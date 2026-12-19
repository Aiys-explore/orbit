//go:build windows

package server

import (
	"context"
	"os/exec"
	"strings"
	"syscall"
)

// cmdQuote quotes one argument for a cmd.exe command line. Batch files receive
// the raw command line rather than a parsed argv, so arguments with spaces or
// shell metacharacters are wrapped in double quotes and embedded quotes doubled.
func cmdQuote(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t&|<>^()%!,;=\"") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// batchCommand runs a .cmd/.bat script through cmd.exe. exec.Command's default
// Windows escaping targets CommandLineToArgvW programs and produces literal
// \" sequences that cmd.exe rejects ("is not recognized"), so build the
// canonical `cmd.exe /d /s /c ""script" args"` command line explicitly.
func batchCommand(ctx context.Context, path string, args []string) *exec.Cmd {
	var b strings.Builder
	b.WriteString(`cmd.exe /d /s /c ""`)
	b.WriteString(strings.ReplaceAll(path, `"`, `""`))
	b.WriteString(`"`)
	for _, a := range args {
		b.WriteByte(' ')
		b.WriteString(cmdQuote(a))
	}
	b.WriteString(`"`)
	cmd := exec.CommandContext(ctx, "cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: b.String()}
	return cmd
}
