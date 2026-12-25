//go:build windows

package server

import (
	"syscall"
	"unsafe"
)

const (
	pidAliveQueryLimitedInformation = 0x1000
	pidAliveStillActive             = 259
)

var (
	procAliveKernel32           = syscall.NewLazyDLL("kernel32.dll")
	procAliveOpenProcess        = procAliveKernel32.NewProc("OpenProcess")
	procAliveGetExitCodeProcess = procAliveKernel32.NewProc("GetExitCodeProcess")
	procAliveCloseHandle        = procAliveKernel32.NewProc("CloseHandle")
)

func defaultPIDAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	handle, _, _ := procAliveOpenProcess.Call(pidAliveQueryLimitedInformation, 0, uintptr(uint32(pid)))
	if handle == 0 {
		return false
	}
	defer procAliveCloseHandle.Call(handle)
	var code uint32
	r, _, _ := procAliveGetExitCodeProcess.Call(handle, uintptr(unsafe.Pointer(&code)))
	return r != 0 && code == pidAliveStillActive
}
