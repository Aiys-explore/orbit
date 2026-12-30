//go:build !windows

package acp

import "os/exec"

func hideConsoleWindow(*exec.Cmd) {}

func buildCmdExec(path string, args []string, dir string) *exec.Cmd {
	cmd := exec.Command(path, args...)
	cmd.Dir = dir
	return cmd
}
