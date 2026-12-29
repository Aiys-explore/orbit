package server

import (
	"errors"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

var deskPicker sync.Mutex

// Run the shell dialog on its own STA, without blocking project operations.
// BIF_RETURNONLYFSDIRS | BIF_EDITBOX | BIF_NEWDIALOGSTYLE | BIF_NONEWFOLDERBUTTON.
func deskPickFolder() (string, error) {
	if !deskPicker.TryLock() {
		return "", errors.New("已有目录选择窗口，请先完成选择")
	}
	defer deskPicker.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ole := syscall.NewLazyDLL("ole32.dll")
	shell := syscall.NewLazyDLL("shell32.dll")
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2)
	if int32(hr) < 0 {
		return "", errors.New("无法打开目录选择窗口，请粘贴完整路径")
	}
	defer ole.NewProc("CoUninitialize").Call()
	title, _ := syscall.UTF16PtrFromString("选择本机项目文件夹")
	var display, path [260]uint16
	info := struct {
		owner, root     uintptr
		display, title  *uint16
		flags           uint32
		callback, param uintptr
		image           int32
	}{display: &display[0], title: title, flags: 0x251}
	pidl, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&info)))
	runtime.KeepAlive(info)
	if pidl == 0 {
		return "", nil
	}
	defer ole.NewProc("CoTaskMemFree").Call(pidl)
	ok, _, _ := shell.NewProc("SHGetPathFromIDListW").Call(pidl, uintptr(unsafe.Pointer(&path[0])))
	if ok == 0 {
		return "", errors.New("请选择本机文件夹，长路径可直接粘贴")
	}
	return deskFolder(syscall.UTF16ToString(path[:]))
}
