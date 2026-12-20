//go:build !windows

package server

import (
	"context"
	"errors"
	"os/exec"
)

func resolveCodexTaskPath() (string, error) {
	path, err := exec.LookPath("codex")
	if err != nil {
		return "", errors.New("未找到 codex 命令，请确认 Codex CLI 已安装并在 PATH 中")
	}
	return path, nil
}

func newTaskCmd(ctx context.Context, path string, args []string) (*exec.Cmd, error) {
	return exec.CommandContext(ctx, path, args...), nil
}

func runTaskProcess(ctx context.Context, cmd *exec.Cmd) taskProcessResult {
	outBuf := &limitedBuffer{limit: taskMaxCaptureBytes}
	errBuf := &limitedBuffer{limit: taskMaxCaptureBytes}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf
	err := cmd.Run()
	res := taskProcessResult{stdout: outBuf.Bytes(), stderr: errBuf.Bytes(), err: err}
	if err == nil {
		code := 0
		res.exitCode = &code
		return res
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code := exitErr.ExitCode()
		res.exitCode = &code
	}
	return res
}
