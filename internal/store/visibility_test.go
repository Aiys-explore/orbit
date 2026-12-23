package store

import (
	"strings"
	"testing"

	"orbit/internal/model"
)

func TestSnapshotHidesUninstalledAgents(t *testing.T) {
	st := newTestStore(t)
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "c1", Prompt: "codex prompt"})
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "z1", Prompt: "zcode prompt"})
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "PermissionRequest", SessionID: "z1", ToolName: "shell"})
	st.EnsureSession("other", "o1", "other agent", false)

	raw := st.Snapshot(nil, model.ACPStatus{})
	if len(raw.Sessions) != 3 || len(raw.Approvals) != 1 {
		t.Fatalf("unfiltered snapshot = %d sessions, %d approvals", len(raw.Sessions), len(raw.Approvals))
	}

	clients := []model.ClientInfo{
		{Agent: "codex", Installed: true},
		{Agent: "zcode", Installed: false},
	}
	snap := st.Snapshot(clients, model.ACPStatus{})
	if len(snap.Sessions) != 2 {
		t.Fatalf("filtered sessions = %+v", snap.Sessions)
	}
	for _, s := range snap.Sessions {
		if s.Agent == "zcode" {
			t.Fatalf("uninstalled zcode session leaked into snapshot: %+v", s)
		}
	}
	seenOther := false
	for _, s := range snap.Sessions {
		if s.Agent == "other" {
			seenOther = true
		}
	}
	if !seenOther {
		t.Fatal("agent missing from clients must stay visible")
	}
	if len(snap.Approvals) != 0 {
		t.Fatalf("filtered approvals = %+v", snap.Approvals)
	}
	for _, ev := range snap.Timeline {
		if strings.HasPrefix(ev.SessionKey, "zcode:") {
			t.Fatalf("uninstalled timeline event leaked: %+v", ev)
		}
	}
	for _, turn := range snap.Turns {
		if strings.HasPrefix(turn.SessionKey, "zcode:") {
			t.Fatalf("uninstalled turn leaked: %+v", turn)
		}
	}
	if len(snap.Timeline) == 0 || len(snap.Turns) == 0 {
		t.Fatalf("installed agent timeline/turns missing: %d timeline, %d turns", len(snap.Timeline), len(snap.Turns))
	}

	// State is only hidden from snapshots; the stored session and approval
	// remain readable and return once the agent is installed again.
	if _, ok := st.GetSession("zcode:z1"); !ok {
		t.Fatal("hidden session was removed from the store")
	}
	again := st.Snapshot([]model.ClientInfo{
		{Agent: "codex", Installed: true},
		{Agent: "zcode", Installed: true},
	}, model.ACPStatus{})
	if len(again.Sessions) != 3 || len(again.Approvals) != 1 {
		t.Fatalf("reinstalled snapshot = %d sessions, %d approvals", len(again.Sessions), len(again.Approvals))
	}
}
