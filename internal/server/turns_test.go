package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"unicode/utf8"

	"orbit/internal/model"
)

func TestSessionTurnsCaptureDedupeAndAPI(t *testing.T) {
	e := newTestEnv(t)

	code, body := e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"UserPromptSubmit","session_id":"z1","prompt":"第一问"}`)
	if code != http.StatusOK {
		t.Fatalf("prompt hook = %d %s", code, body)
	}
	code, body = e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"Stop","session_id":"z1","last_assistant_message":"第一答"}`)
	if code != http.StatusOK {
		t.Fatalf("stop hook = %d %s", code, body)
	}
	code, body = e.do(t, http.MethodPost, "/api/messages", map[string]any{
		"sessionKey": "zcode:z1", "text": "第二问",
	})
	if code != http.StatusOK {
		t.Fatalf("message = %d %s", code, body)
	}
	// The same text arriving later from the agent runtime must not duplicate
	// the panel turn.
	code, body = e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"UserPromptSubmit","session_id":"z1","prompt":"第二问"}`)
	if code != http.StatusOK {
		t.Fatalf("prompt hook 2 = %d %s", code, body)
	}
	snap := e.state(t)
	if len(snap.Turns) != 3 {
		t.Fatalf("turns after panel+prompt = %+v", snap.Turns)
	}
	if snap.TurnsRev == 0 {
		t.Fatal("turnsRev = 0")
	}

	// Stop records the assistant turn even if the same hook then claims the
	// queued message as a continuation prompt.
	code, body = e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"Stop","session_id":"z1","last_assistant_message":"第二答"}`)
	if code != http.StatusOK {
		t.Fatalf("stop hook 2 = %d %s", code, body)
	}
	// A wrapped cross-agent delivery must not become a user turn.
	code, body = e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"UserPromptSubmit","session_id":"z1","prompt":"[Orbit · 来自 Codex · am-1 · 会话 c1]\n\n请核对"}`)
	if code != http.StatusOK {
		t.Fatalf("wrapped prompt = %d %s", code, body)
	}
	// SubagentStop must not become an assistant turn.
	code, body = e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"SubagentStop","session_id":"z1","last_assistant_message":"子任务结果"}`)
	if code != http.StatusOK {
		t.Fatalf("subagent stop = %d %s", code, body)
	}
	// A direct agent-app prompt without a matching panel message is recorded.
	code, body = e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"UserPromptSubmit","session_id":"z1","prompt":"第三问"}`)
	if code != http.StatusOK {
		t.Fatalf("prompt hook 3 = %d %s", code, body)
	}
	code, body = e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"Stop","session_id":"z1","last_assistant_message":"第三答"}`)
	if code != http.StatusOK {
		t.Fatalf("stop hook 3 = %d %s", code, body)
	}
	snap = e.state(t)
	if len(snap.Turns) != 6 {
		t.Fatalf("final turns = %+v", snap.Turns)
	}
	want := []struct{ role, text string }{
		{model.TurnRoleUser, "第一问"},
		{model.TurnRoleAssistant, "第一答"},
		{model.TurnRoleUser, "第二问"},
		{model.TurnRoleAssistant, "第二答"},
		{model.TurnRoleUser, "第三问"},
		{model.TurnRoleAssistant, "第三答"},
	}
	for i, w := range want {
		if snap.Turns[i].Role != w.role || snap.Turns[i].Text != w.text {
			t.Fatalf("turn[%d] = %+v, want %+v", i, snap.Turns[i], w)
		}
	}

	code, raw := e.do(t, http.MethodGet, "/api/sessions/turns?sessionKey=zcode:z1", nil)
	if code != http.StatusOK {
		t.Fatalf("turns API = %d %s", code, raw)
	}
	var out struct {
		SessionKey string       `json:"sessionKey"`
		TurnsRev   uint64       `json:"turnsRev"`
		Turns      []model.Turn `json:"turns"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode turns API: %v (%s)", err, raw)
	}
	if out.SessionKey != "zcode:z1" || out.TurnsRev == 0 || len(out.Turns) != 6 || out.Turns[5].Text != "第三答" {
		t.Fatalf("turns API out = %+v", out)
	}
}

func TestSessionTurnsPreviewFullAndErrors(t *testing.T) {
	e := newTestEnv(t)
	code, body := e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"UserPromptSubmit","session_id":"full","prompt":"长篇回答测试"}`)
	if code != http.StatusOK {
		t.Fatalf("prompt hook = %d %s", code, body)
	}
	long := strings.Repeat("答", 500)
	payload, _ := json.Marshal(map[string]any{
		"hook_event_name":        "Stop",
		"session_id":             "full",
		"last_assistant_message": long,
	})
	code, body = e.do(t, http.MethodPost, "/api/hooks/codex", payload)
	if code != http.StatusOK {
		t.Fatalf("stop hook = %d %s", code, body)
	}
	snap := e.state(t)
	if len(snap.Turns) != 2 || !snap.Turns[1].Truncated {
		t.Fatalf("snapshot turns = %+v", snap.Turns)
	}
	if n := utf8.RuneCountInString(snap.Turns[1].Text); n > 160 {
		t.Fatalf("preview runes = %d", n)
	}
	code, raw := e.do(t, http.MethodGet, "/api/sessions/turns?sessionKey=codex:full", nil)
	if code != http.StatusOK {
		t.Fatalf("turns API = %d %s", code, raw)
	}
	var out struct {
		Turns []model.Turn `json:"turns"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Turns) != 2 || out.Turns[1].Text != long || out.Turns[1].Truncated {
		t.Fatalf("full turn = %+v", out.Turns[1])
	}

	if code, _ := e.do(t, http.MethodGet, "/api/sessions/turns", nil); code != http.StatusBadRequest {
		t.Fatalf("missing sessionKey = %d, want 400", code)
	}
	if code, _ := e.do(t, http.MethodGet, "/api/sessions/turns?sessionKey=codex:nope", nil); code != http.StatusNotFound {
		t.Fatalf("unknown session = %d, want 404", code)
	}
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/sessions/turns?sessionKey=codex:full", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-token turns API = %d, want 401", resp.StatusCode)
	}
}

func TestDispatchPreviewGuardsDelivery(t *testing.T) {
	e := newTestEnv(t)
	e.do(t, http.MethodPost, "/api/hooks/zcode", `{"hook_event_name":"SessionStart","session_id":"test"}`)
	s := e.state(t).Sessions[0]
	send := func(rev int64, text string, want int) {
		t.Helper()
		got, _ := e.do(t, http.MethodPost, "/api/messages", map[string]any{
			"sessionKey": s.Key, "text": text, "dispatchRevision": rev,
		})
		if got != want {
			t.Fatalf("status %d want %d", got, want)
		}
	}
	send(s.UpdatedAt-1, "stale", 409)
	send(s.UpdatedAt, strings.Repeat("核", 7000), 400)
	send(s.UpdatedAt, "review", 200)
	send(s.UpdatedAt, "duplicate", 409)
	if messages := e.state(t).Messages; len(messages) != 1 || messages[0].Text != "review" {
		t.Fatal("unexpected delivery")
	}
}
