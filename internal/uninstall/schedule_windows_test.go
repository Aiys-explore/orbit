//go:build windows

package uninstall

import (
	"os"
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
	if err := scheduleSelfDeleteImpl([]string{file}); err != nil {
		t.Fatalf("scheduleSelfDeleteImpl: %v", err)
	}
	deadline := time.Now().Add(12 * time.Second)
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
