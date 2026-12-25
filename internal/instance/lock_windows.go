//go:build windows

package instance

import (
	"fmt"
	"syscall"
	"unsafe"
)

const (
	waitObject0   = 0x00000000
	waitAbandoned = 0x00000080
	waitTimeout   = 0x00000102
)

var (
	kernel32                = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW        = kernel32.NewProc("CreateMutexW")
	procWaitForSingleObject = kernel32.NewProc("WaitForSingleObject")
	procReleaseMutex        = kernel32.NewProc("ReleaseMutex")
	procCloseHandle         = kernel32.NewProc("CloseHandle")
)

func acquire(name, _ string) (*Lock, error) {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	handle, _, callErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if handle == 0 {
		if callErr != syscall.Errno(0) {
			return nil, callErr
		}
		return nil, fmt.Errorf("CreateMutexW failed")
	}
	event, _, waitErr := procWaitForSingleObject.Call(handle, 0)
	switch event {
	case waitObject0, waitAbandoned:
		return &Lock{release: func() {
			_, _, _ = procReleaseMutex.Call(handle)
			_, _, _ = procCloseHandle.Call(handle)
		}}, nil
	case waitTimeout:
		_, _, _ = procCloseHandle.Call(handle)
		return nil, ErrAlreadyRunning
	default:
		_, _, _ = procCloseHandle.Call(handle)
		if waitErr != syscall.Errno(0) {
			return nil, waitErr
		}
		return nil, fmt.Errorf("WaitForSingleObject failed: %d", event)
	}
}
