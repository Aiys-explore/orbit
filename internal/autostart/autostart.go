// Package autostart enables or disables per-user login launch of Orbit.
package autostart

import "errors"

// ErrUnsupported is returned on platforms that do not implement auto-start.
var ErrUnsupported = errors.New("当前系统不支持开机自动启动")

const runValueName = "Orbit"

// Status describes the current auto-start registration.
type Status struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Command   string `json:"command,omitempty"`
}

// Get reports whether Orbit is registered to start at login.
func Get() (Status, error) {
	return get()
}

// Enable registers exe to start at the current user's login.
func Enable(exe string) error {
	return enable(exe)
}

// Disable removes the login auto-start registration if present.
func Disable() error {
	return disable()
}
