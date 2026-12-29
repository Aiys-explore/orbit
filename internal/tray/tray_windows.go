//go:build windows

// Package tray shows a Windows notification-area icon with a small menu.
package tray

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"orbit/internal/brand"
)

// Options configures the tray icon.
type Options struct {
	Tooltip      string
	OnOpen       func()
	OnRestore    func()
	RestoreLabel func() string
	OnExit       func()
}

var (
	user32              = syscall.NewLazyDLL("user32.dll")
	shell32             = syscall.NewLazyDLL("shell32.dll")
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	procRegisterClassEx = user32.NewProc("RegisterClassExW")
	procCreateWindowEx  = user32.NewProc("CreateWindowExW")
	procDefWindowProc   = user32.NewProc("DefWindowProcW")
	procDestroyWindow   = user32.NewProc("DestroyWindow")
	procGetMessage      = user32.NewProc("GetMessageW")
	procTranslateMsg    = user32.NewProc("TranslateMessage")
	procDispatchMsg     = user32.NewProc("DispatchMessageW")
	procPostQuitMessage = user32.NewProc("PostQuitMessage")
	procPostMessage     = user32.NewProc("PostMessageW")
	procLoadIcon        = user32.NewProc("LoadIconW")
	procLoadImage       = user32.NewProc("LoadImageW")
	procDestroyIcon     = user32.NewProc("DestroyIcon")
	procGetSystemMetric = user32.NewProc("GetSystemMetrics")
	procCreatePopupMenu = user32.NewProc("CreatePopupMenu")
	procAppendMenu      = user32.NewProc("AppendMenuW")
	procTrackPopupMenu  = user32.NewProc("TrackPopupMenu")
	procDestroyMenu     = user32.NewProc("DestroyMenu")
	procGetCursorPos    = user32.NewProc("GetCursorPos")
	procSetForeground   = user32.NewProc("SetForegroundWindow")
	procShellNotifyIcon = shell32.NewProc("Shell_NotifyIconW")
	procSetTimer        = user32.NewProc("SetTimer")
	procKillTimer       = user32.NewProc("KillTimer")
	procGetModuleHandle = kernel32.NewProc("GetModuleHandleW")
	taskbarCreated      = func() uintptr {
		name, _ := syscall.UTF16PtrFromString("TaskbarCreated")
		id, _, _ := user32.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(name)))
		return id
	}()
)

const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmNull          = 0x0000
	wmApp           = 0x8000
	wmTrayCallback  = wmApp + 1
	wmTimer         = 0x0113
	retryTimer      = 1
	wmLButtonUp     = 0x0202
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	nimAdd    = 0
	nimModify = 1
	nimDelete = 2

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004

	mfString    = 0x00000000
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100

	cmdOpen    = 1
	cmdQuit    = 2
	cmdRestore = 3

	imageIcon      = 1
	lrLoadFromFile = 0x00000010
	smCxSmIcon     = 49
	smCySmIcon     = 50
)

var (
	stateMu   sync.Mutex
	stateOpts Options
	stateHWND uintptr
	stateNID  *notifyIconData

	wndProcCallback = syscall.NewCallback(wndProc)
	notifyIcon      = func(op uintptr, nid *notifyIconData) bool {
		ok, _, _ := procShellNotifyIcon.Call(op, uintptr(unsafe.Pointer(nid)))
		return ok != 0
	}
	chooseMenuCommand = trackMenu
)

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

type point struct {
	X int32
	Y int32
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

type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

type notifyIconData struct {
	cbSize           uint32
	hWnd             syscall.Handle
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            syscall.Handle
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         guid
	hBalloonIcon     syscall.Handle
}

func putUTF16(dst []uint16, s string) {
	if len(dst) == 0 {
		return
	}
	u := utf16.Encode([]rune(s))
	n := len(u)
	if n > len(dst)-1 {
		n = len(dst) - 1
	}
	copy(dst[:n], u[:n])
	dst[n] = 0
}

// Explorer may not yet accept icons at login or after TaskbarCreated.
// Keep the callback window alive and retry only while registration is lost.
func ensureIcon(hwnd uintptr) bool {
	stateMu.Lock()
	nid := stateNID
	stateMu.Unlock()
	if nid == nil || uintptr(nid.hWnd) != hwnd {
		return false
	}
	// A duplicate broadcast can arrive while the icon still exists.
	if notifyIcon(nimAdd, nid) || notifyIcon(nimModify, nid) {
		procKillTimer.Call(hwnd, retryTimer)
		return true
	}
	id, _, _ := procSetTimer.Call(hwnd, retryTimer, 3000, 0)
	return id != 0
}

func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	if (taskbarCreated != 0 && uintptr(msg) == taskbarCreated) || (msg == wmTimer && wParam == retryTimer) {
		ensureIcon(hwnd)
		return 0
	}
	switch msg {
	case wmTrayCallback:
		switch lParam & 0xFFFF {
		case wmLButtonUp, wmLButtonDblClk, 0x405: // NIN_BALLOONUSERCLICK
			callOpen()
		case wmRButtonUp:
			showMenu(hwnd)
		}
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procKillTimer.Call(hwnd, retryTimer)
		removeIcon()
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

// Only counts appear on the lock screen, never client or project names.
func Remind(count int) bool {
	stateMu.Lock()
	defer stateMu.Unlock()
	if stateNID == nil {
		return false
	}
	n := *stateNID
	n.uFlags = 0x10 // NIF_INFO
	n.dwInfoFlags = 1
	putUTF16(n.szInfoTitle[:], "Orbit · 工作提醒")
	putUTF16(n.szInfo[:], strconv.Itoa(count)+" 项工作到期，请打开时间线查看。")
	return notifyIcon(nimModify, &n)
}

func callOpen() {
	stateMu.Lock()
	fn := stateOpts.OnOpen
	stateMu.Unlock()
	if fn != nil {
		fn()
	}
}

func removeIcon() {
	stateMu.Lock()
	nid := stateNID
	stateNID = nil
	stateHWND = 0
	stateMu.Unlock()
	if nid != nil {
		notifyIcon(nimDelete, nid)
	}
}

func showMenu(hwnd uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	openText, _ := syscall.UTF16PtrFromString("打开工作台")
	quitText, _ := syscall.UTF16PtrFromString("退出")
	procAppendMenu.Call(menu, mfString, cmdOpen, uintptr(unsafe.Pointer(openText)))
	stateMu.Lock()
	restore, labelFor := stateOpts.OnRestore, stateOpts.RestoreLabel
	stateMu.Unlock()
	text := "恢复胶囊显示和点击"
	if labelFor != nil {
		text = labelFor()
	}
	if restore != nil && text != "" {
		label, _ := syscall.UTF16PtrFromString(text)
		procAppendMenu.Call(menu, mfString, cmdRestore, uintptr(unsafe.Pointer(label)))
	}
	procAppendMenu.Call(menu, mfSeparator, 0, 0)
	procAppendMenu.Call(menu, mfString, cmdQuit, uintptr(unsafe.Pointer(quitText)))
	cmd := chooseMenuCommand(hwnd, menu)
	procPostMessage.Call(hwnd, wmNull, 0, 0)
	procDestroyMenu.Call(menu)
	switch cmd {
	case cmdOpen:
		callOpen()
	case cmdRestore:
		if restore != nil {
			go restore()
		}
	case cmdQuit:
		procPostMessage.Call(hwnd, wmClose, 0, 0)
	}
}

func trackMenu(hwnd, menu uintptr) uintptr {
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForeground.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu, tpmReturnCmd|tpmRightButton,
		uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	return cmd
}

// loadTrayIcon extracts the embedded Orbit icon at the system small-icon
// size so the notification area stays crisp at any DPI.
func loadTrayIcon() (syscall.Handle, bool) {
	data := brand.ICO()
	if len(data) == 0 {
		return 0, false
	}
	path := filepath.Join(os.TempDir(), "orbit-tray-"+strconv.Itoa(os.Getpid())+".ico")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return 0, false
	}
	defer os.Remove(path)
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, false
	}
	cx, _, _ := procGetSystemMetric.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetric.Call(smCySmIcon)
	if cx == 0 || cy == 0 {
		cx, cy = 16, 16
	}
	h, _, _ := procLoadImage.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, cx, cy, lrLoadFromFile)
	if h == 0 {
		return 0, false
	}
	return syscall.Handle(h), true
}

// Run creates the tray icon and pumps messages until the icon is closed.
func Run(o Options) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	stateMu.Lock()
	stateOpts = o
	stateHWND = 0
	stateMu.Unlock()

	icon, customIcon := loadTrayIcon()
	if icon == 0 {
		shared, _, _ := procLoadIcon.Call(0, 32512) // IDI_APPLICATION
		icon = syscall.Handle(shared)
	}
	if customIcon {
		defer procDestroyIcon.Call(uintptr(icon))
	}

	hInstance, _, _ := procGetModuleHandle.Call(0)
	className, _ := syscall.UTF16PtrFromString("OrbitTrayWindow")
	wc := wndClassEx{
		cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		lpfnWndProc:   wndProcCallback,
		hInstance:     syscall.Handle(hInstance),
		hIcon:         icon,
		hIconSm:       icon,
		lpszClassName: className,
	}
	if atom, _, callErr := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
		return errors.New("RegisterClassExW failed: " + callErr.Error())
	}
	defer user32.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(className)), hInstance)
	title, _ := syscall.UTF16PtrFromString("Orbit")
	hwnd, _, callErr := procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		0, 0, 0, 0, 0,
		0, 0, hInstance, 0,
	)
	if hwnd == 0 {
		return errors.New("CreateWindowExW failed: " + callErr.Error())
	}
	nid := &notifyIconData{
		cbSize:           uint32(unsafe.Sizeof(notifyIconData{})),
		hWnd:             syscall.Handle(hwnd),
		uID:              1,
		uFlags:           nifMessage | nifIcon | nifTip,
		uCallbackMessage: wmTrayCallback,
		hIcon:            icon,
	}
	putUTF16(nid.szTip[:], o.Tooltip)
	stateMu.Lock()
	stateHWND = hwnd
	stateNID = nid
	onExit := stateOpts.OnExit
	stateMu.Unlock()
	if !ensureIcon(hwnd) {
		procDestroyWindow.Call(hwnd)
		return errors.New("tray icon registration and retry timer failed")
	}

	var msg msgStruct
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMsg.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMsg.Call(uintptr(unsafe.Pointer(&msg)))
	}
	removeIcon()
	if onExit != nil {
		onExit()
	}
	return nil
}

// Quit asks the tray message loop to exit.
func Quit() {
	stateMu.Lock()
	hwnd := stateHWND
	stateMu.Unlock()
	if hwnd != 0 {
		procPostMessage.Call(hwnd, wmClose, 0, 0)
	}
}
