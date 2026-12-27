package config

import (
	"errors"
	"orbit/internal/model"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestRecoverDescriptorSharedReader(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ORBIT_DATA_DIR", dir)
	old := model.DaemonInfo{PID: 101, URL: "http://127.0.0.1:101", Port: 101}
	if err := WriteDaemonInfo(old); err != nil {
		t.Fatal(err)
	}
	// Simulate a reader that allows writes but cannot share file replacement.
	name, err := syscall.UTF16PtrFromString(DaemonFile())
	if err != nil {
		t.Fatal(err)
	}
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	release := time.AfterFunc(400*time.Millisecond, func() { syscall.CloseHandle(h); close(closed) })
	defer func() {
		if release.Stop() {
			syscall.CloseHandle(h)
		} else {
			<-closed
		}
	}()
	tmp := DaemonFile() + ".tmp"
	if err := os.WriteFile(tmp, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	err = os.Rename(tmp, DaemonFile())
	if !errors.Is(err, syscall.Errno(32)) && !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected file sharing error, got %v", err)
	}
	var code syscall.Errno
	if errors.As(err, &code) {
		t.Logf("original single replacement failed: Win32 code %d", code)
	}
	if got, err := ReadDaemonInfo(); err != nil || got.PID != old.PID {
		t.Fatal("previous file lost")
	}
	next := model.DaemonInfo{PID: 202, URL: "http://127.0.0.1:202", Port: 202}
	if err := WriteDaemonInfo(next); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadDaemonInfo(); err != nil || got.PID != next.PID {
		t.Fatal("new descriptor missing")
	}
	if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("orphaned temp")
	}
}
