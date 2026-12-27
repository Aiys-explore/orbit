package main

import (
	"os"
	"path/filepath"
	"syscall"
	"time"

	"orbit/internal/config"
)

// Serialize discovery through publication of daemon.json. The operating system
// releases the exclusive handle even if the launcher crashes.
func lockStartup() (func(), error) {
	return lockFile("startup.lock", 6*time.Second)
}

// A failed health probe or an unreadable descriptor must never allow two
// writers to the same store. Allow a shutting-down owner time to finish.
func lockDaemon() (func(), error) {
	return lockFile("daemon.lock", 4*time.Second)
}

func lockFile(filename string, timeout time.Duration) (func(), error) {
	name, err := syscall.UTF16PtrFromString(filepath.Join(config.DataDir(), filename))
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		h, e := syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
		if e == nil {
			return func() { syscall.CloseHandle(h) }, nil
		}
		if e != syscall.Errno(32) || time.Now().After(deadline) {
			return nil, os.NewSyscallError("Orbit startup", e)
		}
		time.Sleep(65 * time.Millisecond)
	}
}
