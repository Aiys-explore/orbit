//go:build windows

package uninstall

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestScheduleSelfDeleteRemovesFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "orbit-uninstall.exe")
	if err := os.WriteFile(file, []byte("placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := scheduleSelfDeleteForOwner([]string{file}, 0); err != nil {
		t.Fatalf("scheduleSelfDeleteForOwner: %v", err)
	}
	waitForDeleted(t, file, dir, 12*time.Second)
}

// TestScheduleSelfDeleteWaitsForOwnerProcess reproduces the slow result-dialog
// case: the owner process stays alive longer than the old ~11.5s retry window
// while the helper waits, then exits; only then may the helper delete the
// files and their empty folder.
func TestScheduleSelfDeleteWaitsForOwnerProcess(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping slow owner-exit wait test in -short mode")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "orbit-uninstall.exe")
	if err := os.WriteFile(file, []byte("placeholder"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestScheduleSelfDeleteHelperProcess")
	cmd.Env = append(os.Environ(),
		"ORBIT_SCHEDULE_HELPER=1",
		"ORBIT_SCHEDULE_HELPER_FILE="+file,
		"ORBIT_SCHEDULE_HELPER_HOLD=15s",
	)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start helper owner process: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	// The old implementation gave up after roughly 11.5 seconds. At 13s the
	// owner is still alive, so the file must still exist: deleting it while
	// the owner runs would mean the helper did not wait for the owner.
	time.Sleep(13 * time.Second)
	if _, err := os.Stat(file); err != nil {
		_ = cmd.Process.Kill()
		t.Fatalf("file was deleted while its owner process was still alive: %v\nhelper owner output:\n%s", err, out.String())
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("helper owner process failed: %v\n%s", err, out.String())
	}
	waitForDeleted(t, file, dir, 12*time.Second)
}

func TestScheduleSelfDeleteHelperProcess(t *testing.T) {
	if os.Getenv("ORBIT_SCHEDULE_HELPER") != "1" {
		t.Skip("helper process for TestScheduleSelfDeleteWaitsForOwnerProcess")
	}
	file := os.Getenv("ORBIT_SCHEDULE_HELPER_FILE")
	if err := scheduleSelfDeleteImpl([]string{file}); err != nil {
		t.Fatalf("scheduleSelfDeleteImpl: %v", err)
	}
	hold, err := time.ParseDuration(os.Getenv("ORBIT_SCHEDULE_HELPER_HOLD"))
	if err != nil {
		hold = 2 * time.Second
	}
	time.Sleep(hold)
}

func waitForDeleted(t *testing.T, file, dir string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(file); os.IsNotExist(err) {
			if _, dirErr := os.Stat(dir); os.IsNotExist(dirErr) {
				return
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("file was not deleted")
	}
	t.Fatal("empty directory was not removed")
}
