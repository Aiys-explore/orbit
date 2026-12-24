//go:build windows

package main

import (
	"syscall"
	"unsafe"
)

var (
	user32          = syscall.NewLazyDLL("user32.dll")
	procMessageBoxW = user32.NewProc("MessageBoxW")
)

// messageBox shows a native modal message box and returns the clicked button
// id (idYes / idNo / idCancel).
func messageBox(title, text string, flags uintptr) int {
	t, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return idCancel
	}
	c, err := syscall.UTF16PtrFromString(title)
	if err != nil {
		return idCancel
	}
	r, _, _ := procMessageBoxW.Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), flags)
	return int(r)
}
