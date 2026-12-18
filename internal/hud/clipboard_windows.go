//go:build windows

package hud

import (
	"errors"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32Clip   = syscall.NewLazyDLL("user32.dll")
	kernel32Clip = syscall.NewLazyDLL("kernel32.dll")

	procOpenClipboard    = user32Clip.NewProc("OpenClipboard")
	procCloseClipboard   = user32Clip.NewProc("CloseClipboard")
	procEmptyClipboard   = user32Clip.NewProc("EmptyClipboard")
	procSetClipboardData = user32Clip.NewProc("SetClipboardData")
	procGlobalAlloc      = kernel32Clip.NewProc("GlobalAlloc")
	procGlobalFree       = kernel32Clip.NewProc("GlobalFree")
	procGlobalLock       = kernel32Clip.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32Clip.NewProc("GlobalUnlock")
	procRtlMoveMemory    = kernel32Clip.NewProc("RtlMoveMemory")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 0x0002
)

// copyTextToClipboard places text on the Windows clipboard as CF_UNICODETEXT.
func copyTextToClipboard(text string) error {
	if text == "" {
		return errors.New("空文本")
	}
	u := syscall.StringToUTF16(text)
	var opened uintptr
	for i := 0; i < 5; i++ {
		opened, _, _ = procOpenClipboard.Call(0)
		if opened != 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if opened == 0 {
		return errors.New("剪贴板被占用")
	}
	defer procCloseClipboard.Call()
	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		return errors.New("无法写入剪贴板")
	}
	size := uintptr(len(u) * 2)
	h, _, _ := procGlobalAlloc.Call(gmemMoveable, size)
	if h == 0 {
		return errors.New("内存不足")
	}
	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		procGlobalFree.Call(h)
		return errors.New("无法锁定剪贴板内存")
	}
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)*2))
	procGlobalUnlock.Call(h)
	if r, _, _ := procSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		procGlobalFree.Call(h)
		return errors.New("无法写入剪贴板")
	}
	return nil
}
