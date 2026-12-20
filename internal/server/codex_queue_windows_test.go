//go:build windows

package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"orbit/internal/model"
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

func stateMessageByID(t *testing.T, e *testEnv, id string) model.Message {
	t.Helper()
	for _, m := range e.state(t).Messages {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("message %s missing from state", id)
	return model.Message{}
}

func TestCodexQueueCommandFailureMarksFailed(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	fake := "@echo off\r\necho queue exploded\r\nexit /b 2\r\n"
	if err := os.WriteFile(filepath.Join(dir, "codex.cmd"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	msg := e.st.AddMessage(model.Message{
		Agent: "codex", SessionKey: "codex:cqfail", SessionID: "cqfail", Text: "hi",
	})
	if !e.st.BeginDelivery(msg.ID, "codex-queue") {
		t.Fatal("BeginDelivery failed")
	}
	e.srv.deliverCodexQueueWithTimeout(msg, 5*time.Second)
	got := stateMessageByID(t, e, msg.ID)
	if got.Status != "failed" || got.Delivery != "codex-queue" ||
		!strings.Contains(got.Error, "queue exploded") {
		t.Fatalf("message after failed codex queue = %+v", got)
	}
}

func TestCodexQueueTimeoutMarksFailed(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "codex.cmd"), []byte("@echo off\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "codex.ps1"), []byte("Start-Sleep -Seconds 5\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	msg := e.st.AddMessage(model.Message{
		Agent: "codex", SessionKey: "codex:cqtimeout", SessionID: "cqtimeout", Text: "hi",
	})
	if !e.st.BeginDelivery(msg.ID, "codex-queue") {
		t.Fatal("BeginDelivery failed")
	}
	start := time.Now()
	e.srv.deliverCodexQueueWithTimeout(msg, 200*time.Millisecond)
	elapsed := time.Since(start)
	if elapsed > 4*time.Second {
		t.Fatalf("codex queue timeout took %v, want prompt return", elapsed)
	}
	got := stateMessageByID(t, e, msg.ID)
	if got.Status != "failed" || got.Delivery != "codex-queue" ||
		!strings.Contains(got.Error, "超时") || !strings.Contains(got.Error, "结果未确认") {
		t.Fatalf("message after codex queue timeout = %+v", got)
	}
}

var (
	codexTestKernel32   = syscall.NewLazyDLL("kernel32.dll")
	procTestOpenProcess = codexTestKernel32.NewProc("OpenProcess")
	procTestGetExitCode = codexTestKernel32.NewProc("GetExitCodeProcess")
)

func processStillAlive(pid uint32) bool {
	const (
		processQueryLimitedInformation = 0x1000
		stillActive                    = 259
	)
	h, _, _ := procTestOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if h == 0 {
		return false
	}
	defer func() { _ = syscall.CloseHandle(syscall.Handle(h)) }()
	var code uint32
	ok, _, _ := procTestGetExitCode.Call(h, uintptr(unsafe.Pointer(&code)))
	if ok == 0 {
		return false
	}
	return code == stillActive
}

func TestCodexQueueTimeoutKillsChildProcessTree(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	if err := os.WriteFile(filepath.Join(dir, "codex.cmd"), []byte("@echo off\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	quotedPID := strings.ReplaceAll(pidFile, "'", "''")
	ps := "$psi = New-Object System.Diagnostics.ProcessStartInfo\r\n" +
		"$psi.FileName = 'powershell.exe'\r\n" +
		"$psi.Arguments = '-NoLogo -NoProfile -NonInteractive -Command \"Start-Sleep -Seconds 30\"'\r\n" +
		"$psi.UseShellExecute = $false\r\n" +
		"$psi.CreateNoWindow = $true\r\n" +
		"$child = [System.Diagnostics.Process]::Start($psi)\r\n" +
		"Set-Content -LiteralPath '" + quotedPID + "' -Value $child.Id -Encoding ASCII\r\n" +
		"Start-Sleep -Seconds 30\r\n"
	if err := os.WriteFile(filepath.Join(dir, "codex.ps1"), []byte(ps), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	msg := e.st.AddMessage(model.Message{
		Agent: "codex", SessionKey: "codex:cqtree", SessionID: "cqtree", Text: "hi",
	})
	if !e.st.BeginDelivery(msg.ID, "codex-queue") {
		t.Fatal("BeginDelivery failed")
	}
	start := time.Now()
	e.srv.deliverCodexQueueWithTimeout(msg, 2*time.Second)
	if elapsed := time.Since(start); elapsed > 6*time.Second {
		t.Fatalf("codex queue timeout took %v, want prompt return", elapsed)
	}
	got := stateMessageByID(t, e, msg.ID)
	if got.Status != "failed" || got.Delivery != "codex-queue" ||
		!strings.Contains(got.Error, "超时") || !strings.Contains(got.Error, "结果未确认") {
		t.Fatalf("message after codex queue timeout = %+v", got)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatalf("read child pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		t.Fatalf("child pid = %q err=%v", raw, err)
	}
	t.Cleanup(func() {
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
	})
	deadline := time.Now().Add(2 * time.Second)
	for processStillAlive(uint32(pid)) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if processStillAlive(uint32(pid)) {
		t.Fatalf("child process %d is still alive after timeout", pid)
	}
}
