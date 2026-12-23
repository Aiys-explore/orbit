package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"orbit/internal/model"
	"orbit/internal/openapp"
)

func seedSession(e *testEnv, agent, sid string) {
	e.st.ApplyHookEvent(model.HookEvent{Agent: agent, Name: "SessionStart", SessionID: sid})
}

func postOpenSession(t *testing.T, e *testEnv, key string) (int, map[string]any) {
	t.Helper()
	code, raw := e.do(t, http.MethodPost, "/api/sessions/open", map[string]string{"key": key})
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode open response %q: %v", raw, err)
	}
	return code, out
}

func TestOpenSessionCodexDeepLink(t *testing.T) {
	e := newTestEnv(t)
	const id = "01a281d1-f349-73c1-ba2d-ffd009f95bb8"
	seedSession(e, "codex", id)
	var opened string
	e.srv.OpenURL = func(u string) error { opened = u; return nil }
	e.srv.FocusApp = func(string) openapp.FocusResult {
		t.Fatal("FocusApp should not be called when the codex deep link works")
		return openapp.FocusResult{}
	}

	code, out := postOpenSession(t, e, "codex:"+id)
	if code != http.StatusOK || out["ok"] != true || out["action"] != "deep-link" {
		t.Fatalf("open codex = %d %+v", code, out)
	}
	if opened != "codex://threads/"+id {
		t.Fatalf("opened URL = %q", opened)
	}
}

func TestOpenSessionCodexFallsBackToForeground(t *testing.T) {
	e := newTestEnv(t)
	// A non-UUID Codex session cannot be deep linked, so the Codex window is
	// brought to the foreground instead.
	seedSession(e, "codex", "not-a-uuid")
	var focused []string
	e.srv.OpenURL = func(string) error {
		t.Fatal("OpenURL should not be called for a non-UUID session")
		return nil
	}
	e.srv.FocusApp = func(agent string) openapp.FocusResult {
		focused = append(focused, agent)
		return openapp.FocusResult{OK: true}
	}
	code, out := postOpenSession(t, e, "codex:not-a-uuid")
	if code != http.StatusOK || out["ok"] != true || out["action"] != "foreground" {
		t.Fatalf("bad uuid fallback = %d %+v", code, out)
	}
	if _, hasReason := out["reason"]; hasReason {
		t.Fatalf("successful fallback should not carry a reason: %+v", out)
	}

	// A failing deep link also falls back to foregrounding Codex.
	const id = "01a281d1-f349-73c1-ba2d-ffd009f95bb8"
	seedSession(e, "codex", id)
	e.srv.OpenURL = func(string) error { return errors.New("boom") }
	e.srv.FocusApp = func(agent string) openapp.FocusResult {
		focused = append(focused, "fallback:"+agent)
		return openapp.FocusResult{OK: true}
	}
	code, out = postOpenSession(t, e, "codex:"+id)
	if code != http.StatusOK || out["ok"] != true || out["action"] != "foreground" {
		t.Fatalf("open error fallback = %d %+v", code, out)
	}

	// When both the deep link and the window focus fail, the reason mentions
	// the deep-link failure first and then the focus failure.
	e.srv.FocusApp = func(agent string) openapp.FocusResult {
		focused = append(focused, "fail:"+agent)
		return openapp.FocusResult{Reason: "Windows 未允许自动切换前台窗口"}
	}
	code, out = postOpenSession(t, e, "codex:"+id)
	if code != http.StatusOK || out["ok"] != false || out["action"] != "foreground" {
		t.Fatalf("both failed = %d %+v", code, out)
	}
	reason, _ := out["reason"].(string)
	if !strings.Contains(reason, "boom") || !strings.Contains(reason, "Windows") {
		t.Fatalf("combined reason = %q", reason)
	}
	want := []string{"codex", "fallback:codex", "fail:codex"}
	if len(focused) != len(want) {
		t.Fatalf("focused = %v, want %v", focused, want)
	}
	for i := range want {
		if focused[i] != want[i] {
			t.Fatalf("focused = %v, want %v", focused, want)
		}
	}
}

func TestOpenSessionForegroundsZCodeAndMiniMax(t *testing.T) {
	e := newTestEnv(t)
	seedSession(e, "zcode", "sess_z")
	seedSession(e, "minimax-code", "mvs_1")
	var focused []string
	e.srv.OpenURL = func(string) error {
		t.Fatal("OpenURL should not be called")
		return nil
	}
	e.srv.FocusApp = func(agent string) openapp.FocusResult {
		focused = append(focused, agent)
		return openapp.FocusResult{OK: true}
	}

	for _, tc := range []struct{ key, agent string }{
		{"zcode:sess_z", "zcode"},
		{"minimax-code:mvs_1", "minimax-code"},
	} {
		code, out := postOpenSession(t, e, tc.key)
		if code != http.StatusOK || out["ok"] != true || out["action"] != "foreground" {
			t.Fatalf("open %s = %d %+v", tc.key, code, out)
		}
	}
	if len(focused) != 2 || focused[0] != "zcode" || focused[1] != "minimax-code" {
		t.Fatalf("focused = %v", focused)
	}

	e.srv.FocusApp = func(string) openapp.FocusResult {
		return openapp.FocusResult{Reason: "Windows 未允许自动切换前台窗口"}
	}
	code, out := postOpenSession(t, e, "zcode:sess_z")
	if code != http.StatusOK || out["ok"] != false || !strings.Contains(out["reason"].(string), "Windows") {
		t.Fatalf("focus failure = %d %+v", code, out)
	}
}

func TestOpenSessionUnsupportedFallsBackToFocusAttempt(t *testing.T) {
	e := newTestEnv(t)
	seedSession(e, "claude", "c1")
	e.srv.OpenURL = func(string) error {
		t.Fatal("OpenURL should not be called for claude")
		return nil
	}
	// Agents without a session deep link are still sent to FocusApp; here the
	// real openapp resolver reports that claude has no window target.
	var focused []string
	e.srv.FocusApp = func(agent string) openapp.FocusResult {
		focused = append(focused, agent)
		return openapp.FocusResult{Reason: "该 Agent 暂不支持窗口前置"}
	}
	code, out := postOpenSession(t, e, "claude:c1")
	if code != http.StatusOK || out["ok"] != false || out["action"] != "foreground" {
		t.Fatalf("unsupported = %d %+v", code, out)
	}
	if !strings.Contains(out["reason"].(string), "暂不支持窗口前置") {
		t.Fatalf("unsupported reason = %+v", out)
	}
	if len(focused) != 1 || focused[0] != "claude" {
		t.Fatalf("focused = %v, want [claude]", focused)
	}

	// If a focus target exists for any agent, the same request succeeds via
	// the foreground fallback.
	e.srv.FocusApp = func(string) openapp.FocusResult { return openapp.FocusResult{OK: true} }
	code, out = postOpenSession(t, e, "claude:c1")
	if code != http.StatusOK || out["ok"] != true || out["action"] != "foreground" {
		t.Fatalf("foregrounded unsupported = %d %+v", code, out)
	}

	code, raw := e.do(t, http.MethodPost, "/api/sessions/open", map[string]string{"key": "codex:missing"})
	if code != http.StatusNotFound {
		t.Fatalf("missing session = %d %s", code, raw)
	}
}

func TestOpenSessionMethodSharedByHUDAndHTTP(t *testing.T) {
	e := newTestEnv(t)
	seedSession(e, "zcode", "sess_z")
	e.srv.FocusApp = func(agent string) openapp.FocusResult {
		if agent != "zcode" {
			t.Fatalf("FocusApp(%q), want zcode", agent)
		}
		return openapp.FocusResult{OK: true}
	}
	res, found := e.srv.OpenSession("zcode:sess_z")
	if !found || !res.OK || res.Action != "foreground" || res.Agent != "zcode" || res.SessionID != "sess_z" {
		t.Fatalf("OpenSession = %+v found=%v", res, found)
	}
	if _, found := e.srv.OpenSession("zcode:missing"); found {
		t.Fatal("unknown session key should report found=false")
	}
	if _, found := e.srv.OpenSession("   "); found {
		t.Fatal("blank session key should report found=false")
	}
	rows := readActionLog(t, e)
	if len(rows) != 1 || rows[0]["key"] != "zcode:sess_z" || rows[0]["action"] != "foreground" || rows[0]["ok"] != true {
		t.Fatalf("action log rows = %+v", rows)
	}
}

func TestOpenSessionByIDForUntrackedTaskSession(t *testing.T) {
	e := newTestEnv(t)
	const id = "01a2964c-58ae-7f31-a673-4636f7749233"
	var opened string
	e.srv.OpenURL = func(u string) error { opened = u; return nil }
	e.srv.FocusApp = func(string) openapp.FocusResult {
		t.Fatal("FocusApp should not be called when the Codex deep link works")
		return openapp.FocusResult{}
	}
	code, raw := e.do(t, http.MethodPost, "/api/sessions/open", map[string]string{
		"agent": "codex", "sessionId": id,
	})
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode open response %q: %v", raw, err)
	}
	if code != http.StatusOK || out["ok"] != true || out["action"] != "deep-link" {
		t.Fatalf("open untracked codex = %d %+v", code, out)
	}
	if opened != "codex://threads/"+id {
		t.Fatalf("opened URL = %q", opened)
	}

	// Non-deep-link agents foreground their window even without a tracked session.
	var focused []string
	e.srv.OpenURL = func(string) error {
		t.Fatal("OpenURL should not be called for zcode")
		return nil
	}
	e.srv.FocusApp = func(agent string) openapp.FocusResult {
		focused = append(focused, agent)
		return openapp.FocusResult{OK: true}
	}
	code, raw = e.do(t, http.MethodPost, "/api/sessions/open", map[string]string{
		"agent": "zcode", "sessionId": "sess_task_1",
	})
	out = nil
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode open response %q: %v", raw, err)
	}
	if code != http.StatusOK || out["ok"] != true || out["action"] != "foreground" {
		t.Fatalf("open untracked zcode = %d %+v", code, out)
	}
	if len(focused) != 1 || focused[0] != "zcode" {
		t.Fatalf("focused = %v", focused)
	}

	// A key-only request for a missing tracked session stays 404.
	code, _ = e.do(t, http.MethodPost, "/api/sessions/open", map[string]string{"key": "codex:missing"})
	if code != http.StatusNotFound {
		t.Fatalf("missing tracked key = %d, want 404", code)
	}
	// Agent/sessionId pairs still need both fields.
	code, _ = e.do(t, http.MethodPost, "/api/sessions/open", map[string]string{"agent": "codex"})
	if code != http.StatusBadRequest {
		t.Fatalf("missing sessionId = %d, want 400", code)
	}
}

func TestIsUUID(t *testing.T) {
	cases := map[string]bool{
		"01a281d1-f349-73c1-ba2d-ffd009f95bb8": true,
		"01A281D1-F349-73C1-BA2D-FFD009F95BB8": true,
		"01a281d1f34973c1ba2dffd009f95bb8":     false,
		"01a281d1-f349-73c1-ba2d-ffd009f95bb":  false,
		"01a281d1-f349-73c1-ba2d-ffd009f95bbz": false,
		"":                                     false,
	}
	for in, want := range cases {
		if got := isUUID(in); got != want {
			t.Fatalf("isUUID(%q) = %v, want %v", in, got, want)
		}
	}
}
