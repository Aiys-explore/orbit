package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orbit/internal/model"
	"orbit/internal/persist"
)

func TestStoreWritesSchemaVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := New(path)
	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "UserPromptSubmit", SessionID: "v1", Prompt: "hello",
	})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if persist.SchemaVersion(raw) != persist.CurrentSchemaVersion {
		t.Fatalf("schema_version missing: %s", raw)
	}
}

func TestStoreLoadsUnversionedState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	legacy := `{"sessions":{"codex:legacy":{"key":"codex:legacy","agent":"codex","sessionId":"legacy","title":"旧文件","status":"idle","source":"hook","updatedAt":1}},"messages":[]}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	st := New(path)
	sess, ok := st.GetSession("codex:legacy")
	if !ok || sess.Title != "旧文件" {
		t.Fatalf("legacy session = %+v ok=%v", sess, ok)
	}
}

func TestStoreQuarantinesCorruptState(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	corrupt := []byte("{this is not json")
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	st := New(path)
	if _, ok := st.GetSession("codex:missing"); ok {
		t.Fatal("corrupt file should load as empty state")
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

	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "UserPromptSubmit", SessionID: "fresh", Prompt: "new",
	})
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var p persisted
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatalf("rewritten state.json: %v", err)
	}
	if p.SchemaVersion != persist.CurrentSchemaVersion {
		t.Fatalf("schema_version = %d", p.SchemaVersion)
	}
	if _, ok := p.Sessions["codex:fresh"]; !ok {
		t.Fatalf("rewritten sessions = %+v", p.Sessions)
	}
	still, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	if string(still) != string(corrupt) {
		t.Fatal("corrupt backup was overwritten")
	}
	if strings.Contains(string(raw), "this is not json") {
		t.Fatal("corrupt payload leaked into new state.json")
	}
}
