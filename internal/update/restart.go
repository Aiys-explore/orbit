package update

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Detect launch failures that occur just after CreateProcess (for example,
// failure to bind the service port). Never kill a slow but running child.
func Restart(exePath string, args []string) error {
	if exePath == "" {
		return fmt.Errorf("重启路径为空")
	}
	cmd := exec.Command(exePath, args...)
	cmd.Dir = filepath.Dir(exePath)
	cmd.Stdout = nil
	cmd.Stderr = nil
	cmd.Stdin = nil
	configureDetached(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("无法启动新版本: %w", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("新版本启动后异常退出: %w", err)
		}
		return fmt.Errorf("新版本启动后立即退出")
	case <-time.After(2 * time.Second):
		return nil
	}
}

// StartHelper copies the current executable to a temp helper and asks it to
// finish the swap after pid exits. The helper does not lock exePath.
func StartHelper(exePath, stagedPath string, pid int, restart bool, restartArgs []string) error {
	helper := filepath.Join(os.TempDir(), fmt.Sprintf("orbit-update-helper-%d%s", os.Getpid(), filepath.Ext(exePath)))
	if err := copyFile(exePath, helper); err != nil {
		return fmt.Errorf("无法创建更新助手: %w", err)
	}
	args := []string{"update", "--finish", "--pid", fmt.Sprintf("%d", pid), "--staged", stagedPath, "--target", exePath}
	if restart {
		args = append(args, "--restart")
		for _, a := range restartArgs {
			args = append(args, "--restart-arg", a)
		}
	}
	cmd := exec.Command(helper, args...)
	cmd.Dir = filepath.Dir(exePath)
	configureDetached(cmd)
	if err := cmd.Start(); err != nil {
		_ = os.Remove(helper)
		return fmt.Errorf("无法启动更新助手: %w", err)
	}
	return nil
}

// WaitForPID waits until pid exits or timeout elapses.
func WaitForPID(pid int, timeout time.Duration) bool {
	if pid <= 0 {
		return true
	}
	deadline := time.Now().Add(timeout)
	for {
		if !processAlive(pid) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(120 * time.Millisecond)
	}
}
