package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"orbit/internal/persist"
)

func TestTaskManagerWritesSchemaVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	m := newTaskManager(path, 1)
	defer m.StopAll()
	m.mu.Lock()
	m.tasks["task-1"] = &agentTask{ID: "task-1", Agent: "codex", CWD: "x", State: taskStateSucceeded, TimeoutSec: 60, CreatedAtMs: 1}
	m.order = []string{"task-1"}
	m.saveLocked()
	m.mu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if persist.SchemaVersion(raw) != persist.CurrentSchemaVersion {
		t.Fatalf("schema_version missing: %s", raw)
	}
}

func TestTaskManagerLoadsUnversionedTasks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	legacy := `{"tasks":[{"id":"task-old","agent":"codex","cwd":"x","state":"succeeded","timeoutSec":60,"createdAtMs":1,"output":"保留"}]}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	m := newTaskManager(path, 1)
	defer m.StopAll()
	got, ok := m.Get("task-old")
	if !ok || got.Output != "保留" {
		t.Fatalf("legacy task = %+v ok=%v", got, ok)
	}
}

func TestTaskManagerQuarantinesCorruptTasks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	corrupt := []byte("[[[")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	m := newTaskManager(path, 1)
	defer m.StopAll()
	if _, ok := m.Get("task-old"); ok {
		t.Fatal("corrupt tasks.json should load empty")
	}
	matches, err := filepath.Glob(path + ".corrupt.*.bak")
	if err != nil {
		t.Fatal(err)
	}
	if len(matches) != 1 {
		t.Fatalf("corrupt backups = %v", matches)
	}
	got, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(corrupt) {
		t.Fatalf("backup = %q", got)
	}

	m.mu.Lock()
	m.tasks["task-new"] = &agentTask{ID: "task-new", Agent: "zcode", CWD: "x", State: taskStateSucceeded, TimeoutSec: 60, CreatedAtMs: 2}
	m.order = []string{"task-new"}
	m.saveLocked()
	m.mu.Unlock()

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var p persistedTasks
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	if p.SchemaVersion != persist.CurrentSchemaVersion || len(p.Tasks) != 1 || p.Tasks[0].ID != "task-new" {
		t.Fatalf("rewritten tasks = %+v", p)
	}
}
