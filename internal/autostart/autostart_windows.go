//go:build windows

package autostart

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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

// A non-default data directory (including standalone uninstall rehearsals)
// does not own the user's login settings. Never open HKCU or Startup here.
func isolated() bool { return os.Getenv("ORBIT_DATA_DIR") != "" }

var loginMu sync.Mutex

type loginStore struct {
	read     func() (string, error)
	replace  func(before, after string) error
	shortcut func() (bool, error)
}

var windowsLogin = loginStore{readRun, replaceRun, startupShortcut}

func get(exe string) (Status, error) {
	if isolated() {
		return Status{Isolated: true}, nil
	}
	loginMu.Lock()
	defer loginMu.Unlock()
	return windowsLogin.status(exe)
}

func enable(exe string) error {
	if isolated() {
		return ErrUnsupported
	}
	loginMu.Lock()
	defer loginMu.Unlock()
	return windowsLogin.enable(exe)
}

func remove(exe string) (Status, error) {
	if isolated() {
		return Status{Isolated: true}, nil
	}
	loginMu.Lock()
	defer loginMu.Unlock()
	return windowsLogin.remove(exe)
}

func commandFor(exe string) (string, error) {
	if !filepath.IsAbs(exe) || strings.ContainsAny(exe, "\"\x00\r\n") || !strings.EqualFold(filepath.Ext(exe), ".exe") {
		return "", fmt.Errorf("需要可执行文件的绝对路径")
	}
	return `"` + filepath.Clean(exe) + `" serve --no-browser`, nil
}

// Accept only the exact current command or the previous bare executable.
// Never infer ownership from the value name or the executable basename.
func owns(command, exe string) bool {
	want, err := commandFor(exe)
	if err != nil {
		return false
	}
	old := strings.TrimSuffix(want, " serve --no-browser")
	command = strings.TrimSpace(command)
	return strings.EqualFold(command, want) || strings.EqualFold(command, old) ||
		(!strings.ContainsAny(exe, " \t") && strings.EqualFold(command, filepath.Clean(exe)))
}

func (s loginStore) status(exe string) (Status, error) {
	cmd, err := s.read()
	if err != nil {
		return Status{}, err
	}
	link, err := s.shortcut()
	if err != nil {
		return Status{}, err
	}
	return Status{Supported: true, Enabled: cmd != "" || link, Command: cmd, Owned: owns(cmd, exe), Shortcut: link, Conflict: cmd != "" && link}, nil
}

func (s loginStore) enable(exe string) error {
	want, err := commandFor(exe)
	if err != nil {
		return err
	}
	st, err := s.status(exe)
	if err != nil {
		return err
	}
	if st.Command != "" && !st.Owned {
		return ErrOtherRegistration
	}
	if st.Shortcut {
		if st.Owned {
			if err := s.replace(st.Command, ""); err != nil {
				return err
			}
		}
		return ErrShortcut
	}
	if st.Command == want {
		return nil
	}
	return s.replace(st.Command, want)
}

func (s loginStore) remove(exe string) (Status, error) {
	st, err := s.status(exe)
	if err != nil || !st.Owned {
		return st, err
	}
	return st, s.replace(st.Command, "")
}

// Ask the shell for both Startup folders so a redirected folder is respected.
// CSIDL_FLAG_DONT_VERIFY avoids creating or repairing any folder.
func startupShortcut() (bool, error) {
	folderPath := syscall.NewLazyDLL("shell32.dll").NewProc("SHGetFolderPathW")
	for _, id := range []uintptr{0x07, 0x18} { // CSIDL_STARTUP, CSIDL_COMMON_STARTUP
		var path [syscall.MAX_PATH]uint16
		hr, _, _ := folderPath.Call(0, id|0x4000, 0, 0, uintptr(unsafe.Pointer(&path[0])))
		dir := syscall.UTF16ToString(path[:])
		if hr != 0 || !filepath.IsAbs(dir) {
			return false, fmt.Errorf("无法定位启动目录 (HRESULT %#x)", hr)
		}
		found, err := shortcutIn(dir)
		if err != nil || found {
			return found, err
		}
	}
	return false, nil
}

func shortcutIn(dir string) (bool, error) {
	info, err := os.Lstat(filepath.Join(dir, "Orbit.lnk"))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !info.IsDir(), nil
}

func readRun() (string, error) {
	key, err := openRunKey(keyQueryValue)
	if err == syscall.Errno(errFileNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer closeKey(key)
	return readCommand(key)
}

func readCommand(key syscall.Handle) (string, error) {
	cmd, err := queryString(key, runValueName)
	if err == syscall.Errno(errFileNotFound) {
		return "", nil
	}
	return cmd, err
}

// Recheck the exact value on the writable handle: a newer registration
// must not be clobbered based on an earlier status read.
func replaceRun(before, after string) error {
	var key syscall.Handle
	var err error
	if before == "" {
		key, err = createRunKey()
	} else {
		key, err = openRunKey(keyQueryValue | keySetValue)
	}
	if err != nil {
		return err
	}
	defer closeKey(key)
	current, err := readCommand(key)
	if err != nil {
		return err
	}
	if current != before {
		return ErrOtherRegistration
	}
	if after != "" {
		return setString(key, runValueName, after)
	}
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
	if typ != regSZ || size < 2 || size%2 != 0 || size > 65536 {
		return "", ErrOtherRegistration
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
	if typ != regSZ || size < 2 || size%2 != 0 || buf[size/2-1] != 0 {
		return "", ErrOtherRegistration
	}
	for _, v := range buf[:size/2-1] {
		if v == 0 {
			return "", ErrOtherRegistration
		}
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
