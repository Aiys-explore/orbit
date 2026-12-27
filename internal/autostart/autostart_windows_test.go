//go:build windows

package autostart

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIsolatedProfile(t *testing.T) {
	// Even a regression in the profile guard cannot fall through to HKCU.
	previous := windowsLogin
	t.Cleanup(func() { windowsLogin = previous })
	windowsLogin = loginStore{read: func() (string, error) { t.Fatal("unexpected system access"); return "", nil }}
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	st, err := Get()
	if err != nil || !st.Isolated || st.Enabled || st.Command != "" {
		t.Fatalf("isolated status: %+v, %v", st, err)
	}
	if !errors.Is(Enable(`C:\Apps\Orbit\orbit.exe`), ErrUnsupported) || !errors.Is(Disable(), ErrUnsupported) {
		t.Fatal("isolated profile must not change login settings")
	}
}

const testExe = `C:\My Apps\Orbit\orbit.exe`
const testCommand = `"C:\My Apps\Orbit\orbit.exe" serve --no-browser`

type fakeLogin struct {
	command string
	link    bool
	writes  int
}

func (f *fakeLogin) store() loginStore {
	return loginStore{
		read:     func() (string, error) { return f.command, nil },
		shortcut: func() (bool, error) { return f.link, nil },
		replace: func(old, next string) error {
			if f.command != old {
				return ErrOtherRegistration
			}
			f.command = next
			f.writes++
			return nil
		},
	}
}

func TestEnableDisableRoundTrip(t *testing.T) {
	for _, initial := range []string{"", `"C:\My Apps\Orbit\orbit.exe"`} {
		f := fakeLogin{command: initial}
		s := f.store()
		for i := 0; i < 2; i++ {
			if err := s.enable(testExe); err != nil {
				t.Fatal(err)
			}
		}
		st, err := s.status(strings.ToUpper(testExe))
		if err != nil || !st.Supported || !st.Enabled || !st.Owned || st.Command != testCommand || st.Conflict || f.writes != 1 {
			t.Fatal(st, err, f)
		}
		for i := 0; i < 2; i++ {
			if _, err := s.remove(testExe); err != nil {
				t.Fatal(err)
			}
		}
		if f.command != "" || f.writes != 2 {
			t.Fatal(f)
		}
	}
}

func TestShortcutPreserved(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Orbit.lnk")
	if ok, err := shortcutIn(dir); ok || err != nil {
		t.Fatal(ok, err)
	}
	if err := os.WriteFile(file, []byte("user shortcut"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"", testCommand, `"C:\My Apps\Orbit\orbit.exe"`} {
		f := fakeLogin{command: cmd}
		s := f.store()
		s.shortcut = func() (bool, error) { return shortcutIn(dir) }
		st, err := s.status(testExe)
		if err != nil || !st.Shortcut || !st.Enabled || st.Conflict != (cmd != "") || f.writes != 0 {
			t.Fatal(st, err, f)
		}
		if err := s.enable(testExe); !errors.Is(err, ErrShortcut) || f.command != "" {
			t.Fatal(err, f)
		}
		if _, err := s.remove(testExe); err != nil {
			t.Fatal(err)
		}
		if cmd == "" && f.writes != 0 || cmd != "" && f.writes != 1 {
			t.Fatal(f)
		}
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "user shortcut" {
		t.Fatal(string(data), err)
	}
}

func TestForeignOrCustomRunIsNeverChanged(t *testing.T) {
	for _, cmd := range []string{`"D:\other\orbit.exe"`, `"C:\My Apps\Orbit\orbit.exe.bak"`, testCommand + " --port 123", `cmd /c ` + testCommand, `orbit.exe`, `"C:\My Apps\Orbit\orbit.exe" update`} {
		for _, link := range []bool{true, false} {
			f := fakeLogin{command: cmd, link: link}
			s := f.store()
			if err := s.enable(testExe); !errors.Is(err, ErrOtherRegistration) {
				t.Fatal(cmd, err)
			}
			for _, exe := range []string{testExe, "", "orbit.exe"} {
				st, err := s.remove(exe)
				if err != nil || st.Owned || !st.Enabled || f.command != cmd || f.writes != 0 {
					t.Fatal(cmd, st, err, f)
				}
			}
		}
	}
}

func TestLoginFailuresNeverFallBackToWrites(t *testing.T) {
	f := fakeLogin{command: testCommand}
	s := f.store()
	for _, bad := range []string{"", "orbit.exe", `C:\Orbit\orbit.exe" --other "x.exe`, "C:\\x\x00.exe"} {
		if err := s.enable(bad); err == nil {
			t.Fatal(bad)
		}
	}
	s.shortcut = func() (bool, error) { return false, os.ErrPermission }
	if err := s.enable(testExe); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	if _, err := s.remove(testExe); !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	if f.writes != 0 {
		t.Fatal(f)
	}
	s.shortcut = func() (bool, error) { f.command = `"C:\other\orbit.exe"`; return false, nil }
	if _, err := s.remove(testExe); !errors.Is(err, ErrOtherRegistration) || f.writes != 0 {
		t.Fatal(f, err)
	}
}

func TestScopedDisable(t *testing.T) {
	previous := windowsLogin
	t.Cleanup(func() { windowsLogin = previous })
	f := fakeLogin{command: testCommand, link: true}
	windowsLogin = f.store()
	t.Setenv("ORBIT_DATA_DIR", "")
	if err := DisableFor(`C:\Other\orbit.exe`); !errors.Is(err, ErrOtherRegistration) || f.writes != 0 {
		t.Fatal(f, err)
	}
	if err := DisableFor(testExe); !errors.Is(err, ErrShortcut) || f.writes != 1 || f.command != "" || !f.link {
		t.Fatal(f, err)
	}
	f.link = false
	if err := Enable(testExe); err != nil {
		t.Fatal(err)
	}
	if st, err := GetFor(testExe); err != nil || !st.Owned || st.Command != testCommand {
		t.Fatal(st, err)
	}
	if err := DisableFor(testExe); err != nil || f.command != "" {
		t.Fatal(f, err)
	}
}
