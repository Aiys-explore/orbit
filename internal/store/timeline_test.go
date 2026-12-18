package store

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"orbit/internal/model"
)

func snapshotTimeline(st *Store) []model.TimelineEvent {
	return st.Snapshot(nil, model.ACPStatus{}).Timeline
}

func TestTimelineRecordsHookAndApprovalFlow(t *testing.T) {
	st := newTestStore(t)
	base := time.Unix(1_800_000_000, 0)
	cur := base
	st.now = func() time.Time { return cur }
	step := func() { cur = cur.Add(time.Second) }

	key, _ := st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "UserPromptSubmit", SessionID: "t1", Prompt: "修复登录\n第二行说明",
	})
	step()
	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "PreToolUse", SessionID: "t1", ToolName: "shell",
		ToolInput: json.RawMessage(`{"command":"go test ./..."}`),
	})
	step()
	_, approvalID := st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "PermissionRequest", SessionID: "t1", ToolName: "shell",
		ToolInput: json.RawMessage(`{"command":"rm -rf build"}`),
	})
	step()
	if _, err := st.ResolveApproval(approvalID, "allow_once", ""); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	step()
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "PostToolUse", SessionID: "t1", ToolName: "shell"})
	step()
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "Stop", SessionID: "t1", LastMessage: "已修复\n附注"})

	events := snapshotTimeline(st)
	want := []struct{ kind, label, detail, status string }{
		{model.TimelinePrompt, "", "修复登录", ""},
		{model.TimelineTool, "shell", "go test ./...", ""},
		{model.TimelineApproval, "shell", "rm -rf build", ""},
		{model.TimelineApprovalDone, "shell", "", "allowed"},
		{model.TimelineToolDone, "shell", "", ""},
		{model.TimelineStop, "", "已修复", ""},
	}
	if len(events) != len(want) {
		t.Fatalf("events = %+v", events)
	}
	seenIDs := map[string]bool{}
	for i, w := range want {
		ev := events[i]
		if ev.SessionKey != key || ev.Kind != w.kind || ev.Label != w.label ||
			ev.Detail != w.detail || ev.Status != w.status {
			t.Fatalf("event[%d] = %+v, want %+v", i, ev, w)
		}
		if ev.ID == "" || seenIDs[ev.ID] {
			t.Fatalf("bad event id: %+v", ev)
		}
		seenIDs[ev.ID] = true
		if wantAt := base.Add(time.Duration(i) * time.Second).UnixMilli(); ev.At != wantAt {
			t.Fatalf("event[%d].At = %d, want %d", i, ev.At, wantAt)
		}
	}
	if events[2].Ref != approvalID || events[3].Ref != approvalID {
		t.Fatalf("approval refs = %q / %q, want %q", events[2].Ref, events[3].Ref, approvalID)
	}
}

func TestTimelineRecordsExpiredAndCancelledApprovals(t *testing.T) {
	st := newTestStore(t)
	_, id := st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "PermissionRequest", SessionID: "e1", ToolName: "shell",
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := st.WaitApproval(ctx, id, time.Second); ok {
		t.Fatal("wait should fail after cancel")
	}
	events := snapshotTimeline(st)
	if len(events) != 2 || events[0].Kind != model.TimelineApproval ||
		events[1].Kind != model.TimelineApprovalDone || events[1].Status != "cancelled" {
		t.Fatalf("events after cancel = %+v", events)
	}

	key, id2 := st.ApplyHookEvent(model.HookEvent{
		Agent: "zcode", Name: "PermissionRequest", SessionID: "e2", ToolName: "write",
	})
	st.CancelApprovalsForSession(key, "cancelled")
	events = snapshotTimeline(st)
	found := 0
	for _, ev := range events {
		if ev.SessionKey == key && ev.Kind == model.TimelineApprovalDone && ev.Ref == id2 && ev.Status == "cancelled" {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("cancel event for %s not recorded: %+v", key, events)
	}
}

func TestTimelineRingAndSnapshotAreBounded(t *testing.T) {
	st := newTestStore(t)
	base := time.Unix(1_800_000_000, 0)
	cur := base
	st.now = func() time.Time { return cur }

	for i := 0; i < 75; i++ {
		cur = base.Add(time.Duration(i) * time.Millisecond)
		st.ApplyHookEvent(model.HookEvent{
			Agent: "codex", Name: "PreToolUse", SessionID: "ring", ToolName: fmt.Sprintf("t%02d", i),
		})
	}
	events := snapshotTimeline(st)
	if len(events) != maxTimelinePerSession {
		t.Fatalf("events = %d, want %d", len(events), maxTimelinePerSession)
	}
	if events[0].Label != "t15" || events[len(events)-1].Label != "t74" {
		t.Fatalf("ring kept %q..%q", events[0].Label, events[len(events)-1].Label)
	}

	// Ten more sessions overflow the snapshot cap; the newest events win.
	offset := 1000
	for s := 0; s < 10; s++ {
		for i := 0; i < 60; i++ {
			cur = base.Add(time.Duration(offset) * time.Millisecond)
			offset++
			st.ApplyHookEvent(model.HookEvent{
				Agent: "zcode", Name: "PreToolUse", SessionID: fmt.Sprintf("s%d", s), ToolName: "x",
			})
		}
	}
	events = snapshotTimeline(st)
	if len(events) != maxTimelineSnapshot {
		t.Fatalf("snapshot events = %d, want %d", len(events), maxTimelineSnapshot)
	}
	if events[len(events)-1].At != cur.UnixMilli() {
		t.Fatalf("newest event missing: last At %d, want %d", events[len(events)-1].At, cur.UnixMilli())
	}
	for i := 1; i < len(events); i++ {
		if events[i].At < events[i-1].At {
			t.Fatalf("timeline not ordered at %d", i)
		}
	}
}

func TestTimelineSkipsInternalSessions(t *testing.T) {
	st := newTestStore(t)
	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "UserPromptSubmit", SessionID: "bg",
		Prompt: "This is an app-generated request: suggest a reply",
	})
	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "Stop", SessionID: "bg",
	})
	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "UserPromptSubmit", SessionID: "real", Prompt: "正常任务",
	})
	snap := st.Snapshot(nil, model.ACPStatus{})
	if len(snap.Sessions) != 1 || snap.Sessions[0].SessionID != "real" {
		t.Fatalf("sessions = %+v", snap.Sessions)
	}
	if len(snap.Timeline) != 1 || snap.Timeline[0].SessionKey != "codex:real" {
		t.Fatalf("timeline = %+v", snap.Timeline)
	}
}

func TestTimelinePersistsSeedsAndPrunes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := New(path)
	base := time.Unix(1_800_000_000, 0)
	cur := base
	st.now = func() time.Time { return cur }
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "p1", Prompt: "hello"})
	cur = base.Add(time.Second)
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "Stop", SessionID: "p1"})

	reloaded := New(path)
	events := snapshotTimeline(reloaded)
	if len(events) != 2 || events[0].Kind != model.TimelinePrompt || events[1].Kind != model.TimelineStop {
		t.Fatalf("reloaded timeline = %+v", events)
	}
	oldIDs := map[string]bool{events[0].ID: true, events[1].ID: true}
	reloaded.now = func() time.Time { return base.Add(2 * time.Second) }
	reloaded.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "PreToolUse", SessionID: "p1", ToolName: "shell"})
	for _, ev := range snapshotTimeline(reloaded) {
		if ev.Kind == model.TimelineTool && oldIDs[ev.ID] {
			t.Fatalf("new event reused persisted id %q", ev.ID)
		}
	}

	// A state file saved before timelines existed gets one seeded point from
	// the session's recorded last event.
	legacyPath := filepath.Join(t.TempDir(), "legacy.json")
	legacy := `{"sessions":{"codex:legacy":{"key":"codex:legacy","agent":"codex","sessionId":"legacy","status":"done","lastEvent":"Stop","lastEventAt":1700000000000,"updatedAt":1700000000000}}}`
	if err := os.WriteFile(legacyPath, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	seeded := snapshotTimeline(New(legacyPath))
	if len(seeded) != 1 || seeded[0].Kind != model.TimelineStop || seeded[0].At != 1700000000000 ||
		seeded[0].SessionKey != "codex:legacy" || seeded[0].ID == "" {
		t.Fatalf("seeded timeline = %+v", seeded)
	}

	// Pruning old sessions also drops their history.
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "old", Prompt: "old"})
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "SessionEnd", SessionID: "old"})
	later := base.Add(40 * 24 * time.Hour)
	cur = later
	st.now = func() time.Time { return cur }
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "p1", Prompt: "still active"})
	st.PruneInactiveSessions(later.UnixMilli(), SessionRetentionMs)
	for _, ev := range snapshotTimeline(st) {
		if ev.SessionKey == "zcode:old" {
			t.Fatalf("pruned session history kept: %+v", ev)
		}
	}
	reloaded = New(path)
	for _, ev := range snapshotTimeline(reloaded) {
		if ev.SessionKey == "zcode:old" {
			t.Fatalf("pruned session history reloaded: %+v", ev)
		}
	}
}
