//go:build windows

package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runIdleCodexQueueCase exercises the idle Codex hand-off: after a turn stops,
// a queued message must be delivered by running
// `codex queue --thread <id> --message <text> --resume` through the shim that
// makeShim writes into a temp PATH.
func runIdleCodexQueueCase(t *testing.T, makeShim func(dir, argsFile string)) string {
	t.Helper()
	e := newTestEnv(t)
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	makeShim(dir, argsFile)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	code, body := e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"UserPromptSubmit","session_id":"cq1","prompt":"start"}`)
	if code != http.StatusOK {
		t.Fatalf("prompt hook = %d %s", code, body)
	}
	code, body = e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"Stop","session_id":"cq1"}`)
	if code != http.StatusOK {
		t.Fatalf("stop hook = %d %s", code, body)
	}
	code, body = e.do(t, http.MethodPost, "/api/messages", map[string]any{
		"sessionKey": "codex:cq1", "text": "ping from test",
	})
	if code != http.StatusOK {
		t.Fatalf("message = %d %s", code, body)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		snap := e.state(t)
		if len(snap.Messages) == 1 && snap.Messages[0].Status == "delivered" &&
			snap.Messages[0].Delivery == "codex-queue" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("codex queue delivery did not finish: %+v", snap.Messages)
		}
		time.Sleep(20 * time.Millisecond)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read fake codex args: %v", err)
	}
	return string(raw)
}

func assertCodexQueueArgs(t *testing.T, args string) {
	t.Helper()
	for _, want := range []string{"queue", "--thread", "cq1", "--message", "ping from test", "--resume"} {
		if !strings.Contains(args, want) {
			t.Fatalf("codex args %q missing %q", args, want)
		}
	}
}

// TestCodexIdleMessageDeliversViaQueue covers a plain .cmd shim with no sibling
// .ps1 script (the cmd.exe batch branch).
func TestCodexIdleMessageDeliversViaQueue(t *testing.T) {
	args := runIdleCodexQueueCase(t, func(dir, argsFile string) {
		fake := "@echo off\r\necho %* > \"" + argsFile + "\"\r\n"
		if err := os.WriteFile(filepath.Join(dir, "codex.cmd"), []byte(fake), 0o755); err != nil {
			t.Fatal(err)
		}
	})
	assertCodexQueueArgs(t, args)
}

// TestCodexIdleMessageDeliversViaPowerShellShim covers the npm-style install
// on Windows where codex.cmd has a sibling codex.ps1 and Orbit prefers it.
func TestCodexIdleMessageDeliversViaPowerShellShim(t *testing.T) {
	args := runIdleCodexQueueCase(t, func(dir, argsFile string) {
		if err := os.WriteFile(filepath.Join(dir, "codex.cmd"), []byte("@echo off\r\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		ps := "$args -join ' ' | Set-Content -Path '" + strings.ReplaceAll(argsFile, "'", "''") + "' -Encoding ASCII\r\n"
		if err := os.WriteFile(filepath.Join(dir, "codex.ps1"), []byte(ps), 0o755); err != nil {
			t.Fatal(err)
		}
	})
	assertCodexQueueArgs(t, args)
}
