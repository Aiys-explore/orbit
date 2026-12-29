//go:build !windows

package server

func deskLongPath(path string) string { return path }
