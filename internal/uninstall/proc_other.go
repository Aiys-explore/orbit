//go:build !windows

package uninstall

import "errors"

var errUnsupported = errors.New("仅支持 Windows")

func processImagePath(pid int) (string, error) { return "", errUnsupported }

func processAlive(pid int) bool { return false }

func terminatePID(pid int) error { return errUnsupported }

func terminatePathProcesses(targetExe string, log func(string)) int { return 0 }

func closeEdgePanels(dataDir string, log func(string)) {}

func scheduleSelfDeleteImpl(files []string) error { return errUnsupported }
