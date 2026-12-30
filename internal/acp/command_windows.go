//go:build windows

package acp

import (
	"os/exec"
	"strings"
	"syscall"
)

const createNoWindow = 0x08000000

// hideConsoleWindow runs console children (cmd.exe, node, npx shims) without a
// console window. The Orbit daemon has no console of its own, so a console
// child would otherwise open a fresh "命令提示符" window for every ACP session
// or judge review. Existing CmdLine and flags are preserved.
func hideConsoleWindow(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= createNoWindow
}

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
	hideConsoleWindow(cmd)
	cmd.Dir = dir
	return cmd
}
