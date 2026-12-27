//go:build !windows

package main

func lockStartup() (func(), error) { return func() {}, nil }
func lockDaemon() (func(), error)  { return func() {}, nil }
