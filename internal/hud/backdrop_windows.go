package hud

import (
	"math"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// Keep desktop pixels in the compositor. Tightly bounded popups
// sit below the per-pixel-alpha HUD, which still owns all input.
// Accent blur is optional and not guaranteed on every Windows build.
var (
	setAccent      = user32DLL.NewProc("SetWindowCompositionAttribute")
	positionGlass  = user32DLL.NewProc("SetWindowPos")
	glassClassOnce sync.Once
	glassClass     uint16
)

type glassGeometry struct {
	capsule, panel rectF
	origin         point
}

type backdrop struct {
	layers   [6]uintptr
	failed   bool
	geometry glassGeometry
}

func newBackdrop() uintptr {
	if setAccent.Find() != nil {
		return 0
	}
	instance, _, _ := procGetModuleHandleW.Call(0)
	glassClassOnce.Do(func() {
		name, _ := syscall.UTF16PtrFromString("OrbitGlassBackdrop")
		wc := wndClassEx{cbSize: uint32(unsafe.Sizeof(wndClassEx{})), lpfnWndProc: procDefWindowProcW.Addr(), hInstance: syscall.Handle(instance), lpszClassName: name}
		atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		glassClass = uint16(atom)
	})
	if glassClass == 0 {
		return 0
	}
	hwnd, _, _ := procCreateWindowExW.Call(wsExNoActivate|wsExToolWindow|wsExTopmost, uintptr(glassClass), 0, wsPopup, 0, 0, CanvasW, CanvasH, 0, 0, instance, 0)
	if hwnd == 0 {
		return 0
	}
	// WCA_ACCENT_POLICY / ACCENT_ENABLE_BLURBEHIND
	policy := [4]uint32{3, 0, 0, 0}
	data := struct {
		attribute uint32
		value     unsafe.Pointer
		size      uintptr
	}{19, unsafe.Pointer(&policy), unsafe.Sizeof(policy)}
	ok, _, _ := setAccent.Call(hwnd, uintptr(unsafe.Pointer(&data)))
	runtime.KeepAlive(&policy)
	if ok == 0 {
		procDestroyWindow.Call(hwnd)
		return 0
	}
	return hwnd
}

func (b *backdrop) close() {
	for _, hwnd := range b.layers {
		if hwnd != 0 {
			procDestroyWindow.Call(hwnd)
		}
	}
	*b = backdrop{}
}

func (b *backdrop) hide() {
	if b.geometry == (glassGeometry{}) {
		return
	}
	for _, hwnd := range b.layers {
		if hwnd != 0 {
			procShowWindow.Call(hwnd, 0)
		}
	}
	b.geometry = glassGeometry{}
}

func (h *hudWindow) glassShape() glassGeometry {
	d := h.dock
	if !d.Backdrop || d.Still || !glassMode(d) || h.invisible || h.transparent || h.dragging {
		return glassGeometry{}
	}
	var g glassGeometry
	if d.Mode == "glass" && d.Opacity > 0 {
		g.capsule = h.lay.capsule
	}
	if h.quickVis > .01 {
		g.panel = h.lay.quick
	} else if h.open > .01 {
		g.panel = h.lay.panel
	}
	if g != (glassGeometry{}) {
		g.origin = point{int32(math.Round(h.lay.originX)), int32(math.Round(h.lay.originY))}
	}
	return g
}

// SetWindowRgn clips input but on some builds DWM blurs the HWND's
// entire bounding box. Inscribe five non-overlapping strips in the pill.
// A separate inset surface covers the hover card without blurring the gap.
func (g glassGeometry) bounds() (out [6]rect) {
	offset := func(x, y, x2, y2 float64) rect {
		return rect{g.origin.X + int32(math.Ceil(x)), g.origin.Y + int32(math.Ceil(y)),
			g.origin.X + int32(math.Floor(x2)), g.origin.Y + int32(math.Floor(y2))}
	}
	p := g.panel
	if p.w > 16 && p.h > 16 {
		out[5] = offset(p.x+7, p.y+7, p.x+p.w-7, p.y+p.h-7)
	}
	c := g.capsule
	r := math.Min(c.w, c.h) / 2
	if r < 5 {
		return
	}
	vertical := c.h > c.w
	if vertical {
		c = rectF{c.y, c.x, c.h, c.w}
	}
	left, right := c.x+r, c.x+c.w-r
	cuts := [6]float64{math.Ceil(c.x + 1), math.Round(left - .78*r), math.Round(left - .46*r),
		math.Round(right + .46*r), math.Round(right + .78*r), math.Floor(c.x + c.w - 1)}
	for i := 0; i < 5; i++ {
		a, b := cuts[i], cuts[i+1]
		dx := math.Max(left-a, b-right)
		half := math.Sqrt(math.Max(0, r*r-dx*dx))
		top, bottom := c.y+r-half, c.y+r+half
		if vertical {
			out[i] = offset(top, a, bottom, b)
		} else {
			out[i] = offset(a, top, b, bottom)
		}
	}
	return
}

func (h *hudWindow) syncBackdrop() bool {
	b := &h.glass
	if !h.dock.Backdrop || h.dock.Still || !glassMode(h.dock) {
		b.close()
		return false
	}
	if b.failed || h.hwnd == 0 {
		return false
	}
	g := h.glassShape()
	if g == (glassGeometry{}) {
		b.hide()
		return false
	}
	if b.geometry == g {
		return true
	}
	for i, r := range g.bounds() {
		hwnd := b.layers[i]
		if r.R <= r.L || r.B <= r.T {
			if hwnd != 0 {
				procShowWindow.Call(hwnd, 0)
			}
			continue
		}
		if hwnd == 0 {
			hwnd = newBackdrop()
			b.layers[i] = hwnd
		}
		if hwnd != 0 {
			// SWP_NOACTIVATE | SWP_SHOWWINDOW
			if ok, _, _ := positionGlass.Call(hwnd, h.hwnd, uintptr(r.L), uintptr(r.T), uintptr(r.R-r.L), uintptr(r.B-r.T), 0x50); ok != 0 {
				continue
			}
		}
		b.close()
		b.failed = true
		return false
	}
	b.geometry = g
	return true
}
