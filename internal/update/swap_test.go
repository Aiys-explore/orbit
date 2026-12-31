package update

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSwapReplacesBinaryAndKeepsOld(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "orbit.exe")
	staged := filepath.Join(dir, "orbit.exe.new")
	if err := os.WriteFile(exe, []byte("old-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Swap(exe, staged); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "new-bin" {
		t.Fatalf("exe = %q", got)
	}
	old, err := os.ReadFile(OldPath(exe))
	if err != nil {
		t.Fatal(err)
	}
	if string(old) != "old-bin" {
		t.Fatalf("old = %q", old)
	}
}

func TestSwapRollsBackWhenPlaceFails(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "orbit.exe")
	if err := os.WriteFile(exe, []byte("old-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing.exe")
	if _, err := Swap(exe, missing); err == nil {
		t.Fatal("expected swap to fail")
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old-bin" {
		t.Fatalf("rollback lost original binary: %q", got)
	}
}

func TestSwapRollsBackWhenDestinationBlocked(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "orbit.exe")
	staged := filepath.Join(dir, "orbit.exe.new")
	if err := os.WriteFile(exe, []byte("old-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staged, []byte("new-bin"), 0o755); err != nil {
		t.Fatal(err)
	}

	origPlace := placeFileFn
	placeFileFn = func(src, dest string) error {
		return os.ErrPermission
	}
	t.Cleanup(func() { placeFileFn = origPlace })

	if _, err := Swap(exe, staged); err == nil {
		t.Fatal("expected place failure")
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "old-bin" {
		t.Fatalf("rollback lost original binary: %q", got)
	}
	if _, err := os.Stat(OldPath(exe)); !os.IsNotExist(err) {
		t.Fatalf("old sidecar should be restored, stat err=%v", err)
	}
}

func TestCleanupOldRemovesSidecar(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "orbit.exe")
	if err := os.WriteFile(exe, []byte("cur"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(OldPath(exe), []byte("stale"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".new", ".new.part", ".old.manual", ".old-orbit-personal", ".bak-20261231"} {
		if err := os.WriteFile(exe+suffix, []byte("in progress"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := CleanupOld(exe); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(OldPath(exe)); !os.IsNotExist(err) {
		t.Fatalf("stale .old still present: %v", err)
	}
	for _, suffix := range []string{".new", ".new.part", ".old.manual", ".old-orbit-personal", ".bak-20261231"} {
		if got, err := os.ReadFile(exe + suffix); err != nil || string(got) != "in progress" {
			t.Fatalf("in-progress %s changed: %v", suffix, err)
		}
	}
}

func TestRollbackIgnoresStaleBackup(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "orbit.exe")
	staged := exe + ".new"
	for path, body := range map[string]string{exe: "current", staged: "new", OldPath(exe): "stale"} {
		if err := os.WriteFile(path, []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	backup, err := Swap(exe, staged)
	if err != nil {
		t.Fatal(err)
	}
	if err := backup.Rollback(); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{exe: "current", OldPath(exe): "stale"} {
		if got, err := os.ReadFile(path); err != nil || string(got) != want {
			t.Fatalf("%s = %q, want %s: %v", path, got, want, err)
		}
	}
}
