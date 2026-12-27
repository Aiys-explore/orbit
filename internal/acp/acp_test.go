package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/model"
	"orbit/internal/store"
)

func TestConnRequestResponseAndCallbacks(t *testing.T) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()

	notifCh := make(chan string, 1)
	var conn *Conn
	conn = NewConn(c2sW,
		func(method string, params json.RawMessage) (any, *RPCError) {
			if method == "client/ping" {
				return map[string]any{"pong": true}, nil
			}
			return nil, &RPCError{Code: -32601, Message: "no method"}
		},
		func(method string, params json.RawMessage) {
			notifCh <- method
		})
	conn.Start(s2cR)
	defer conn.Close(io.EOF)

	// Both the test goroutine and the fake server goroutine write to the same
	// buffered writer, so every write+flush pair must hold a shared lock.
	// Without it a Flush that has not reset its buffer yet races with the next
	// WriteString and corrupts the buffered JSON line.
	serverOut := bufio.NewWriter(s2cW)
	var serverOutMu sync.Mutex
	writeServer := func(line string) {
		serverOutMu.Lock()
		defer serverOutMu.Unlock()
		_, _ = serverOut.WriteString(line)
		_ = serverOut.Flush()
	}
	serverLines := make(chan string, 4)
	go func() {
		scanner := bufio.NewScanner(c2sR)
		for scanner.Scan() {
			line := scanner.Text()
			var msg rpcMessage
			if err := json.Unmarshal([]byte(line), &msg); err != nil {
				continue
			}
			switch msg.Method {
			case "test/echo":
				writeServer(`{"jsonrpc":"2.0","id":` + string(msg.ID) + `,"result":{"ok":true}}` + "\n")
			case "test/fail":
				writeServer(`{"jsonrpc":"2.0","id":` + string(msg.ID) + `,"error":{"code":-32000,"message":"boom"}}` + "\n")
			case "":
				serverLines <- line
			}
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := conn.Request(ctx, "test/echo", map[string]any{"x": 1})
	if err != nil {
		t.Fatalf("echo request: %v", err)
	}
	if !strings.Contains(string(raw), `"ok":true`) {
		t.Fatalf("echo result = %s", raw)
	}
	if _, err := conn.Request(ctx, "test/fail", nil); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("fail request error = %v", err)
	}

	// Server-initiated request.
	writeServer(`{"jsonrpc":"2.0","id":"srv1","method":"client/ping","params":{"a":1}}` + "\n")
	select {
	case line := <-serverLines:
		if !strings.Contains(line, `"id":"srv1"`) || !strings.Contains(line, `"pong":true`) {
			t.Fatalf("server got response = %s", line)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no response to server request")
	}

	if err := conn.Notify("test/notify", map[string]any{"n": 1}); err != nil {
		t.Fatalf("notify: %v", err)
	}
	writeServer(`{"jsonrpc":"2.0","method":"session/update","params":{"x":1}}` + "\n")
	select {
	case method := <-notifCh:
		if method != "session/update" {
			t.Fatalf("notification method = %q", method)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("notification handler not called")
	}

	conn.Close(errorsNew("closed"))
	if _, err := conn.Request(ctx, "test/echo", nil); err == nil {
		t.Fatal("request after close should fail")
	}
}

func errorsNew(s string) error { return &RPCError{Code: 1, Message: s} }

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("write failed") }

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func TestConnRequestWriteStatus(t *testing.T) {
	conn := NewConn(failingWriter{}, nil, nil)
	if _, written, err := conn.RequestWithWriteStatus(context.Background(), "test/fail-write", nil); err == nil || written {
		t.Fatalf("write failure = written:%v err:%v, want written=false and error", written, err)
	}

	pr, pw := io.Pipe()
	defer pr.Close()
	defer pw.Close()
	go func() { _, _ = io.Copy(io.Discard, pr) }()
	type writeSignal struct {
		once sync.Once
		done chan struct{}
	}
	signal := &writeSignal{done: make(chan struct{})}
	conn2 := NewConn(writerFunc(func(p []byte) (int, error) {
		signal.once.Do(func() { close(signal.done) })
		return pw.Write(p)
	}), nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	type result struct {
		written bool
		err     error
	}
	resCh := make(chan result, 1)
	go func() {
		_, written, err := conn2.RequestWithWriteStatus(ctx, "test/cancel", nil)
		resCh <- result{written: written, err: err}
	}()
	select {
	case <-signal.done:
	case <-time.After(2 * time.Second):
		t.Fatal("request was not written")
	}
	cancel()
	select {
	case got := <-resCh:
		if !got.written || got.err == nil {
			t.Fatalf("canceled after write = written:%v err:%v, want written=true and error", got.written, got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RequestWithWriteStatus did not return after cancel")
	}
}

func hasArg(arg string) bool {
	for _, a := range os.Args[1:] {
		if a == arg {
			return true
		}
	}
	return false
}

// TestACPHelperProcess is the fake ACP server used by TestManagerACPFlow.
func TestACPHelperProcess(t *testing.T) {
	if !hasArg("--helper") {
		return
	}
	helperMain()
	os.Exit(0)
}

func helperSend(out *bufio.Writer, v any) {
	data, _ := json.Marshal(v)
	_, _ = out.Write(data)
	_ = out.WriteByte('\n')
	_ = out.Flush()
}

func appendHelperLog(path string, raw json.RawMessage) {
	if path == "" {
		return
	}
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		_, _ = f.Write(append(bytes.TrimSpace(raw), '\n'))
		_ = f.Close()
	}
}

func helperMain() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 64*1024), 1024*1024)
	out := bufio.NewWriter(os.Stdout)
	var promptID json.RawMessage
	var promptSession string
	sessionCount := 0
	chunk := func(text string) map[string]any {
		return map[string]any{
			"jsonrpc": "2.0",
			"method":  "session/update",
			"params": map[string]any{
				"sessionId": promptSession,
				"update": map[string]any{
					"sessionUpdate": "agent_message_chunk",
					"content":       map[string]any{"type": "text", "text": text},
				},
			},
		}
	}
	for in.Scan() {
		line := bytes.TrimSpace(in.Bytes())
		if len(line) == 0 {
			continue
		}
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if json.Unmarshal(line, &msg) != nil {
			continue
		}
		if msg.Method == "" && len(msg.ID) > 0 {
			if string(bytes.TrimSpace(msg.ID)) == `"srv-perm-1"` {
				var resp struct {
					Outcome struct {
						Outcome  string `json:"outcome"`
						OptionID string `json:"optionId"`
					} `json:"outcome"`
				}
				_ = json.Unmarshal(msg.Result, &resp)
				helperSend(out, chunk("你好，来自模拟 ACP"))
				if resp.Outcome.Outcome == "selected" && resp.Outcome.OptionID == "allow-once" {
					helperSend(out, chunk("审批通过"))
				}
				helperSend(out, map[string]any{
					"jsonrpc": "2.0",
					"id":      promptID,
					"result":  map[string]any{"stopReason": "end_turn"},
				})
			}
			continue
		}
		switch msg.Method {
		case "initialize":
			appendHelperLog(os.Getenv("ACP_TEST_INITIALIZE_LOG"), msg.Params)
			helperSend(out, map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result": map[string]any{
					"protocolVersion":   1,
					"agentCapabilities": map[string]any{"loadSession": false},
					"authMethods":       []any{},
				},
			})
		case "session/new":
			sessionCount++
			if outPath := os.Getenv("ACP_TEST_SESSION_NEW_LOG"); outPath != "" {
				if f, ferr := os.OpenFile(outPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); ferr == nil {
					_, _ = f.Write(append(bytes.TrimSpace(msg.Params), '\n'))
					_ = f.Close()
				}
			}
			helperSend(out, map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result":  map[string]any{"sessionId": fmt.Sprintf("acp-fake-%d", sessionCount)},
			})
		case "session/resume":
			if outPath := os.Getenv("ACP_TEST_RESUME_LOG"); outPath != "" {
				if f, ferr := os.OpenFile(outPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); ferr == nil {
					_, _ = f.Write(append(bytes.TrimSpace(msg.Params), '\n'))
					_ = f.Close()
				}
			}
			var resumeParams struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(msg.Params, &resumeParams)
			if resumeParams.SessionID == "acp-invalid" {
				helperSend(out, map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"error":   map[string]any{"code": -32000, "message": "session not found"},
				})
				continue
			}
			if delay := os.Getenv("ACP_TEST_RESUME_DELAY_MS"); delay != "" {
				if ms, derr := strconv.Atoi(delay); derr == nil && ms > 0 {
					time.Sleep(time.Duration(ms) * time.Millisecond)
				}
			}
			helperSend(out, map[string]any{
				"jsonrpc": "2.0",
				"id":      msg.ID,
				"result": map[string]any{
					"modes": map[string]any{"currentModeId": "default", "availableModes": []any{}},
				},
			})
		case "session/prompt":
			promptID = msg.ID
			var params struct {
				SessionID string `json:"sessionId"`
			}
			_ = json.Unmarshal(msg.Params, &params)
			promptSession = params.SessionID
			appendHelperLog(os.Getenv("ACP_TEST_PROMPT_LOG"), msg.Params)
			switch os.Getenv("ACP_TEST_PROMPT_MODE") {
			case "hang":
				continue
			case "delay":
				ms := 400
				if raw := os.Getenv("ACP_TEST_PROMPT_DELAY_MS"); raw != "" {
					if v, derr := strconv.Atoi(raw); derr == nil && v >= 0 {
						ms = v
					}
				}
				time.Sleep(time.Duration(ms) * time.Millisecond)
				helperSend(out, map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"result":  map[string]any{"stopReason": "end_turn"},
				})
				continue
			case "error":
				helperSend(out, map[string]any{
					"jsonrpc": "2.0",
					"id":      msg.ID,
					"error":   map[string]any{"code": -32000, "message": "fake prompt failure"},
				})
				continue
			case "exit":
				if signal := os.Getenv("ACP_TEST_PROMPT_EXIT_SIGNAL"); signal != "" {
					deadline := time.Now().Add(5 * time.Second)
					for time.Now().Before(deadline) {
						if _, statErr := os.Stat(signal); statErr == nil {
							break
						}
						time.Sleep(5 * time.Millisecond)
					}
				} else if raw := os.Getenv("ACP_TEST_PROMPT_EXIT_MS"); raw != "" {
					if ms, derr := strconv.Atoi(raw); derr == nil && ms > 0 {
						time.Sleep(time.Duration(ms) * time.Millisecond)
					}
				}
				os.Exit(0)
			}
			helperSend(out, map[string]any{
				"jsonrpc": "2.0",
				"method":  "session/update",
				"params": map[string]any{
					"sessionId": promptSession,
					"update": map[string]any{
						"sessionUpdate": "tool_call",
						"title":         "运行命令",
						"name":          "bash",
						"toolCallId":    "tc-1",
						"status":        "pending",
						"rawInput":      map[string]any{"command": "echo hi"},
					},
				},
			})
			helperSend(out, map[string]any{
				"jsonrpc": "2.0",
				"id":      "srv-perm-1",
				"method":  "session/request_permission",
				"params": map[string]any{
					"sessionId": promptSession,
					"toolCall": map[string]any{
						"toolCallId": "tc-1",
						"title":      "运行命令",
						"name":       "bash",
						"kind":       "execute",
						"rawInput":   map[string]any{"command": "echo hi"},
					},
					"options": []any{
						map[string]any{"optionId": "allow-once", "name": "Allow once", "kind": "allow_once"},
						map[string]any{"optionId": "deny", "name": "Deny", "kind": "reject_once"},
					},
				},
			})
		}
	}
}

func TestManagerStartAdvertisesOrbitMCPServer(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	newLog := filepath.Join(t.TempDir(), "session-new.jsonl")
	t.Setenv("ACP_TEST_SESSION_NEW_LOG", newLog)
	initLog := filepath.Join(t.TempDir(), "initialize.jsonl")
	t.Setenv("ACP_TEST_INITIALIZE_LOG", initLog)
	fields := []string{exe, "-test.run=^TestACPHelperProcess$", "--", "--helper"}

	st := store.New(filepath.Join(t.TempDir(), "state.json"))
	mgr := NewManager(st)
	mgr.SetMCPExe(`C:\Program Files\Orbit\orbit.exe`)
	defer mgr.Stop()

	mgr.SetVersion("test-rc9")
	first, err := mgr.Start(t.TempDir(), fields)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	second, err := mgr.Start(t.TempDir(), fields)
	if err != nil || first == second {
		t.Fatalf("second Start: %v", err)
	}
	initData, err := os.ReadFile(initLog)
	var init struct {
		ClientInfo struct{ Name, Version string }
	}
	if err != nil || json.Unmarshal(initData, &init) != nil || init.ClientInfo.Name != "orbit" || init.ClientInfo.Version != "test-rc9" {
		t.Fatal("initialize did not use the configured Orbit version")
	}
	data, err := os.ReadFile(newLog)
	if err != nil {
		t.Fatalf("read session/new log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("session/new calls = %d", len(lines))
	}
	var aliases []string
	for i, key := range []string{first, second} {
		var params struct {
			Cwd        string `json:"cwd"`
			McpServers []struct {
				Name    string                         `json:"name"`
				Command string                         `json:"command"`
				Args    []string                       `json:"args"`
				Env     []struct{ Name, Value string } `json:"env"`
			} `json:"mcpServers"`
		}
		if err := json.Unmarshal([]byte(lines[i]), &params); err != nil {
			t.Fatalf("decode session/new: %v", err)
		}
		if len(params.McpServers) != 1 {
			t.Fatalf("mcpServers = %+v", params.McpServers)
		}
		server := params.McpServers[0]
		if server.Name != "orbit" || server.Command != `C:\Program Files\Orbit\orbit.exe` ||
			len(server.Args) != 2 || server.Args[0] != "mcp" || server.Args[1] != "--client=minimax-code" ||
			len(server.Env) != 1 || server.Env[0].Name != "ORBIT_MCP_SESSION_ID" || !strings.HasPrefix(server.Env[0].Value, "orbit-acp:") {
			t.Fatal("invalid ACP MCP declaration")
		}
		alias := server.Env[0].Value
		if got, ok := mgr.ResolveAlias(alias); !ok || got != key {
			t.Fatal("alias did not resolve to its own session")
		}
		aliases = append(aliases, alias)
	}
	if _, ok := mgr.ResolveAlias("orbit-acp:unknown"); ok {
		t.Fatal("unknown alias resolved")
	}
	mgr.Stop()
	for _, alias := range aliases {
		if _, ok := mgr.ResolveAlias(alias); ok {
			t.Fatal("stopped alias remained valid")
		}
	}
}

func TestManagerResumeKeepsExistingSession(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fields := []string{exe, "-test.run=^TestACPHelperProcess$", "--", "--helper"}
	cwd := t.TempDir()
	newLog := filepath.Join(t.TempDir(), "session-new.jsonl")
	resumeLog := filepath.Join(t.TempDir(), "session-resume.jsonl")
	t.Setenv("ACP_TEST_SESSION_NEW_LOG", newLog)
	t.Setenv("ACP_TEST_RESUME_LOG", resumeLog)

	st := store.New(filepath.Join(t.TempDir(), "state.json"))
	key := st.EnsureSession("minimax-code", "acp-existing-1", "MiniMax ACP · Orbit", true)
	st.UpdateSession(key, func(s *model.Session) {
		s.Status = model.StatusIdle
		s.CWD = cwd
		s.LastMessage = "原有消息"
		s.HookPIDs = []int{111, 222}
	})
	mgr := NewManager(st)
	mgr.SetMCPExe(`C:\Program Files\Orbit\orbit.exe`)
	defer mgr.Stop()

	if _, err := mgr.Resume(" ", cwd, fields); err == nil {
		t.Fatal("Resume with empty id should fail")
	}
	got, err := mgr.Resume("acp-existing-1", cwd, fields)
	if err != nil {
		t.Fatalf("Resume: %v", err)
	}
	if got != key {
		t.Fatalf("key = %q want %q", got, key)
	}
	sess, ok := st.GetSession(key)
	if !ok || !sess.ACPManaged || sess.Status != model.StatusIdle || sess.CWD != cwd || sess.LastMessage != "原有消息" {
		t.Fatalf("session after resume = %+v ok=%v", sess, ok)
	}
	if len(sess.HookPIDs) != 0 {
		t.Fatalf("stale hook pids after resume = %+v", sess.HookPIDs)
	}
	status := mgr.Status(fields)
	if !status.Running || status.Sessions != 1 || status.Error != "" {
		t.Fatalf("status = %+v", status)
	}
	// Resuming again reuses the attached session and sends no second request.
	if again, err := mgr.Resume("acp-existing-1", cwd, fields); err != nil || again != key {
		t.Fatalf("second Resume = %q err=%v", again, err)
	}
	if _, err := os.Stat(newLog); !os.IsNotExist(err) {
		t.Fatalf("resume should not call session/new: %v", err)
	}
	data, err := os.ReadFile(resumeLog)
	if err != nil {
		t.Fatalf("read resume log: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 1 {
		t.Fatalf("session/resume calls = %d: %s", len(lines), data)
	}
	var params struct {
		SessionID  string `json:"sessionId"`
		Cwd        string `json:"cwd"`
		McpServers []struct {
			Name    string `json:"name"`
			Command string `json:"command"`
			Env     []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &params); err != nil {
		t.Fatalf("decode resume params %q: %v", lines[0], err)
	}
	if params.SessionID != "acp-existing-1" || params.Cwd != cwd || len(params.McpServers) != 1 ||
		params.McpServers[0].Name != "orbit" || params.McpServers[0].Command != `C:\Program Files\Orbit\orbit.exe` {
		t.Fatalf("resume params = %+v", params)
	}
	if env := params.McpServers[0].Env; len(env) != 1 || env[0].Name != "ORBIT_MCP_SESSION_ID" || env[0].Value != "acp-existing-1" {
		t.Fatalf("resume mcp env = %+v", env)
	}
}

func TestManagerResumeClearsStaleChainBeforeRequestKeepsNewChain(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fields := []string{exe, "-test.run=^TestACPHelperProcess$", "--", "--helper"}
	cwd := t.TempDir()
	resumeLog := filepath.Join(t.TempDir(), "session-resume.jsonl")
	t.Setenv("ACP_TEST_RESUME_LOG", resumeLog)
	t.Setenv("ACP_TEST_RESUME_DELAY_MS", "250")

	st := store.New(filepath.Join(t.TempDir(), "state.json"))
	key := st.EnsureSession("minimax-code", "acp-race-1", "MiniMax ACP · Orbit", true)
	st.UpdateSession(key, func(s *model.Session) { s.HookPIDs = []int{111, 222} })
	mgr := NewManager(st)
	defer mgr.Stop()

	type resumeResult struct {
		key string
		err error
	}
	done := make(chan resumeResult, 1)
	go func() {
		got, err := mgr.Resume("acp-race-1", cwd, fields)
		done <- resumeResult{got, err}
	}()

	deadline := time.Now().Add(5 * time.Second)
	for {
		if data, rerr := os.ReadFile(resumeLog); rerr == nil && strings.Contains(string(data), "acp-race-1") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("session/resume request was not observed")
		}
		time.Sleep(10 * time.Millisecond)
	}
	sess, _ := st.GetSession(key)
	if len(sess.HookPIDs) != 0 {
		t.Fatalf("stale hook pids should be cleared before session/resume: %+v", sess.HookPIDs)
	}
	// Simulate a hook arriving while session/resume is still in flight.
	st.UpdateSession(key, func(s *model.Session) { s.HookPIDs = []int{4321, 8765} })

	select {
	case res := <-done:
		if res.err != nil || res.key != key {
			t.Fatalf("Resume = %q err=%v", res.key, res.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Resume did not finish")
	}
	sess, _ = st.GetSession(key)
	if len(sess.HookPIDs) != 2 || sess.HookPIDs[0] != 4321 || sess.HookPIDs[1] != 8765 {
		t.Fatalf("new hook chain recorded during resume was lost: %+v", sess.HookPIDs)
	}
}

func TestManagerResumeInvalidSessionDoesNotAttach(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fields := []string{exe, "-test.run=^TestACPHelperProcess$", "--", "--helper"}
	cwd := t.TempDir()
	st := store.New(filepath.Join(t.TempDir(), "state.json"))
	mgr := NewManager(st)
	defer mgr.Stop()

	if _, err := mgr.Resume("acp-invalid", cwd, fields); err == nil || !strings.Contains(err.Error(), "session/resume 失败") {
		t.Fatalf("Resume invalid error = %v", err)
	}
	if status := mgr.Status(fields); status.Sessions != 0 {
		t.Fatalf("invalid resume attached sessions: %+v", status)
	}
	if _, ok := st.GetSession("minimax-code:acp-invalid"); ok {
		t.Fatal("invalid resume created a session entry")
	}
}

func TestManagerACPFlow(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fields := []string{exe, "-test.run=^TestACPHelperProcess$", "--", "--helper"}
	cwd := t.TempDir()

	st := store.New(filepath.Join(t.TempDir(), "state.json"))
	mgr := NewManager(st)
	defer mgr.Stop()

	if status := mgr.Status([]string{"definitely-missing-acp-xyz", "acp"}); status.Available || status.Hint == "" {
		t.Fatalf("missing command status = %+v", status)
	}
	if _, err := mgr.Start(filepath.Join(t.TempDir(), "missing"), fields); err == nil || !strings.Contains(err.Error(), "工作目录不存在") {
		t.Fatalf("bad cwd error = %v", err)
	}

	key, err := mgr.Start(cwd, fields)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if key != "minimax-code:acp-fake-1" {
		t.Fatalf("session key = %q", key)
	}
	sess, ok := st.GetSession(key)
	if !ok || !sess.ACPManaged || sess.Status != model.StatusIdle || sess.CWD != cwd {
		t.Fatalf("session after start = %+v ok=%v", sess, ok)
	}
	status := mgr.Status(fields)
	if !status.Available || !status.Running || status.Sessions != 1 || status.Error != "" {
		t.Fatalf("status = %+v", status)
	}

	// A second Start reuses the process and creates another session.
	key2, err := mgr.Start(cwd, fields)
	if err != nil {
		t.Fatalf("second Start: %v", err)
	}
	if key2 != "minimax-code:acp-fake-2" {
		t.Fatalf("second key = %q", key2)
	}
	if status := mgr.Status(fields); status.Sessions != 2 {
		t.Fatalf("sessions after second start = %d", status.Sessions)
	}

	msg := st.AddMessage(model.Message{Agent: "minimax-code", SessionKey: key, SessionID: "acp-fake-1", Text: "执行一下"})
	if err := mgr.SendPrompt(key, msg.ID, msg.Text); err != nil {
		t.Fatalf("SendPrompt: %v", err)
	}

	var approval model.Approval
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snap := st.Snapshot(nil, model.ACPStatus{})
		if len(snap.Approvals) > 0 {
			approval = snap.Approvals[0]
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if approval.ID == "" {
		t.Fatal("ACP permission request never appeared")
	}
	if !approval.Resolvable || approval.ToolName != "bash" || approval.RequestID != "tc-1" || len(approval.Options) != 2 {
		t.Fatalf("approval = %+v", approval)
	}
	if approval.Description != "运行命令" || !strings.Contains(string(approval.ToolInput), "echo hi") {
		t.Fatalf("approval details = %+v", approval)
	}
	if sess, _ := st.GetSession(key); sess.Status != model.StatusWaitingApproval {
		t.Fatalf("status while waiting = %q", sess.Status)
	}

	if _, err := st.ResolveApproval(approval.ID, "allow-once", ""); err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}

	deadline = time.Now().Add(5 * time.Second)
	var finalSess model.Session
	var finalMsg model.Message
	for time.Now().Before(deadline) {
		snap := st.Snapshot(nil, model.ACPStatus{})
		finalSess, _ = st.GetSession(key)
		finalMsg = snap.Messages[len(snap.Messages)-1]
		if finalSess.Status == model.StatusIdle && strings.Contains(finalSess.LastMessage, "审批通过") &&
			finalMsg.Status == "delivered" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if finalSess.Status != model.StatusIdle || finalSess.CurrentTool != "" {
		t.Fatalf("final session = %+v", finalSess)
	}
	if !strings.Contains(finalSess.LastMessage, "你好，来自模拟 ACP") || !strings.Contains(finalSess.LastMessage, "审批通过") {
		t.Fatalf("last message = %q", finalSess.LastMessage)
	}
	if finalMsg.Status != "delivered" || finalMsg.Delivery != "acp:prompt" {
		t.Fatalf("final message = %+v", finalMsg)
	}

	st.UpdateSession(key, func(s *model.Session) { s.HookPIDs = []int{777} })
	mgr.Stop()
	if status := mgr.Status(fields); status.Running || status.Sessions != 0 {
		t.Fatalf("status after stop = %+v", status)
	}
	sess, _ = st.GetSession(key)
	if sess.Status != model.StatusIdle || sess.LastMessage != "ACP 会话已停止" {
		t.Fatalf("session after stop = %+v", sess)
	}
	if len(sess.HookPIDs) != 0 {
		t.Fatalf("hook pids after ACP stop = %+v", sess.HookPIDs)
	}
	if err := mgr.SendPrompt(key, "msg-x", "hi"); err == nil {
		t.Fatal("SendPrompt after stop should fail")
	}
}

func newFakeACPManager(t *testing.T) (*store.Store, *Manager, string, []string) {
	t.Helper()
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fields := []string{exe, "-test.run=^TestACPHelperProcess$", "--", "--helper"}
	st := store.New(filepath.Join(t.TempDir(), "state.json"))
	mgr := NewManager(st)
	t.Cleanup(mgr.Stop)
	key, err := mgr.Start(t.TempDir(), fields)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	return st, mgr, key, fields
}

func waitPromptLog(t *testing.T, path, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if data, err := os.ReadFile(path); err == nil && strings.Contains(string(data), want) {
			return
		}
		if time.Now().After(deadline) {
			data, _ := os.ReadFile(path)
			t.Fatalf("prompt log %s missing %q; got %q", path, want, string(data))
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func waitACPMessageStatus(t *testing.T, st *store.Store, id, want string) model.Message {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last model.Message
	for {
		snap := st.Snapshot(nil, model.ACPStatus{})
		for _, m := range snap.Messages {
			if m.ID == id {
				last = m
				if m.Status == want {
					return m
				}
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("message %s status = %q error=%q, want %q", id, last.Status, last.Error, want)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitACPSessionState(t *testing.T, st *store.Store, key, desc string, fn func(model.Session) bool) model.Session {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last model.Session
	for {
		sess, ok := st.GetSession(key)
		if ok {
			last = sess
			if fn(sess) {
				return sess
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("session %s did not reach %s: %+v", key, desc, last)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestManagerPromptStaysDeliveringUntilResponse(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "prompt.log")
	t.Setenv("ACP_TEST_PROMPT_LOG", logPath)
	t.Setenv("ACP_TEST_PROMPT_MODE", "delay")
	t.Setenv("ACP_TEST_PROMPT_DELAY_MS", "600")
	st, mgr, key, _ := newFakeACPManager(t)

	msg := st.AddMessage(model.Message{
		Agent: "minimax-code", SessionKey: key, SessionID: "acp-fake-1", Text: "slow prompt",
	})
	if err := mgr.SendPrompt(key, msg.ID, msg.Text); err != nil {
		t.Fatalf("SendPrompt: %v", err)
	}
	waitPromptLog(t, logPath, "slow prompt")
	if got := st.DeliveryStatus(msg.ID); got != "delivering" {
		t.Fatalf("status while prompt in flight = %q, want delivering", got)
	}
	final := waitACPMessageStatus(t, st, msg.ID, "delivered")
	if final.Delivery != "acp:prompt" || final.Error != "" {
		t.Fatalf("final message = %+v", final)
	}
	waitACPSessionState(t, st, key, "idle after prompt", func(sess model.Session) bool {
		return sess.Status == model.StatusIdle && sess.CurrentTool == ""
	})
}

func TestManagerPromptErrorMarksFailed(t *testing.T) {
	t.Setenv("ACP_TEST_PROMPT_MODE", "error")
	st, mgr, key, _ := newFakeACPManager(t)

	msg := st.AddMessage(model.Message{
		Agent: "minimax-code", SessionKey: key, SessionID: "acp-fake-1", Text: "bad prompt",
	})
	if err := mgr.SendPrompt(key, msg.ID, msg.Text); err != nil {
		t.Fatalf("SendPrompt: %v", err)
	}
	final := waitACPMessageStatus(t, st, msg.ID, "failed")
	if final.Delivery != "acp:prompt" || !strings.Contains(final.Error, "fake prompt failure") {
		t.Fatalf("failed message = %+v", final)
	}
	waitACPSessionState(t, st, key, "error session", func(sess model.Session) bool {
		return sess.Status == model.StatusError && strings.Contains(sess.LastMessage, "ACP 发送失败")
	})
}

func TestManagerProcessExitFailsDeliveringAndQueuedMessages(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "prompt.log")
	signalPath := filepath.Join(t.TempDir(), "exit.signal")
	t.Setenv("ACP_TEST_PROMPT_LOG", logPath)
	t.Setenv("ACP_TEST_PROMPT_MODE", "exit")
	t.Setenv("ACP_TEST_PROMPT_EXIT_SIGNAL", signalPath)
	st, mgr, key, fields := newFakeACPManager(t)

	first := st.AddMessage(model.Message{
		Agent: "minimax-code", SessionKey: key, SessionID: "acp-fake-1", Text: "in flight prompt",
	})
	if err := mgr.SendPrompt(key, first.ID, first.Text); err != nil {
		t.Fatalf("SendPrompt first: %v", err)
	}
	waitPromptLog(t, logPath, "in flight prompt")
	second := st.AddMessage(model.Message{
		Agent: "minimax-code", SessionKey: key, SessionID: "acp-fake-1", Text: "queued prompt",
	})
	if err := mgr.SendPrompt(key, second.ID, second.Text); err != nil {
		t.Fatalf("SendPrompt second: %v", err)
	}
	if err := os.WriteFile(signalPath, []byte("exit"), 0o600); err != nil {
		t.Fatal(err)
	}

	firstFinal := waitACPMessageStatus(t, st, first.ID, "failed")
	secondFinal := waitACPMessageStatus(t, st, second.ID, "failed")
	if firstFinal.Delivery != "acp:prompt" || !strings.Contains(firstFinal.Error, "投递结果未确认") {
		t.Fatalf("in-flight message = %+v", firstFinal)
	}
	if secondFinal.Delivery != "acp:prompt" || !strings.Contains(secondFinal.Error, "消息未发送") {
		t.Fatalf("queued message = %+v", secondFinal)
	}
	waitACPSessionState(t, st, key, "ACP exit", func(sess model.Session) bool {
		return sess.Status == model.StatusIdle && sess.LastMessage == "ACP 进程已结束"
	})
	deadline := time.Now().Add(5 * time.Second)
	for mgr.Status(fields).Sessions != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("sessions after exit = %+v", mgr.Status(fields))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestManagerPromptQueueFull(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "prompt.log")
	t.Setenv("ACP_TEST_PROMPT_LOG", logPath)
	t.Setenv("ACP_TEST_PROMPT_MODE", "hang")
	st, mgr, key, _ := newFakeACPManager(t)

	first := st.AddMessage(model.Message{
		Agent: "minimax-code", SessionKey: key, SessionID: "acp-fake-1", Text: "blocking prompt",
	})
	if err := mgr.SendPrompt(key, first.ID, first.Text); err != nil {
		t.Fatalf("SendPrompt first: %v", err)
	}
	waitPromptLog(t, logPath, "blocking prompt")
	for i := 0; i < 32; i++ {
		msg := st.AddMessage(model.Message{
			Agent: "minimax-code", SessionKey: key, SessionID: "acp-fake-1",
			Text: fmt.Sprintf("queued-%d", i),
		})
		if err := mgr.SendPrompt(key, msg.ID, msg.Text); err != nil {
			t.Fatalf("queue slot %d: %v", i, err)
		}
	}
	extra := st.AddMessage(model.Message{
		Agent: "minimax-code", SessionKey: key, SessionID: "acp-fake-1", Text: "overflow prompt",
	})
	if err := mgr.SendPrompt(key, extra.ID, extra.Text); err == nil || !strings.Contains(err.Error(), "队列已满") {
		t.Fatalf("overflow SendPrompt error = %v, want queue full", err)
	}
	if got := st.DeliveryStatus(first.ID); got != "delivering" {
		t.Fatalf("blocking prompt status = %q, want delivering", got)
	}
	overflow := waitACPMessageStatus(t, st, extra.ID, "failed")
	if overflow.Delivery != "acp:prompt" || !strings.Contains(overflow.Error, "队列已满") {
		t.Fatalf("overflow message = %+v, want failed with queue-full reason", overflow)
	}
}
