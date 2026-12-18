//go:build !windows

package openapp

import (
	"os/exec"
	"runtime"
)

func openURL(rawURL string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "darwin" {
		cmd = exec.Command("open", rawURL)
	} else {
		cmd = exec.Command("xdg-open", rawURL)
	}
	return cmd.Start()
}

func focusAgent(agent string) FocusResult {
	return FocusResult{Reason: "仅 Windows 支持窗口前置"}
}
