//go:build windows && orbit_native

package hud

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestNativeDesktop(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	tid, _, _ := kernel32DLL.NewProc("GetCurrentThreadId").Call()
	desk, _, _ := user32DLL.NewProc("GetThreadDesktop").Call(tid)
	var name [128]uint16
	var n uint32
	user32DLL.NewProc("GetUserObjectInformationW").Call(desk, 2, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), uintptr(unsafe.Pointer(&n)))
	if s := syscall.UTF16ToString(name[:]); !strings.HasPrefix(s, "OrbitNative") || s != os.Getenv("ORBIT_TEST_DESKTOP") {
		t.Fatal("use scripts/check_native.py on a private desktop")
	}
	EnableDPIAwareness()
	real := monitors()
	main := selectMonitor(real, "")
	b := main.bounds
	if b.R <= b.L {
		t.Fatal("no display")
	}
	cls, _ := syscall.UTF16PtrFromString("STATIC")
	app, _, err := procCreateWindowExW.Call(wsExNoActivate, uintptr(unsafe.Pointer(cls)), 0, wsPopup, uintptr(b.L), uintptr(b.T), uintptr(b.R-b.L), uintptr(b.B-b.T), 0, 0, 0, 0)
	if app == 0 {
		t.Fatal(err)
	}
	defer procDestroyWindow.Call(app)
	procShowWindow.Call(app, swShowNoActivate)
	if !fullscreenOn(app, b) {
		t.Fatal("borderless window does not cover main display")
	}

	var alt atomic.Bool
	var screens atomic.Value
	screens.Store(real)
	d := DefaultDock()
	d.Mode = "mini"
	d.Through, d.Still = true, true
	path := filepath.Join(t.TempDir(), "hud.json")
	if err := SaveDock(path, d); err != nil {
		t.Fatal(err)
	}
	c := NewController()
	done := make(chan error, 1)
	var reads atomic.Int32
	inputs := desktopInputs{
		screens: func() []monitor {
			reads.Add(1)
			return screens.Load().([]monitor)
		},
		front: func() uintptr { return app },
		alt:   alt.Load,
	}
	var clicks atomic.Int32
	opts := Options{ConfigPath: path, Control: c, OpenPanel: func() { clicks.Add(1) }}
	go func() { done <- runWindow(opts, inputs) }()
	update := func(p Patch) Desktop {
		t.Helper()
		state, e := c.Update(context.Background(), p)
		if e != nil {
			t.Fatal(e)
		}
		return state
	}
	update(Patch{})
	hwnd := atomic.LoadUintptr(&activeHWND)
	defer func() {
		Quit()
		select {
		case e := <-done:
			if e != nil {
				t.Error(e)
			}
		case <-time.After(3 * time.Second):
			t.Error("HUD failed to close")
		}
		if ok, _, _ := user32DLL.NewProc("IsWindow").Call(hwnd); ok != 0 {
			t.Error("HUD survived Quit")
		}
	}()
	ctx, _, _ := user32DLL.NewProc("GetWindowDpiAwarenessContext").Call(hwnd)
	if ok, _, _ := user32DLL.NewProc("AreDpiAwarenessContextsEqual").Call(ctx, ^uintptr(3)); ok == 0 {
		t.Fatal("HUD is not per-monitor V2 aware")
	}
	dpi, _, _ := user32DLL.NewProc("GetDpiForWindow").Call(hwnd)
	t.Logf("private HWND PMv2, actual DPI=%d, displays=%d; injected foreground HWND, Alt and topology", dpi, len(real))
	check := func(label string, visible, through bool, work *Rect) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			v, _, _ := isVisible.Call(hwnd)
			ex, _, _ := getStyle.Call(hwnd, ^uintptr(19))
			var r rect
			ok, _, _ := windowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
			const required = wsExNoActivate | wsExLayered | wsExTopmost | wsExToolWindow
			pos := true
			if work != nil {
				left, top := int32(math.Round(work.X+(work.W-CanvasW)/2)), int32(work.Y)
				pos = r == (rect{left, top, left + CanvasW, top + CanvasH})
			}
			if ok != 0 && (v != 0) == visible && (ex&0x20 != 0) == through && ex&required == required && pos {
				t.Logf("%s visible=%t ex=%#x rect=%v", label, v != 0, ex, r)
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s visible=%t ex=%#x rect=%v", label, v != 0, ex, r)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	check("fullscreen startup", false, true, nil)
	procShowWindow.Call(app, 0)
	check("fullscreen hidden", true, true, &main.work)
	procShowWindow.Call(app, swShowNoActivate)
	check("fullscreen entered", false, true, nil)
	for _, other := range real {
		if other.ID == main.ID {
			continue
		}
		update(Patch{Monitor: &other.ID})
		check("fullscreen on a different real monitor", true, true, &other.work)
		update(Patch{Monitor: &main.ID})
		check("return to fullscreen monitor", false, true, nil)
		break
	}
	if ok, _, e := user32DLL.NewProc("SetWindowPos").Call(app, 0, 0, 0, 300, 240, 0x14); ok == 0 {
		t.Fatal(e)
	}
	check("fullscreen resized", true, true, &main.work)
	send := user32DLL.NewProc("SendMessageW")
	const center = CanvasW/2 | 31<<16
	send.Call(hwnd, wmLButtonDown, 1, center)
	send.Call(hwnd, wmLButtonUp, 0, center)
	if clicks.Load() != 0 {
		t.Fatal("click accepted while transparent")
	}
	alt.Store(true)
	check("Alt down", true, false, nil)
	send.Call(hwnd, wmLButtonDown, 1, center)
	alt.Store(false)
	send.Call(hwnd, wmTimer, hudTimerID, 0)
	check("Alt released during press", true, false, nil)
	send.Call(hwnd, wmLButtonUp, 0, center)
	if clicks.Load() != 1 {
		t.Fatal("expected a single private HWND click")
	}
	check("Alt up", true, true, nil)
	if !LoadDock(path).Through {
		t.Fatal("temporary Alt persisted")
	}
	// Require refresh on the next tick. A one-second fallback poll alone
	// would also eventually move the window and mask a lost notification.
	expectRefresh := func(before int32) {
		t.Helper()
		send.Call(hwnd, wmTimer, hudTimerID, 0)
		if reads.Load() <= before {
			t.Fatal("display notification did not invalidate monitor cache")
		}
	}
	side := monitor{Screen: Screen{ID: "test-side"}, bounds: rect{-1920, 0, 0, 1080}, work: Rect{-1920, 0, 1920, 1040}}
	screens.Store([]monitor{main, side})
	before := reads.Load()
	send.Call(hwnd, wmDisplayChange, 32, 1920|1080<<16)
	expectRefresh(before)
	update(Patch{Monitor: &side.ID})
	check("secondary", true, true, &side.work)
	side.bounds = rect{-2560, -360, 0, 1080}
	side.work = Rect{-2560, -320, 2560, 1400}
	screens.Store([]monitor{main, side})
	suggested := rect{-1200, -50, -240, 730}
	before = reads.Load()
	send.Call(hwnd, wmDpiChanged, 144|144<<16, uintptr(unsafe.Pointer(&suggested)))
	expectRefresh(before)
	check("simulated 144 DPI geometry", true, true, &side.work)
	screens.Store([]monitor{main})
	before = reads.Load()
	send.Call(hwnd, wmDisplayChange, 32, 1920|1080<<16)
	expectRefresh(before)
	check("disconnect", true, true, &main.work)
	if state := update(Patch{}); state.Active != main.ID || state.Dock.Monitor != side.ID {
		t.Fatal("fallback lost preference")
	}
	screens.Store([]monitor{main, side})
	send.Call(hwnd, wmDisplayChange, 32, 1920|1080<<16)
	send.Call(hwnd, wmDpiChanged, 96|96<<16, uintptr(unsafe.Pointer(&suggested)))
	check("reconnect", true, true, &side.work)
	if saved := LoadDock(path); saved.Monitor != side.ID || saved.Scale != d.Scale || saved.Offset != d.Offset {
		t.Fatal("dock preference changed")
	}
}
