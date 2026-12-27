package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/acp"
	"orbit/internal/model"
	"orbit/internal/store"
)

type testEnv struct {
	srv   *Server
	st    *store.Store
	ts    *httptest.Server
	dir   string
	token string
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ORBIT_DATA_DIR", filepath.Join(dir, "data"))
	for _, key := range []string{"HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "XDG_CONFIG_HOME", "COPILOT_HOME", "GEMINI_CLI_HOME", "QWEN_HOME"} {
		t.Setenv(key, dir)
	}
	t.Setenv("QWEN_HOME", filepath.Join(dir, ".qwen"))
	t.Setenv("COPILOT_HOME", filepath.Join(dir, ".copilot"))
	system := filepath.Join(os.Getenv("SystemRoot"), "System32")
	t.Setenv("PATH", strings.Join([]string{dir, system, filepath.Join(system, "WindowsPowerShell", "v1.0")}, string(os.PathListSeparator)))
	// Every original Agent starts installed (its config directory exists) so
	// snapshot filtering does not hide sessions created by these tests.
	for _, c := range []struct {
		env  string
		path string
	}{
		{"CLAUDE_CONFIG_DIR", filepath.Join(dir, "claude")},
		{"CODEX_HOME", filepath.Join(dir, "codex")},
		{"ZCODE_CONFIG_DIR", filepath.Join(dir, "zcode")},
		{"MINIMAX_DATA_DIR", filepath.Join(dir, "minimax")},
		{"DSH_HOME", filepath.Join(dir, "dsh")},
	} {
		t.Setenv(c.env, c.path)
		if err := os.MkdirAll(c.path, 0o755); err != nil {
			t.Fatalf("create %s: %v", c.path, err)
		}
	}
	st := store.New(filepath.Join(dir, "state.json"))
	mgr := acp.NewManager(st)
	srv := New(st, "test-token", `C:\fake\orbit.exe`, "test", mgr)
	// Existing tests inject synthetic hook PIDs; treat those as live unless a
	// liveness test overrides pidAlive.
	srv.pidAlive = func(int) bool { return true }
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	t.Cleanup(srv.tasks.StopAll)
	return &testEnv{srv: srv, st: st, ts: ts, dir: dir, token: "test-token"}
}

func (e *testEnv) do(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			reader = strings.NewReader(v)
		case []byte:
			reader = bytes.NewReader(v)
		default:
			data, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			reader = bytes.NewReader(data)
		}
	}
	req, err := http.NewRequest(method, e.ts.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if e.token != "" {
		req.Header.Set("X-Orbit-Token", e.token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, data
}

func (e *testEnv) state(t *testing.T) model.Snapshot {
	t.Helper()
	code, data := e.do(t, http.MethodGet, "/api/state", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/state = %d: %s", code, data)
	}
	var snap model.Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	return snap
}

func waitFor(t *testing.T, timeout time.Duration, desc string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestAuthAndStaticAssets(t *testing.T) {
	e := newTestEnv(t)

	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/state", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-token status = %d, want 401", resp.StatusCode)
	}

	code, data := e.do(t, http.MethodGet, "/api/state?token=test-token", nil)
	if code != http.StatusOK {
		t.Fatalf("query token status = %d", code)
	}

	code, data = e.do(t, http.MethodGet, "/api/health", nil)
	if code != http.StatusOK || !strings.Contains(string(data), `"ok":true`) {
		t.Fatalf("health = %d %s", code, data)
	}

	for _, tc := range []struct {
		path string
		want string
	}{
		{"/", "Orbit"},
		{"/app.js", "EventSource"},
		{"/bot.js", "HudBot"},
		{"/style.css", "--cyan"},
	} {
		req, _ := http.NewRequest(http.MethodGet, e.ts.URL+tc.path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), tc.want) {
			t.Fatalf("GET %s = %d, missing %q", tc.path, resp.StatusCode, tc.want)
		}
	}

	for _, agent := range []string{"claude", "codex", "zcode", "minimax-code", "deepseek", "gemini", "cursor", "opencode", "copilot", "qwen"} {
		req, _ = http.NewRequest(http.MethodGet, e.ts.URL+"/logo/"+agent, nil)
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		logoBody, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" ||
			len(logoBody) < 100 || logoBody[0] != 0x89 || string(logoBody[1:4]) != "PNG" {
			t.Fatalf("GET /logo/%s = %d %q len=%d", agent, resp.StatusCode, resp.Header.Get("Content-Type"), len(logoBody))
		}
	}
	req, _ = http.NewRequest(http.MethodGet, e.ts.URL+"/logo/nope", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown logo status = %d, want 404", resp.StatusCode)
	}

	for _, tc := range []struct {
		path  string
		ctype string
		magic []byte
	}{
		{"/brand-icon.png", "image/png", []byte{0x89, 'P', 'N', 'G'}},
		{"/favicon.ico", "image/x-icon", []byte{0, 0, 1, 0}},
	} {
		req, _ = http.NewRequest(http.MethodGet, e.ts.URL+tc.path, nil)
		resp, err = http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != tc.ctype ||
			len(body) < len(tc.magic) || string(body[:len(tc.magic)]) != string(tc.magic) {
			t.Fatalf("GET %s = %d %q len=%d", tc.path, resp.StatusCode, resp.Header.Get("Content-Type"), len(body))
		}
	}

	req, _ = http.NewRequest(http.MethodGet, e.ts.URL+"/missing.js", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing asset status = %d", resp.StatusCode)
	}

	snap := e.state(t)
	if len(snap.Sessions) != 0 || len(snap.Clients) != 10 {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestHookApprovalResolveFlow(t *testing.T) {
	e := newTestEnv(t)

	code, body := e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"UserPromptSubmit","session_id":"thread-1","prompt":"帮我改代码","cwd":"C:\\work"}`)
	if code != http.StatusOK || strings.TrimSpace(string(body)) != "{}" {
		t.Fatalf("prompt hook = %d %s", code, body)
	}
	snap := e.state(t)
	if len(snap.Sessions) != 1 {
		t.Fatalf("sessions = %+v", snap.Sessions)
	}
	sess := snap.Sessions[0]
	if sess.Key != "codex:thread-1" || sess.Status != model.StatusWorking || sess.Title != "帮我改代码" {
		t.Fatalf("session = %+v", sess)
	}

	type hookResult struct {
		status int
		body   string
		err    error
	}
	resultCh := make(chan hookResult, 1)
	go func() {
		req, err := http.NewRequest(http.MethodPost, e.ts.URL+"/api/hooks/codex", strings.NewReader(
			`{"hook_event_name":"PermissionRequest","session_id":"thread-1","tool_name":"shell","tool_input":{"command":"ls"},"tool_use_id":"call-1"}`))
		if err != nil {
			resultCh <- hookResult{err: err}
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Orbit-Token", e.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			resultCh <- hookResult{err: err}
			return
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		resultCh <- hookResult{status: resp.StatusCode, body: string(data)}
	}()

	var approval model.Approval
	waitFor(t, 3*time.Second, "pending approval", func() bool {
		snap := e.state(t)
		if len(snap.Approvals) == 1 {
			approval = snap.Approvals[0]
			return true
		}
		return false
	})
	if !approval.Resolvable || approval.ToolName != "shell" || approval.RequestID != "call-1" || len(approval.Options) != 3 {
		t.Fatalf("approval = %+v", approval)
	}
	snap = e.state(t)
	if snap.Sessions[0].Status != model.StatusWaitingApproval {
		t.Fatalf("session status = %q", snap.Sessions[0].Status)
	}

	code, body = e.do(t, http.MethodPost, "/api/approvals/"+approval.ID+"/resolve", map[string]any{
		"decision": "allow_once", "message": "ok",
	})
	if code != http.StatusOK {
		t.Fatalf("resolve = %d %s", code, body)
	}
	select {
	case res := <-resultCh:
		if res.err != nil {
			t.Fatalf("hook request: %v", res.err)
		}
		if res.status != http.StatusOK {
			t.Fatalf("hook status = %d %s", res.status, res.body)
		}
		var out map[string]any
		if err := json.Unmarshal([]byte(res.body), &out); err != nil {
			t.Fatalf("decode hook response %q: %v", res.body, err)
		}
		decision := out["hookSpecificOutput"].(map[string]any)["decision"].(map[string]any)
		if decision["behavior"] != "allow" {
			t.Fatalf("hook response = %s", res.body)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("hook shim did not return after approval")
	}

	snap = e.state(t)
	if len(snap.Approvals) != 0 || snap.Sessions[0].Status != model.StatusWorking {
		t.Fatalf("state after approval = %+v", snap)
	}
}

func TestMiniMaxExternalApprovalAndACPOverride(t *testing.T) {
	e := newTestEnv(t)

	code, body := e.do(t, http.MethodPost, "/api/hooks/minimax-code",
		`{"hook_event_name":"PermissionRequest","session_id":"mm-1","tool_name":"bash"}`)
	if code != http.StatusOK || strings.TrimSpace(string(body)) != "{}" {
		t.Fatalf("permission hook = %d %s", code, body)
	}
	snap := e.state(t)
	if len(snap.Approvals) != 1 || snap.Approvals[0].Resolvable {
		t.Fatalf("approvals = %+v", snap.Approvals)
	}
	if snap.Sessions[0].Status != model.StatusWaitingApproval || !snap.Sessions[0].ExternalWait {
		t.Fatalf("session = %+v", snap.Sessions[0])
	}
	code, _ = e.do(t, http.MethodPost, "/api/approvals/"+snap.Approvals[0].ID+"/resolve", map[string]any{"decision": "allow_once"})
	if code != http.StatusBadRequest {
		t.Fatalf("resolve external = %d, want 400", code)
	}

	code, _ = e.do(t, http.MethodPost, "/api/hooks/minimax-code",
		`{"hook_event_name":"PostToolUse","session_id":"mm-1","tool_name":"bash"}`)
	if code != http.StatusOK {
		t.Fatalf("post tool hook = %d", code)
	}
	snap = e.state(t)
	if len(snap.Approvals) != 0 || snap.Sessions[0].Status != model.StatusWorking || snap.Sessions[0].ExternalWait {
		t.Fatalf("state after tool = %+v", snap)
	}

	e.st.EnsureSession("minimax-code", "acp-9", "ACP", true)
	code, body = e.do(t, http.MethodPost, "/api/hooks/minimax-code",
		`{"hook_event_name":"UserPromptSubmit","session_id":"acp-9","prompt":"dup"}`)
	if code != http.StatusOK || strings.TrimSpace(string(body)) != "{}" {
		t.Fatalf("acp hook = %d %s", code, body)
	}
	sess, _ := e.st.GetSession("minimax-code:acp-9")
	if sess.Status != model.StatusIdle || sess.LastEvent == "UserPromptSubmit" {
		t.Fatalf("ACP-managed session accepted hook event: %+v", sess)
	}
}

func TestHookStopMessageContinuation(t *testing.T) {
	e := newTestEnv(t)
	code, _ := e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"UserPromptSubmit","session_id":"z-1","prompt":"开始"}`)
	if code != http.StatusOK {
		t.Fatalf("prompt hook = %d", code)
	}
	code, body := e.do(t, http.MethodPost, "/api/messages", map[string]any{
		"sessionKey": "zcode:z-1", "text": "请继续",
	})
	if code != http.StatusOK {
		t.Fatalf("message = %d %s", code, body)
	}
	code, body = e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"Stop","session_id":"z-1"}`)
	if code != http.StatusOK {
		t.Fatalf("stop hook = %d %s", code, body)
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		t.Fatal(err)
	}
	if out["decision"] != "block" || out["reason"] != "请继续" {
		t.Fatalf("stop response = %s", body)
	}
	snap := e.state(t)
	if len(snap.Messages) != 1 || snap.Messages[0].Status != "delivered" || snap.Messages[0].Delivery != "hook:stop" {
		t.Fatalf("messages = %+v", snap.Messages)
	}
	if snap.Sessions[0].Status != model.StatusWorking || !strings.Contains(snap.Sessions[0].LastMessage, "请继续") {
		t.Fatalf("session = %+v", snap.Sessions[0])
	}

	code, body = e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"Stop","session_id":"z-1"}`)
	if code != http.StatusOK || strings.TrimSpace(string(body)) != "{}" {
		t.Fatalf("second stop = %d %s", code, body)
	}
	snap = e.state(t)
	if snap.Sessions[0].Status != model.StatusDone {
		t.Fatalf("session after second stop = %+v", snap.Sessions[0])
	}

	code, _ = e.do(t, http.MethodPost, "/api/messages", map[string]any{"sessionKey": "zcode:z-1", "text": "  "})
	if code != http.StatusBadRequest {
		t.Fatalf("empty message = %d", code)
	}
	code, _ = e.do(t, http.MethodPost, "/api/messages", map[string]any{"sessionKey": "missing:1", "text": "hi"})
	if code != http.StatusBadRequest {
		t.Fatalf("unknown session = %d", code)
	}
}

func TestSettingsAndACPErrors(t *testing.T) {
	e := newTestEnv(t)
	code, body := e.do(t, http.MethodPost, "/api/settings", map[string]any{
		"acpCommand": "npx -y @minimax-ai/code-acp acp",
		"acpCwd":     e.dir,
	})
	if code != http.StatusOK {
		t.Fatalf("save settings = %d %s", code, body)
	}
	code, body = e.do(t, http.MethodGet, "/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("get settings = %d", code)
	}
	var settings struct {
		ACPCommand []string `json:"acpCommand"`
		ACPCwd     string   `json:"acpCwd"`
	}
	if err := json.Unmarshal(body, &settings); err != nil {
		t.Fatal(err)
	}
	if len(settings.ACPCommand) != 4 || settings.ACPCommand[0] != "npx" || settings.ACPCwd != e.dir {
		t.Fatalf("settings = %+v", settings)
	}

	code, body = e.do(t, http.MethodPost, "/api/acp/start", map[string]any{
		"cwd":     filepath.Join(e.dir, "missing"),
		"command": "mcode acp",
	})
	if code != http.StatusBadGateway || !strings.Contains(string(body), "工作目录不存在") {
		t.Fatalf("acp start bad cwd = %d %s", code, body)
	}
	code, _ = e.do(t, http.MethodPost, "/api/acp/stop", map[string]any{})
	if code != http.StatusOK {
		t.Fatalf("acp stop = %d", code)
	}
}

func findClient(rows []model.ClientInfo, agent string) (model.ClientInfo, bool) {
	for _, c := range rows {
		if c.Agent == agent {
			return c, true
		}
	}
	return model.ClientInfo{}, false
}

func TestSnapshotHonorsInstalledClients(t *testing.T) {
	e := newTestEnv(t)
	code, body := e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"UserPromptSubmit","session_id":"thread-1","prompt":"codex task"}`)
	if code != http.StatusOK {
		t.Fatalf("codex prompt = %d %s", code, body)
	}
	code, body = e.do(t, http.MethodPost, "/api/hooks/zcode",
		`{"hook_event_name":"UserPromptSubmit","session_id":"z-1","prompt":"zcode task"}`)
	if code != http.StatusOK {
		t.Fatalf("zcode prompt = %d %s", code, body)
	}
	if snap := e.state(t); len(snap.Sessions) != 2 {
		t.Fatalf("sessions = %+v", snap.Sessions)
	}

	// Simulate ZCode being uninstalled: its config directory disappears.
	if err := os.RemoveAll(filepath.Join(e.dir, "zcode")); err != nil {
		t.Fatal(err)
	}
	snap := e.state(t)
	if len(snap.Sessions) != 1 || snap.Sessions[0].Agent != "codex" {
		t.Fatalf("sessions after uninstall = %+v", snap.Sessions)
	}
	zcode, ok := findClient(snap.Clients, "zcode")
	if !ok || zcode.Installed {
		t.Fatalf("zcode client row = %+v ok=%v", zcode, ok)
	}
	if _, ok := e.st.GetSession("zcode:z-1"); !ok {
		t.Fatal("filtered session was deleted from the store")
	}
	_, listed := callAgentTool(t, e, "list_sessions", nil, map[string]any{})
	rows, _ := listed["sessions"].([]any)
	for _, row := range rows {
		if m, ok := row.(map[string]any); ok && m["client"] == "zcode" {
			t.Fatalf("list_sessions still includes uninstalled zcode: %+v", row)
		}
	}

	// Reinstalling the config directory brings the stored session back.
	if err := os.MkdirAll(filepath.Join(e.dir, "zcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if snap = e.state(t); len(snap.Sessions) != 2 {
		t.Fatalf("sessions after reinstall = %+v", snap.Sessions)
	}
}

func TestHudSnapshotFiltersUninstalledAgent(t *testing.T) {
	e := newTestEnv(t)
	e.st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "c1", Prompt: "codex"})
	e.st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "z1", Prompt: "zcode"})
	if err := os.RemoveAll(filepath.Join(e.dir, "zcode")); err != nil {
		t.Fatal(err)
	}
	snap := e.srv.HudSnapshot()
	if len(snap.Sessions) != 1 || snap.Sessions[0].Agent != "codex" {
		t.Fatalf("hud snapshot sessions = %+v", snap.Sessions)
	}
	if zcode, ok := findClient(snap.Clients, "zcode"); !ok || zcode.Installed {
		t.Fatalf("hud zcode client row = %+v ok=%v", zcode, ok)
	}
}

func TestHudClientsCacheRefreshes(t *testing.T) {
	e := newTestEnv(t)
	base := time.Now()
	if c, ok := findClient(e.srv.hudClients(base), "zcode"); !ok || !c.Installed {
		t.Fatalf("initial zcode row = %+v ok=%v", c, ok)
	}
	if err := os.RemoveAll(filepath.Join(e.dir, "zcode")); err != nil {
		t.Fatal(err)
	}
	if c, _ := findClient(e.srv.hudClients(base.Add(time.Second)), "zcode"); !c.Installed {
		t.Fatalf("cache refreshed before interval: %+v", c)
	}
	at := base.Add(hudClientRefreshInterval)
	deadline := time.Now().Add(3 * time.Second)
	for {
		c, ok := findClient(e.srv.hudClients(at), "zcode")
		if ok && !c.Installed {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("cache did not refresh after interval: %+v", c)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestSSEInitialSnapshot(t *testing.T) {
	e := newTestEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.ts.URL+"/api/events?token="+e.token, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("sse connect: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("sse status=%d type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	reader := bufio.NewReader(resp.Body)
	line, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read event line: %v", err)
	}
	if strings.TrimSpace(line) != "event: state" {
		t.Fatalf("event line = %q", line)
	}
	dataLine, err := reader.ReadString('\n')
	if err != nil {
		t.Fatalf("read data line: %v", err)
	}
	payload := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(dataLine), "data:"))
	var snap model.Snapshot
	if err := json.Unmarshal([]byte(payload), &snap); err != nil {
		t.Fatalf("decode sse payload %q: %v", payload, err)
	}
	if len(snap.Clients) != 10 {
		t.Fatalf("clients = %+v", snap.Clients)
	}
	cancel()
	resp.Body.Close()
}
