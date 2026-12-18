//go:build !windows

package webview2

import "errors"

// Host is a no-op stub on non-Windows platforms; the Edge app window and
// default-browser fallbacks remain platform-specific.
type Host struct{}

func New(string, []string) *Host { return &Host{} }

func (h *Host) Open(string) error { return errors.New("WebView2 面板仅在 Windows 上可用") }

func (h *Host) Close() {}
