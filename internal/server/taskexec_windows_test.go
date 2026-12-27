//go:build windows

package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func psLiteral(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func writeFakeCodexPS1(t *testing.T, dir, argsFile, stdinFile string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "codex.cmd"), []byte("@echo off\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		`$ErrorActionPreference = 'Stop'`,
		`$args -join ' ' | Set-Content -LiteralPath '` + psLiteral(argsFile) + `' -Encoding ASCII`,
		// Mirror the npm-style shim: when invoked as a pipeline script the
		// prompt is piped through PowerShell (whose default $OutputEncoding is
		// US-ASCII on Windows PowerShell 5.1), otherwise stdin is inherited.
		`if ($MyInvocation.ExpectingInput) {`,
		`  $stdin = ($input | & powershell.exe -NoLogo -NoProfile -NonInteractive -Command "[Console]::In.ReadToEnd()" | Out-String).Trim()`,
		`} else {`,
		`  $stdin = [Console]::In.ReadToEnd().Trim()`,
		`}`,
		`[System.IO.File]::WriteAllText('` + psLiteral(stdinFile) + `', $stdin, [System.Text.UTF8Encoding]::new($false))`,
		`Write-Output '{"type":"thread.started","thread_id":"thread-fake-1"}'`,
		`Write-Output '{"type":"item.completed","item":{"id":"item_1","type":"error","message":"warning only","severity":"warning"}}'`,
		`Write-Output '{"type":"item.completed","item":{"id":"item_2","type":"agent_message","text":"fake codex result","phase":"final_answer"}}'`,
		`Write-Output '{"type":"turn.completed","usage":{"input_tokens":12,"output_tokens":3}}'`,
	}
	ps := strings.Join(lines, "\r\n") + "\r\n"
	if err := os.WriteFile(filepath.Join(dir, "codex.ps1"), []byte(ps), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestRunTaskCodexAdapterWithFakeShim(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args.txt")
	stdinFile := filepath.Join(dir, "stdin.txt")
	writeFakeCodexPS1(t, dir, argsFile, stdinFile)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	prompt := "请处理这个任务：可以"
	code, out := callAgentTool(t, e, "run_task", nil, map[string]any{
		"agent":  "codex",
		"prompt": prompt,
		"cwd":    dir,
		"model":  "gpt-test",
		"mode":   "workspace-write",
		"wait":   20,
	})
	if code != http.StatusOK {
		t.Fatalf("run_task = %d %+v", code, out)
	}
	if out["state"] != taskStateSucceeded || out["output"] != "fake codex result" ||
		out["sessionId"] != "thread-fake-1" || out["exitCode"] != float64(0) {
		t.Fatalf("run_task result = %+v", out)
	}
	usage, _ := out["usage"].(map[string]any)
	if usage["input_tokens"] != float64(12) || usage["output_tokens"] != float64(3) {
		t.Fatalf("usage = %+v", usage)
	}
	argsRaw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read fake codex args: %v", err)
	}
	argsText := string(argsRaw)
	for _, want := range []string{"exec", "--cd " + dir, "--sandbox workspace-write", "-m gpt-test", "--json", "--skip-git-repo-check"} {
		if !strings.Contains(argsText, want) {
			t.Fatalf("codex args %q missing %q", argsText, want)
		}
	}
	stdinRaw, err := os.ReadFile(stdinFile)
	if err != nil {
		t.Fatalf("read fake codex stdin: %v", err)
	}
	if got := strings.TrimSpace(string(stdinRaw)); got != prompt {
		t.Fatalf("codex stdin = %q, want %q", got, prompt)
	}

	// Resume: no --cd/--sandbox, positional thread id, prompt still via stdin.
	code, out = callAgentTool(t, e, "run_task", nil, map[string]any{
		"agent":  "codex",
		"prompt": "请继续：可以",
		"cwd":    dir,
		"resume": "thread-fake-1",
		"wait":   20,
	})
	if code != http.StatusOK || out["state"] != taskStateSucceeded {
		t.Fatalf("resume run_task = %d %+v", code, out)
	}
	argsRaw, err = os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	argsText = string(argsRaw)
	for _, want := range []string{"exec resume", "--json", "--skip-git-repo-check", "thread-fake-1"} {
		if !strings.Contains(argsText, want) {
			t.Fatalf("resume args %q missing %q", argsText, want)
		}
	}
	for _, unwanted := range []string{"--sandbox", "--cd", "-m "} {
		if strings.Contains(argsText, unwanted) {
			t.Fatalf("resume args %q should not contain %q", argsText, unwanted)
		}
	}
	stdinRaw, err = os.ReadFile(stdinFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(stdinRaw)); got != "请继续：可以" {
		t.Fatalf("resume stdin = %q", got)
	}
}

func TestRunTaskZCodeAdapterWithFakeCmd(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "zargs.txt")
	envFile := filepath.Join(dir, "zenv.txt")
	cmdPath := filepath.Join(dir, "fake-zcode.cmd")
	scriptPath := filepath.Join(dir, "fake-zcode.cjs")
	if err := os.WriteFile(scriptPath, []byte("// fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	lines := []string{
		"@echo off",
		`> "%FAKE_ZCODE_ARGS%" echo %*`,
		`> "%FAKE_ZCODE_ENV%" echo %ORBIT_DATA_DIR%`,
		`if "%ELECTRON_RUN_AS_NODE%"=="" exit /b 3`,
		`if "%ZCODE_BUILTIN_PROVIDER_CONFIG_FILE%"=="" exit /b 4`,
		`echo {"sessionId":"sess_fake_1","response":"fake zcode result","usage":{"inputTokens":7}}`,
	}
	if err := os.WriteFile(cmdPath, []byte(strings.Join(lines, "\r\n")+"\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	serverDataDir := os.Getenv("ORBIT_DATA_DIR")
	t.Setenv("ORBIT_ZCODE_EXE", cmdPath)
	t.Setenv("ORBIT_ZCODE_SCRIPT", scriptPath)
	t.Setenv("FAKE_ZCODE_ARGS", argsFile)
	t.Setenv("FAKE_ZCODE_ENV", envFile)
	t.Setenv("ZCODE_BUILTIN_PROVIDER_CONFIG_FILE", "")
	t.Setenv("ZCODE_PERSONAL_PROVIDER_CONFIG_FILE", "")

	code, out := callAgentTool(t, e, "run_task", nil, map[string]any{
		"agent":  "zcode",
		"prompt": "check this please",
		"cwd":    dir,
		"mode":   "build",
		"resume": "sess_prev",
		"wait":   20,
	})
	if code != http.StatusOK {
		t.Fatalf("run_task = %d %+v", code, out)
	}
	if out["state"] != taskStateSucceeded || out["output"] != "fake zcode result" ||
		out["sessionId"] != "sess_fake_1" || out["exitCode"] != float64(0) {
		t.Fatalf("run_task result = %+v", out)
	}
	usage, _ := out["usage"].(map[string]any)
	if usage["inputTokens"] != float64(7) {
		t.Fatalf("usage = %+v", usage)
	}
	argsRaw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read fake zcode args: %v", err)
	}
	argsText := string(argsRaw)
	for _, want := range []string{scriptPath, "-p", "check this please", "--cwd", dir, "--mode build", "--json", "--resume sess_prev"} {
		if !strings.Contains(argsText, want) {
			t.Fatalf("zcode args %q missing %q", argsText, want)
		}
	}
	envRaw, err := os.ReadFile(envFile)
	if err != nil {
		t.Fatalf("read fake zcode env: %v", err)
	}
	childDataDir := strings.TrimSpace(strings.TrimPrefix(string(envRaw), "\ufeff"))
	if childDataDir == "" || childDataDir == serverDataDir || !strings.Contains(childDataDir, "orbit-task-env") {
		t.Fatalf("child ORBIT_DATA_DIR = %q (server %q), want isolated path", childDataDir, serverDataDir)
	}
}

func TestRunTaskZCodeAdapterFailure(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	cmdPath := filepath.Join(dir, "fail-zcode.cmd")
	scriptPath := filepath.Join(dir, "fail-zcode.cjs")
	if err := os.WriteFile(scriptPath, []byte("// fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cmdPath, []byte("@echo off\r\necho zcode exploded 1>&2\r\nexit /b 2\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORBIT_ZCODE_EXE", cmdPath)
	t.Setenv("ORBIT_ZCODE_SCRIPT", scriptPath)
	t.Setenv("ZCODE_BUILTIN_PROVIDER_CONFIG_FILE", "")
	t.Setenv("ZCODE_PERSONAL_PROVIDER_CONFIG_FILE", "")

	code, out := callAgentTool(t, e, "run_task", nil, map[string]any{
		"agent": "zcode", "prompt": "fail please", "cwd": dir, "wait": 20,
	})
	if code != http.StatusOK {
		t.Fatalf("run_task = %d %+v", code, out)
	}
	if out["state"] != taskStateFailed {
		t.Fatalf("failed task = %+v", out)
	}
	if msg, _ := out["error"].(string); !strings.Contains(msg, "zcode 执行失败") || !strings.Contains(msg, "zcode exploded") {
		t.Fatalf("failure error = %q", msg)
	}
	if out["exitCode"] != float64(2) {
		t.Fatalf("failure exitCode = %v, want 2", out["exitCode"])
	}
}

func TestRunTaskTimeoutKillsProcessTree(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	if err := os.WriteFile(filepath.Join(dir, "codex.cmd"), []byte("@echo off\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	psLines := []string{
		`$ErrorActionPreference = 'Stop'`,
		`$psi = New-Object System.Diagnostics.ProcessStartInfo`,
		`$psi.FileName = 'powershell.exe'`,
		`$psi.Arguments = '-NoLogo -NoProfile -NonInteractive -Command "Start-Sleep -Seconds 30"'`,
		`$psi.UseShellExecute = $false`,
		`$psi.CreateNoWindow = $true`,
		`$child = [System.Diagnostics.Process]::Start($psi)`,
		`[System.IO.File]::WriteAllText('` + psLiteral(pidFile) + `', [string]$child.Id)`,
		`Start-Sleep -Seconds 30`,
	}
	if err := os.WriteFile(filepath.Join(dir, "codex.ps1"), []byte(strings.Join(psLines, "\r\n")+"\r\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// The deadline includes PowerShell startup, which can take over a second
	// under load before the shim can start the child and record its PID.
	start := time.Now()
	code, out := callAgentTool(t, e, "run_task", nil, map[string]any{
		"agent": "codex", "prompt": "sleep", "cwd": dir, "timeoutSec": 2, "wait": 20,
	})
	if code != http.StatusOK {
		t.Fatalf("run_task = %d %+v", code, out)
	}
	if elapsed := time.Since(start); elapsed > 8*time.Second {
		t.Fatalf("timeout run_task took %v, want prompt return", elapsed)
	}
	if out["state"] != taskStateTimeout {
		t.Fatalf("timeout task = %+v", out)
	}
	if msg, _ := out["error"].(string); !strings.Contains(msg, "超时") {
		t.Fatalf("timeout error = %q", msg)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(pidFile); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("child pid file %s was not written", pidFile)
		}
		time.Sleep(20 * time.Millisecond)
	}
	raw, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil || pid <= 0 {
		t.Fatalf("child pid = %q err=%v", raw, err)
	}
	// The helper exits on its own if termination fails. Never kill by a PID
	// that Windows may have reused after the job ended.
	deadline = time.Now().Add(2 * time.Second)
	for processStillAlive(uint32(pid)) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if processStillAlive(uint32(pid)) {
		t.Fatalf("child process %d is still alive after task timeout", pid)
	}
}
