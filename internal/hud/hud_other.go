//go:build !windows

package hud

// Run is a no-op on platforms without the native Win32 island window.
func Run(o Options) error {
	_ = o
	return nil
}

// Quit is a no-op on non-Windows platforms.
func Quit() {}

// EnableDPIAwareness is a no-op on non-Windows platforms.
func EnableDPIAwareness() {}
