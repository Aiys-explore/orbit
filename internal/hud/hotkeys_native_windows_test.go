//go:build windows && orbit_native

package hud

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Launch only through check_native.run_private. Fail closed before calling
// RegisterHotKey if this process did not inherit the private test desktop.
func TestNativeHotkeys(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	name := func(d uintptr) string {
		var buf [128]uint16
		var n uint32
		if ok, _, _ := user32DLL.NewProc("GetUserObjectInformationW").Call(d, 2, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&n))); ok == 0 {
			t.Fatal("cannot verify desktop")
		}
		return syscall.UTF16ToString(buf[:])
	}
	thread, _, _ := kernel32DLL.NewProc("GetCurrentThreadId").Call()
	desk, _, _ := user32DLL.NewProc("GetThreadDesktop").Call(thread)
	input, _, _ := user32DLL.NewProc("OpenInputDesktop").Call(0, 0, 1)
	if input == 0 {
		t.Fatal("cannot verify input desktop")
	}
	defer user32DLL.NewProc("CloseDesktop").Call(input)
	if s := name(desk); !strings.HasPrefix(s, "OrbitNative") || s != os.Getenv("ORBIT_TEST_DESKTOP") || strings.EqualFold(s, name(input)) {
		t.Fatal("refusing shortcut test outside non-input desktop")
	}
	EnableDPIAwareness()
	dir := t.TempDir()
	path := filepath.Join(dir, "hud.json")
	d := DefaultDock()
	d.Hidden, d.Through, d.HideFullscreen = true, true, false
	if err := SaveDock(path, d); err != nil {
		t.Fatal(err)
	}
	if err := writeHotkeys(filepath.Join(dir, "hotkeys.json"), hotkeyConfig{hotkeyLabel('H'), hotkeyLabel('W'), hotkeyLabel('Q')}); err != nil {
		t.Fatal(err)
	}
	cls, _ := syscall.UTF16PtrFromString("STATIC")
	probe, _, e := procCreateWindowExW.Call(wsExNoActivate, uintptr(unsafe.Pointer(cls)), 0, wsPopup, 0, 0, 10, 10, 0, 0, 0, 0)
	if probe == 0 {
		t.Fatal(e)
	}
	defer procDestroyWindow.Call(probe)
	api := winHotkeys{}
	// Inspect actual nested HMENUs. No popup or pointer input is used.
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		t.Fatal("cannot create test menu")
	}
	defer procDestroyMenu.Call(menu)
	testWindow := hudWindow{}
	testWindow.hotkeys.active = hotkeyConfig{Toggle: hotkeyLabel('H'), Quick: hotkeyLabel('9')}
	testWindow.desktopMenu(menu)
	getSub := user32DLL.NewProc("GetSubMenu")
	group, _, _ := getSub.Call(menu, 0)
	for i, selected := range []int{1, 0, 2} {
		list, _, _ := getSub.Call(group, uintptr(i))
		for j := 0; j < 3; j++ {
			id, _, _ := user32DLL.NewProc("GetMenuItemID").Call(list, uintptr(j))
			flags, _, _ := user32DLL.NewProc("GetMenuState").Call(list, id, 0)
			if id != uintptr(cmdHotkeys+3*i+j) || flags == 0xffffffff || (flags&mfChecked != 0) != (j == selected) {
				t.Fatalf("unexpected native menu item %d/%d", i, j)
			}
		}
	}
	t.Log("nine native menu choices and checked states verified")
	var opened atomic.Int32
	c := NewController()
	done := make(chan error, 1)
	go func() { done <- Run(Options{ConfigPath: path, Control: c, OpenPanel: func() { opened.Add(1) }}) }()
	defer Quit()
	if _, err := c.Update(context.Background(), Patch{}); err != nil {
		t.Fatal(err)
	}
	hwnd := atomic.LoadUintptr(&activeHWND)
	tid, _, _ := user32DLL.NewProc("GetWindowThreadProcessId").Call(hwnd, 0)
	owner, _, _ := user32DLL.NewProc("GetThreadDesktop").Call(tid)
	if name(owner) != name(desk) {
		t.Fatal("unexpected HUD desktop")
	}
	for i, k := range []byte("HWQ") {
		id := uintptr(100 + i)
		err := api.register(probe, id, hotkeyMods|modNoRepeat, uintptr(k))
		if err == nil {
			api.unregister(probe, id)
		}
		if err != syscall.Errno(1409) {
			t.Fatalf("expected duplicate registration error for %c, got %v", k, err)
		}
	}
	t.Log("non-input desktop: H/W/Q registered, second HWND rejected all three with ERROR_HOTKEY_ALREADY_REGISTERED")
	send := user32DLL.NewProc("SendMessageW")
	press := func(i uintptr, key byte) {
		send.Call(hwnd, wmHotkey, hotkeyBase+i, hotkeyMods|uintptr(key)<<16)
	}
	check := func(label string, wantVisible, wantThrough bool) {
		t.Helper()
		v, _, _ := isVisible.Call(hwnd)
		ex, _, _ := getStyle.Call(hwnd, ^uintptr(19))
		if (v != 0) != wantVisible || (ex&0x20 != 0) != wantThrough || ex&wsExLayered == 0 {
			t.Fatalf("%s visible=%v ex=%#x", label, v, ex)
		}
		t.Logf("%s visible=%t ex=%#x", label, v != 0, ex)
	}
	send.Call(hwnd, wmTimer, hudTimerID, 0)
	check("saved hidden", false, true)
	press(2, 'W')
	if opened.Load() != 1 {
		t.Fatal("workbench callback")
	}
	check("workbench only", false, true)
	press(4, 'Q')
	time.Sleep(450 * time.Millisecond)
	check("quick after hover timeout", true, false)
	press(4, 'Q')
	check("quick closed", false, true)
	press(4, 'Q')
	check("temporary quick", true, false)
	time.Sleep(5500 * time.Millisecond)
	check("quick automatically closed", false, true)
	if saved := LoadDock(path); !saved.Hidden || !saved.Through {
		t.Fatal("temporary change persisted")
	}
	press(0, 'H')
	check("restore", true, false)
	press(0, 'H')
	check("hide", false, false)
	press(0, 'H')
	check("restore again", true, false)
	if saved := LoadDock(path); saved.Hidden || saved.Through {
		t.Fatal("restore not persisted")
	}
	Quit()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("quit timeout")
	}
	for i, k := range []byte("HWQ") {
		id := uintptr(100 + i)
		if err := api.register(probe, id, hotkeyMods|modNoRepeat, uintptr(k)); err != nil {
			t.Fatal(err)
		}
		if !api.unregister(probe, id) {
			t.Fatal("probe release failed")
		}
	}
	t.Log("all three bindings reacquired and released by second HWND after HUD exit")
}
