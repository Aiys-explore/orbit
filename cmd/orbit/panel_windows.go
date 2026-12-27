//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"orbit/internal/config"
)

const (
	panelWindowTitle = "Orbit"
	panelWindowClass = "Chrome_WidgetWin_1"
	panelWindowSize  = "1200,820"

	swShow       = 5
	swRestore    = 9
	wmClose      = 0x0010
	panelPoll    = 120 * time.Millisecond
	panelLaunchT = 5 * time.Second

	panelSlotName    = `Local\OrbitPanelLaunch`
	panelWaitObject  = 0x00000000
	panelWaitTimeout = 0x00000102
)

var (
	user32Panel = syscall.NewLazyDLL("user32.dll")
	kernelPanel = syscall.NewLazyDLL("kernel32.dll")

	procEnumWindows         = user32Panel.NewProc("EnumWindows")
	procGetWindowTextW      = user32Panel.NewProc("GetWindowTextW")
	procGetClassNameW       = user32Panel.NewProc("GetClassNameW")
	procIsWindowVisible     = user32Panel.NewProc("IsWindowVisible")
	procIsIconic            = user32Panel.NewProc("IsIconic")
	procShowWindow          = user32Panel.NewProc("ShowWindow")
	procSetForegroundWindow = user32Panel.NewProc("SetForegroundWindow")
	procBringWindowToTop    = user32Panel.NewProc("BringWindowToTop")
	procPostMessageW        = user32Panel.NewProc("PostMessageW")

	procCreateSemaphoreW = kernelPanel.NewProc("CreateSemaphoreW")
	procWaitForSingleObj = kernelPanel.NewProc("WaitForSingleObject")
	procReleaseSemaphore = kernelPanel.NewProc("ReleaseSemaphore")
	procCloseHandlePanel = kernelPanel.NewProc("CloseHandle")
)

var (
	panelEnumCallback = syscall.NewCallback(panelEnumProc)
	panelFindMu       sync.Mutex
	panelFoundHWND    uintptr
	panelStaleHWNDs   []uintptr
)

// panelTitleState classifies an Edge app window title. A connected panel
// ("Orbit") or one still loading ("Orbit · 连接中") is live; the disconnected
// title ("Orbit · 未连接") belongs to a stale window left by an old run and
// must not swallow the click. The HUD island shares the "Orbit" title but uses
// its own window class, so the class check keeps it out.
func panelTitleState(title string) (live, stale bool) {
	t := strings.TrimSpace(title)
	if t == panelWindowTitle {
		return true, false
	}
	if !strings.HasPrefix(t, panelWindowTitle+" · ") {
		return false, false
	}
	if strings.Contains(t, "未连接") {
		return false, true
	}
	return true, false
}

func panelEnumProc(hwnd, _ uintptr) uintptr {
	if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
		return 1
	}
	var cls [64]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&cls[0])), uintptr(len(cls)))
	if n == 0 || syscall.UTF16ToString(cls[:n]) != panelWindowClass {
		return 1
	}
	var buf [256]uint16
	n, _, _ = procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return 1
	}
	live, stale := panelTitleState(syscall.UTF16ToString(buf[:n]))
	if live {
		if panelFoundHWND == 0 {
			panelFoundHWND = hwnd
		} else {
			panelStaleHWNDs = append(panelStaleHWNDs, hwnd)
		}
		return 1
	}
	if stale {
		panelStaleHWNDs = append(panelStaleHWNDs, hwnd)
	}
	return 1
}

// findPanelWindow locates the live Edge app window that shows the panel and
// closes stale or duplicate panel windows after the enumeration.
func findPanelWindow() uintptr {
	panelFindMu.Lock()
	defer panelFindMu.Unlock()
	panelFoundHWND = 0
	panelStaleHWNDs = panelStaleHWNDs[:0]
	procEnumWindows.Call(panelEnumCallback, 0)
	for _, hwnd := range panelStaleHWNDs {
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
	return panelFoundHWND
}

// panelLaunchGuard keeps one panel launch in flight so repeated clicks while
// Edge is still creating its window cannot spawn duplicate windows.
type panelLaunchGuard struct {
	mu     sync.Mutex
	active bool
}

func (g *panelLaunchGuard) begin() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active {
		return false
	}
	g.active = true
	return true
}

func (g *panelLaunchGuard) end() {
	g.mu.Lock()
	g.active = false
	g.mu.Unlock()
}

var panelLauncher panelLaunchGuard

// panelLaunchSlot is a cross-process named semaphore. The slot is held from
// just before Edge starts until the panel window is visible, so rapid launches
// from separate orbit.exe processes (each CLI process reuses the running
// daemon) still produce only one panel window.
type panelLaunchSlot struct {
	handle uintptr
}

func openPanelSlot(name string) uintptr {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	h, _, _ := procCreateSemaphoreW.Call(0, 1, 1, uintptr(unsafe.Pointer(namePtr)))
	return h
}

func waitPanelSlot(h uintptr) *panelLaunchSlot {
	r, _, _ := procWaitForSingleObj.Call(h, 0)
	if r != panelWaitObject {
		procCloseHandlePanel.Call(h)
		return nil
	}
	return &panelLaunchSlot{handle: h}
}

func acquirePanelSlot(name string) (*panelLaunchSlot, bool) {
	h := openPanelSlot(name)
	if h == 0 {
		return nil, false
	}
	slot := waitPanelSlot(h)
	if slot == nil {
		return nil, false
	}
	return slot, true
}

func (s *panelLaunchSlot) release() {
	if s == nil || s.handle == 0 {
		return
	}
	procReleaseSemaphore.Call(s.handle, 1, 0)
	procCloseHandlePanel.Call(s.handle)
	s.handle = 0
}

// acquirePanelLaunch reserves the single launch slot for this process and
// every other orbit.exe in the same desktop session. A false result means a
// launch is already in flight and its window is on the way. If the OS refuses
// to create the named semaphore, the launch still proceeds under the
// in-process guard instead of leaving the panel unopenable.
func acquirePanelLaunch() (func(), bool) {
	if !panelLauncher.begin() {
		return nil, false
	}
	h := openPanelSlot(panelSlotName)
	if h == 0 {
		return func() { panelLauncher.end() }, true
	}
	slot := waitPanelSlot(h)
	if slot == nil {
		panelLauncher.end()
		return nil, false
	}
	return func() {
		slot.release()
		panelLauncher.end()
	}, true
}

func focusPanelWindow() bool {
	hwnd := findPanelWindow()
	if hwnd == 0 {
		return false
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	} else {
		procShowWindow.Call(hwnd, swShow)
	}
	if ok, _, _ := procSetForegroundWindow.Call(hwnd); ok == 0 {
		procBringWindowToTop.Call(hwnd)
	}
	return true
}

func findEdge() string {
	var candidates []string
	for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
		if base := os.Getenv(env); base != "" {
			candidates = append(candidates, filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"))
		}
	}
	if p, err := exec.LookPath("msedge.exe"); err == nil {
		candidates = append(candidates, p)
	}
	for _, c := range candidates {
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func edgeAppArgs(rawURL, profileDir string) []string {
	args := []string{
		"--app=" + rawURL,
		"--user-data-dir=" + profileDir,
		"--no-first-run",
		"--no-default-browser-check",
		"--window-size=" + panelWindowSize,
	}
	return append(args, panelEdgeFlags...)
}

// startPanel focuses the running panel window, or opens the panel in an Edge
// app window (no address bar or tabs) backed by a dedicated profile directory.
// It blocks until the window appears or the wait expires while holding the
// launch slot, so repeated clicks or rapid launches from several orbit.exe
// processes never open more than one window. Window-thread callers (HUD, tray)
// invoke openPanel in a goroutine.
func startPanel(rawURL string) error {
	if focusPanelWindow() {
		return nil
	}
	release, ok := acquirePanelLaunch()
	if !ok {
		return nil
	}
	defer release()
	if focusPanelWindow() {
		return nil
	}
	exe := findEdge()
	if exe == "" {
		return errors.New("未找到 Microsoft Edge")
	}
	profileDir := filepath.Join(config.DataDir(), "panel-edge")
	if err := os.MkdirAll(profileDir, 0o700); err != nil {
		return err
	}
	if err := startDetached(exec.Command(exe, edgeAppArgs(rawURL, profileDir)...)); err != nil {
		return err
	}
	deadline := time.Now().Add(panelLaunchT)
	for time.Now().Before(deadline) {
		time.Sleep(panelPoll)
		if findPanelWindow() != 0 {
			return nil
		}
	}
	return nil
}
