//go:build windows

package openapp

import (
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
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
	procCreateToolhelp32Snapshot   = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW            = kernel32.NewProc("Process32FirstW")
	procProcess32NextW             = kernel32.NewProc("Process32NextW")
)

const (
	th32csSnapProcess  = 0x00000002
	summonWaitTimeout  = 2500 * time.Millisecond
	summonPollInterval = 80 * time.Millisecond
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

func processImagePath(pid uint32) string {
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
	return syscall.UTF16ToString(buf[:size])
}

func processBaseName(pid uint32) string {
	full := processImagePath(pid)
	if i := strings.LastIndexAny(full, `\/`); i >= 0 {
		full = full[i+1:]
	}
	return full
}

type processEntry32W struct {
	Size            uint32
	Usage           uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	Threads         uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

// findRunningExe returns the executable path of a running process for agent,
// or "" when the app is not running. It lets FocusAgent wake a background app
// whose window was closed.
func findRunningExe(agent string) string {
	names := ProcessNames(agent)
	if len(names) == 0 {
		return ""
	}
	wanted := make(map[string]bool, len(names))
	for _, name := range names {
		wanted[strings.ToLower(name)] = true
	}
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return ""
	}
	defer procCloseHandle.Call(snap)
	var entry processEntry32W
	entry.Size = uint32(unsafe.Sizeof(entry))
	ok, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	for ok != 0 {
		name := syscall.UTF16ToString(entry.ExeFile[:])
		if wanted[strings.ToLower(name)] {
			if path := processImagePath(entry.ProcessID); path != "" {
				return path
			}
		}
		ok, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	}
	return ""
}

// launchDetached starts the app executable again so an already-running
// Electron instance receives its second-instance event and reveals its main
// window. The short-lived second process is left to exit on its own.
func launchDetached(exe string) error {
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

// supportsSummon reports whether FocusAgent should relaunch a running app to
// reveal a closed window. ZCode and MiniMax Code keep running after their
// window is closed and show/create the main window on a second launch.
func supportsSummon(agent string) bool {
	return agent == "zcode" || agent == "minimax-code"
}

// summonAppWindow relaunches a running app with a closed window and waits for
// its main window to become visible. attempted is false when the app is not
// running (nothing was launched).
func summonAppWindow(agent string, runningExe func(string) string, launch func(string) error, findWindow func(string) uintptr, timeout, interval time.Duration) (hwnd uintptr, attempted bool) {
	exe := runningExe(agent)
	if exe == "" {
		return 0, false
	}
	if err := launch(exe); err != nil {
		return 0, true
	}
	deadline := time.Now().Add(timeout)
	for {
		if hwnd := findWindow(agent); hwnd != 0 {
			return hwnd, true
		}
		if !time.Now().Before(deadline) {
			return 0, true
		}
		time.Sleep(interval)
	}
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
	if hwnd == 0 && supportsSummon(agent) {
		var attempted bool
		hwnd, attempted = summonAppWindow(agent, findRunningExe, launchDetached, findAppWindow, summonWaitTimeout, summonPollInterval)
		if hwnd == 0 {
			if attempted {
				return FocusResult{Reason: "未找到 " + appDisplayName(agent) + " 窗口，已尝试唤醒运行中的应用但窗口未出现"}
			}
			return FocusResult{Reason: "未找到 " + appDisplayName(agent) + " 窗口（应用可能未运行）"}
		}
	}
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
