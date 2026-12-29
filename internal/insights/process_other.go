//go:build !windows

package insights

import "os/exec"

func hideWindow(*exec.Cmd) {}
