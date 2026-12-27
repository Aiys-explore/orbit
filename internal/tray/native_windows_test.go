//go:build windows && orbit_native

package tray

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"orbit/internal/hud"
)

func TestNativeTray(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	tid, _, _ := kernel32.NewProc("GetCurrentThreadId").Call()
	desk, _, _ := user32.NewProc("GetThreadDesktop").Call(tid)
	var name [128]uint16
	var n uint32
	user32.NewProc("GetUserObjectInformationW").Call(desk, 2, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), uintptr(unsafe.Pointer(&n)))
	if s := syscall.UTF16ToString(name[:]); !strings.HasPrefix(s, "OrbitNative") || s != os.Getenv("ORBIT_TEST_DESKTOP") {
		t.Fatal("use scripts/check_native.py on a private desktop")
	}
	hud.EnableDPIAwareness()
	c := hud.NewController()
	path := filepath.Join(t.TempDir(), "hud.json")
	d := hud.DefaultDock()
	d.Hidden, d.Through, d.HideFullscreen = true, true, false
	if err := hud.SaveDock(path, d); err != nil {
		t.Fatal(err)
	}
	closed := make(chan error, 1)
	go func() { closed <- hud.Run(hud.Options{Control: c, ConfigPath: path}) }()
	if _, err := c.Update(context.Background(), hud.Patch{}); err != nil {
		t.Fatal(err)
	}
	defer func() {
		hud.Quit()
		select {
		case err := <-closed:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Error("HUD exit timeout")
		}
	}()
	cls, _ := syscall.UTF16PtrFromString("OrbitIslandWindow")
	island, _, _ := user32.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(cls)), 0)
	var pid uint32
	user32.NewProc("GetWindowThreadProcessId").Call(island, uintptr(unsafe.Pointer(&pid)))
	if island == 0 || int(pid) != os.Getpid() {
		t.Fatal("private HUD not found")
	}
	check := func(visible, through bool) {
		t.Helper()
		until := time.Now().Add(2 * time.Second)
		for {
			v, _, _ := user32.NewProc("IsWindowVisible").Call(island)
			ex, _, _ := user32.NewProc("GetWindowLongPtrW").Call(island, ^uintptr(19))
			if (v != 0) == visible && (ex&0x20 != 0) == through && ex&0x80000 != 0 {
				t.Logf("HUD visible=%t ex=%#x", v != 0, ex)
				return
			}
			if time.Now().After(until) {
				t.Fatalf("HUD visible=%t ex=%#x", v != 0, ex)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
	check(false, true)
	if taskbarCreated == 0 {
		t.Fatal("TaskbarCreated not registered")
	}
	// Replace only the callbacks that would contact Explorer or show a popup.
	prevNotify, prevChoose := notifyIcon, chooseMenuCommand
	defer func() { notifyIcon, chooseMenuCommand = prevNotify, prevChoose }()
	ops := make(chan uintptr, 32)
	attempts := 0
	notifyIcon = func(op uintptr, nid *notifyIconData) bool {
		if nid.hWnd == 0 || nid.hIcon == 0 || nid.uID != 1 || nid.uCallbackMessage != wmTrayCallback {
			t.Error("malformed tray registration")
		}
		if op == nimAdd {
			attempts++
		}
		ops <- op
		// Fail initial registration and the first post-restart attempt.
		return op == nimDelete || (op == nimAdd && (attempts == 2 || attempts == 4)) || (op == nimModify && attempts == 5)
	}
	chooseMenuCommand = func(hwnd, menu uintptr) uintptr {
		id, _, _ := user32.NewProc("GetMenuItemID").Call(menu, 1)
		if id != cmdRestore {
			t.Error("restore menu item missing")
			return 0
		}
		return id
	}
	expect := func(want uintptr) {
		t.Helper()
		select {
		case got := <-ops:
			if got != want {
				t.Fatalf("shell operation %d, want %d", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("timeout waiting for shell operation %d", want)
		}
	}
	restored := make(chan struct{}, 1)
	done := make(chan error, 1)
	go func() {
		done <- Run(Options{Tooltip: "Orbit", OnRestore: func() { c.Restore(); restored <- struct{}{} }})
	}()
	defer func() {
		Quit()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("tray exit timeout")
		}
		expect(nimDelete)
	}()
	expect(nimAdd)
	expect(nimModify)
	expect(nimAdd)
	t.Log("simulated initial shell failure recovered by real WM_TIMER")
	stateMu.Lock()
	hwnd := stateHWND
	stateMu.Unlock()
	if hwnd == 0 {
		t.Fatal("tray HWND missing")
	}
	send := user32.NewProc("SendMessageW")
	send.Call(hwnd, taskbarCreated, 0, 0)
	expect(nimAdd)
	expect(nimModify)
	expect(nimAdd)
	t.Log("simulated TaskbarCreated and shell outage recovered by real WM_TIMER")
	send.Call(hwnd, taskbarCreated, 0, 0)
	expect(nimAdd)
	expect(nimModify)
	send.Call(hwnd, wmTrayCallback, 1, wmRButtonUp)
	select {
	case <-restored:
	case <-time.After(3 * time.Second):
		t.Fatal("restore callback timeout")
	}
	check(true, false)
	if saved := hud.LoadDock(path); saved.Hidden || saved.Through || saved.HideFullscreen {
		t.Fatal("restore was not persisted")
	}
	select {
	case op := <-ops:
		t.Fatalf("retry continued after success: %d", op)
	case <-time.After(3300 * time.Millisecond):
	}
	t.Log("duplicate registration handled, real menu item with simulated selection restored HUD, retry stopped")
}
