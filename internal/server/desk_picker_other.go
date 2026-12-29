//go:build !windows

package server

import "errors"

func deskPickFolder() (string, error) {
	return "", errors.New("请粘贴本机项目目录的绝对路径，或从最近会话选择")
}
