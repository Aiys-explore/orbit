//go:build windows

package webview2

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"
)

type session struct {
	url         string
	dataDir     string
	browserArgs []string

	mu       sync.Mutex
	hwnd     uintptr
	closed   bool
	ready    chan struct{}
	readyErr error
	done     chan struct{}

	readyOnce   sync.Once
	cleanupOnce sync.Once

	env      unsafe.Pointer
	ctl      unsafe.Pointer
	core     unsafe.Pointer
	envH     *comHandler
	ctlH     *comHandler
	envSaved bool
	envOld   string
	envHad   bool
}

func newSession(rawURL, dataDir string, browserArgs []string) *session {
	return &session{
		url:         rawURL,
		dataDir:     dataDir,
		browserArgs: append([]string(nil), browserArgs...),
		ready:       make(chan struct{}),
		done:        make(chan struct{}),
	}
}

func (s *session) markReady(err error) {
	s.readyOnce.Do(func() {
		s.mu.Lock()
		s.readyErr = err
		s.mu.Unlock()
		close(s.ready)
	})
}

func (s *session) waitReady() error {
	select {
	case <-s.ready:
		s.mu.Lock()
		err := s.readyErr
		s.mu.Unlock()
		return err
	case <-time.After(panelReadyWait):
		return errors.New("等待 WebView2 面板窗口超时")
	}
}

func (s *session) setHWND(h uintptr) {
	s.mu.Lock()
	s.hwnd = h
	s.mu.Unlock()
}

func (s *session) getHWND() uintptr {
	s.mu.Lock()
	h := s.hwnd
	s.mu.Unlock()
	return h
}

func (s *session) isClosed() bool {
	s.mu.Lock()
	c := s.closed
	s.mu.Unlock()
	return c
}

func (s *session) postFocus() bool {
	if h := s.getHWND(); h != 0 && !s.isClosed() {
		procPostMessage.Call(h, wmAppFocus, 0, 0)
		return true
	}
	return false
}

func (s *session) postClose() {
	if h := s.getHWND(); h != 0 {
		procPostMessage.Call(h, wmClose, 0, 0)
	}
}

func (s *session) fail(err error) {
	s.markReady(err)
	s.postClose()
}

func (s *session) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(s.done)
	defer s.markReady(errors.New("面板窗口已关闭"))

	hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded)
	if hresultFailed(hr) {
		s.fail(fmt.Errorf("COM 初始化失败（HRESULT 0x%08X）", uint32(hr)))
		return
	}
	defer procCoUninitialize.Call()

	if err := registerPanelClass(); err != nil {
		s.fail(err)
		return
	}
	hwnd, err := createPanelWindow(s)
	if err != nil {
		s.fail(err)
		return
	}
	s.setHWND(hwnd)
	if err := s.startWebView(); err != nil {
		s.fail(err)
		procDestroyWindow.Call(hwnd)
		s.cleanup()
		return
	}
	var m msg
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
	s.cleanup()
}

func (s *session) startWebView() error {
	proc, err := createEnvironmentProc(s.dataDir)
	if err != nil {
		return err
	}
	udf := filepath.Join(s.dataDir, "panel-webview2")
	if err := os.MkdirAll(udf, 0o700); err != nil {
		return err
	}
	if len(s.browserArgs) > 0 {
		old, had := os.LookupEnv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS")
		s.envOld, s.envHad, s.envSaved = old, had, true
		if err := os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", strings.Join(s.browserArgs, " ")); err != nil {
			s.restoreEnv()
			return err
		}
	}
	s.envH = newHandler(handlerEnv, s)
	udfPtr, keep, err := strArg(udf)
	if err != nil {
		s.restoreEnv()
		return err
	}
	hr, _, _ := proc.Call(0, udfPtr, 0, uintptr(unsafe.Pointer(s.envH)))
	runtime.KeepAlive(keep)
	runtime.KeepAlive(s.envH)
	if hresultFailed(hr) {
		s.restoreEnv()
		return fmt.Errorf("WebView2 环境创建失败（HRESULT 0x%08X），请确认已安装 WebView2 Runtime", uint32(hr))
	}
	return nil
}

func (s *session) handleEnvironment(hr int32, env unsafe.Pointer) {
	if s.isClosed() {
		return
	}
	s.restoreEnv()
	if hr < 0 || env == nil {
		s.fail(fmt.Errorf("WebView2 环境创建失败（HRESULT 0x%08X）", uint32(hr)))
		return
	}
	comAddRef(env)
	s.env = env
	s.ctlH = newHandler(handlerCtl, s)
	hwnd := s.getHWND()
	res := comCall(env, 3, hwnd, uintptr(unsafe.Pointer(s.ctlH)))
	runtime.KeepAlive(s.ctlH)
	if hresultFailed(res) {
		s.fail(fmt.Errorf("WebView2 控制器请求失败（HRESULT 0x%08X）", uint32(res)))
	}
}

func (s *session) handleController(hr int32, ctl unsafe.Pointer) {
	if s.isClosed() {
		return
	}
	if hr < 0 || ctl == nil {
		s.fail(fmt.Errorf("WebView2 控制器创建失败（HRESULT 0x%08X）", uint32(hr)))
		return
	}
	comAddRef(ctl)
	s.ctl = ctl
	var coreRaw uintptr
	res := comCall(ctl, 25, uintptr(unsafe.Pointer(&coreRaw)))
	if hresultFailed(res) || coreRaw == 0 {
		s.fail(fmt.Errorf("获取 WebView2 核心对象失败（HRESULT 0x%08X）", uint32(res)))
		return
	}
	s.core = ptrAt(coreRaw)
	s.applyBounds()
	comCall(s.ctl, 4, 1) // put_IsVisible(TRUE)
	urlPtr, keep, err := strArg(s.url)
	if err != nil {
		s.fail(err)
		return
	}
	res = comCall(s.core, 5, urlPtr) // Navigate
	runtime.KeepAlive(keep)
	if hresultFailed(res) {
		s.fail(fmt.Errorf("WebView2 导航失败（HRESULT 0x%08X）", uint32(res)))
		return
	}
	if hwnd := s.getHWND(); hwnd != 0 {
		procShowWindow.Call(hwnd, swShow)
		procUpdateWindow.Call(hwnd)
		focusPanelHwnd(hwnd)
		s.moveFocus()
	}
	s.markReady(nil)
}

func (s *session) applyBounds() {
	ctl := s.ctl
	hwnd := s.getHWND()
	if ctl == nil || hwnd == 0 {
		return
	}
	var r rect
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if r.Right-r.Left <= 0 || r.Bottom-r.Top <= 0 {
		return
	}
	// ICoreWebView2Controller::put_Bounds(RECT) takes the 16-byte RECT by
	// pointer under the Windows x64 ABI.
	comCall(ctl, 6, uintptr(unsafe.Pointer(&r)))
	runtime.KeepAlive(&r)
}

func (s *session) moveFocus() {
	if s.ctl != nil {
		comCall(s.ctl, 12, 0) // COREWEBVIEW2_MOVE_FOCUS_REASON_PROGRAMMATIC
	}
}

func (s *session) restoreEnv() {
	if !s.envSaved {
		return
	}
	s.envSaved = false
	if s.envHad {
		_ = os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", s.envOld)
	} else {
		_ = os.Unsetenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS")
	}
}

func (s *session) cleanup() {
	s.cleanupOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		s.hwnd = 0
		s.mu.Unlock()
		s.restoreEnv()
		if s.ctl != nil {
			comCall(s.ctl, 24) // Close
			comRelease(s.core)
			comRelease(s.ctl)
			s.core, s.ctl = nil, nil
		}
		if s.env != nil {
			comRelease(s.env)
			s.env = nil
		}
	})
}
