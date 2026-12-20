//go:build windows

package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

func resolveCodexTaskPath() (string, error) {
	path, err := exec.LookPath("codex")
	if err != nil {
		return "", errors.New("未找到 codex 命令，请确认 Codex CLI 已安装并在 PATH 中")
	}
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
		candidate := strings.TrimSuffix(path, filepath.Ext(path)) + ".ps1"
		if info, statErr := os.Stat(candidate); statErr == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	return path, nil
}

func newTaskCmd(ctx context.Context, path string, args []string) (*exec.Cmd, error) {
	lower := strings.ToLower(path)
	var cmd *exec.Cmd
	switch {
	case strings.HasSuffix(lower, ".ps1"):
		// Windows PowerShell 5.1 defaults $OutputEncoding to US-ASCII, which
		// turns non-ASCII stdin piped through npm-style .ps1 shims into "?".
		// Run the shim through -Command with UTF-8 output encoding and pass
		// the arguments inline; the shim then inherits stdin directly instead
		// of re-encoding it through the PowerShell pipeline.
		var b strings.Builder
		b.WriteString("$OutputEncoding=[Console]::InputEncoding=[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false); & '")
		b.WriteString(strings.ReplaceAll(path, "'", "''"))
		b.WriteString("'")
		for _, a := range args {
			b.WriteString(" '")
			b.WriteString(strings.ReplaceAll(a, "'", "''"))
			b.WriteString("'")
		}
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", b.String())
	case strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat"):
		cmd = batchCommand(ctx, path, args)
	default:
		cmd = exec.CommandContext(ctx, path, args...)
	}
	if cmd.WaitDelay == 0 {
		cmd.WaitDelay = 2 * time.Second
	}
	return cmd, nil
}

// runTaskProcess runs cmd inside a kill-on-close Job Object so timeouts and
// daemon exits terminate the whole child process tree. Unlike the older codex
// queue helper, Job Object setup failures are reported instead of silently
// running the command outside a job.
func runTaskProcess(ctx context.Context, cmd *exec.Cmd) taskProcessResult {
	outBuf := &limitedBuffer{limit: taskMaxCaptureBytes}
	errBuf := &limitedBuffer{limit: taskMaxCaptureBytes}
	cmd.Stdout = outBuf
	cmd.Stderr = errBuf

	job, err := newKillOnCloseJob()
	if err != nil {
		return taskProcessResult{err: fmt.Errorf("无法创建用于终止子进程树的 Job Object: %w", err)}
	}
	defer func() { _ = syscall.CloseHandle(job) }()

	ready := make(chan struct{})
	var assigned atomic.Bool
	cmd.Cancel = func() error {
		<-ready
		if assigned.Load() {
			if err := terminateJob(job); err == nil {
				return nil
			}
		}
		if cmd.Process != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	if err := cmd.Start(); err != nil {
		close(ready)
		return taskProcessResult{stdout: outBuf.Bytes(), stderr: errBuf.Bytes(), err: err}
	}
	if assignErr := assignProcessToJob(job, cmd.Process); assignErr != nil {
		close(ready)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return taskProcessResult{
			stdout: outBuf.Bytes(),
			stderr: errBuf.Bytes(),
			err:    fmt.Errorf("无法将任务进程加入 Job Object: %w", assignErr),
		}
	}
	assigned.Store(true)
	close(ready)

	waitErr := cmd.Wait()
	res := taskProcessResult{stdout: outBuf.Bytes(), stderr: errBuf.Bytes(), err: waitErr}
	if waitErr == nil {
		code := 0
		res.exitCode = &code
		return res
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		code := exitErr.ExitCode()
		res.exitCode = &code
	}
	return res
}
