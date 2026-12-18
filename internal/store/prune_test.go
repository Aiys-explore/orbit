package store

import (
	"path/filepath"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestPruneInactiveSessions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := New(path)
	base := time.Unix(1_800_000_000, 0)
	st.now = func() time.Time { return base }

	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "old-idle"})
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "SessionEnd", SessionID: "old-idle"})
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "old-done"})
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "Stop", SessionID: "old-done"})
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "old-working"})
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "PermissionRequest", SessionID: "old-waiting", ToolName: "shell"})
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "old-queued-msg"})
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "SessionEnd", SessionID: "old-queued-msg"})
	st.AddMessage(model.Message{Agent: "zcode", SessionKey: "zcode:old-queued-msg", Text: "still pending"})

	// A session right at the 30-day boundary is kept.
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "boundary"})
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "SessionEnd", SessionID: "boundary"})

	now := base.Add(31 * 24 * time.Hour)
	st.now = func() time.Time { return now }
	st.ApplyHookEvent(model.HookEvent{Agent: "minimax-code", Name: "UserPromptSubmit", SessionID: "fresh"})
	st.ApplyHookEvent(model.HookEvent{Agent: "minimax-code", Name: "SessionEnd", SessionID: "fresh"})

	// Move the boundary session to exactly 30 days before now.
	st.mu.Lock()
	boundary := st.sessions["codex:boundary"]
	boundary.UpdatedAt = now.Add(-30 * 24 * time.Hour).UnixMilli()
	boundary.LastEventAt = boundary.UpdatedAt
	st.mu.Unlock()

	removed := st.PruneInactiveSessions(now.UnixMilli(), SessionRetentionMs)
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	for _, key := range []string{"codex:old-idle", "codex:old-done"} {
		if _, ok := st.GetSession(key); ok {
			t.Fatalf("%s should be pruned", key)
		}
	}
	for _, key := range []string{"codex:old-working", "zcode:old-waiting", "zcode:old-queued-msg", "codex:boundary", "minimax-code:fresh"} {
		if _, ok := st.GetSession(key); !ok {
			t.Fatalf("%s should be kept", key)
		}
	}

	// The prune is persisted.
	reloaded := New(path)
	if _, ok := reloaded.GetSession("codex:old-idle"); ok {
		t.Fatal("pruned session reloaded from disk")
	}
	if _, ok := reloaded.GetSession("codex:boundary"); !ok {
		t.Fatal("kept session missing after reload")
	}
}
