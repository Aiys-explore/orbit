package hud

import (
	"path/filepath"
	"testing"
	"time"
)

func TestTransparentMenuAndSliders(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hud.json")
	h := hudWindow{dock: DefaultDock(), opts: Options{ConfigPath: path}}
	h.dock.Icons = 73
	for _, tc := range []struct {
		cmd  uintptr
		mode string
	}{{cmdTransparent, "float"}, {cmdTransparent, "classic"}, {cmdAlpha, "glass"}, {cmdAlpha + 20, "glass"}, {cmdTransparent, "float"}} {
		if !h.appearanceCommand(tc.cmd, time.Now()) || LoadDock(path) != h.dock || h.dock.Mode != tc.mode || h.dock.Icons != 73 {
			t.Fatal(tc, h.dock)
		}
	}
	if h.dock.Opacity != 0 || h.dock.Outline != 0 {
		t.Fatal("zero opacity was lost")
	}
}
