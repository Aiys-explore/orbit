package update

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const oldSuffix = ".old"

// OldPath returns the sidecar path used for the previous executable.
func OldPath(exePath string) string {
	return exePath + oldSuffix
}

// CleanupOld removes a leftover previous executable. Failure is ignored by
// callers that only want a best-effort cleanup on startup.
func CleanupOld(exePath string) error {
	if exePath == "" {
		return nil
	}
	err := os.Remove(OldPath(exePath))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	_ = os.Remove(exePath + ".new")
	_ = os.Remove(exePath + ".new.part")
	return nil
}

// Swap replaces exePath with stagedPath. The current file is renamed to
// exePath+".old" first so a running Windows executable can be upgraded in
// place. If placing the new file fails, the previous binary is restored.
func Swap(exePath, stagedPath string) error {
	if exePath == "" || stagedPath == "" {
		return fmt.Errorf("更新路径为空")
	}
	exePath = filepath.Clean(exePath)
	stagedPath = filepath.Clean(stagedPath)
	if _, err := os.Stat(stagedPath); err != nil {
		return fmt.Errorf("找不到已校验的新程序: %w", err)
	}

	oldPath := OldPath(exePath)
	if err := os.Remove(oldPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("无法清理旧的备份 %s: %w", oldPath, err)
	}

	renamed := false
	if _, err := os.Stat(exePath); err == nil {
		if err := os.Rename(exePath, oldPath); err != nil {
			return fmt.Errorf("无法重命名正在使用的程序: %w", err)
		}
		renamed = true
	} else if !os.IsNotExist(err) {
		return err
	}

	if err := placeFileFn(stagedPath, exePath); err != nil {
		if renamed {
			if rbErr := os.Rename(oldPath, exePath); rbErr != nil {
				return fmt.Errorf("放置新程序失败: %v；回滚也失败: %v", err, rbErr)
			}
		}
		return fmt.Errorf("放置新程序失败，已回滚: %w", err)
	}
	_ = os.Remove(stagedPath)
	return nil
}

// Rollback restores exePath from exePath+".old" after a failed restart.
func Rollback(exePath string) error {
	oldPath := OldPath(exePath)
	if _, err := os.Stat(oldPath); err != nil {
		return fmt.Errorf("没有可回滚的备份: %w", err)
	}
	_ = os.Remove(exePath)
	if err := os.Rename(oldPath, exePath); err != nil {
		return fmt.Errorf("回滚失败: %w", err)
	}
	return nil
}

var placeFileFn = placeFile

func placeFile(src, dest string) error {
	if err := os.Rename(src, dest); err == nil {
		return nil
	}
	return copyFile(src, dest)
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(dest)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(dest)
		return closeErr
	}
	return nil
}
