//go:build windows

package openapp

import (
	"errors"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procEnumWindows              = user32.NewProc("EnumWindows")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procGetWindowTextLengthW     = user32.NewProc("GetWindowTextLengthW")
	procGetWindow                = user32.NewProc("GetWindow")
	procGetWindowRect            = user32.NewProc("GetWindowRect")
	procGetWindowLongW           = user32.NewProc("GetWindowLongW")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procIsIconic                 = user32.NewProc("IsIconic")
	procShowWindow               = user32.NewProc("ShowWindow")
	procSetWindowPos             = user32.NewProc("SetWindowPos")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procKeybdEvent               = user32.NewProc("keybd_event")
	procShellExecuteW            = shell32.NewProc("ShellExecuteW")

	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
	procGetCurrentThreadId         = kernel32.NewProc("GetCurrentThreadId")
)

const (
	swShow                         = 5
	swRestore                      = 9
	gwOwner                        = 4
	wsExToolWindow                 = 0x00000080
	wsExTopmost                    = 0x00000008
	swpNoSize                      = 0x0001
	swpNoMove                      = 0x0002
	swpShowWindow                  = 0x0040
	processQueryLimitedInformation = 0x1000
	vkMenu                         = 0x12
	keyeventfKeyUp                 = 0x0002
	hwndTopmost                    = ^uintptr(0)
	hwndNotTopmost                 = ^uintptr(1)
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

// gwlExStyleArg is GWL_EXSTYLE (-20) as a uintptr argument.
var gwlExStyleArg = ^uintptr(19)

var (
	focusEnumMu     sync.Mutex
	focusEnumNames  map[string]bool
	focusEnumPIDs   map[uint32]string
	focusEnumFound  uintptr
	focusEnumArea   int64
	focusEnumProcCB = syscall.NewCallback(focusEnumProc)
)

func focusEnumProc(hwnd, _ uintptr) uintptr {
	if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
		return 1
	}
	if owner, _, _ := procGetWindow.Call(hwnd, gwOwner); owner != 0 {
		return 1
	}
	if length, _, _ := procGetWindowTextLengthW.Call(hwnd); length == 0 {
		return 1
	}
	style, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyleArg)
	if uint32(style)&wsExToolWindow != 0 {
		return 1
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return 1
	}
	name, ok := focusEnumPIDs[pid]
	if !ok {
		name = processBaseName(pid)
		focusEnumPIDs[pid] = name
	}
	if name == "" || !focusEnumNames[strings.ToLower(name)] {
		return 1
	}
	area := int64(0)
	var r winRect
	if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok != 0 {
		w, h := int64(r.Right-r.Left), int64(r.Bottom-r.Top)
		if w > 0 && h > 0 {
			area = w * h
		}
	}
	if focusEnumFound == 0 || area > focusEnumArea {
		focusEnumFound = hwnd
		focusEnumArea = area
	}
	return 1
}

func processBaseName(pid uint32) string {
	handle, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if handle == 0 {
		return ""
	}
	defer procCloseHandle.Call(handle)
	var buf [1024]uint16
	size := uint32(len(buf))
	ok, _, _ := procQueryFullProcessImageNameW.Call(handle, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || size == 0 {
		return ""
	}
	full := syscall.UTF16ToString(buf[:size])
	if i := strings.LastIndexAny(full, `\/`); i >= 0 {
		full = full[i+1:]
	}
	return full
}

func findAppWindow(agent string) uintptr {
	names := ProcessNames(agent)
	if len(names) == 0 {
		return 0
	}
	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[strings.ToLower(name)] = true
	}
	focusEnumMu.Lock()
	defer focusEnumMu.Unlock()
	focusEnumNames = wanted
	focusEnumPIDs = make(map[uint32]string, 32)
	focusEnumFound = 0
	focusEnumArea = 0
	procEnumWindows.Call(focusEnumProcCB, 0)
	return focusEnumFound
}

func isForeground(hwnd uintptr) bool {
	fg, _, _ := procGetForegroundWindow.Call()
	return fg == hwnd
}

func focusAgent(agent string) FocusResult {
	hwnd := findAppWindow(agent)
	if hwnd == 0 {
		return FocusResult{Reason: "未找到 " + appDisplayName(agent) + " 窗口（应用可能未运行）"}
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	} else {
		procShowWindow.Call(hwnd, swShow)
	}
	if isForeground(hwnd) {
		return FocusResult{OK: true}
	}
	if ok, _, _ := procSetForegroundWindow.Call(hwnd); ok != 0 && isForeground(hwnd) {
		return FocusResult{OK: true}
	}
	// Windows refuses SetForegroundWindow from a background process. Lift the
	// window over others, tap Alt to satisfy the input rule, then retry.
	exStyle, _, _ := procGetWindowLongW.Call(hwnd, gwlExStyleArg)
	if uint32(exStyle)&wsExTopmost == 0 {
		flags := uintptr(swpNoSize | swpNoMove | swpShowWindow)
		procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, flags)
		procSetWindowPos.Call(hwnd, hwndNotTopmost, 0, 0, 0, 0, flags)
	}
	procKeybdEvent.Call(vkMenu, 0, 0, 0)
	procKeybdEvent.Call(vkMenu, 0, keyeventfKeyUp, 0)
	procBringWindowToTop.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
	if isForeground(hwnd) {
		return FocusResult{OK: true}
	}
	fg, _, _ := procGetForegroundWindow.Call()
	fgTid, _, _ := procGetWindowThreadProcessId.Call(fg, 0)
	curTid, _, _ := procGetCurrentThreadId.Call()
	attached := false
	if fgTid != 0 && curTid != 0 && fgTid != curTid {
		if ok, _, _ := procAttachThreadInput.Call(curTid, fgTid, 1); ok != 0 {
			attached = true
		}
	}
	procBringWindowToTop.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
	if attached {
		procAttachThreadInput.Call(curTid, fgTid, 0)
	}
	if isForeground(hwnd) {
		return FocusResult{OK: true}
	}
	return FocusResult{Reason: "Windows 未允许自动切换前台窗口"}
}

func openURL(rawURL string) error {
	verb, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := syscall.UTF16PtrFromString(rawURL)
	if err != nil {
		return err
	}
	ret, _, _ := procShellExecuteW.Call(0,
		uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, swShow)
	if ret <= 32 {
		return errors.New("系统无法打开链接（协议可能未注册）")
	}
	if strings.HasPrefix(strings.ToLower(rawURL), "codex://") {
		// Codex may already be open behind the panel; raise its window so the
		// thread is visible after the link switches it.
		_ = focusAgent("codex")
	}
	return nil
}
