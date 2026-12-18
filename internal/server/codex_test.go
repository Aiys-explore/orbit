package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"orbit/internal/hooks"
	"orbit/internal/model"
)

func TestCodexActiveMessageUsesStopContinuation(t *testing.T) {
	e := newTestEnv(t)
	if _, err := hooks.Install("codex", e.srv.Exe); err != nil {
		t.Fatalf("install codex hooks: %v", err)
	}
	code, _ := e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"UserPromptSubmit","session_id":"c-1","prompt":"start"}`)
	if code != http.StatusOK {
		t.Fatalf("prompt hook = %d", code)
	}
	// While the turn is active the message waits for the Stop hook; codex CLI
	// must not be required.
	t.Setenv("PATH", t.TempDir())
	code, body := e.do(t, http.MethodPost, "/api/messages", map[string]any{
		"sessionKey": "codex:c-1", "text": "继续",
	})
	if code != http.StatusOK {
		t.Fatalf("message = %d %s", code, body)
	}
	code, body = e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"Stop","session_id":"c-1"}`)
	if code != http.StatusOK {
		t.Fatalf("stop hook = %d %s", code, body)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if out["decision"] != "block" || out["reason"] != "继续" {
		t.Fatalf("stop response = %s", body)
	}
	snap := e.state(t)
	if len(snap.Messages) != 1 || snap.Messages[0].Status != "delivered" || snap.Messages[0].Delivery != "hook:stop" {
		t.Fatalf("messages = %+v", snap.Messages)
	}
	if snap.Sessions[0].Status != model.StatusWorking {
		t.Fatalf("session = %+v", snap.Sessions[0])
	}
}

func TestCodexIdleMessageFailsWithoutCLI(t *testing.T) {
	e := newTestEnv(t)
	code, _ := e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"UserPromptSubmit","session_id":"c-1","prompt":"start"}`)
	if code != http.StatusOK {
		t.Fatalf("prompt hook = %d", code)
	}
	code, _ = e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"Stop","session_id":"c-1"}`)
	if code != http.StatusOK {
		t.Fatalf("stop hook = %d", code)
	}
	t.Setenv("PATH", t.TempDir())
	code, body := e.do(t, http.MethodPost, "/api/messages", map[string]any{
		"sessionKey": "codex:c-1", "text": "hi",
	})
	if code != http.StatusOK {
		t.Fatalf("message = %d %s", code, body)
	}
	waitFor(t, 3*time.Second, "failed codex message", func() bool {
		snap := e.state(t)
		return len(snap.Messages) == 1 && snap.Messages[0].Status == "failed" &&
			strings.Contains(snap.Messages[0].Error, "未找到 codex")
	})
}

func TestCodexActiveMessageFallsBackToQueueWhenHooksMissing(t *testing.T) {
	e := newTestEnv(t)
	code, _ := e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"UserPromptSubmit","session_id":"c-2","prompt":"start"}`)
	if code != http.StatusOK {
		t.Fatalf("prompt hook = %d", code)
	}
	t.Setenv("PATH", t.TempDir())
	code, body := e.do(t, http.MethodPost, "/api/messages", map[string]any{
		"sessionKey": "codex:c-2", "text": "hi",
	})
	if code != http.StatusOK {
		t.Fatalf("message = %d %s", code, body)
	}
	waitFor(t, 3*time.Second, "queue fallback without hooks", func() bool {
		snap := e.state(t)
		return len(snap.Messages) == 1 && snap.Messages[0].Status == "failed" &&
			snap.Messages[0].Delivery == "codex-queue" &&
			strings.Contains(snap.Messages[0].Error, "未找到 codex")
	})
}
