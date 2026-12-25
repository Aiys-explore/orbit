//go:build windows

package autostart

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"
)

const (
	hkeyCurrentUser = 0x80000001
	keyQueryValue   = 0x0001
	keySetValue     = 0x0002
	regSZ           = 1
	errFileNotFound = 2
	runKeyPath      = `Software\Microsoft\Windows\CurrentVersion\Run`
)

var (
	advapi32             = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW    = advapi32.NewProc("RegOpenKeyExW")
	procRegCreateKeyExW  = advapi32.NewProc("RegCreateKeyExW")
	procRegSetValueExW   = advapi32.NewProc("RegSetValueExW")
	procRegQueryValueExW = advapi32.NewProc("RegQueryValueExW")
	procRegDeleteValueW  = advapi32.NewProc("RegDeleteValueW")
	procRegCloseKey      = advapi32.NewProc("RegCloseKey")
)

func get() (Status, error) {
	st := Status{Supported: true}
	key, err := openRunKey(keyQueryValue)
	if err != nil {
		if err == syscall.Errno(errFileNotFound) {
			return st, nil
		}
		return st, err
	}
	defer closeKey(key)
	cmd, err := queryString(key, runValueName)
	if err != nil {
		if err == syscall.Errno(errFileNotFound) {
			return st, nil
		}
		return st, err
	}
	st.Enabled = strings.TrimSpace(cmd) != ""
	st.Command = cmd
	return st, nil
}

func enable(exe string) error {
	exe = strings.TrimSpace(exe)
	if exe == "" {
		return fmt.Errorf("可执行文件路径为空")
	}
	key, err := createRunKey()
	if err != nil {
		return err
	}
	defer closeKey(key)
	return setString(key, runValueName, quoteExe(exe))
}

func disable() error {
	key, err := openRunKey(keySetValue)
	if err != nil {
		if err == syscall.Errno(errFileNotFound) {
			return nil
		}
		return err
	}
	defer closeKey(key)
	name, err := syscall.UTF16PtrFromString(runValueName)
	if err != nil {
		return err
	}
	r, _, _ := procRegDeleteValueW.Call(uintptr(key), uintptr(unsafe.Pointer(name)))
	if r != 0 && r != errFileNotFound {
		return syscall.Errno(r)
	}
	return nil
}

func quoteExe(exe string) string {
	if strings.HasPrefix(exe, `"`) && strings.HasSuffix(exe, `"`) {
		return exe
	}
	return `"` + exe + `"`
}

func openRunKey(access uint32) (syscall.Handle, error) {
	path, err := syscall.UTF16PtrFromString(runKeyPath)
	if err != nil {
		return 0, err
	}
	var key syscall.Handle
	r, _, _ := procRegOpenKeyExW.Call(
		uintptr(hkeyCurrentUser),
		uintptr(unsafe.Pointer(path)),
		0,
		uintptr(access),
		uintptr(unsafe.Pointer(&key)),
	)
	if r != 0 {
		return 0, syscall.Errno(r)
	}
	return key, nil
}

func createRunKey() (syscall.Handle, error) {
	path, err := syscall.UTF16PtrFromString(runKeyPath)
	if err != nil {
		return 0, err
	}
	var key syscall.Handle
	r, _, _ := procRegCreateKeyExW.Call(
		uintptr(hkeyCurrentUser),
		uintptr(unsafe.Pointer(path)),
		0,
		0,
		0,
		uintptr(keyQueryValue|keySetValue),
		0,
		uintptr(unsafe.Pointer(&key)),
		0,
	)
	if r != 0 {
		return 0, syscall.Errno(r)
	}
	return key, nil
}

func queryString(key syscall.Handle, name string) (string, error) {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", err
	}
	var typ uint32
	var size uint32
	r, _, _ := procRegQueryValueExW.Call(
		uintptr(key),
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		0,
		uintptr(unsafe.Pointer(&size)),
	)
	if r != 0 {
		return "", syscall.Errno(r)
	}
	if size == 0 {
		return "", nil
	}
	buf := make([]uint16, size/2+1)
	r, _, _ = procRegQueryValueExW.Call(
		uintptr(key),
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r != 0 {
		return "", syscall.Errno(r)
	}
	return syscall.UTF16ToString(buf), nil
}

func setString(key syscall.Handle, name, value string) error {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return err
	}
	data, err := syscall.UTF16FromString(value)
	if err != nil {
		return err
	}
	r, _, _ := procRegSetValueExW.Call(
		uintptr(key),
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(regSZ),
		uintptr(unsafe.Pointer(&data[0])),
		uintptr(len(data)*2),
	)
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func closeKey(key syscall.Handle) {
	_, _, _ = procRegCloseKey.Call(uintptr(key))
}
