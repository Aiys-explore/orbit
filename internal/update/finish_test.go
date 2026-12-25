package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFinishSwapsAfterMissingPID(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "orbit.exe")
	staged := filepath.Join(dir, "orbit.exe.new")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Finish(FinishOptions{Target: exe, Staged: staged, Restart: false}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new" {
		t.Fatalf("exe = %q", got)
	}
}
