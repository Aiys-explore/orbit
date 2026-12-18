//go:build !windows

package main

import "errors"

func startPanel(string) error {
	return errors.New("面板应用窗口仅在 Windows 上可用")
}
