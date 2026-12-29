//go:build !windows

package tray

import "errors"

// Options configures the tray icon.
type Options struct {
	Tooltip      string
	OnOpen       func()
	OnRestore    func()
	RestoreLabel func() string
	OnExit       func()
}

// Run reports that the tray is only available on Windows.
func Run(o Options) error {
	return errors.New("system tray is only supported on Windows")
}

// Quit is a no-op outside Windows.
func Quit()           {}
func Remind(int) bool { return false }
