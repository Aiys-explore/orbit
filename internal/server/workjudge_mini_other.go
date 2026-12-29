//go:build !windows

package server

import "os"

// ReadOnlyPrompt owns and stops the direct ACP process.
func isolateMiniJudge(*os.Process) (func(), error) { return func() {}, nil }
