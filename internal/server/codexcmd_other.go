//go:build !windows

package server

import "os/exec"

// batchCommand is only reachable for Windows .cmd/.bat shims.
func batchCommand(path string, args []string) *exec.Cmd {
	return exec.Command(path, args...)
}
