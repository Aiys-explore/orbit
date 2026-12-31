package server

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Run UI Automation out of process. A hung provider cannot block Orbit indefinitely.
// No title, path or user input is interpolated into PowerShell source.
//go:embed minimax_jump.ps1
var miniJumpScript string

func jumpMiniMax(target miniJumpTarget) bool {
	return runMiniJump(target, miniJumpScript) == 0
}

func runMiniJump(target miniJumpTarget, script string) int {
	title := target.Title
	data, err := json.Marshal(target)
	if err != nil || len(data) > 32768 {
		return -1
	}
	if strings.TrimSpace(title) == "" || len(title) > 2048 {
		return -1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
	defer cancel()
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	if !filepath.IsAbs(exe) {
		return -1
	}
	cmd := exec.CommandContext(ctx, exe, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Stdin = strings.NewReader(base64.StdEncoding.EncodeToString(data) + "\n")
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return exit.ExitCode()
		}
		return -1
	}
	return 0
}
