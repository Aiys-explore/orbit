//go:build windows

package hud

import (
	"errors"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32DLL = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW              = user32DLL.NewProc("RegisterClassExW")
	procCreateWindowExW               = user32DLL.NewProc("CreateWindowExW")
	procDefWindowProcW                = user32DLL.NewProc("DefWindowProcW")
	procDestroyWindow                 = user32DLL.NewProc("DestroyWindow")
	procGetMessageW                   = user32DLL.NewProc("GetMessageW")
	procTranslateMessage              = user32DLL.NewProc("TranslateMessage")
	procDispatchMessageW              = user32DLL.NewProc("DispatchMessageW")
	procPostQuitMessage               = user32DLL.NewProc("PostQuitMessage")
	procPostMessageW                  = user32DLL.NewProc("PostMessageW")
	procShowWindow                    = user32DLL.NewProc("ShowWindow")
	procSetTimer                      = user32DLL.NewProc("SetTimer")
	procKillTimer                     = user32DLL.NewProc("KillTimer")
	procGetCursorPos                  = user32DLL.NewProc("GetCursorPos")
	procSetCapture                    = user32DLL.NewProc("SetCapture")
	procReleaseCapture                = user32DLL.NewProc("ReleaseCapture")
	procUpdateLayeredWindow           = user32DLL.NewProc("UpdateLayeredWindow")
	procSystemParametersInfoW         = user32DLL.NewProc("SystemParametersInfoW")
	procGetSystemMetrics              = user32DLL.NewProc("GetSystemMetrics")
	procCreatePopupMenu               = user32DLL.NewProc("CreatePopupMenu")
	procAppendMenuW                   = user32DLL.NewProc("AppendMenuW")
	procTrackPopupMenu                = user32DLL.NewProc("TrackPopupMenu")
	procDestroyMenu                   = user32DLL.NewProc("DestroyMenu")
	procSetForegroundWindow           = user32DLL.NewProc("SetForegroundWindow")
	procLoadCursorW                   = user32DLL.NewProc("LoadCursorW")
	procSetCursor                     = user32DLL.NewProc("SetCursor")
	procSetProcessDPIAware            = user32DLL.NewProc("SetProcessDPIAware")
	procSetProcessDpiAwarenessContext = user32DLL.NewProc("SetProcessDpiAwarenessContext")
	procGetModuleHandleW              = kernel32DLL.NewProc("GetModuleHandleW")
)

const (
	hudClassName = "OrbitIslandWindow"

	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmSetCursor      = 0x0020
	wmMouseActivate  = 0x0021
	wmTimer          = 0x0113
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmRButtonUp      = 0x0205
	wmCaptureChanged = 0x0215
	wmDisplayChange  = 0x007e
	wmDpiChanged     = 0x02e0
	wmNull           = 0x0000

	wsPopup        = 0x80000000
	wsExLayered    = 0x00080000
	wsExToolWindow = 0x00000080
	wsExTopmost    = 0x00000008
	wsExNoActivate = 0x08000000

	swShowNoActivate = 4
	ulwAlpha         = 2
	acSrcAlpha       = 1
	spiGetWorkArea   = 0x0030
	idcHand          = 32649
	maNoActivate     = 3
	hudTimerID       = 1
	hudTimerMS       = 50

	hoverDelay    = 140 * time.Millisecond
	closeDelay    = 280 * time.Millisecond
	snapEvery     = 100 * time.Millisecond
	panelActiveAt = 0.8

	cmdOpen       = 1
	cmdReset      = 2
	cmdQuit       = 3
	cmdResetScale = 4
	cmdAppearance = 5

	cmdThemeSystem = 10
	cmdThemeDark   = 11
	cmdThemeLight  = 12
	cmdThemeWarm   = 13

	mfPopup     = 0x00000010
	mfChecked   = 0x00000008
	mfSeparator = 0x00000800
)

type point struct{ X, Y int32 }
type size struct{ SX, SY int32 }
type rect struct{ L, T, R, B int32 }

type blendFunction struct {
	BlendOp             uint8
	BlendFlags          uint8
	SourceConstantAlpha uint8
	AlphaFormat         uint8
}

type wndClassEx struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     syscall.Handle
	hIcon         syscall.Handle
	hCursor       syscall.Handle
	hbrBackground syscall.Handle
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       syscall.Handle
}

type msgStruct struct {
	hwnd     uintptr
	message  uint32
	wParam   uintptr
	lParam   uintptr
	time     uint32
	pt       point
	lPrivate uint32
}

var (
	hudWndProcCallback = syscall.NewCallback(hudWndProc)
	hudClassOnce       sync.Once
	hudClassErr        error
	activeHud          *hudWindow
	activeHWND         uintptr
)

// EnableDPIAwareness opts the process into per-monitor DPI awareness so the
// HUD coordinates match physical screen pixels. Call it before creating any
// window.
func EnableDPIAwareness() {
	if procSetProcessDpiAwarenessContext.Find() == nil {
		// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is (HANDLE)-4.
		if r, _, _ := procSetProcessDpiAwarenessContext.Call(^uintptr(3)); r != 0 {
			return
		}
	}
	procSetProcessDPIAware.Call()
}

// Quit asks the floating HUD message loop to exit.
func Quit() {
	hwnd := atomic.LoadUintptr(&activeHWND)
	if hwnd != 0 {
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
}

type hudWindow struct {
	glass                              backdrop
	hotkeys                            hotkeyState
	glance                             Glance
	showQuota                          bool
	inputs                             desktopInputs
	opts                               Options
	start                              time.Time
	work                               Rect
	dock                               Dock
	edgeUntil                          time.Time
	edgeOpen                           bool
	displays                           []monitor
	lastDisplay, lastFull              time.Time
	fullscreen, transparent, invisible bool

	cv                 *canvas
	te                 *textEngine
	memDC, dib, dibOld uintptr
	bits               unsafe.Pointer

	view             hudView
	haveSnap         bool
	lastSnapTick     time.Time
	lastFullSnapshot time.Time
	tracker          talkTracker
	talkUntil        map[string]time.Time
	flights          []hudFlight

	lay        hudLayout
	haveLayout bool

	open             float64
	quickOn          bool
	quickVis         float64
	quickIdx         int
	quickInside      time.Time
	pinned           bool
	suppress         bool
	dragging         bool
	lmbDown          bool
	lmbDownOnCapsule bool
	beforeDrag       Dock
	gripX, gripY     float64

	pressCapZone    hitArea
	hasPressCapZone bool
	downX, downY    int32
	pressHit        hitArea
	hasPressHit     bool
	hoverStart      time.Time
	lastInside      time.Time
	hoverKey        string
	pressKey        string

	// On-demand redraw state: the scene is only repainted when its visual
	// signature changes (or the layout is rebuilt).
	viewGen     int
	renderDirty bool
	lastKey     string

	flash      string
	flashBad   bool
	flashUntil time.Time

	themeKey    string // resolved palette key currently drawn
	themeCheck  time.Time
	systemLight bool

	demoMode  bool
	demoStart time.Time
	demoPhase int

	pokeAt   time.Time
	greeting greetingState

	mouseX, mouseY int32
	tracks         map[string]eyeTrack
	cursorMoved    time.Time
	hoveredInside  bool
	overCapsule    bool
	overPanel      bool
	inMenu         bool

	rawRegistered bool
	rawRetryAfter time.Time

	hwnd uintptr
}

func registerHudClass() error {
	hudClassOnce.Do(func() {
		hInstance, _, _ := procGetModuleHandleW.Call(0)
		className, _ := syscall.UTF16PtrFromString(hudClassName)
		wc := wndClassEx{
			cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
			lpfnWndProc:   hudWndProcCallback,
			hInstance:     syscall.Handle(hInstance),
			lpszClassName: className,
		}
		atom, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
		if atom == 0 {
			hudClassErr = errors.New("RegisterClassExW failed: " + callErr.Error())
		}
	})
	return hudClassErr
}

func queryWorkArea() Rect {
	var r rect
	ok, _, _ := procSystemParametersInfoW.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&r)), 0)
	if ok != 0 && r.R > r.L && r.B > r.T {
		return Rect{X: float64(r.L), Y: float64(r.T), W: float64(r.R - r.L), H: float64(r.B - r.T)}
	}
	w, _, _ := procGetSystemMetrics.Call(0)
	h, _, _ := procGetSystemMetrics.Call(1)
	return Rect{X: 0, Y: 0, W: float64(w), H: float64(h)}
}

// Run creates the floating island window and pumps its message loop until Quit
// or the right-click menu exits.
func Run(o Options) error {
	return runWindow(o, systemInputs())
}

func runWindow(o Options, inputs desktopInputs) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := registerHudClass(); err != nil {
		return err
	}
	memDC, dib, bits, dibOld, err := createDIBSection(CanvasW, CanvasH)
	if err != nil {
		return err
	}
	te, err := newTextEngine()
	if err != nil {
		destroyDIBSection(memDC, dib, dibOld)
		return err
	}
	// The DIB already owns the pixel buffer. Avoid allocating a second canvas.
	cv := &canvas{w: CanvasW, h: CanvasH, pix: unsafe.Slice((*uint32)(bits), CanvasW*CanvasH)}
	now := time.Now()
	h := &hudWindow{
		inputs:    inputs,
		opts:      o,
		start:     now,
		work:      queryWorkArea(),
		dock:      LoadDock(o.ConfigPath),
		cv:        cv,
		te:        te,
		memDC:     memDC,
		dib:       dib,
		dibOld:    dibOld,
		bits:      bits,
		talkUntil: make(map[string]time.Time),
	}
	cleanup := func() {
		h.glass.close()
		te.close()
		destroyDIBSection(memDC, dib, dibOld)
		h.te = nil
		h.memDC, h.dib, h.dibOld, h.bits = 0, 0, 0, nil
	}

	h.pollSnapshot(now)
	h.lastSnapTick = now

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString(hudClassName)
	title, _ := syscall.UTF16PtrFromString("Orbit")
	exStyle := uintptr(wsExLayered | wsExToolWindow | wsExTopmost | wsExNoActivate)
	hwnd, _, callErr := procCreateWindowExW.Call(
		exStyle,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		uintptr(wsPopup),
		0, 0, CanvasW, CanvasH,
		0, 0, hInstance, 0,
	)
	if hwnd == 0 {
		cleanup()
		return errors.New("CreateWindowExW failed: " + callErr.Error())
	}
	h.hwnd = hwnd
	activeHud = h
	atomic.StoreUintptr(&activeHWND, hwnd)

	if id, _, _ := procSetTimer.Call(hwnd, hudTimerID, hudTimerMS, 0); id == 0 {
		activeHud = nil
		atomic.StoreUintptr(&activeHWND, 0)
		procDestroyWindow.Call(hwnd)
		cleanup()
		return errors.New("SetTimer failed")
	}
	h.initHotkeys(winHotkeys{}, time.Now())
	defer h.hotkeys.release(hwnd, 0)
	// Apply saved visibility and fullscreen policy before the first show.
	h.tick(time.Now())
	if !h.invisible {
		procShowWindow.Call(hwnd, swShowNoActivate)
	}

	var msg msgStruct
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	activeHud = nil
	atomic.StoreUintptr(&activeHWND, 0)
	cleanup()
	return nil
}

func hudWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	h := activeHud
	switch msg {
	case wmHotkey:
		if h != nil && hwnd == h.hwnd && h.handleHotkey(wParam, lParam, time.Now()) {
			h.tick(time.Now())
		}
		return 0
	case wmMouseActivate:
		return maNoActivate
	case wmSetCursor:
		if h != nil && hwnd == h.hwnd && h.cursorIsHand() {
			if cur, _, _ := procLoadCursorW.Call(0, idcHand); cur != 0 {
				procSetCursor.Call(cur)
				return 1
			}
		}
	case wmTimer:
		if h != nil && hwnd == h.hwnd {
			h.tick(time.Now())
		}
		return 0
	case wmLButtonDown:
		if h != nil && hwnd == h.hwnd {
			h.onLButtonDown(h.buttonPoint(lParam))
		}
		return 0
	case wmLButtonUp:
		if h != nil && hwnd == h.hwnd {
			h.onLButtonUp(h.buttonPoint(lParam))
		}
		return 0
	case wmCaptureChanged:
		if h != nil && hwnd == h.hwnd && h.lmbDown {
			h.cancelPress()
		}
		return 0
	case wmDisplayChange, wmDpiChanged:
		if h != nil && hwnd == h.hwnd {
			h.lastDisplay, h.lastFull = time.Time{}, time.Time{}
			h.renderDirty = true
		}
		return 0
	case wmRButtonUp:
		if h != nil && hwnd == h.hwnd {
			h.onRButtonUp()
		}
		return 0
	case wmInput:
		if h != nil && hwnd == h.hwnd {
			h.onRawInput(lParam, time.Now())
		}
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		if h != nil && hwnd == h.hwnd {
			h.glass.close()
			h.hotkeys.release(hwnd, 0)
		}
		procKillTimer.Call(hwnd, hudTimerID)
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func (h *hudWindow) cursorIsHand() bool {
	if h.dragging || !h.haveLayout {
		return false
	}
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	px := float64(pt.X) - h.lay.originX
	py := float64(pt.Y) - h.lay.originY
	if h.quickOn && h.quickVis >= panelActiveAt {
		if _, ok := h.lay.quickHitAt(px, py); ok {
			return true
		}
	}
	if _, ok := h.lay.hitAt(px, py, h.open >= panelActiveAt); ok {
		return true
	}
	return h.lay.capsule.contains(px, py)
}
