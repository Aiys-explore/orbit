//go:build windows

package openapp

import (
	"strings"
	"testing"
	"unsafe"
)

func TestFindAppWindowMatchesProcessName(t *testing.T) {
	for _, agent := range []string{"codex", "zcode", "minimax-code"} {
		agent := agent
		t.Run(agent, func(t *testing.T) {
			hwnd := findAppWindow(agent)
			if hwnd == 0 {
				t.Skip(agent + " window is not open")
			}
			var pid uint32
			procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			name := processBaseName(pid)
			ok := false
			for _, want := range ProcessNames(agent) {
				if strings.EqualFold(name, want) {
					ok = true
					break
				}
			}
			if !ok {
				t.Fatalf("%s window pid %d has process %q", agent, pid, name)
			}
			t.Logf("%s window pid=%d process=%s", agent, pid, name)
		})
	}
	if findAppWindow("claude") != 0 {
		t.Fatal("unsupported agent returned a window")
	}
}
