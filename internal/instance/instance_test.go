package instance

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAcquireDaemonExclusive(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ORBIT_DATA_DIR", dir)

	first, err := AcquireDaemon()
	if err != nil {
		t.Fatalf("first AcquireDaemon: %v", err)
	}
	defer first.Release()

	second, err := AcquireDaemon()
	if !errors.Is(err, ErrAlreadyRunning) {
		if second != nil {
			second.Release()
		}
		t.Fatalf("second AcquireDaemon err = %v, want ErrAlreadyRunning", err)
	}

	first.Release()
	third, err := AcquireDaemon()
	if err != nil {
		t.Fatalf("AcquireDaemon after release: %v", err)
	}
	third.Release()
}

func TestAcquireDaemonIndependentDataDirs(t *testing.T) {
	a := t.TempDir()
	b := t.TempDir()

	t.Setenv("ORBIT_DATA_DIR", a)
	lockA, err := AcquireDaemon()
	if err != nil {
		t.Fatalf("lock A: %v", err)
	}
	defer lockA.Release()

	t.Setenv("ORBIT_DATA_DIR", b)
	lockB, err := AcquireDaemon()
	if err != nil {
		t.Fatalf("lock B should be independent of A: %v", err)
	}
	lockB.Release()
}

func TestUpdateLockIndependentOfDaemonAndProfile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ORBIT_DATA_DIR", dir)
	exe := filepath.Join(dir, "orbit.exe")
	d, err := AcquireDaemon()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Release()
	lock, err := AcquireUpdate(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	if other, err := AcquireUpdate(exe); !errors.Is(err, ErrAlreadyRunning) {
		other.Release()
		t.Fatal("second update acquired lock")
	}
	done := make(chan struct{})
	go func() { lock.Release(); close(done) }()
	<-done
	again, err := AcquireUpdate(exe)
	if err != nil {
		t.Fatal(err)
	}
	again.Release()
}

func TestLockNameStable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Orbit")
	a := lockName(dir)
	b := lockName(dir + string(filepath.Separator))
	if a == "" || a != b {
		t.Fatalf("lock names = %q %q", a, b)
	}
	if lockName(dir) == lockName(dir+"-other") {
		t.Fatal("different data dirs must not share a lock name")
	}
}

func TestReleaseNilSafe(t *testing.T) {
	var l *Lock
	l.Release()
	(&Lock{}).Release()
}

func TestAcquireDaemonCrossProcess(t *testing.T) {
	if os.Getenv("ORBIT_INSTANCE_HELPER") == "1" {
		_, err := AcquireDaemon()
		if !errors.Is(err, ErrAlreadyRunning) {
			if err == nil {
				t.Fatal("helper acquired lock held by parent")
			}
			t.Fatalf("helper AcquireDaemon: %v", err)
		}
		return
	}
	dir := t.TempDir()
	t.Setenv("ORBIT_DATA_DIR", dir)
	lock, err := AcquireDaemon()
	if err != nil {
		t.Fatalf("parent AcquireDaemon: %v", err)
	}
	defer lock.Release()

	cmd := exec.Command(os.Args[0], "-test.run=^TestAcquireDaemonCrossProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), "ORBIT_INSTANCE_HELPER=1", "ORBIT_DATA_DIR="+dir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("helper process: %v\n%s", err, out)
	}
}
