package mcp

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orbit/internal/acp"
	"orbit/internal/config"
	"orbit/internal/hooks"
	"orbit/internal/model"
	"orbit/internal/server"
	"orbit/internal/store"
)

type mcpTestEnv struct {
	st  *store.Store
	dir string
}

func newMCPTestEnv(t *testing.T) *mcpTestEnv {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("ORBIT_DATA_DIR", filepath.Join(dir, "data"))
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
	srv := server.New(st, "tok", `C:\fake\orbit.exe`, "test", mgr)
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	if err := config.WriteDaemonInfo(model.DaemonInfo{PID: 123, Port: 1, URL: ts.URL, Token: "tok"}); err != nil {
		t.Fatalf("write daemon info: %v", err)
	}
	for _, agent := range []string{"codex", "zcode", "claude"} {
		if _, err := hooks.Install(agent, `C:\fake\orbit.exe`); err != nil {
			t.Fatalf("install %s hooks: %v", agent, err)
		}
	}
	return &mcpTestEnv{st: st, dir: dir}
}

func runMCP(t *testing.T, client string, lines []string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	code := Run(Options{
		Client:  client,
		Version: "test",
		Stdin:   strings.NewReader(strings.Join(lines, "\n") + "\n"),
		Stdout:  &out,
	})
	if code != 0 {
		t.Fatalf("mcp.Run exit = %d", code)
	}
	var responses []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var resp map[string]any
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			t.Fatalf("non-JSON protocol line %q: %v", line, err)
		}
		responses = append(responses, resp)
	}
	return responses
}

func responseByID(t *testing.T, responses []map[string]any, want float64) map[string]any {
	t.Helper()
	for _, r := range responses {
		if id, ok := r["id"].(float64); ok && id == want {
			return r
		}
	}
	t.Fatalf("response id %v not found in %+v", want, responses)
	return nil
}

func toolText(t *testing.T, resp map[string]any) string {
	t.Helper()
	result, ok := resp["result"].(map[string]any)
	if !ok {
		t.Fatalf("missing result: %+v", resp)
	}
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		t.Fatalf("missing content: %+v", result)
	}
	item := content[0].(map[string]any)
	text, _ := item["text"].(string)
	return text
}

func TestMCPProtocolAndCodexMetaCaller(t *testing.T) {
	env := newMCPTestEnv(t)
	env.st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "c1", Prompt: "codex task"})
	env.st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "z1", Prompt: "zcode task"})

	responses := runMCP(t, "codex", []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_sessions","arguments":{},"_meta":{"threadId":"c1","x-codex-turn-metadata":{"turn_id":"t-1"}}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"send_message","arguments":{"to":"z1","text":"来自 MCP 的消息"},"_meta":{"threadId":"c1"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"get_replies","arguments":{},"_meta":{"threadId":"c1"}}}`,
	})
	if len(responses) != 5 {
		t.Fatalf("responses = %d, want 5: %+v", len(responses), responses)
	}

	init := responseByID(t, responses, 1)["result"].(map[string]any)
	instructions, _ := init["instructions"].(string)
	for _, term := range []string{"address", "<agent>:<sessionId>", "idempotency_key", "cursor", "cancel_task"} {
		if !strings.Contains(instructions, term) {
			t.Errorf("missing tool guidance for %s", term)
		}
	}
	if init["protocolVersion"] != "2025-06-18" {
		t.Fatalf("protocolVersion = %v", init["protocolVersion"])
	}
	info := init["serverInfo"].(map[string]any)
	if info["name"] != "orbit" || info["version"] != "test" {
		t.Fatalf("serverInfo = %+v", info)
	}
	if _, ok := init["capabilities"].(map[string]any)["tools"]; !ok {
		t.Fatalf("capabilities = %+v", init["capabilities"])
	}

	tools := responseByID(t, responses, 2)["result"].(map[string]any)["tools"].([]any)
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	for _, want := range []string{"list_sessions", "send_message", "get_replies", "run_task", "get_task", "cancel_task"} {
		if !names[want] {
			t.Fatalf("tool %s missing from %+v", want, names)
		}
	}

	var listOut struct {
		Sessions []map[string]any `json:"sessions"`
	}
	if err := json.Unmarshal([]byte(toolText(t, responseByID(t, responses, 3))), &listOut); err != nil {
		t.Fatalf("decode list_sessions: %v", err)
	}
	selfFound := false
	for _, row := range listOut.Sessions {
		if row["client"] == "codex" && row["id"] == "codex:c1" && row["address"] == row["id"] &&
			row["key"] == row["id"] && row["sessionId"] == "c1" && row["live"] == true && row["self"] == true {
			selfFound = true
		}
	}
	if !selfFound {
		t.Fatalf("self session not resolved from _meta.threadId: %+v", listOut.Sessions)
	}

	var sendOut map[string]any
	if err := json.Unmarshal([]byte(toolText(t, responseByID(t, responses, 4))), &sendOut); err != nil {
		t.Fatalf("decode send_message: %v", err)
	}
	if sendOut["delivered"] != true {
		t.Fatalf("send_message = %+v", sendOut)
	}
	msgID, _ := sendOut["id"].(string)
	snap := env.st.Snapshot(nil, model.ACPStatus{})
	if len(snap.Messages) == 0 || snap.Messages[0].SessionKey != "zcode:z1" ||
		!strings.Contains(snap.Messages[0].Text, "来自 MCP 的消息") ||
		!strings.Contains(snap.Messages[0].Text, msgID) {
		t.Fatalf("queued message = %+v", snap.Messages)
	}

	var repliesOut struct {
		Messages []map[string]any `json:"messages"`
	}
	if err := json.Unmarshal([]byte(toolText(t, responseByID(t, responses, 5))), &repliesOut); err != nil {
		t.Fatalf("decode get_replies: %v", err)
	}
	if len(repliesOut.Messages) != 1 || repliesOut.Messages[0]["id"] != msgID ||
		repliesOut.Messages[0]["state"] != "waiting" {
		t.Fatalf("get_replies = %+v", repliesOut.Messages)
	}
}

func TestMCPClaudeEnvSession(t *testing.T) {
	env := newMCPTestEnv(t)
	env.st.ApplyHookEvent(model.HookEvent{Agent: "claude", Name: "UserPromptSubmit", SessionID: "claude-1", Prompt: "hi"})
	t.Setenv("CLAUDE_CODE_SESSION_ID", "claude-1")
	responses := runMCP(t, "claude", []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_sessions","arguments":{}}}`,
	})
	text := toolText(t, responses[0])
	var out struct {
		Sessions []map[string]any `json:"sessions"`
	}
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("decode list_sessions: %v", err)
	}
	found := false
	for _, row := range out.Sessions {
		if row["client"] == "claude" && (row["id"] == "claude:claude-1" || row["sessionId"] == "claude-1") && row["self"] == true {
			found = true
		}
	}
	if !found {
		t.Fatalf("claude env session not resolved as self: %+v", out.Sessions)
	}
}

func TestMCPMiniMaxEnvSession(t *testing.T) {
	env := newMCPTestEnv(t)
	env.st.EnsureSession("minimax-code", "acp-env-1", "MiniMax ACP · Test", true)

	// A resumed ACP session receives ORBIT_MCP_SESSION_ID in its MCP env.
	t.Setenv("ORBIT_MCP_SESSION_ID", "acp-env-1")
	responses := runMCP(t, "minimax-code", []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_sessions","arguments":{}}}`,
	})
	var out struct {
		Sessions []map[string]any `json:"sessions"`
	}
	if err := json.Unmarshal([]byte(toolText(t, responses[0])), &out); err != nil {
		t.Fatalf("decode list_sessions: %v", err)
	}
	found := false
	for _, row := range out.Sessions {
		if row["client"] == "minimax-code" && (row["id"] == "minimax-code:acp-env-1" || row["sessionId"] == "acp-env-1") && row["self"] == true {
			found = true
		}
	}
	if !found {
		t.Fatalf("ORBIT_MCP_SESSION_ID session not resolved as self: %+v", out.Sessions)
	}

	// An unknown env id fails closed and does not create a ghost session.
	t.Setenv("ORBIT_MCP_SESSION_ID", "acp-env-ghost")
	responses = runMCP(t, "minimax-code", []string{
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"send_message","arguments":{"to":"acp-env-1","text":"hi"}}}`,
	})
	var refused struct {
		Delivered bool   `json:"delivered"`
		Reason    string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(toolText(t, responses[0])), &refused); err != nil {
		t.Fatalf("decode send_message refusal: %v", err)
	}
	if refused.Delivered || !strings.Contains(refused.Reason, "无法判断") {
		t.Fatalf("unknown env send_message = %+v", refused)
	}
	if _, ok := env.st.GetSession("minimax-code:acp-env-ghost"); ok {
		t.Fatal("unknown env id created a ghost session")
	}
}

func TestMCPDaemonUnavailable(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	responses := runMCP(t, "codex", []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_sessions","arguments":{}}}`,
	})
	init := responseByID(t, responses, 1)["result"].(map[string]any)
	if init["protocolVersion"] != "2024-11-05" {
		t.Fatalf("protocolVersion fallback = %v", init["protocolVersion"])
	}
	errResp := responseByID(t, responses, 2)["result"].(map[string]any)
	if errResp["isError"] != true || !strings.Contains(toolText(t, responseByID(t, responses, 2)), "Orbit 后台未运行") {
		t.Fatalf("daemon unavailable response = %+v", errResp)
	}
}

func TestCallerFromMeta(t *testing.T) {
	cases := []struct {
		name, client string
		meta         map[string]any
		wantClient   string
		wantSID      string
		wantTurn     string
	}{
		{
			name: "turn metadata object", client: "codex",
			meta:       map[string]any{"x-codex-turn-metadata": map[string]any{"thread_id": "t-1", "turn_id": "turn-9"}},
			wantClient: "codex", wantSID: "t-1", wantTurn: "turn-9",
		},
		{
			name: "turn metadata string", client: "codex",
			meta:       map[string]any{"x-codex-turn-metadata": `{"thread_id":"t-2","turn_id":"turn-2"}`},
			wantClient: "codex", wantSID: "t-2", wantTurn: "turn-2",
		},
		{
			name: "openai thread key", client: "codex",
			meta:       map[string]any{"openai/threadId": "t-3"},
			wantClient: "codex", wantSID: "t-3",
		},
		{
			name: "generic thread id uses client flag", client: "zcode",
			meta:       map[string]any{"threadId": "z-1"},
			wantClient: "zcode", wantSID: "z-1",
		},
		{
			name: "generic thread id defaults to codex", client: "",
			meta:       map[string]any{"thread_id": "c-9"},
			wantClient: "codex", wantSID: "c-9",
		},
		{
			name: "no meta", client: "zcode", meta: nil,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, sid, turn := callerFromMeta(tc.meta, tc.client)
			if c != tc.wantClient || sid != tc.wantSID || turn != tc.wantTurn {
				t.Fatalf("callerFromMeta = (%q,%q,%q), want (%q,%q,%q)", c, sid, turn, tc.wantClient, tc.wantSID, tc.wantTurn)
			}
		})
	}
}
