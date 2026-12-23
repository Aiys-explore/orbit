//go:build windows

package hud

import (
	"path/filepath"
	"testing"

	"orbit/internal/model"
	"orbit/internal/store"
)

func TestViewFromSnapshotOmitsUninstalledAgent(t *testing.T) {
	st := store.New(filepath.Join(t.TempDir(), "state.json"))
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "c1", Prompt: "codex"})
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "z1", Prompt: "zcode"})
	snap := st.Snapshot([]model.ClientInfo{
		{Agent: "codex", Installed: true},
		{Agent: "zcode", Installed: false},
	}, model.ACPStatus{})

	view := viewFromSnapshot(snap)
	if len(view.marks) != 1 || view.marks[0].Agent != "codex" {
		t.Fatalf("marks = %+v, want only codex", view.marks)
	}
	if view.sum.Total != 1 || view.sum.Working != 1 {
		t.Fatalf("summary = %+v, want 1 session working", view.sum)
	}
	if len(view.sessions) != 1 || view.sessions[0].Agent != "codex" {
		t.Fatalf("view sessions = %+v", view.sessions)
	}
}
