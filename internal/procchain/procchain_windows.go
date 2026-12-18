//go:build windows

// Package procchain returns the ancestor process ids of the current process.
// It is used to match an MCP server process back to the client session whose
// hooks ran from the same application process tree.
package procchain

import (
	"syscall"
	"unsafe"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procCreateToolhelp32Snap = kernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW      = kernel32.NewProc("Process32FirstW")
	procProcess32NextW       = kernel32.NewProc("Process32NextW")
	procCloseHandle          = kernel32.NewProc("CloseHandle")
)

const (
	th32csSnapProcess    = 0x00000002
	invalidHandleValue   = ^uintptr(0)
	processEntry32WBytes = 568 // sizeof(PROCESSENTRY32W) on 64-bit Windows
	maxAncestorDepth     = 32
)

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

// Parents returns the ancestor process ids of pid, nearest parent first.
func Parents(pid int) []int {
	if pid <= 0 {
		return nil
	}
	snap, _, _ := procCreateToolhelp32Snap.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == invalidHandleValue {
		return nil
	}
	defer procCloseHandle.Call(snap)
	parentOf := make(map[uint32]uint32, 256)
	var entry processEntry32W
	entry.Size = uint32(unsafe.Sizeof(entry))
	ok, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	for ok != 0 {
		parentOf[entry.ProcessID] = entry.ParentProcessID
		ok, _, _ = procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	}
	out := make([]int, 0, 8)
	seen := make(map[uint32]bool, 8)
	cur := uint32(pid)
	for len(out) < maxAncestorDepth {
		parent := parentOf[cur]
		if parent == 0 || parent == cur || seen[parent] {
			break
		}
		seen[parent] = true
		out = append(out, int(parent))
		cur = parent
	}
	return out
}
