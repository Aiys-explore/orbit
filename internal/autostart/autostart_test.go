package autostart

import (
	"errors"
	"runtime"
	"testing"
)

func TestUnsupportedOnNonWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows registers a real Run key")
	}
	st, err := Get()
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if st.Supported || st.Enabled {
		t.Fatalf("status = %+v", st)
	}
	if err := Enable(`C:\Apps\Orbit\orbit.exe`); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Enable err = %v, want ErrUnsupported", err)
	}
	if err := Disable(); err != nil {
		t.Fatalf("Disable: %v", err)
	}
}
