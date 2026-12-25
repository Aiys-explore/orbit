package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckSafeBlocksUnlessForced(t *testing.T) {
	act := Activity{PendingApprovals: 1, InFlightDeliveries: 2, ActiveTasks: 1}
	if err := CheckSafe(act, false); err == nil {
		t.Fatal("expected guard to block update")
	}
	if err := CheckSafe(act, true); err != nil {
		t.Fatalf("force should bypass guards: %v", err)
	}
	if err := CheckSafe(Activity{}, false); err != nil {
		t.Fatalf("idle activity should be safe: %v", err)
	}
}

func TestInspectDiskCountsInFlightWork(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "state.json")
	tasks := filepath.Join(dir, "tasks.json")
	if err := os.WriteFile(state, []byte(`{"messages":[{"status":"queued"},{"status":"delivered"},{"status":"delivering"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tasks, []byte(`{"tasks":[{"state":"running"},{"state":"succeeded"},{"state":"queued"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	act := InspectDisk(state, tasks)
	if act.InFlightDeliveries != 2 || act.ActiveTasks != 2 || act.PendingApprovals != 0 {
		t.Fatalf("activity = %+v", act)
	}
}

func TestActivityReasons(t *testing.T) {
	act := Activity{PendingApprovals: 2}
	if !act.Blocked() {
		t.Fatal("expected blocked")
	}
	if got := act.Reasons(); len(got) != 1 || got[0] != "2 条待审批" {
		t.Fatalf("reasons = %v", got)
	}
}
