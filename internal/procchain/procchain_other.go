//go:build !windows

package procchain

import "os"

// Parents returns the immediate parent process id on platforms without a
// process snapshot implementation.
func Parents(pid int) []int {
	if pid <= 0 {
		return nil
	}
	if ppid := os.Getppid(); ppid > 0 && ppid != pid {
		return []int{ppid}
	}
	return nil
}
