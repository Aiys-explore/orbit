//go:build !windows

package webview2

func (*Host) WindowDone() <-chan struct{} { return nil }
func (*Host) Focus() bool                 { return false }
