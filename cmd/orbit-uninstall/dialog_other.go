//go:build !windows

package main

import "fmt"

func messageBox(title, text string, flags uintptr) int {
	fmt.Println(title)
	fmt.Println(text)
	return idCancel
}
