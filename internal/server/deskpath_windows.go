package server

import (
	"strings"
	"syscall"
)

// Expand 8.3 aliases without resolving junctions. Both the original
// directory tree and the resolved target must stay within the workspace.
func deskLongPath(path string) string {
	if !strings.Contains(path, "~") || !localDeskPath(path) {
		return path
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return path
	}
	buf := make([]uint16, 260)
	for {
		n, err := syscall.GetLongPathName(p, &buf[0], uint32(len(buf)))
		if err != nil || n == 0 || n > 32768 {
			return path
		}
		if n < uint32(len(buf)) {
			return syscall.UTF16ToString(buf[:n])
		}
		buf = make([]uint16, n+1)
	}
}
