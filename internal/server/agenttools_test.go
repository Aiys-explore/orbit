package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/acp"
	"orbit/internal/hooks"
	"orbit/internal/model"
	"orbit/internal/store"
)

func hookCallWithChain(t *testing.T, e *testEnv, agent, payload, chain string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, e.ts.URL+"/api/hooks/"+agent, strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Orbit-Token", e.token)
	if chain != "" {
		req.Header.Set("X-Orbit-Process-Chain", chain)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	data := make([]byte, 0, 1024)
	buf := make([]byte, 1024)
	for {
		n, rerr := resp.Body.Read(buf)
		data = append(data, buf[:n]...)
		if rerr != nil {
			break
		}
	}
	return resp.StatusCode, string(data)
}

func callAgentTool(t *testing.T, e *testEnv, name string, caller, args map[string]any) (int, map[string]any) {
	t.Helper()
	body := map[string]any{"arguments": args}
	if caller != nil {
		body["caller"] = caller
	}
	code, raw := e.do(t, http.MethodPost, "/api/agent-tools/"+name, body)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode %s response %q: %v", name, raw, err)
	}
	return code, out
}

func installAgentHooks(t *testing.T, e *testEnv, agents ...string) {
	t.Helper()
	for _, agent := range agents {
		if _, err := hooks.Install(agent, e.srv.Exe); err != nil {
			t.Fatalf("install %s hooks: %v", agent, err)
		}
	}
}

func TestAgentListSessionsAndCallerResolution(t *testing.T) {
	e := newTestEnv(t)
	installAgentHooks(t, e, "codex", "zcode")

	if code, body := hookCallWithChain(t, e, "codex",
		`{"hook_event_name":"UserPromptSubmit","session_id":"c1","prompt":"codex task","cwd":"C:\\work\\a"}`, "500,400"); code != 200 {
		t.Fatalf("codex prompt = %d %s", code, body)
	}
	if code, body := hookCallWithChain(t, e, "zcode",
		`{"hook_event_name":"UserPromptSubmit","session_id":"z1","prompt":"zcode task"}`, "700"); code != 200 {
		t.Fatalf("zcode prompt = %d %s", code, body)
	}

	_, out := callAgentTool(t, e, "list_sessions", map[string]any{"client": "codex", "metaSessionId": "c1"}, map[string]any{})
	rows, _ := out["sessions"].([]any)
	if len(rows) != 2 {
		t.Fatalf("list_sessions rows = %+v", out)
	}
	var sawCodex, sawZCode bool
	for _, r := range rows {
		row := r.(map[string]any)
		switch row["client"] {
		case "codex":
			sawCodex = true
			if row["id"] != "codex:c1" || row["sessionId"] != "c1" || row["self"] != true || row["state"] != "running" || row["reachable"] != true || row["live"] != true {
				t.Fatalf("codex row = %+v", row)
			}
			if !strings.Contains(row["reason"].(string), "Stop hook") {
				t.Fatalf("codex reason = %v", row["reason"])
			}
		case "zcode":
			sawZCode = true
			if row["id"] != "zcode:z1" || row["sessionId"] != "z1" || row["self"] != false || row["state"] != "running" || row["reachable"] != true || row["live"] != true {
				t.Fatalf("zcode row = %+v", row)
			}
		}
	}
	if !sawCodex || !sawZCode {
		t.Fatalf("missing sessions in %+v", rows)
	}

	// Process-chain caller resolution for ZCode (no _meta thread id).
	_, out = callAgentTool(t, e, "list_sessions", map[string]any{"client": "zcode", "ancestors": []int{999, 700, 1}}, map[string]any{})
	for _, r := range out["sessions"].([]any) {
		row := r.(map[string]any)
		if row["client"] == "zcode" && row["self"] != true {
			t.Fatalf("zcode should resolve self via process chain: %+v", row)
		}
		if row["client"] == "codex" && row["self"] != false {
			t.Fatalf("codex should not be self for zcode: %+v", row)
		}
	}

	// Idle ZCode is reachable=null (only at next turn end), self is false without caller.
	if code, body := hookCallWithChain(t, e, "zcode", `{"hook_event_name":"Stop","session_id":"z1"}`, "700"); code != 200 {
		t.Fatalf("zcode stop = %d %s", code, body)
	}
	_, out = callAgentTool(t, e, "list_sessions", nil, map[string]any{})
	for _, r := range out["sessions"].([]any) {
		row := r.(map[string]any)
		if row["client"] == "zcode" {
			if row["reachable"] != nil || row["self"] != false {
				t.Fatalf("idle zcode row = %+v", row)
			}
			if !strings.Contains(row["reason"].(string), "下一回合") {
				t.Fatalf("idle zcode reason = %v", row["reason"])
			}
		}
	}

	// MiniMax hooks-only sessions cannot receive messages.
	if code, body := hookCallWithChain(t, e, "minimax-code", `{"hook_event_name":"UserPromptSubmit","session_id":"m1","prompt":"mm"}`, ""); code != 200 {
		t.Fatalf("minimax prompt = %d %s", code, body)
	}
	_, out = callAgentTool(t, e, "list_sessions", map[string]any{"client": "codex", "metaSessionId": "c1"}, map[string]any{})
	foundMM := false
	for _, r := range out["sessions"].([]any) {
		row := r.(map[string]any)
		if row["client"] == "minimax-code" {
			foundMM = true
			if row["reachable"] != false || !strings.Contains(row["reason"].(string), "MiniMax") {
				t.Fatalf("minimax row = %+v", row)
			}
		}
	}
	if !foundMM {
		t.Fatal("minimax session missing")
	}
}

func TestACPMiniMaxHooksRecordChainForMCPCaller(t *testing.T) {
	e := newTestEnv(t)
	key := e.st.EnsureSession("minimax-code", "acp-m1", "MiniMax ACP · Test", true)

	// The ACP runtime also fires user hooks. They must stay ignored for
	// session state, but their process chain is kept so the session's Orbit
	// MCP server can be attributed to this ACP session.
	code, body := hookCallWithChain(t, e, "minimax-code",
		`{"hook_event_name":"PreToolUse","session_id":"acp-m1","tool_name":"bash","tool_input":{"command":"echo hi"}}`, "900,800,700")
	if code != 200 {
		t.Fatalf("acp duplicate hook = %d %s", code, body)
	}
	sess, ok := e.st.GetSession(key)
	if !ok {
		t.Fatal("acp session missing")
	}
	if len(sess.HookPIDs) != 3 || sess.HookPIDs[0] != 900 || sess.HookPIDs[1] != 800 || sess.HookPIDs[2] != 700 {
		t.Fatalf("hook pids = %+v", sess.HookPIDs)
	}
	if sess.Status != "idle" || sess.LastEvent == "PreToolUse" {
		t.Fatalf("duplicate hook should not mutate acp session: %+v", sess)
	}

	_, out := callAgentTool(t, e, "list_sessions", map[string]any{"client": "minimax-code", "ancestors": []int{800, 700}}, map[string]any{})
	found := false
	for _, r := range out["sessions"].([]any) {
		row := r.(map[string]any)
		if row["client"] == "minimax-code" && row["sessionId"] == "acp-m1" {
			found = true
			if row["self"] != true {
				t.Fatalf("acp session should resolve self via process chain: %+v", row)
			}
		}
	}
	if !found {
		t.Fatalf("acp session missing: %+v", out)
	}
	if got := replyToolName("minimax-code"); got != "mcp__orbit__send_message" {
		t.Fatalf("minimax reply tool = %q", got)
	}
	if got := replyToolName("codex"); got != "mcp__orbit__send_message" {
		t.Fatalf("codex reply tool = %q", got)
	}
}

func agentSessionIsSelf(out map[string]any, client, id string) bool {
	rows, _ := out["sessions"].([]any)
	for _, r := range rows {
		row, ok := r.(map[string]any)
		if ok && row["client"] == client && (row["id"] == id || row["sessionId"] == id || row["key"] == client+":"+id) && row["self"] == true {
			return true
		}
	}
	return false
}

func TestACPMiniMaxIdentityAfterReloadAndFailClosed(t *testing.T) {
	e := newTestEnv(t)
	key := e.st.EnsureSession("minimax-code", "acp-m1", "MiniMax ACP · Test", true)
	e.st.UpdateSession(key, func(s *model.Session) { s.HookPIDs = []int{9999} })

	// Reloading the persisted store clears in-memory hook process chains.
	reloaded := store.New(filepath.Join(e.dir, "state.json"))
	sess, ok := reloaded.GetSession(key)
	if !ok || len(sess.HookPIDs) != 0 {
		t.Fatalf("reloaded session = %+v ok=%v", sess, ok)
	}
	srv := New(reloaded, e.token, `C:\fake\orbit.exe`, "test", acp.NewManager(reloaded))
	ts := httptest.NewServer(srv)
	defer ts.Close()
	env := &testEnv{srv: srv, st: reloaded, ts: ts, dir: e.dir, token: e.token}

	// A stale chain from before the restart must not attribute the caller.
	_, out := callAgentTool(t, env, "send_message", map[string]any{"client": "minimax-code", "ancestors": []int{9999}}, map[string]any{"to": "acp-m1", "text": "hi"})
	reason, _ := out["reason"].(string)
	if out["delivered"] != false || !strings.Contains(reason, "无法判断") {
		t.Fatalf("stale chain send_message = %+v", out)
	}

	// The session-scoped env injected on resume identifies the ACP session
	// even while HookPIDs are empty.
	_, out = callAgentTool(t, env, "list_sessions", map[string]any{"client": "minimax-code", "envSessionId": "acp-m1"}, map[string]any{})
	if !agentSessionIsSelf(out, "minimax-code", "acp-m1") {
		t.Fatalf("envSessionId did not resolve ACP session as self: %+v", out)
	}

	// An unknown env id is refused and must not create a ghost session.
	_, out = callAgentTool(t, env, "send_message", map[string]any{"client": "minimax-code", "envSessionId": "ghost-1"}, map[string]any{"to": "acp-m1", "text": "hi"})
	reason, _ = out["reason"].(string)
	if out["delivered"] != false || !strings.Contains(reason, "无法判断") {
		t.Fatalf("unknown env send_message = %+v", out)
	}
	if _, ok := reloaded.GetSession("minimax-code:ghost-1"); ok {
		t.Fatal("unknown env id created a ghost session")
	}

	// Two ACP sessions sharing the same hook chain are ambiguous; refuse
	// instead of guessing which one is the caller.
	reloaded.EnsureSession("minimax-code", "acp-m2", "MiniMax ACP · Test 2", true)
	for _, id := range []string{"acp-m1", "acp-m2"} {
		payload := `{"hook_event_name":"PreToolUse","session_id":"` + id + `","tool_name":"bash","tool_input":{}}`
		if code, body := hookCallWithChain(t, env, "minimax-code", payload, "777,666"); code != 200 {
			t.Fatalf("acp duplicate hook = %d %s", code, body)
		}
	}
	_, out = callAgentTool(t, env, "send_message", map[string]any{"client": "minimax-code", "ancestors": []int{777}}, map[string]any{"to": "acp-m2", "text": "hi"})
	reason, _ = out["reason"].(string)
	if out["delivered"] != false || !strings.Contains(reason, "无法判断") {
		t.Fatalf("ambiguous chain send_message = %+v", out)
	}

	// Explicit env identity remains authoritative when the chain is ambiguous.
	_, out = callAgentTool(t, env, "list_sessions", map[string]any{"client": "minimax-code", "envSessionId": "acp-m1", "ancestors": []int{777}}, map[string]any{})
	if !agentSessionIsSelf(out, "minimax-code", "acp-m1") {
		t.Fatalf("explicit env id should win over ambiguous chain: %+v", out)
	}
}

func TestCallerChainDoesNotCrossClients(t *testing.T) {
	e := newTestEnv(t)
	hookCallWithChain(t, e, "minimax-code", `{"hook_event_name":"UserPromptSubmit","session_id":"m1","prompt":"mm"}`, "900,800")

	// Without a client flag the chain resolves the MiniMax session.
	_, out := callAgentTool(t, e, "list_sessions", map[string]any{"ancestors": []int{800}}, map[string]any{})
	for _, r := range out["sessions"].([]any) {
		row := r.(map[string]any)
		if row["client"] == "minimax-code" && row["self"] != true {
			t.Fatalf("minimax should be self without client flag: %+v", row)
		}
	}

	// A caller started with --client=codex is never attributed to another
	// client's session even when they share a process ancestor.
	_, out = callAgentTool(t, e, "list_sessions", map[string]any{"client": "codex", "ancestors": []int{800}}, map[string]any{})
	for _, r := range out["sessions"].([]any) {
		row := r.(map[string]any)
		if row["self"] == true {
			t.Fatalf("client=codex must not match another client's session: %+v", row)
		}
	}
	_, out = callAgentTool(t, e, "send_message", map[string]any{"client": "codex", "ancestors": []int{800}}, map[string]any{"to": "m1", "text": "hi"})
	if out["delivered"] != false || !strings.Contains(out["reason"].(string), "无法判断") {
		t.Fatalf("send with foreign chain should be refused: %+v", out)
	}
}

func TestSendMessageAndBidirectionalReply(t *testing.T) {
	e := newTestEnv(t)
	installAgentHooks(t, e, "codex", "zcode")
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"UserPromptSubmit","session_id":"c1","prompt":"codex"}`, "500")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"UserPromptSubmit","session_id":"z1","prompt":"zcode"}`, "700")
	codexCaller := map[string]any{"client": "codex", "metaSessionId": "c1"}
	zcodeCaller := map[string]any{"client": "zcode", "ancestors": []int{700}}

	code, out := callAgentTool(t, e, "send_message", codexCaller, map[string]any{"to": "z1", "text": "请检查 X"})
	if code != 200 || out["delivered"] != true || out["state"] != "queued" || out["expectReply"] != true {
		t.Fatalf("send_message = %d %+v", code, out)
	}
	msgID, _ := out["id"].(string)
	if msgID == "" {
		t.Fatalf("missing message id: %+v", out)
	}
	to, _ := out["to"].(map[string]any)
	if to["client"] != "zcode" || to["sessionId"] != "z1" {
		t.Fatalf("to = %+v", to)
	}
	snap := e.state(t)
	last := snap.Messages[0]
	if last.From != "agent:codex" || last.SessionKey != "zcode:z1" || last.Status != "queued" {
		t.Fatalf("queued message = %+v", last)
	}
	if !strings.Contains(last.Text, "[Orbit · 来自 Codex · "+msgID+" · 会话 c1]") ||
		!strings.Contains(last.Text, "请检查 X") ||
		!strings.Contains(last.Text, "reply_to: "+msgID) ||
		!strings.Contains(last.Text, "mcp__orbit__send_message") ||
		!strings.Contains(last.Text, "你的回复会回到发送方的会话") {
		t.Fatalf("delivered text = %q", last.Text)
	}

	// ZCode's Stop hook picks the message up as a continuation prompt.
	code, body := hookCallWithChain(t, e, "zcode", `{"hook_event_name":"Stop","session_id":"z1"}`, "700")
	var stopOut map[string]any
	if err := json.Unmarshal([]byte(body), &stopOut); err != nil || code != 200 {
		t.Fatalf("zcode stop = %d %s", code, body)
	}
	if stopOut["decision"] != "block" || stopOut["reason"] != last.Text {
		t.Fatalf("zcode stop response = %s", body)
	}

	// ZCode replies with reply_to; it goes back to Codex's active turn queue.
	code, out = callAgentTool(t, e, "send_message", zcodeCaller, map[string]any{"reply_to": msgID, "text": "检查完了，没问题"})
	if code != 200 || out["delivered"] != true || out["expectReply"] != false {
		t.Fatalf("reply send = %d %+v", code, out)
	}
	replyID, _ := out["id"].(string)
	if replyID == "" || replyID == msgID {
		t.Fatalf("reply id = %+v", out)
	}
	snap = e.state(t)
	replyQueued := snap.Messages[0]
	if replyQueued.SessionKey != "codex:c1" || replyQueued.From != "agent:zcode" {
		t.Fatalf("reply queued message = %+v", replyQueued)
	}
	if !strings.Contains(replyQueued.Text, "[Orbit · 来自 ZCode · "+replyID+" · 会话 z1 · 回复 "+msgID+"]") ||
		!strings.Contains(replyQueued.Text, "检查完了，没问题") || strings.Contains(replyQueued.Text, "reply_to:") {
		t.Fatalf("reply delivered text = %q", replyQueued.Text)
	}

	// Before Codex's Stop hook claims it, get_replies returns the reply and
	// cancels the queued duplicate.
	code, out = callAgentTool(t, e, "get_replies", codexCaller, map[string]any{"id": msgID})
	if code != 200 || out["count"] != float64(1) {
		t.Fatalf("get_replies = %d %+v", code, out)
	}
	row := out["messages"].([]any)[0].(map[string]any)
	if row["state"] != "replied" {
		t.Fatalf("reply row = %+v", row)
	}
	replies := row["replies"].([]any)
	first := replies[0].(map[string]any)
	if first["id"] != replyID || first["text"] != "检查完了，没问题" {
		t.Fatalf("reply item = %+v", first)
	}
	if from := first["from"].(map[string]any); from["client"] != "zcode" || from["sessionId"] != "z1" {
		t.Fatalf("reply from = %+v", from)
	}
	// The cancelled copy must not be injected by Codex's Stop hook.
	_, stopBody := hookCallWithChain(t, e, "codex", `{"hook_event_name":"Stop","session_id":"c1"}`, "500")
	if strings.TrimSpace(stopBody) != "{}" {
		t.Fatalf("codex stop after get_replies = %s", stopBody)
	}
	// Given once.
	_, out = callAgentTool(t, e, "get_replies", codexCaller, map[string]any{"id": msgID})
	row = out["messages"].([]any)[0].(map[string]any)
	if row["state"] != "read" || row["readBefore"] != float64(1) {
		t.Fatalf("reply row after read = %+v", row)
	}
	_, out = callAgentTool(t, e, "get_replies", codexCaller, map[string]any{"id": msgID, "again": true})
	row = out["messages"].([]any)[0].(map[string]any)
	if row["state"] != "replied" || len(row["replies"].([]any)) != 1 {
		t.Fatalf("reply row again = %+v", row)
	}

	// Second round: auto-delivery via Codex Stop hook wins before get_replies.
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"UserPromptSubmit","session_id":"c1","prompt":"again"}`, "500")
	_, out = callAgentTool(t, e, "send_message", codexCaller, map[string]any{"to": "z1", "text": "再确认一下"})
	msgID2 := out["id"].(string)
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"Stop","session_id":"z1"}`, "700")
	_, out = callAgentTool(t, e, "send_message", zcodeCaller, map[string]any{"reply_to": msgID2, "text": "确认无误"})
	replyID2 := out["id"].(string)
	_, stopBody = hookCallWithChain(t, e, "codex", `{"hook_event_name":"Stop","session_id":"c1"}`, "500")
	var stopOut2 map[string]any
	if err := json.Unmarshal([]byte(stopBody), &stopOut2); err != nil {
		t.Fatalf("codex stop2: %v %s", err, stopBody)
	}
	if stopOut2["decision"] != "block" || !strings.Contains(stopOut2["reason"].(string), "确认无误") ||
		!strings.Contains(stopOut2["reason"].(string), replyID2) {
		t.Fatalf("codex stop2 response = %s", stopBody)
	}
	_, out = callAgentTool(t, e, "get_replies", codexCaller, map[string]any{"id": msgID2})
	row = out["messages"].([]any)[0].(map[string]any)
	if row["state"] != "read" || row["readBefore"] != float64(1) || row["replies"] != nil {
		t.Fatalf("auto delivered row = %+v", row)
	}
	// again:true must not turn an auto-delivered reply back into "replied".
	_, out = callAgentTool(t, e, "get_replies", codexCaller, map[string]any{"id": msgID2, "again": true})
	row = out["messages"].([]any)[0].(map[string]any)
	if row["state"] != "read" || row["replies"] != nil {
		t.Fatalf("auto delivered row with again = %+v", row)
	}
}

func TestGetRepliesWaitPickUpAndRefusals(t *testing.T) {
	e := newTestEnv(t)
	installAgentHooks(t, e, "codex", "zcode")
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"UserPromptSubmit","session_id":"c1","prompt":"codex"}`, "500")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"UserPromptSubmit","session_id":"z2","prompt":"zcode"}`, "800")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"Stop","session_id":"z2"}`, "800")
	codexCaller := map[string]any{"client": "codex", "metaSessionId": "c1"}
	zcodeCaller := map[string]any{"client": "zcode", "ancestors": []int{800}}

	// zcode z2 is idle; sending to active Codex is allowed and queued.
	code, out := callAgentTool(t, e, "send_message", zcodeCaller, map[string]any{"to": "c1", "text": "帮我算一下"})
	if code != 200 || out["delivered"] != true {
		t.Fatalf("zcode send = %d %+v", code, out)
	}
	msgID := out["id"].(string)
	_, stopBody := hookCallWithChain(t, e, "codex", `{"hook_event_name":"Stop","session_id":"c1"}`, "500")
	if !strings.Contains(stopBody, "帮我算一下") {
		t.Fatalf("codex stop = %s", stopBody)
	}

	// Long-poll get_replies starts while there is no reply yet.
	type result struct {
		out map[string]any
		dur time.Duration
	}
	ch := make(chan result, 1)
	go func() {
		start := time.Now()
		_, res := callAgentTool(t, e, "get_replies", zcodeCaller, map[string]any{"id": msgID, "wait": 3})
		ch <- result{out: res, dur: time.Since(start)}
	}()
	time.Sleep(150 * time.Millisecond)
	code, out = callAgentTool(t, e, "send_message", codexCaller, map[string]any{"reply_to": msgID, "text": "结果是 42"})
	if code != 200 || out["delivered"] != true {
		t.Fatalf("codex reply = %d %+v", code, out)
	}
	select {
	case res := <-ch:
		if res.dur > 2*time.Second {
			t.Fatalf("get_replies wait took too long: %v", res.dur)
		}
		row := res.out["messages"].([]any)[0].(map[string]any)
		if row["state"] != "replied" {
			t.Fatalf("long poll row = %+v", row)
		}
		if row["replies"].([]any)[0].(map[string]any)["text"] != "结果是 42" {
			t.Fatalf("long poll replies = %+v", row)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("get_replies wait did not return after reply")
	}
	// The queued delivery into idle ZCode was cancelled by reading it.
	_, stopBody = hookCallWithChain(t, e, "zcode", `{"hook_event_name":"Stop","session_id":"z2"}`, "800")
	if strings.TrimSpace(stopBody) != "{}" {
		t.Fatalf("zcode stop after get_replies = %s", stopBody)
	}

	// Waiting for a message that stays unanswered times out with state waiting.
	_, out = callAgentTool(t, e, "send_message", zcodeCaller, map[string]any{"to": "c1", "text": "没有回复的测试"})
	msgID2 := out["id"].(string)
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"Stop","session_id":"c1"}`, "500")
	// Codex is now working again after claiming the message.
	start := time.Now()
	_, out = callAgentTool(t, e, "get_replies", zcodeCaller, map[string]any{"id": msgID2, "wait": 1})
	if time.Since(start) < 700*time.Millisecond {
		t.Fatalf("get_replies returned too early: %v", time.Since(start))
	}
	row := out["messages"].([]any)[0].(map[string]any)
	if row["state"] != "waiting" {
		t.Fatalf("timed-out row = %+v", row)
	}

	// Refusals: unknown caller, bogus reply_to, self send, unreachable target.
	_, out = callAgentTool(t, e, "send_message", map[string]any{}, map[string]any{"to": "c1", "text": "hi"})
	if out["delivered"] != false || !strings.Contains(out["reason"].(string), "无法判断") {
		t.Fatalf("unknown caller = %+v", out)
	}
	_, out = callAgentTool(t, e, "send_message", codexCaller, map[string]any{"reply_to": "am-missing", "text": "hi"})
	if out["delivered"] != false || !strings.Contains(out["reason"].(string), "reply_to") {
		t.Fatalf("bogus reply_to = %+v", out)
	}
	_, out = callAgentTool(t, e, "send_message", codexCaller, map[string]any{"to": "c1", "text": "hi"})
	if out["delivered"] != false || !strings.Contains(out["reason"].(string), "自己") {
		t.Fatalf("self send = %+v", out)
	}
	hookCallWithChain(t, e, "minimax-code", `{"hook_event_name":"UserPromptSubmit","session_id":"m1","prompt":"mm"}`, "")
	_, out = callAgentTool(t, e, "send_message", codexCaller, map[string]any{"to": "m1", "text": "hi"})
	if out["delivered"] != false || !strings.Contains(out["reason"].(string), "MiniMax") {
		t.Fatalf("minimax target = %+v", out)
	}
	// get_replies without caller is refused.
	_, out = callAgentTool(t, e, "get_replies", nil, map[string]any{})
	if len(out["messages"].([]any)) != 0 || !strings.Contains(out["reason"].(string), "无法判断") {
		t.Fatalf("get_replies unknown caller = %+v", out)
	}
	// Unknown id reports an empty list with a reason.
	_, out = callAgentTool(t, e, "get_replies", zcodeCaller, map[string]any{"id": "am-nope"})
	if len(out["messages"].([]any)) != 0 || !strings.Contains(out["reason"].(string), "没有找到") {
		t.Fatalf("get_replies unknown id = %+v", out)
	}
}

func TestGetRepliesReturnsEachDuplicateReplyOnce(t *testing.T) {
	e := newTestEnv(t)
	installAgentHooks(t, e, "codex", "zcode")
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"UserPromptSubmit","session_id":"c1","prompt":"codex"}`, "500")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"UserPromptSubmit","session_id":"z3","prompt":"zcode"}`, "810")
	hookCallWithChain(t, e, "zcode", `{"hook_event_name":"Stop","session_id":"z3"}`, "810")
	codexCaller := map[string]any{"client": "codex", "metaSessionId": "c1"}
	zcodeCaller := map[string]any{"client": "zcode", "ancestors": []int{810}}

	code, out := callAgentTool(t, e, "send_message", zcodeCaller, map[string]any{"to": "c1", "text": "问题"})
	if code != 200 || out["delivered"] != true {
		t.Fatalf("zcode send = %d %+v", code, out)
	}
	msgID := out["id"].(string)
	hookCallWithChain(t, e, "codex", `{"hook_event_name":"Stop","session_id":"c1"}`, "500")

	var replyIDs []string
	for _, text := range []string{"第一份回复", "第二份回复"} {
		code, out = callAgentTool(t, e, "send_message", codexCaller, map[string]any{"reply_to": msgID, "text": text})
		if code != 200 || out["delivered"] != true {
			t.Fatalf("codex reply %q = %d %+v", text, code, out)
		}
		replyIDs = append(replyIDs, out["id"].(string))
	}
	if replyIDs[0] == replyIDs[1] {
		t.Fatalf("duplicate reply ids = %v", replyIDs)
	}

	_, out = callAgentTool(t, e, "get_replies", zcodeCaller, map[string]any{"id": msgID})
	row := out["messages"].([]any)[0].(map[string]any)
	if row["state"] != "replied" {
		t.Fatalf("reply row = %+v", row)
	}
	replies := row["replies"].([]any)
	if len(replies) != 2 {
		t.Fatalf("replies = %+v, want both replies", replies)
	}
	for i, text := range []string{"第一份回复", "第二份回复"} {
		if replies[i].(map[string]any)["text"] != text {
			t.Fatalf("reply %d = %+v", i, replies[i])
		}
	}
	_, out = callAgentTool(t, e, "get_replies", zcodeCaller, map[string]any{"id": msgID})
	row = out["messages"].([]any)[0].(map[string]any)
	if row["state"] != "read" || row["readBefore"] != float64(2) || row["replies"] != nil {
		t.Fatalf("read row after duplicate replies = %+v", row)
	}
	_, stopBody := hookCallWithChain(t, e, "zcode", `{"hook_event_name":"Stop","session_id":"z3"}`, "810")
	if strings.TrimSpace(stopBody) != "{}" {
		t.Fatalf("zcode stop after get_replies = %s", stopBody)
	}
}

func TestSendMessageRefusesOfflineTarget(t *testing.T) {
	e := newTestEnv(t)
	e.st.EnsureAgentSession("codex", "c-off")
	e.st.EnsureAgentSession("zcode", "z-off")
	caller := map[string]any{"client": "codex", "metaSessionId": "c-off"}

	_, out := callAgentTool(t, e, "list_sessions", caller, map[string]any{})
	found := false
	for _, r := range out["sessions"].([]any) {
		row := r.(map[string]any)
		if row["client"] == "zcode" && row["sessionId"] == "z-off" {
			found = true
			if row["reachable"] != false || !strings.Contains(row["reason"].(string), "未安装 Orbit hooks") {
				t.Fatalf("offline zcode row = %+v", row)
			}
		}
	}
	if !found {
		t.Fatalf("offline zcode session missing from list: %+v", out)
	}
	code, out := callAgentTool(t, e, "send_message", caller, map[string]any{"to": "z-off", "text": "hi"})
	if code != 200 || out["delivered"] != false || !strings.Contains(out["reason"].(string), "未安装 Orbit hooks") {
		t.Fatalf("send to offline target = %d %+v", code, out)
	}
	if msgs := e.state(t).Messages; len(msgs) != 0 {
		t.Fatalf("offline refusal queued messages: %+v", msgs)
	}
}

func TestGetRepliesFinalizeRefetchesWhenDeliveryStarts(t *testing.T) {
	e := newTestEnv(t)
	parent := e.st.AddAgentMessage(model.AgentMessage{
		ID: "am-race", FromKey: "codex:c1", FromAgent: "codex", FromSessionID: "c1",
		ToKey: "zcode:z1", ToAgent: "zcode", ToSessionID: "z1", Text: "question", Asked: true,
	})
	replyMsg := model.AgentMessage{
		ID: "am-race-reply", FromKey: "zcode:z1", FromAgent: "zcode", FromSessionID: "z1",
		ToKey: "codex:c1", ToAgent: "codex", ToSessionID: "c1",
		Text: "looks good", ReplyTo: parent.ID, DeliveryMessageID: "dm-race", State: "queued",
	}
	reply := model.AgentReply{
		ID: "am-race-reply", MessageID: parent.ID, FromKey: "zcode:z1", FromAgent: "zcode",
		FromSessionID: "z1", Text: "looks good", DeliveryMessageID: "dm-race",
	}
	dm := model.Message{
		ID: "dm-race", Agent: "codex", SessionKey: "codex:c1", SessionID: "c1",
		Text: "reply delivered", Status: "queued",
	}
	if _, ok := e.st.RecordAgentReply(parent.ID, reply, replyMsg, &dm); !ok {
		t.Fatal("RecordAgentReply failed")
	}

	rows, given, reason := e.srv.agentReplyRows("codex:c1", parent.ID, false, "", false, e.srv.nowMs())
	if len(rows) != 1 || rows[0]["state"] != "replied" || len(given[parent.ID]) != 1 {
		t.Fatalf("initial rows = %+v given=%+v reason=%q", rows, given, reason)
	}
	// Simulate auto-delivery starting after get_replies built its rows.
	if !e.st.BeginDelivery("dm-race", "codex-queue") {
		t.Fatal("BeginDelivery failed")
	}
	rows, reason = e.srv.finalizeReplyRows("codex:c1", parent.ID, false, "", false, rows, given, reason)
	if len(rows) != 1 || rows[0]["state"] != "read" {
		t.Fatalf("rows after concurrent delivery = %+v reason=%q", rows, reason)
	}
	if _, has := rows[0]["replies"]; has {
		t.Fatalf("raced reply was still returned: %+v", rows[0])
	}
	if e.st.DeliveryStatus("dm-race") != "delivering" {
		t.Fatalf("dm-race status = %q, want delivering", e.st.DeliveryStatus("dm-race"))
	}
	got, _ := e.st.GetAgentMessage(parent.ID)
	if len(got.Replies) != 1 || got.Replies[0].Read {
		t.Fatalf("reply after race = %+v, want unread while delivery is in flight", got.Replies)
	}

	// again:true must not return a reply whose auto-delivery is in flight as
	// "replied" or cancel/mutate that in-flight delivery.
	rowsAgain, givenAgain, reasonAgain := e.srv.agentReplyRows("codex:c1", parent.ID, true, "", false, e.srv.nowMs())
	if len(rowsAgain) != 1 || rowsAgain[0]["state"] != "read" || len(givenAgain[parent.ID]) != 0 {
		t.Fatalf("again rows = %+v given=%+v reason=%q", rowsAgain, givenAgain, reasonAgain)
	}
	rowsAgain, _ = e.srv.finalizeReplyRows("codex:c1", parent.ID, true, "", false, rowsAgain, givenAgain, reasonAgain)
	if len(rowsAgain) != 1 || rowsAgain[0]["state"] != "read" {
		t.Fatalf("again rows after finalize = %+v", rowsAgain)
	}
	got, _ = e.st.GetAgentMessage(parent.ID)
	if got.Replies[0].Read || e.st.DeliveryStatus("dm-race") != "delivering" {
		t.Fatalf("again:true mutated in-flight reply: %+v status=%q", got.Replies[0], e.st.DeliveryStatus("dm-race"))
	}

	// Even with again:true, a delivery that starts between row construction and
	// finalization must trigger a refetch instead of returning "replied".
	parent2 := e.st.AddAgentMessage(model.AgentMessage{
		ID: "am-race-2", FromKey: "codex:c1", FromAgent: "codex", FromSessionID: "c1",
		ToKey: "zcode:z1", ToAgent: "zcode", ToSessionID: "z1", Text: "question 2", Asked: true,
	})
	reply2 := model.AgentReply{
		ID: "am-race-reply-2", MessageID: parent2.ID, FromKey: "zcode:z1", FromAgent: "zcode",
		FromSessionID: "z1", Text: "looks good again", DeliveryMessageID: "dm-race-2",
	}
	replyMsg2 := model.AgentMessage{
		ID: "am-race-reply-2", FromKey: "zcode:z1", FromAgent: "zcode", FromSessionID: "z1",
		ToKey: "codex:c1", ToAgent: "codex", ToSessionID: "c1",
		Text: "looks good again", ReplyTo: parent2.ID, DeliveryMessageID: "dm-race-2", State: "queued",
	}
	dm2 := model.Message{
		ID: "dm-race-2", Agent: "codex", SessionKey: "codex:c1", SessionID: "c1",
		Text: "reply delivered 2", Status: "queued",
	}
	if _, ok := e.st.RecordAgentReply(parent2.ID, reply2, replyMsg2, &dm2); !ok {
		t.Fatal("RecordAgentReply second failed")
	}
	rows2, given2, reason2 := e.srv.agentReplyRows("codex:c1", parent2.ID, true, "", false, e.srv.nowMs())
	if len(rows2) != 1 || rows2[0]["state"] != "replied" {
		t.Fatalf("again initial rows = %+v reason=%q", rows2, reason2)
	}
	if !e.st.BeginDelivery("dm-race-2", "codex-queue") {
		t.Fatal("BeginDelivery dm-race-2 failed")
	}
	rows2, reason2 = e.srv.finalizeReplyRows("codex:c1", parent2.ID, true, "", false, rows2, given2, reason2)
	if len(rows2) != 1 || rows2[0]["state"] != "read" {
		t.Fatalf("again raced rows = %+v reason=%q", rows2, reason2)
	}
	if _, has := rows2[0]["replies"]; has {
		t.Fatalf("again raced reply was still returned: %+v", rows2[0])
	}
	if e.st.DeliveryStatus("dm-race-2") != "delivering" {
		t.Fatalf("dm-race-2 status = %q, want delivering", e.st.DeliveryStatus("dm-race-2"))
	}
}
