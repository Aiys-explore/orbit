//go:build windows

// Package webview2 hosts a local web page in a native Win32 window using
// Microsoft's WebView2 runtime. It is a minimal pure-Go COM binding with the
// x64 loader embedded; unsupported platforms or a missing runtime return an
// error so the caller can fall back to the Edge app window.
package webview2

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"orbit/internal/brand"
)

const (
	panelWindowClass = "OrbitPanelWindow"
	panelWindowTitle = "Orbit"
	panelWindowW     = 1200
	panelWindowH     = 820
	panelReadyWait   = 12 * time.Second
)

// Host owns at most one native WebView2 panel window.
type Host struct {
	dataDir     string
	browserArgs []string
	mu          sync.Mutex
	cur         *session
}

// New creates a host rooted at dataDir. browserArgs are passed to the
// WebView2 browser process (the same lean flags used by the Edge fallback).
func New(dataDir string, browserArgs []string) *Host {
	return &Host{dataDir: dataDir, browserArgs: append([]string(nil), browserArgs...)}
}

// Open shows the panel window, creating it if needed, or focuses the existing
// window. It waits until the WebView2 controller has been created or fails.
func (h *Host) Open(rawURL string) error {
	h.mu.Lock()
	s := h.cur
	if s != nil {
		select {
		case <-s.done:
			s = nil
			h.cur = nil
		default:
		}
	}
	if s != nil && s.isClosed() {
		h.mu.Unlock()
		<-s.done
		h.mu.Lock()
		if h.cur == s {
			h.cur = nil
		}
		s = nil
	}
	if s != nil {
		h.mu.Unlock()
		if err := s.waitReady(); err != nil {
			return err
		}
		if s.postFocus() {
			return nil
		}
		return h.Open(rawURL)
	}
	s = newSession(rawURL, h.dataDir, h.browserArgs)
	h.cur = s
	h.mu.Unlock()
	go s.run()
	go func() {
		<-s.done
		h.mu.Lock()
		if h.cur == s {
			h.cur = nil
		}
		h.mu.Unlock()
	}()
	if err := s.waitReady(); err != nil {
		s.postClose()
		h.mu.Lock()
		if h.cur == s {
			h.cur = nil
		}
		h.mu.Unlock()
		return err
	}
	return nil
}

// Close closes the panel window if it is open.
func (h *Host) Close() {
	h.mu.Lock()
	s := h.cur
	h.cur = nil
	h.mu.Unlock()
	if s == nil {
		return
	}
	s.postClose()
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
	}
}

var (
	panelClassOnce sync.Once
	panelClassErr  error
	panelWndProcCB = syscall.NewCallback(wndProc)
)

func registerPanelClass() error {
	panelClassOnce.Do(func() {
		iconBig, iconSmall := loadPanelIcons()
		cursor, _, _ := procLoadCursor.Call(0, idcArrow)
		className, err := syscall.UTF16PtrFromString(panelWindowClass)
		if err != nil {
			panelClassErr = err
			return
		}
		hInstance, _, _ := procGetModuleHandle.Call(0)
		wc := wndClassEx{
			cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
			style:         csHRedraw | csVRedraw,
			lpfnWndProc:   panelWndProcCB,
			hInstance:     hInstance,
			hIcon:         iconBig,
			hCursor:       cursor,
			hbrBackground: 6, // COLOR_WINDOW + 1
			lpszClassName: className,
			hIconSm:       iconSmall,
		}
		atom, _, callErr := procRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc)))
		runtime.KeepAlive(className)
		if atom == 0 {
			panelClassErr = fmt.Errorf("RegisterClassExW 失败: %v", callErr)
		}
	})
	return panelClassErr
}

func loadPanelIcons() (uintptr, uintptr) {
	data := brand.ICO()
	if len(data) == 0 {
		return 0, 0
	}
	path := filepath.Join(os.TempDir(), fmt.Sprintf("orbit-panel-%d.ico", os.Getpid()))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return 0, 0
	}
	defer os.Remove(path)
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0
	}
	load := func(metric uintptr) uintptr {
		cx, _, _ := procGetSystemMetrics.Call(metric)
		cy, _, _ := procGetSystemMetrics.Call(metric + 1)
		if cx == 0 || cy == 0 {
			cx, cy = 32, 32
		}
		h, _, _ := procLoadImage.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, cx, cy, lrLoadFromFile)
		runtime.KeepAlive(p)
		return h
	}
	return load(smCxIcon), load(smCxSmIcon)
}

func createPanelWindow(s *session) (uintptr, error) {
	var wa rect
	procSystemParameters.Call(spiGetWorkArea, 0, uintptr(unsafe.Pointer(&wa)), 0)
	ww, wh := panelWindowW, panelWindowH
	x, y := 0, 0
	if wa.Right > wa.Left && wa.Bottom > wa.Top {
		x = int(wa.Left) + (int(wa.Right-wa.Left)-ww)/2
		y = int(wa.Top) + (int(wa.Bottom-wa.Top)-wh)/2
		if x < int(wa.Left) {
			x = int(wa.Left)
		}
		if y < int(wa.Top) {
			y = int(wa.Top)
		}
	}
	cls, err := syscall.UTF16PtrFromString(panelWindowClass)
	if err != nil {
		return 0, err
	}
	title, err := syscall.UTF16PtrFromString(panelWindowTitle)
	if err != nil {
		return 0, err
	}
	hInstance, _, _ := procGetModuleHandle.Call(0)
	hwnd, _, callErr := procCreateWindowEx.Call(
		0,
		uintptr(unsafe.Pointer(cls)),
		uintptr(unsafe.Pointer(title)),
		wsOverlappedWindow,
		uintptr(int64(x)),
		uintptr(int64(y)),
		uintptr(ww),
		uintptr(wh),
		0, 0,
		hInstance,
		uintptr(unsafe.Pointer(s)),
	)
	if hwnd == 0 {
		runtime.KeepAlive(cls)
		runtime.KeepAlive(title)
		return 0, fmt.Errorf("CreateWindowExW 失败: %v", callErr)
	}
	// Set the caption explicitly as well; some Windows shield/DPI wrappers
	// drop lpWindowName during creation.
	procSetWindowText.Call(hwnd, uintptr(unsafe.Pointer(title)))
	runtime.KeepAlive(cls)
	runtime.KeepAlive(title)
	return hwnd, nil
}

func focusPanelHwnd(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, swRestore)
	} else {
		procShowWindow.Call(hwnd, swShow)
	}
	procSetForeground.Call(hwnd)
	procBringWindowToTop.Call(hwnd)
}

func wndProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	if message == wmNCCreate {
		// CREATESTRUCT.lpCreateParams is the first pointer-sized field.
		lpCreateParams := *(*uintptr)(ptrAt(lParam))
		procSetWindowLongPtr.Call(hwnd, gwlUserData, lpCreateParams)
		r, _, _ := procDefWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
		return r
	}
	raw, _, _ := procGetWindowLongPtr.Call(hwnd, gwlUserData)
	s := (*session)(ptrAt(raw))
	if s != nil {
		switch message {
		case wmSize:
			if wParam != sizeMinimized {
				s.applyBounds()
			}
			return 0
		case wmClose:
			procDestroyWindow.Call(hwnd)
			return 0
		case wmDestroy:
			s.cleanup()
			procPostQuitMessage.Call(0)
			return 0
		case wmDpiChanged:
			if lParam != 0 {
				r := (*rect)(ptrAt(lParam))
				procSetWindowPos.Call(hwnd, 0,
					uintptr(int64(r.Left)), uintptr(int64(r.Top)),
					uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top),
					swpNoZOrder|swpNoActivate)
			}
			return 0
		case wmAppFocus:
			s.applyBounds()
			focusPanelHwnd(hwnd)
			s.moveFocus()
			return 0
		}
	}
	r, _, _ := procDefWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
	return r
}
