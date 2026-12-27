package update

import (
	"fmt"
	"orbit/internal/instance"
	"os"
	"time"
)

// FinishOptions completes an update after the previous process exits.
type FinishOptions struct {
	PID         int
	Target      string
	Staged      string
	Restart     bool
	RestartArgs []string
	Wait        time.Duration
}

// Finish waits for the previous process, swaps the verified binary into
// place, optionally restarts Orbit, and rolls back if restart fails.
func Finish(opts FinishOptions) error {
	wait := opts.Wait
	if wait <= 0 {
		wait = 20 * time.Second
	}
	if opts.PID > 0 && !WaitForPID(opts.PID, wait) {
		return fmt.Errorf("等待 Orbit 退出超时，未替换程序文件")
	}
	lock, err := instance.AcquireUpdate(opts.Target)
	if err != nil {
		return fmt.Errorf("无法获取更新锁: %w", err)
	}
	defer lock.Release()
	if err := Swap(opts.Target, opts.Staged); err != nil {
		return err
	}
	if !opts.Restart {
		_ = CleanupOld(opts.Target)
		return nil
	}
	if err := Restart(opts.Target, opts.RestartArgs); err != nil {
		if rbErr := Rollback(opts.Target); rbErr != nil {
			return fmt.Errorf("%v；回滚失败: %v", err, rbErr)
		}
		return fmt.Errorf("%v；已回滚到上一版本", err)
	}
	// Best-effort: the previous sidecar is removed now if unlocked, otherwise
	// the next startup cleans it up.
	_ = os.Remove(OldPath(opts.Target))
	return nil
}
