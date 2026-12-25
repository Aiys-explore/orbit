//go:build windows

package autostart

import (
	"os"
	"strings"
	"testing"
)

func TestEnableDisableRoundTrip(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	prev, err := Get()
	if err != nil {
		t.Fatalf("Get before: %v", err)
	}
	t.Cleanup(func() {
		if prev.Enabled {
			_ = setStringRestore(prev.Command)
			return
		}
		_ = Disable()
	})

	if err := Enable(exe); err != nil {
		t.Fatalf("Enable: %v", err)
	}
	st, err := Get()
	if err != nil {
		t.Fatalf("Get after enable: %v", err)
	}
	if !st.Supported || !st.Enabled {
		t.Fatalf("status after enable = %+v", st)
	}
	if !strings.Contains(strings.ToLower(st.Command), strings.ToLower(exe)) {
		t.Fatalf("command = %q, want to contain %q", st.Command, exe)
	}
	if err := Disable(); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	st, err = Get()
	if err != nil {
		t.Fatalf("Get after disable: %v", err)
	}
	if st.Enabled {
		t.Fatalf("still enabled: %+v", st)
	}
}

func setStringRestore(command string) error {
	key, err := createRunKey()
	if err != nil {
		return err
	}
	defer closeKey(key)
	return setString(key, runValueName, command)
}
