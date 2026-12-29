package uninstall

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orbit/internal/autostart"
	"orbit/internal/config"
	"orbit/internal/hooks"
	"orbit/internal/mcpconfig"
	"orbit/internal/model"
)

func isolateUninstallEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "GEMINI_CLI_HOME", "QWEN_HOME", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(key, dir)
	}
	prev := terminateLeftovers
	t.Cleanup(func() { terminateLeftovers = prev })
	terminateLeftovers = func(target string, _ func(string)) int {
		if target != filepath.Join(dir, "app", "orbit.exe") {
			t.Fatal("unexpected process target", target)
		}
		return 0
	}
	t.Setenv("ORBIT_DATA_DIR", filepath.Join(dir, "data"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(dir, "claude"))
	t.Setenv("CODEX_HOME", filepath.Join(dir, "codex"))
	t.Setenv("ZCODE_CONFIG_DIR", filepath.Join(dir, "zcode"))
	t.Setenv("MINIMAX_DATA_DIR", filepath.Join(dir, "minimax"))
	t.Setenv("DSH_HOME", filepath.Join(dir, "dsh"))
	return dir
}

func stubScheduleSelfDelete(t *testing.T) *[][]string {
	t.Helper()
	var calls [][]string
	prev := scheduleSelfDelete
	scheduleSelfDelete = func(files []string) error {
		calls = append(calls, append([]string(nil), files...))
		return nil
	}
	t.Cleanup(func() { scheduleSelfDelete = prev })
	return &calls
}

func TestRunRemovesAgentsDataAndSchedulesDelete(t *testing.T) {
	dir := isolateUninstallEnv(t)
	calls := stubScheduleSelfDelete(t)
	exe := filepath.Join(dir, "app", "orbit.exe")
	self := filepath.Join(dir, "app", "orbit-uninstall.exe")
	if err := os.MkdirAll(filepath.Dir(exe), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("exe"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(self, []byte("self"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"claude", "codex", "zcode", "minimax-code", "cursor", "gemini", "qwen"} {
		if _, err := hooks.Install(agent, exe); err != nil {
			t.Fatalf("install hooks %s: %v", agent, err)
		}
		if mcpconfig.Supported(agent) {
			if _, err := mcpconfig.Install(agent, exe); err != nil {
				t.Fatalf("install MCP %s: %v", agent, err)
			}
		}
	}
	dataDir := config.DataDir()
	if err := os.MkdirAll(filepath.Join(dataDir, "panel-webview2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "state.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	var logs []string
	res := Run(Options{
		ExePath:   exe,
		SelfPath:  self,
		DeleteExe: true,
		Log:       func(line string) { logs = append(logs, line) },
	})
	if res.Failed != 0 {
		t.Fatalf("Failed = %d; logs:\n%s", res.Failed, strings.Join(logs, "\n"))
	}
	if !strings.Contains(strings.Join(logs, "\n"), "跳过系统开机启动设置") {
		t.Fatal("isolated uninstall did not skip login settings", logs)
	}
	if res.Stopped || res.StopNote != "not-running" {
		t.Fatalf("stop = %v %q", res.Stopped, res.StopNote)
	}
	if !res.DataRemoved {
		t.Fatal("data directory was not removed")
	}
	if _, err := os.Stat(dataDir); !os.IsNotExist(err) {
		t.Fatalf("data directory still exists: %v", err)
	}
	for _, agent := range []string{"claude", "codex", "zcode", "minimax-code", "cursor", "gemini", "qwen"} {
		if hooks.Status(agent, exe).HooksInstalled {
			t.Fatalf("%s hooks still installed", agent)
		}
		if mcpconfig.Supported(agent) {
			if ok, path := mcpconfig.Status(agent, exe); ok {
				t.Fatalf("%s MCP still installed (%s)", agent, path)
			}
		}
	}
	if len(*calls) != 1 {
		t.Fatalf("self-delete called %d times", len(*calls))
	}
	got := (*calls)[0]
	if len(got) != 2 || got[0] != exe || got[1] != self {
		t.Fatalf("scheduled files = %v", got)
	}
}

func TestRunKeepDataKeepsDataDir(t *testing.T) {
	isolateUninstallEnv(t)
	stubScheduleSelfDelete(t)
	dataDir := config.DataDir()
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	stateFile := filepath.Join(dataDir, "state.json")
	if err := os.WriteFile(stateFile, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := Run(Options{KeepData: true})
	if res.Failed != 0 {
		t.Fatalf("Failed = %d", res.Failed)
	}
	if !res.DataSkipped {
		t.Fatal("DataSkipped = false")
	}
	if _, err := os.Stat(stateFile); err != nil {
		t.Fatalf("data file was removed: %v", err)
	}
}

func TestRunStopsDaemonThroughShutdownAPI(t *testing.T) {
	isolateUninstallEnv(t)
	stubScheduleSelfDelete(t)
	child := exec.Command("ping.exe", "-n", "30", "127.0.0.1")
	if err := child.Start(); err != nil {
		t.Fatalf("start helper process: %v", err)
	}
	t.Cleanup(func() { _ = child.Process.Kill() })

	var shutdownHit atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pid": child.Process.Pid})
		case "/api/shutdown":
			if r.Method != http.MethodPost || r.Header.Get("X-Orbit-Token") != "tok" {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			shutdownHit.Store(true)
			go func() { _ = child.Process.Kill() }()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	parsed, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatal(err)
	}
	if err := config.WriteDaemonInfo(model.DaemonInfo{
		PID:       child.Process.Pid,
		Port:      port,
		Token:     "tok",
		URL:       srv.URL,
		StartedAt: time.Now().UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	res := Run(Options{KeepData: true, WaitDelay: 5 * time.Second})
	if !shutdownHit.Load() {
		t.Fatal("POST /api/shutdown was not called")
	}
	if !res.Stopped || res.StopNote != "stopped" {
		t.Fatalf("stopped = %v, note = %q", res.Stopped, res.StopNote)
	}
	if res.Failed != 0 {
		t.Fatalf("Failed = %d", res.Failed)
	}
	if _, err := os.Stat(config.DaemonFile()); !os.IsNotExist(err) {
		t.Fatalf("daemon.json still exists: %v", err)
	}
}

func TestRunReportsFailureWhenDaemonCannotBeStopped(t *testing.T) {
	isolateUninstallEnv(t)
	stubScheduleSelfDelete(t)
	child := exec.Command("ping.exe", "-n", "30", "127.0.0.1")
	if err := child.Start(); err != nil {
		t.Fatalf("start helper process: %v", err)
	}
	t.Cleanup(func() { _ = child.Process.Kill() })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/health" {
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "pid": child.Process.Pid})
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	parsed, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatal(err)
	}
	if err := config.WriteDaemonInfo(model.DaemonInfo{
		PID:       child.Process.Pid,
		Port:      port,
		Token:     "tok",
		URL:       srv.URL,
		StartedAt: time.Now().UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	var logs []string
	res := Run(Options{KeepData: true, Log: func(line string) { logs = append(logs, line) }})
	if res.StopNote != "stop-failed" || res.Failed == 0 {
		t.Fatalf("stop = %v %q, Failed = %d; logs:\n%s", res.Stopped, res.StopNote, res.Failed, strings.Join(logs, "\n"))
	}
	if !processAlive(child.Process.Pid) {
		t.Fatal("unrelated helper process was terminated")
	}
}

func TestUninstallLoginOwnership(t *testing.T) {
	const exe = `C:\Target\orbit.exe`
	for _, tc := range []struct {
		name     string
		exe      string
		isolated bool
		status   autostart.Status
		err      error
		want     string
	}{
		{"unknown-target", "", false, autostart.Status{}, nil, "未指定"},
		{"rehearsal", exe, true, autostart.Status{}, nil, "跳过"},
		{"own", exe, false, autostart.Status{Supported: true, Owned: true, Command: exe}, nil, "已移除本版本"},
		{"foreign", exe, false, autostart.Status{Supported: true, Command: "other"}, nil, "已保留其他版本"},
		{"shortcut", exe, false, autostart.Status{Supported: true, Shortcut: true}, nil, "已保留启动文件夹"},
		{"changed", exe, false, autostart.Status{}, autostart.ErrOtherRegistration, "已保留无法确认"},
		{"access-denied", exe, false, autostart.Status{}, os.ErrPermission, "清理本版本的 Run 启动项失败"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.isolated {
				t.Setenv("ORBIT_DATA_DIR", t.TempDir())
			} else {
				t.Setenv("ORBIT_DATA_DIR", "")
			}
			calls := 0
			var lines []string
			err := removeAutostart(tc.exe, func(target string) (autostart.Status, error) {
				calls++
				if target != exe || tc.isolated {
					t.Fatalf("unexpected target %q", target)
				}
				return tc.status, tc.err
			}, func(s string) { lines = append(lines, s) })
			wantCalls := 1
			if tc.exe == "" || tc.isolated {
				wantCalls = 0
			}
			if calls != wantCalls || (err != nil) != (tc.err == os.ErrPermission) || !strings.Contains(strings.Join(lines, "\n"), tc.want) {
				t.Fatal(calls, err, lines)
			}
		})
	}
}

func TestBrokenHookFileRetainsUninstallerForRetry(t *testing.T) {
	root := isolateUninstallEnv(t)
	calls := stubScheduleSelfDelete(t)
	path := hooks.CodexConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	self := filepath.Join(root, "orbit-uninstall.exe")
	if err := os.WriteFile(self, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	res := Run(Options{SelfPath: self, KeepData: true, DeleteExe: true})
	content, _ := os.ReadFile(path)
	if res.AgentsFailed == 0 || len(*calls) != 0 || string(content) != "{" {
		t.Fatalf("unsafe cleanup %+v", res)
	}
}
