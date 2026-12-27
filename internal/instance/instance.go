// Package instance provides an OS-level single-instance lock for the Orbit
// daemon. Windows uses a named mutex; other platforms use an exclusive flock
// so tests can run on Linux.
package instance

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"orbit/internal/config"
)

// ErrAlreadyRunning is returned when another process already holds the lock.
var ErrAlreadyRunning = errors.New("orbit instance already running")

// Lock is a held single-instance lock. Release must be called when the
// daemon exits so a later process can acquire it.
type Lock struct {
	release func()
}

// Windows mutexes are recursive for the owning thread, and some flock
// implementations treat a second lock from the same process as success.
// Track held names in-process so a second AcquireDaemon fails even before
// the OS lock is consulted.
var (
	heldMu    sync.Mutex
	heldNames = map[string]int{}
)

// AcquireDaemon takes the per-user Orbit daemon lock for the current data
// directory. A second concurrent caller receives ErrAlreadyRunning.
func AcquireDaemon() (*Lock, error) {
	return acquireTracked(lockName(config.DataDir()), lockFile(config.DataDir()))
}

// AcquireUpdate serializes changes to one executable, even when different
// data directories or the CLI and HTTP interface share the installation.
func AcquireUpdate(exe string) (*Lock, error) {
	key := lockName(exe) + ".update"
	return acquireTracked(key, filepath.Join(os.TempDir(), key+".lock"))
}

func acquireTracked(name, path string) (*Lock, error) {
	heldMu.Lock()
	if heldNames[name] > 0 {
		heldMu.Unlock()
		return nil, ErrAlreadyRunning
	}
	heldNames[name]++
	heldMu.Unlock()

	lock, err := acquire(name, path)
	if err != nil {
		releaseHeld(name)
		return nil, err
	}
	osRelease := lock.release
	lock.release = func() {
		if osRelease != nil {
			osRelease()
		}
		releaseHeld(name)
	}
	return lock, nil
}

func releaseHeld(name string) {
	heldMu.Lock()
	heldNames[name]--
	if heldNames[name] <= 0 {
		delete(heldNames, name)
	}
	heldMu.Unlock()
}

// Release drops the lock. It is safe to call on a nil Lock.
func (l *Lock) Release() {
	if l == nil || l.release == nil {
		return
	}
	l.release()
	l.release = nil
}

func lockName(dataDir string) string {
	sum := sha256.Sum256([]byte(normalizeDir(dataDir)))
	return `Local\Orbit.SingleInstance.` + hex.EncodeToString(sum[:8])
}

func lockFile(dataDir string) string {
	return filepath.Join(dataDir, "orbit.lock")
}

func normalizeDir(dataDir string) string {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		dir = "."
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return strings.ToLower(filepath.Clean(dir))
}
