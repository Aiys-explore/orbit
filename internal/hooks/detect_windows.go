package hooks

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var getDriveType = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDriveTypeW")

func localVolume(volume string) bool {
	root, err := syscall.UTF16PtrFromString(volume + "\\")
	if err != nil {
		return false
	}
	kind, _, _ := getDriveType.Call(uintptr(unsafe.Pointer(root)))
	return kind == 2 || kind == 3 || kind == 6 // removable, fixed, RAM disk
}

// Query only the matching basename. One failed lookup covers all Windows
// command extensions without enumerating unrelated directory entries.
func commandIn(dir, name string) bool {
	pattern, err := syscall.UTF16PtrFromString(filepath.Join(dir, name+".*"))
	if err != nil {
		return false
	}
	var f syscall.Win32finddata
	h, err := syscall.FindFirstFile(pattern, &f)
	if err != nil {
		return false
	}
	defer syscall.FindClose(h)
	for {
		file := strings.ToLower(syscall.UTF16ToString(f.FileName[:]))
		if f.FileAttributes&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 && strings.TrimSuffix(file, filepath.Ext(file)) == name {
			switch filepath.Ext(file) {
			case ".exe", ".cmd", ".bat", ".ps1", ".com":
				return true
			}
		}
		if syscall.FindNextFile(h, &f) != nil {
			return false
		}
	}
}
