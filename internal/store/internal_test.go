package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"orbit/internal/model"
)

const appGeneratedPrompt = "This is an app-generated request for a suggested next user message. The user did not write this message. Your suggestion will appear in the user's empty message composer."

func TestCodexAppGeneratedSessionsHidden(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := New(path)
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "real", Prompt: "修复登录问题"})
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "bg", Prompt: appGeneratedPrompt})
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "zbg", Prompt: appGeneratedPrompt})
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "SessionStart", SessionID: "untitled"})

	bg, ok := st.GetSession("codex:bg")
	if !ok || !bg.Internal || !bg.IsInternal() || bg.Status != model.StatusWorking {
		t.Fatalf("background session = %+v ok=%v", bg, ok)
	}
	snap := st.Snapshot(nil, model.ACPStatus{})
	seen := map[string]bool{}
	for _, s := range snap.Sessions {
		seen[s.Key] = true
	}
	if seen["codex:bg"] {
		t.Fatal("background codex session leaked into snapshot")
	}
	if !seen["codex:real"] || !seen["zcode:zbg"] || !seen["codex:untitled"] {
		t.Fatalf("visible sessions = %v", seen)
	}
	for _, s := range st.Sessions() {
		if s.Key == "codex:bg" {
			t.Fatal("background codex session leaked into Sessions()")
		}
	}
	if zbg, ok := st.GetSession("zcode:zbg"); !ok || zbg.Internal {
		t.Fatalf("non-codex session must stay visible: %+v ok=%v", zbg, ok)
	}

	// Stop replaces LastMessage with assistant output; the internal flag keeps
	// the session hidden.
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "Stop", SessionID: "bg", LastMessage: "建议回复内容"})
	bg, _ = st.GetSession("codex:bg")
	if !bg.Internal || !bg.IsInternal() {
		t.Fatalf("stopped background session = %+v", bg)
	}
	for _, s := range st.Snapshot(nil, model.ACPStatus{}).Sessions {
		if s.Key == "codex:bg" {
			t.Fatal("stopped background session leaked into snapshot")
		}
	}

	reloaded := New(path)
	bg, ok = reloaded.GetSession("codex:bg")
	if !ok || !bg.Internal {
		t.Fatalf("reloaded background = %+v ok=%v", bg, ok)
	}
	for _, s := range reloaded.Snapshot(nil, model.ACPStatus{}).Sessions {
		if s.Key == "codex:bg" {
			t.Fatal("reloaded snapshot leaked background session")
		}
	}
}

func TestLegacyCodexBackgroundSessionsHiddenOnLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	legacy := map[string]any{
		"sessions": map[string]any{
			"codex:bg-title": map[string]any{
				"key": "codex:bg-title", "agent": "codex", "sessionId": "bg-title",
				"title":     model.Truncate(appGeneratedPrompt, 64),
				"status":    "idle",
				"source":    "hook",
				"updatedAt": 1,
			},
			"codex:bg-last": map[string]any{
				"key": "codex:bg-last", "agent": "codex", "sessionId": "bg-last",
				"lastMessage": appGeneratedPrompt,
				"status":      "done",
				"source":      "hook",
				"updatedAt":   1,
			},
			"codex:untitled": map[string]any{
				"key": "codex:untitled", "agent": "codex", "sessionId": "untitled",
				"status": "idle", "source": "hook", "updatedAt": 1,
			},
			"claude:plain": map[string]any{
				"key": "claude:plain", "agent": "claude", "sessionId": "plain",
				"title": appGeneratedPrompt, "status": "idle", "source": "hook", "updatedAt": 1,
			},
		},
		"messages": []any{},
	}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	st := New(path)
	for _, key := range []string{"codex:bg-title", "codex:bg-last"} {
		s, ok := st.GetSession(key)
		if !ok || !s.Internal {
			t.Fatalf("legacy %s = %+v ok=%v", key, s, ok)
		}
	}
	seen := map[string]bool{}
	for _, s := range st.Snapshot(nil, model.ACPStatus{}).Sessions {
		seen[s.Key] = true
	}
	if seen["codex:bg-title"] || seen["codex:bg-last"] {
		t.Fatalf("legacy background leaked: %v", seen)
	}
	if !seen["codex:untitled"] || !seen["claude:plain"] {
		t.Fatalf("normal sessions missing: %v", seen)
	}
}
