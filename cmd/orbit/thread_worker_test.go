package main

import (
	"orbit/internal/server"
	"testing"
)

func TestThreadWorkerRejectsNonThreadTargets(t *testing.T) {
	const target = "codex://threads/12345678-1234-1234-1234-123456789abc"
	if !server.IsCodexThreadURL(target) {
		t.Fatal("valid link rejected")
	}
	for _, args := range [][]string{nil, {"file:///abc"}, {"https://example.invalid/"}, {target, "--flag"}, {target + "?arg"}, {target + "/x"}, {target + " "}, {"codex://threads/"}} {
		if runThreadChild(args) != 2 {
			t.Fatal("unsafe target", args)
		}
	}
	if launchThreadChild("missing-exe", target) == nil {
		t.Fatal("start failure swallowed")
	}
}
