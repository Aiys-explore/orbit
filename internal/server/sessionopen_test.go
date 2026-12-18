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

func rejectOpenCalls(t *testing.T, e *testEnv) {
	t.Helper()
	e.srv.OpenURL = func(string) error {
		t.Fatal("OpenURL should not be called")
		return nil
	}
	e.srv.FocusApp = func(string) openapp.FocusResult {
		t.Fatal("FocusApp should not be called")
		return openapp.FocusResult{}
	}
}

func TestOpenSessionCodexDeepLink(t *testing.T) {
	e := newTestEnv(t)
	const id = "01a281d1-f349-73c1-ba2d-ffd009f95bb8"
	seedSession(e, "codex", id)
	var opened string
	e.srv.OpenURL = func(u string) error { opened = u; return nil }
	e.srv.FocusApp = func(string) openapp.FocusResult {
		t.Fatal("FocusApp should not be called for codex")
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

func TestOpenSessionCodexRejectsBadIDAndOpenError(t *testing.T) {
	e := newTestEnv(t)
	seedSession(e, "codex", "not-a-uuid")
	rejectOpenCalls(t, e)
	code, out := postOpenSession(t, e, "codex:not-a-uuid")
	if code != http.StatusOK || out["ok"] != false || !strings.Contains(out["reason"].(string), "UUID") {
		t.Fatalf("bad uuid = %d %+v", code, out)
	}

	const id = "01a281d1-f349-73c1-ba2d-ffd009f95bb8"
	seedSession(e, "codex", id)
	e.srv.OpenURL = func(string) error { return errors.New("boom") }
	code, out = postOpenSession(t, e, "codex:"+id)
	if code != http.StatusOK || out["ok"] != false || !strings.Contains(out["reason"].(string), "boom") {
		t.Fatalf("open error = %d %+v", code, out)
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

func TestOpenSessionUnsupportedAndMissing(t *testing.T) {
	e := newTestEnv(t)
	seedSession(e, "claude", "c1")
	rejectOpenCalls(t, e)
	code, out := postOpenSession(t, e, "claude:c1")
	if code != http.StatusOK || out["ok"] != false || out["action"] != "none" {
		t.Fatalf("unsupported = %d %+v", code, out)
	}
	code, raw := e.do(t, http.MethodPost, "/api/sessions/open", map[string]string{"key": "codex:missing"})
	if code != http.StatusNotFound {
		t.Fatalf("missing session = %d %s", code, raw)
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
