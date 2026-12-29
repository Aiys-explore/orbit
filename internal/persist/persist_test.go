package persist

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteAtomicRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	payload := map[string]any{"schema_version": CurrentSchemaVersion, "ok": true}
	if err := WriteJSON(path, payload); err != nil {
		t.Fatalf("WriteJSON: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got["ok"] != true {
		t.Fatalf("got = %+v", got)
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatalf("temp file left behind: %v", err)
	}
}

func TestSchemaVersionMissingIsZero(t *testing.T) {
	if got := SchemaVersion([]byte(`{"sessions":{}}`)); got != 0 {
		t.Fatalf("SchemaVersion = %d, want 0", got)
	}
	if got := SchemaVersion([]byte(`{"schema_version":1,"sessions":{}}`)); got != 1 {
		t.Fatalf("SchemaVersion = %d, want 1", got)
	}
}

func TestQuarantineCorruptMovesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	original := []byte("{not-json")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 25, 1, 2, 3, 0, time.UTC)
	bak, err := QuarantineCorrupt(path, now)
	if err != nil {
		t.Fatalf("QuarantineCorrupt: %v", err)
	}
	if !strings.Contains(filepath.Base(bak), "state.json.corrupt.") || !strings.HasSuffix(bak, ".bak") {
		t.Fatalf("backup path = %q", bak)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("original still present: %v", err)
	}
	got, err := os.ReadFile(bak)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("backup contents = %q", got)
	}
}

func TestCompactStateAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	payload := map[string]any{"schema_version": CurrentSchemaVersion, "record": "月报 <draft>\n& ok"}
	if err := WriteCompactJSON(path, payload); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	var got map[string]any
	if err != nil || json.Unmarshal(raw, &got) != nil || got["record"] != payload["record"] || SchemaVersion(raw) != CurrentSchemaVersion {
		t.Fatal("compact roundtrip failed")
	}
	if err := WriteCompactJSON(path, make(chan int)); err == nil {
		t.Fatal("invalid payload published")
	}
	if after, err := os.ReadFile(path); err != nil || string(raw) != string(after) {
		t.Fatal("previous snapshot changed")
	}
	if _, err := os.Stat(path + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temporary file left behind")
	}
}
