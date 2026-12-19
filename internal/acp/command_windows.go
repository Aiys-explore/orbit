//go:build windows

package acp

import (
	"os/exec"
	"strings"
	"syscall"
)

// buildCmdExec invokes a .cmd/.bat shim through cmd.exe /d /s /c. Go's normal
// argument escaping turns embedded quotes into \" which cmd.exe does not
// unescape (for example npx.cmd under "C:\Program Files\nodejs"), so the raw
// command line is passed through SysProcAttr.CmdLine with the complete command
// wrapped in an outer quote pair for cmd /s /c.
func buildCmdExec(path string, args []string, dir string) *exec.Cmd {
	parts := []string{quoteCmdArg(path)}
	for _, a := range args {
		parts = append(parts, quoteCmdArg(a))
	}
	raw := `cmd.exe /d /s /c "` + strings.Join(parts, " ") + `"`
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: raw}
	cmd.Dir = dir
	return cmd
}
