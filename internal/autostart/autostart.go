// Package autostart manages Orbit's per-user login registration.
package autostart

import (
	"errors"
	"os"
)

var (
	ErrUnsupported       = errors.New("当前系统或隔离数据目录不支持管理开机自动启动")
	ErrShortcut          = errors.New("已保留启动文件夹中的 Orbit.lnk，快捷方式需由用户管理")
	ErrOtherRegistration = errors.New("Run 中的 Orbit 项属于其他版本或自定义命令，已保留")
)

const runValueName = "Orbit"

// Status describes registrations, not whether Windows actually ran them.
// Shortcut only reports the file's presence; its target is never executed.
type Status struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Command   string `json:"command,omitempty"`
	Owned     bool   `json:"owned"`
	Shortcut  bool   `json:"shortcut"`
	Conflict  bool   `json:"conflict"`
	Isolated  bool   `json:"isolated,omitempty"`
}

// Get reports ownership relative to this executable.
func Get() (Status, error) {
	exe, err := os.Executable()
	if err != nil {
		return Status{}, err
	}
	return GetFor(exe)
}

func GetFor(exe string) (Status, error) { return get(exe) }

// Enable registers a capsule-only launch. An existing shortcut takes
// precedence. ErrShortcut means no managed Run registration remains.
func Enable(exe string) error { return enable(exe) }

func Disable() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return DisableFor(exe)
}

// DisableFor never removes another install's registration or a shortcut.
// Report a remaining startup source to callers that would print "disabled".
func DisableFor(exe string) error {
	st, err := RemoveFor(exe)
	switch {
	case err != nil:
		return err
	case st.Isolated:
		return ErrUnsupported
	case st.Command != "" && !st.Owned:
		return ErrOtherRegistration
	case st.Shortcut:
		return ErrShortcut
	default:
		return nil
	}
}

// RemoveFor removes only a recognized Run command owned by exe. It returns
// the pre-removal status so uninstall can report exactly what was retained.
func RemoveFor(exe string) (Status, error) { return remove(exe) }
