package main

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"time"

	"orbit/internal/openapp"
	"orbit/internal/server"
)

// The Windows shell loads protocol handlers, registry keys and ETW providers
// into its caller. Do not keep them in the long-lived desktop daemon.
func launchThreadChild(exe, uri string) error {
	if !server.IsCodexThreadURL(uri) {
		return errors.New("会话链接无效")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	// Run reaps the helper. The assistant itself is never a cancellation target.
	if err := exec.CommandContext(ctx, exe, "__codex-thread", uri).Run(); err != nil {
		if ctx.Err() != nil {
			return errors.New("打开会话超时")
		}
		return errors.New("系统未能打开会话链接，请检查 Codex 是否已安装")
	}
	return nil
}

func runThreadChild(args []string) int {
	if runtime.GOOS != "windows" || len(args) != 1 || !server.IsCodexThreadURL(args[0]) {
		return 2
	}
	if openapp.OpenURL(args[0]) != nil {
		return 1
	}
	return 0
}
