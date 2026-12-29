//go:build windows

package server

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Reproduce a CLI exiting successfully with a descendant holding its output
// handles. It must not turn a completed operation into a failed delivery.
func TestInheritedPipe(t *testing.T) {
	switch os.Getenv("ORBIT_PIPE_FIXTURE") {
	case "sleeper":
		time.Sleep(8 * time.Second)
		os.Exit(0)
	case "leader":
		child := exec.Command(os.Args[0], "-test.run=^TestInheritedPipe$")
		child.Env = append(os.Environ(), "ORBIT_PIPE_FIXTURE=sleeper")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if child.Start() != nil {
			os.Exit(2)
		}
		fmt.Println("receipt")
		os.Exit(0)
	}
	for _, queue := range []bool{false, true} {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInheritedPipe$")
		cmd.WaitDelay = 200 * time.Millisecond
		cmd.Env = append(os.Environ(), "ORBIT_PIPE_FIXTURE=leader")
		var data []byte
		var err error
		if queue {
			data, err = runCodexQueueCommand(ctx, cmd)
		} else {
			r := runTaskProcess(ctx, cmd)
			data, err = r.stdout, r.err
		}
		cancel()
		if err != nil || strings.TrimSpace(string(data)) != "receipt" {
			t.Fatalf("queue=%t err=%v output=%q", queue, err, data)
		}
	}
}

func TestFailedLeaderIsNotAcknowledged(t *testing.T) {
	if os.Getenv("ORBIT_FAILED_LEADER") == "1" {
		fmt.Println("Queued message")
		os.Exit(17)
	}
	for _, queue := range []bool{true, false} {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestFailedLeaderIsNotAcknowledged$")
		cmd.Env = append(os.Environ(), "ORBIT_FAILED_LEADER=1")
		var err error
		if queue {
			_, err = runCodexQueueCommand(ctx, cmd)
		} else {
			err = runTaskProcess(ctx, cmd).err
		}
		cancel()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 17 {
			t.Fatalf("queue=%t lost error: %v", queue, err)
		}
	}
}
