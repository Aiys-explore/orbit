package hud

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

type monitor struct {
	Screen
	bounds  rect
	work    Rect
	primary bool
}
type monitorInfo struct {
	Size         uint32
	Bounds, Work rect
	Flags        uint32
	Device       [32]uint16
}

var (
	enumScreens   = user32DLL.NewProc("EnumDisplayMonitors")
	readScreen    = user32DLL.NewProc("GetMonitorInfoW")
	foreground    = user32DLL.NewProc("GetForegroundWindow")
	windowRect    = user32DLL.NewProc("GetWindowRect")
	windowClass   = user32DLL.NewProc("GetClassNameW")
	getStyle      = user32DLL.NewProc("GetWindowLongPtrW")
	setStyle      = user32DLL.NewProc("SetWindowLongPtrW")
	keyState      = user32DLL.NewProc("GetAsyncKeyState")
	isVisible     = user32DLL.NewProc("IsWindowVisible")
	monitorMu     sync.Mutex
	enumerated    []monitor
	collectScreen = syscall.NewCallback(func(handle, dc, area, data uintptr) uintptr {
		var m monitorInfo
		m.Size = uint32(unsafe.Sizeof(m))
		if ok, _, _ := readScreen.Call(handle, uintptr(unsafe.Pointer(&m))); ok != 0 {
			w := m.Work
			label := fmt.Sprintf("显示器 %d · %d × %d", len(enumerated)+1, m.Bounds.R-m.Bounds.L, m.Bounds.B-m.Bounds.T)
			if m.Flags&1 != 0 {
				label += "（主屏）"
			}
			enumerated = append(enumerated, monitor{Screen{syscall.UTF16ToString(m.Device[:]), label}, m.Bounds, Rect{float64(w.L), float64(w.T), float64(w.R - w.L), float64(w.B - w.T)}, m.Flags&1 != 0})
		}
		return 1
	})
)

func monitors() []monitor {
	monitorMu.Lock()
	defer monitorMu.Unlock()
	enumerated = nil
	enumScreens.Call(0, 0, collectScreen, 0)
	if len(enumerated) == 0 {
		return []monitor{{Screen: Screen{"", "主屏"}, primary: true, work: queryWorkArea()}}
	}
	return enumerated
}
func selectMonitor(list []monitor, id string) monitor {
	var fallback monitor
	for i, m := range list {
		if i == 0 || m.primary {
			fallback = m
		}
		if m.ID == id {
			return m
		}
	}
	return fallback
}
func (h *hudWindow) dragMonitor(p point) {
	for _, m := range h.displays {
		if p.X >= m.bounds.L && p.X < m.bounds.R && p.Y >= m.bounds.T && p.Y < m.bounds.B {
			if h.work != m.work {
				h.lastFull = time.Time{}
			}
			h.work = m.work
			h.dock.Monitor = m.ID
			return
		}
	}
}
func covers(r, b rect) bool {
	return b.R > b.L && b.B > b.T && r.L <= b.L && r.T <= b.T && r.R >= b.R && r.B >= b.B
}

// Keep external input separate from window operations. Tests can supply a
// private desktop's windows without changing global focus or keyboard state.
type desktopInputs struct {
	cursor  func() (point, bool)
	screens func() []monitor
	front   func() uintptr
	alt     func() bool
}

func systemInputs() desktopInputs {
	return desktopInputs{
		screens: monitors,
		front:   func() uintptr { w, _, _ := foreground.Call(); return w },
		alt:     func() bool { v, _, _ := keyState.Call(0x12); return v&0x8000 != 0 },
	}
}

func fullscreenOn(hwnd uintptr, bounds rect) bool {
	if hwnd == 0 {
		return false
	}
	if visible, _, _ := isVisible.Call(hwnd); visible == 0 {
		return false
	}
	var r rect
	if ok, _, _ := windowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 || !covers(r, bounds) {
		return false
	}
	var class [128]uint16
	windowClass.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	style, _, _ := getStyle.Call(hwnd, ^uintptr(15))
	return fullscreenWindow(r, bounds, syscall.UTF16ToString(class[:]), style)
}

func fullscreenWindow(r, bounds rect, class string, style uintptr) bool {
	if !covers(r, bounds) || style&0x20000000 != 0 { // WS_MINIMIZE
		return false
	}
	switch class {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd", hudClassName:
		return false
	}
	// Maximized, framed windows can extend past the display's edges.
	return style&0xc00000 != 0xc00000 || r == bounds
}

func (h *hudWindow) interactionPolicy(alt bool) (hide, through bool) {
	if h.lmbDown || h.inMenu {
		return false, false
	}
	return h.dock.Hidden || (h.dock.HideFullscreen && h.fullscreen), h.dock.Through && !alt
}

func (h *hudWindow) controlTick(now time.Time) bool {
	if h.opts.Control == nil || h.dragging || h.lmbDown || h.inMenu {
		return false
	}
	select {
	case c := <-h.opts.Control.requests:
		if c.ctx.Err() != nil {
			return true
		}
		d, err := c.patch.apply(h.dock)
		if c.patch.Monitor != nil && *c.patch.Monitor != "" && selectMonitor(h.displays, *c.patch.Monitor).ID != *c.patch.Monitor {
			err = errors.New("显示器已断开")
		}
		if err == nil && c.patch.Hotkeys != nil {
			if d != h.dock {
				err = errors.New("请单独保存快捷键")
			} else {
				err = h.applyHotkeys(*c.patch.Hotkeys, true)
			}
		}
		// A temporary peek does not change Dock. Respect an explicit hide
		// even if the saved preference already says hidden.
		if err == nil && (c.restore || (c.patch.Hidden != nil && d.Hidden)) {
			h.endHotkeyPeek()
		}
		if err == nil && d != h.dock {
			err = SaveDock(h.opts.ConfigPath, d)
			if err == nil || c.restore {
				if d.Hidden != h.dock.Hidden || d.Through != h.dock.Through {
					h.endHotkeyPeek()
				}
				if err != nil {
					h.setFlash("已恢复，本次设置未能保存", true, now)
				}
				h.dock = d
				h.themeCheck = time.Time{}
				h.lastFull = time.Time{}
				h.edgeUntil = now.Add(1200 * time.Millisecond)
				h.refreshWork()
				h.rebuildLayout()
			}
		}
		state := Desktop{Gestures: actionNames, Hotkeys: h.hotkeys.active, Dock: h.dock, Active: selectMonitor(h.displays, h.dock.Monitor).ID}
		for _, m := range h.displays {
			state.Screens = append(state.Screens, m.Screen)
		}
		c.response <- result{state, err}
		return true
	default:
		return false
	}
}
func (h *hudWindow) desktopTick(now time.Time) bool {
	if h.inputs.screens == nil {
		h.inputs = systemInputs()
	}
	if h.lastDisplay.IsZero() || now.Sub(h.lastDisplay) > time.Second {
		h.lastDisplay = now
		h.displays = h.inputs.screens()
		h.refreshWork()
	}
	// Serve bursts from the workbench and plugin even on the slower hidden timer.
	for i := 0; i < 8 && h.controlTick(now); i++ {
	}
	if h.hwnd == 0 {
		return false
	}
	if h.lastFull.IsZero() || now.Sub(h.lastFull) > 250*time.Millisecond {
		h.lastFull = now
		h.fullscreen = h.dock.HideFullscreen && fullscreenOn(h.inputs.front(), selectMonitor(h.displays, h.dock.Monitor).bounds)
	}
	// Holding Alt temporarily recovers input, even when running without a tray.
	hide, through := h.interactionPolicy(h.dock.Through && h.inputs.alt())
	if !h.fullscreen {
		h.hotkeys.revealUntil = time.Time{}
	}
	if h.hotkeys.peek && !h.quickOn {
		h.endHotkeyPeek()
	}
	if !h.inMenu && !h.lmbDown {
		if h.hotkeys.peek {
			hide, through = h.dock.HideFullscreen && h.fullscreen, false
		}
		if now.Before(h.hotkeys.revealUntil) && (h.hotkeys.peek || !h.dock.Hidden) {
			hide = false
		}
	}
	if h.transparent != through {
		style, _, _ := getStyle.Call(h.hwnd, ^uintptr(19))
		style &^= 0x20
		if through {
			style |= 0x20
		}
		if old, _, _ := setStyle.Call(h.hwnd, ^uintptr(19), style); old != 0 {
			h.transparent = through
		}
		h.renderDirty = true
	}
	if hide != h.invisible {
		h.invisible = hide
		h.renderDirty = true
		if hide {
			h.glass.hide()
			procShowWindow.Call(h.hwnd, 0)
			procSetTimer.Call(h.hwnd, hudTimerID, 200, 0)
		} else {
			h.lastSnapTick = time.Time{}
			h.lastFullSnapshot = time.Time{}
			procSetTimer.Call(h.hwnd, hudTimerID, hudTimerMS, 0)
			procShowWindow.Call(h.hwnd, swShowNoActivate)
		}
	}
	if hide || through {
		h.glass.hide()
		h.setWheelCapture(false, now)
		h.overCapsule = false
		h.hoverStart = time.Time{}
		h.open = 0
		h.quickOn = false
		h.quickVis = 0
		h.pinned = false
	}
	return hide
}
func (h *hudWindow) desktopMenu(menu uintptr) {
	h.hotkeyMenu(menu)
	if sub := subMenu(menu, "显示器"); sub != 0 {
		menuItem(sub, cmdMonitor, "跟随主屏", h.dock.Monitor == "")
		for i, m := range h.displays {
			menuItem(sub, cmdMonitor+1+uintptr(i), m.Name, h.dock.Monitor == m.ID)
		}
	}
	menuItem(menu, cmdFull, "全屏时自动隐藏", h.dock.HideFullscreen)
	menuItem(menu, cmdThrough, "点击下方窗口（按住 Alt 操作胶囊）", h.dock.Through)
	if h.opts.Control != nil {
		menuItem(menu, cmdHide, "隐藏胶囊（从托盘或工作台恢复）", false)
	}
}
func (h *hudWindow) desktopCommand(cmd uintptr, choices []monitor) bool {
	if h.hotkeyCommand(cmd, time.Now()) {
		return true
	}
	switch {
	case cmd == cmdHide:
		h.endHotkeyPeek()
		h.dock.Hidden = true
	case cmd == cmdFull:
		h.endHotkeyPeek()
		h.dock.HideFullscreen = !h.dock.HideFullscreen
	case cmd == cmdThrough:
		h.endHotkeyPeek()
		h.dock.Through = !h.dock.Through
	case cmd == cmdMonitor:
		h.dock.Monitor = ""
	case cmd > cmdMonitor && cmd <= cmdMonitor+uintptr(len(choices)):
		h.dock.Monitor = choices[cmd-cmdMonitor-1].ID
	default:
		return false
	}
	h.lastFull = time.Time{}
	h.refreshWork()
	h.rebuildLayout()
	_ = SaveDock(h.opts.ConfigPath, h.dock)
	return true
}

func (h *hudWindow) pointer(pt point) (float64, float64) {
	if h.transparent {
		return -math.MaxFloat32, -math.MaxFloat32
	}
	return float64(pt.X) - h.lay.originX, float64(pt.Y) - h.lay.originY
}
