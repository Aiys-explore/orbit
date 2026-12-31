package update

import (
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const oldSuffix = ".old"

// OldPath returns the sidecar path used for the previous executable.
func OldPath(exePath string) string {
	return exePath + oldSuffix
}

// Only remove updater-owned sidecars, never manual backups or staged downloads.
var backupSuffix = regexp.MustCompile("^" + regexp.QuoteMeta(oldSuffix) + "(-orbit-[0-9a-f]{32})?$")

func CleanupOld(exePath string) error {
	if exePath == "" {
		return nil
	}
	dir, base := filepath.Dir(exePath), filepath.Base(exePath)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var first error
	for _, entry := range entries {
		name := entry.Name()
		suffix, ok := strings.CutPrefix(name, base)
		if !ok || !entry.Type().IsRegular() || !backupSuffix.MatchString(suffix) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) && first == nil {
			first = err
		}
	}
	return first
}

// Backup refers to this swap only. A stale .old may belong to an MCP
// process that has survived several updates.
type Backup struct{ target, path string }

// Swap installs a staged executable and returns its exact rollback handle.
func Swap(exePath, stagedPath string) (Backup, error) {
	if exePath == "" || stagedPath == "" {
		return Backup{}, fmt.Errorf("更新路径为空")
	}
	exePath = filepath.Clean(exePath)
	stagedPath = filepath.Clean(stagedPath)
	if _, err := os.Stat(stagedPath); err != nil {
		return Backup{}, fmt.Errorf("找不到已校验的新程序: %w", err)
	}
	var backup Backup
	if _, err := os.Stat(exePath); err == nil {
		oldPath := OldPath(exePath)
		// Do not require deletion or even renaming of a previous backup.
		if _, err := os.Lstat(oldPath); !os.IsNotExist(err) {
			var id [16]byte
			rand.Read(id[:])
			oldPath += fmt.Sprintf("-orbit-%x", id)
		}
		if err := os.Rename(exePath, oldPath); err != nil {
			return Backup{}, fmt.Errorf("无法重命名正在使用的程序: %w", err)
		}
		backup = Backup{target: exePath, path: oldPath}
	} else if !os.IsNotExist(err) {
		return Backup{}, err
	}
	if err := placeFileFn(stagedPath, exePath); err != nil {
		if backup.path == "" {
			return Backup{}, fmt.Errorf("放置新程序失败: %w", err)
		}
		if rbErr := os.Rename(backup.path, exePath); rbErr != nil {
			return Backup{}, fmt.Errorf("放置新程序失败: %v；回滚也失败: %v", err, rbErr)
		}
		return Backup{}, fmt.Errorf("放置新程序失败，已回滚: %w", err)
	}
	_ = os.Remove(stagedPath)
	return backup, nil
}

func (b Backup) Rollback() error {
	if b.path == "" {
		return fmt.Errorf("没有可回滚的备份")
	}
	if err := os.Rename(b.path, b.target); err != nil {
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
