package server

import (
	"bytes"
	"net/http"
	"testing"

	"orbit/internal/hud"
	"orbit/internal/model"
)

func TestCompanionLimitedView(t *testing.T) {
	e := newTestEnv(t)
	e.st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "private-id", Prompt: "private-text"})
	auth := e.token
	e.token = ""
	for _, route := range []string{"/api/hud", "/api/companion"} {
		if status, _ := e.do(t, "GET", route, nil); status != http.StatusUnauthorized {
			t.Fatalf("unprotected %s: %d", route, status)
		}
	}
	e.token = auth
	status, body := e.do(t, "GET", "/api/companion", nil)
	if status != 200 || !bytes.Contains(body, []byte(`"agent":"codex"`)) || bytes.Contains(body, []byte("private-")) || bytes.Contains(body, []byte(auth)) {
		t.Fatalf("invalid projection: %s", body)
	}
	if status, _ := e.do(t, "GET", "/api/hud", nil); status != 503 {
		t.Fatal(status)
	}
	e.srv.Desktop = DesktopHandler(hud.NewController())
	for _, input := range []string{`{"command":"exit"}`, `{"through":true}{}`, `{"scale":"one"}`} {
		if status, _ := e.do(t, "POST", "/api/hud", input); status != 400 {
			t.Fatal(status)
		}
	}
}
