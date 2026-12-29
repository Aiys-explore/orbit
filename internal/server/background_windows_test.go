package server

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
)

func TestBackgroundConsole(t *testing.T) {
	if os.Getenv("ORBIT_TEST_CONSOLE_CHILD") == "1" {
		hwnd, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleWindow").Call()
		fmt.Printf("console=%d", hwnd)
		return
	}
	for _, name := range []string{"task", "queue"} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestBackgroundConsole$")
			cmd.Env = append(os.Environ(), "ORBIT_TEST_CONSOLE_CHILD=1")
			var out []byte
			var err error
			if name == "task" {
				res := runTaskProcess(ctx, cmd)
				out, err = res.stdout, res.err
			} else {
				out, err = runCodexQueueCommand(ctx, cmd)
			}
			if cmd.SysProcAttr == nil || !cmd.SysProcAttr.HideWindow || cmd.SysProcAttr.CreationFlags&0x08000000 == 0 {
				t.Error("background command can open a terminal")
			}
			if err != nil || !strings.HasPrefix(string(out), "console=0") {
				t.Fatalf("console probe: %q, %v", out, err)
			}
		})
	}
}
