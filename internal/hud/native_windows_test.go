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
	var cursor atomic.Pointer[point]
	opened := make(chan string, 10)
	inputs := desktopInputs{
		cursor: func() (point, bool) {
			if p := cursor.Load(); p != nil {
				return *p, true
			}
			return point{}, false
		},
		screens: func() []monitor {
			reads.Add(1)
			return screens.Load().([]monitor)
		},
		front: func() uintptr { return app },
		alt:   alt.Load,
	}
	var clicks atomic.Int32
	opts := Options{OpenView: func(view string) { opened <- view }, ConfigPath: path, Control: c, OpenPanel: func() { clicks.Add(1) }}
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
	screens.Store(real)
	send.Call(hwnd, wmDisplayChange, 32, 0)
	exerciseNativeFloat(t, hwnd, real, path, update, &cursor, opened)
}

// Pointer samples are supplied on the private desktop. Monitor enumeration,
// Win32 capture, the layered HWND, timer, mouse dispatch and disk are real.
func exerciseNativeFloat(t *testing.T, hwnd uintptr, real []monitor, path string,
	update func(Patch) Desktop, cursor *atomic.Pointer[point], opened chan string) {
	t.Helper()
	if len(real) < 2 {
		t.Log("single monitor: physical crossing unavailable")
		return
	}
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	main := selectMonitor(real, "")
	var side monitor
	for _, m := range real {
		if m.ID != main.ID {
			side = m
			break
		}
	}
	send := user32DLL.NewProc("SendMessageW")
	tick := func() { send.Call(hwnd, wmTimer, hudTimerID, 0) }
	move := func(p point) { cursor.Store(&p); tick() }
	bounds := func() rect {
		var r rect
		if ok, _, _ := windowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
			t.Fatal("window gone")
		}
		return r
	}
	button := func(msg uintptr, p point) {
		box := bounds()
		lp := uintptr(uint16(p.X-box.L)) | uintptr(uint16(p.Y-box.T))<<16
		var down uintptr
		if msg == wmLButtonDown {
			down = 1
		}
		send.Call(hwnd, msg, down, lp)
	}
	center := func(l hudLayout, r rectF) point {
		return point{int32(math.Round(l.originX + r.x + r.w/2)), int32(math.Round(l.originY + r.y + r.h/2))}
	}
	check := func(m monitor, vertical bool) hudLayout {
		t.Helper()
		state := update(Patch{})
		lay := computeLayout(te, hudView{}, state.Dock, m.work)
		tick()
		b := bounds()
		if state.Active != m.ID || state.Dock.Vertical != vertical || lay.horizontal == vertical || int32(lay.originX) != b.L || int32(lay.originY) != b.T || LoadDock(path) != state.Dock {
			t.Fatalf("placement mismatch active=%v vertical=%v saved=%v origin=(%.0f %.0f) actual=%v", state.Active == m.ID, vertical, LoadDock(path) == state.Dock, lay.originX, lay.originY, b)
		}
		for _, r := range []rectF{lay.capsule, lay.panel, lay.quick} {
			x, y := r.x+float64(b.L), r.y+float64(b.T)
			if x < m.work.X || y < m.work.Y || x+r.w > m.work.X+m.work.W || y+r.h > m.work.Y+m.work.H {
				t.Fatalf("clipped %v %v", m.work, r)
			}
		}
		return lay
	}
	away := point{-30000, -30000}
	mode, place, off := "float", "free", false
	move(away)
	on := true
	update(Patch{Monitor: &main.ID, Mode: &mode, Placement: &place, Through: &off, HideFullscreen: &off, Backdrop: &on, Still: &off})
	findGlass := func() uintptr {
		name, _ := syscall.UTF16PtrFromString("OrbitGlassBackdrop")
		hwnd, _, _ := user32DLL.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(name)), 0)
		return hwnd
	}
	var blurred int
	var crossings, links int
	for _, vertical := range []bool{false, true} {
		update(Patch{Vertical: &vertical})
		l := check(main, vertical)
		for idx, m := range []monitor{side, main, side, main} {
			start := center(l, l.capsule)
			move(start)
			button(wmLButtonDown, start)
			frac := []float64{.84, .25, .18, .78}[idx]
			end := point{int32(m.work.X + m.work.W*frac), int32(m.work.Y + m.work.H*(1-frac))}
			for i := int32(1); i <= 10; i++ {
				move(point{start.X + (end.X-start.X)*i/10, start.Y + (end.Y-start.Y)*i/10})
			}
			button(wmLButtonUp, end)
			l = check(m, vertical)
			cap := center(l, l.capsule)
			if math.Abs(float64(end.X-cap.X)) > 2 || math.Abs(float64(end.Y-cap.Y)) > 2 {
				t.Fatalf("missed drag %v vs %v", cap, end)
			}
			crossings++
			move(away)
			time.Sleep(closeDelay + 50*time.Millisecond)
			tick()
			item := hoverLinks[idx]
			hit, ok := l.hitByKey("view:" + item.view)
			if !ok {
				t.Fatal("no link")
			}
			target := center(l, rectF{hit.x, hit.y, hit.w, hit.h})
			move(target)
			button(wmLButtonDown, target)
			button(wmLButtonUp, target)
			select {
			case <-opened:
				t.Fatal("closed panel clickable")
			default:
			}
			move(cap)
			time.Sleep(hoverDelay + 80*time.Millisecond)
			tick()
			if layer := findGlass(); layer != 0 {
				var box rect
				shown, _, _ := isVisible.Call(layer)
				windowRect.Call(layer, uintptr(unsafe.Pointer(&box)))
				if shown == 0 || box != (glassGeometry{panel: l.panel, origin: point{bounds().L, bounds().T}}).bounds()[5] {
					t.Fatal("misplaced hover backdrop", box, bounds())
				}
				blurred++
			}
			move(target)
			button(wmLButtonDown, target)
			button(wmLButtonUp, target)
			select {
			case got := <-opened:
				if got != item.view {
					t.Fatal("link", got, item.view)
				}
				links++
			case <-time.After(250 * time.Millisecond):
				t.Fatalf("hover link %s did not activate at %v in %v", item.view, target, bounds())
			}
			move(away)
		}
	}
	update(Patch{Backdrop: &off})
	tick()
	if findGlass() != 0 {
		t.Fatal("backdrop still present after switch off")
	}
	if blurred != 0 && blurred != links {
		t.Fatal("inconsistent blur coverage", blurred)
	}
	t.Logf("aligned native hover backdrops: %d; layer released on disable", blurred)
	t.Logf("physical work areas %v and %v: %d cross-screen drags, %d hover clicks, both orientations and all saved positions verified", main.work, side.work, crossings, links)
}
