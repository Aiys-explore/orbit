//go:build windows

package hud

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

type fakeHotkeys struct {
	t           *testing.T
	bound       map[uintptr]uintptr
	conflict    uintptr
	failRelease bool
}

func (f *fakeHotkeys) register(hwnd, id, mods, key uintptr) error {
	if hwnd != 42 || mods != 0x4007 || f.bound[id] != 0 || !strings.ContainsRune("HWQ789", rune(key)) {
		f.t.Fatalf("unexpected registration: %d %d %#x %q", hwnd, id, mods, key)
	}
	if key == f.conflict {
		return syscall.Errno(1409)
	}
	f.bound[id] = key
	return nil
}
func (f *fakeHotkeys) unregister(hwnd, id uintptr) bool {
	if hwnd != 42 || f.bound[id] == 0 {
		f.t.Fatal("released unrelated binding")
	}
	if f.failRelease {
		return false
	}
	delete(f.bound, id)
	return true
}

func mockHotkeys(t *testing.T) (*hudWindow, *fakeHotkeys) {
	f := &fakeHotkeys{t: t, bound: map[uintptr]uintptr{}}
	h := &hudWindow{hwnd: 42, opts: Options{ConfigPath: filepath.Join(t.TempDir(), "hud.json")}, dock: DefaultDock()}
	h.initHotkeys(f, time.Now())
	return h, f
}

func TestHotkeysPresetsAndReload(t *testing.T) {
	h, f := mockHotkeys(t)
	if len(f.bound) != 0 || h.hotkeys.issue != "" {
		t.Fatal("default registration")
	}
	if _, err := os.Stat(h.hotkeyPath()); !os.IsNotExist(err) {
		t.Fatal("default wrote config")
	}
	for i, a := range hotkeyActions {
		for j, key := range a.keys {
			if !h.desktopCommand(cmdHotkeys+uintptr(3*i+j+1), nil) || f.bound[hotkeyBase+uintptr(2*i+j)] != uintptr(key) || len(f.bound) != i+1 {
				t.Fatal("preset not applied", i, j)
			}
		}
	}
	if _, err := os.Stat(h.opts.ConfigPath); !os.IsNotExist(err) {
		t.Fatal("hotkey menu wrote hud.json")
	}
	saved := h.hotkeys.active
	h.hotkeys.release(42, 0)
	h.hotkeys = hotkeyState{}
	h.initHotkeys(f, time.Now())
	if saved != h.hotkeys.active || len(f.bound) != 3 {
		t.Fatal("restart")
	}
	h.desktopCommand(cmdHotkeys+3, nil)
	if h.hotkeys.active.Workbench != "" || len(f.bound) != 2 {
		t.Fatal("disable one")
	}
	h.desktopCommand(cmdHotkeysOff, nil)
	if cfg, err := readHotkeys(h.hotkeyPath()); err != nil || cfg != (hotkeyConfig{}) || len(f.bound) != 0 {
		t.Fatal("disable all")
	}
}

func TestHotkeysConflictAndAtomicRollback(t *testing.T) {
	h, f := mockHotkeys(t)
	h.desktopCommand(cmdHotkeys+1, nil)
	old := h.hotkeys.active
	f.conflict = '7'
	h.desktopCommand(cmdHotkeys+2, nil)
	if !strings.Contains(h.hotkeys.issue, "已被占用") || !h.flashBad || h.hotkeys.active != old || f.bound[hotkeyBase] != 'H' {
		t.Fatal("conflict lost old binding")
	}
	f.conflict = 'Q'
	next := hotkeyConfig{hotkeyLabel('7'), hotkeyLabel('W'), hotkeyLabel('Q')}
	if err := h.applyHotkeys(next, true); err == nil || len(f.bound) != 1 || f.bound[hotkeyBase] != 'H' {
		t.Fatal("partial registration survived")
	}
	if cfg, err := readHotkeys(h.hotkeyPath()); err != nil || cfg != old {
		t.Fatal("persisted failed registration")
	}
	f.conflict = 0
	h.opts.ConfigPath = filepath.Join(t.TempDir(), "missing", "hud.json")
	if err := h.applyHotkeys(next, true); err == nil || len(f.bound) != 1 || h.hotkeys.active != old {
		t.Fatal("write failure was not rolled back")
	}
	f.failRelease = true
	if err := h.applyHotkeys(hotkeyConfig{}, false); err == nil || h.handleHotkey(hotkeyBase, hotkeyMods|'H'<<16, time.Now()) {
		t.Fatal("disabled message accepted")
	}
	f.failRelease = false
	if !h.hotkeys.release(42, 0) || !h.hotkeys.release(42, 0) || len(f.bound) != 0 {
		t.Fatal("cleanup")
	}
}

func TestHotkeysInvalidAndStartupConflict(t *testing.T) {
	h, f := mockHotkeys(t)
	for _, raw := range []string{`{"toggle":"Win+L"}`, `{"quick":"Ctrl+Alt+Shift+H"}`, `{"workbench":"F12"}`, `{"unknown":1}`, `{bad`, `{} {}`} {
		if err := os.WriteFile(h.hotkeyPath(), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		h.initHotkeys(f, time.Now())
		if len(f.bound) != 0 || !h.flashBad || h.hotkeys.issue == "" {
			t.Fatal("accepted", raw)
		}
	}
	f.conflict = 'W'
	h.dock.Hidden, h.dock.Through = true, true
	if err := SaveDock(h.opts.ConfigPath, h.dock); err != nil {
		t.Fatal(err)
	}
	if err := writeHotkeys(h.hotkeyPath(), hotkeyConfig{Toggle: hotkeyLabel('H'), Workbench: hotkeyLabel('W')}); err != nil {
		t.Fatal(err)
	}
	h.initHotkeys(f, time.Now())
	if len(f.bound) != 0 || h.dock.Hidden || h.dock.Through || !LoadDock(h.opts.ConfigPath).Hidden {
		t.Fatal("startup fallback")
	}
}

func TestHotkeysMessageGuardsAndActions(t *testing.T) {
	h, _ := mockHotkeys(t)
	now := time.Now()
	cfg := hotkeyConfig{hotkeyLabel('H'), hotkeyLabel('W'), hotkeyLabel('Q')}
	if err := h.applyHotkeys(cfg, false); err != nil {
		t.Fatal(err)
	}
	for _, m := range [][2]uintptr{{0, 0}, {hotkeyBase + 6, 0}, {hotkeyBase, 0}, {hotkeyBase, hotkeyMods | 'W'<<16}, {hotkeyBase + 1, hotkeyMods | '7'<<16}} {
		if h.handleHotkey(m[0], m[1], now) {
			t.Fatal("stale or invalid event")
		}
	}
	press := func(i uintptr, key byte) bool { return h.handleHotkey(hotkeyBase+i, hotkeyMods|uintptr(key)<<16, now) }
	h.inMenu = true
	if press(0, 'H') {
		t.Fatal("menu interrupted")
	}
	h.inMenu = false
	h.lmbDown = true
	if press(0, 'H') {
		t.Fatal("drag interrupted")
	}
	h.lmbDown = false
	h.dock.Through = true
	if !press(0, 'H') || !LoadDock(h.opts.ConfigPath).Hidden {
		t.Fatal("hide")
	}
	calls := 0
	h.opts.OpenPanel = func() { calls++ }
	if !press(2, 'W') || calls != 1 || !h.dock.Hidden {
		t.Fatal("workbench")
	}
	if !press(4, 'Q') || !h.quickOn || !h.quickInside.After(now) || !h.dock.Hidden || !h.dock.Through {
		t.Fatal("temporary peek")
	}
	if !press(4, 'Q') || h.quickOn || h.hotkeys.peek {
		t.Fatal("close peek")
	}
	h.invisible = true
	h.fullscreen = true
	h.opts.ConfigPath = filepath.Join(t.TempDir(), "missing", "hud.json")
	if !press(0, 'H') || h.dock.Hidden || h.dock.Through || !h.hotkeys.revealUntil.After(now) || !h.flashBad {
		t.Fatal("in-memory recovery")
	}
}
