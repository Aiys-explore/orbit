//go:build !windows

package server

import (
	"context"
	"os/exec"
)

// batchCommand is only reachable for Windows .cmd/.bat shims.
func batchCommand(ctx context.Context, path string, args []string) *exec.Cmd {
	return exec.CommandContext(ctx, path, args...)
}

func runCodexQueueCommand(_ context.Context, cmd *exec.Cmd) ([]byte, error) {
	return cmd.CombinedOutput()
}
