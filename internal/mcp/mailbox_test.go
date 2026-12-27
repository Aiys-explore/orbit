package mcp

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
)

type mailboxCall struct {
	name      string
	done      <-chan struct{}
	Arguments map[string]any
	Caller    map[string]any
}

// Only this loopback fixture can receive calls. Inspect the wire fields, not
// callerPayload, so an accidental identity fallback cannot hide in decoding.
func mailboxDaemon(t *testing.T, respond func(http.ResponseWriter, mailboxCall)) func() []mailboxCall {
	t.Helper()
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	var mu sync.Mutex
	var calls []mailboxCall
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "/api/agent-tools/"
		var call mailboxCall
		if r.Method != "POST" || !strings.HasPrefix(r.URL.Path, prefix) || r.URL.RawQuery != "" ||
			r.Header.Get("X-Orbit-Token") != "synthetic" || json.NewDecoder(r.Body).Decode(&call) != nil || call.Arguments == nil {
			t.Error("invalid Orbit daemon request")
			w.WriteHeader(400)
			return
		}
		call.name = strings.TrimPrefix(r.URL.Path, prefix)
		call.done = r.Context().Done()
		mu.Lock()
		calls = append(calls, call)
		mu.Unlock()
		respond(w, call)
	}))
	t.Cleanup(ts.Close)
	if err := config.WriteDaemonInfo(model.DaemonInfo{URL: ts.URL, Port: 1, Token: "synthetic"}); err != nil {
		t.Fatal(err)
	}
	return func() []mailboxCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]mailboxCall(nil), calls...)
	}
}

const syntheticPairing = `{"code":"ABCD2345","inbox":"box-A","expiresAt":123456789,"note":"synthetic"}`

func mailboxRPC(name, args string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s,"_meta":{"client":"codex","threadId":"spoof","connection":"spoof","x-codex-turn-metadata":{"thread_id":"spoof","turn_id":"spoof"}},"meta":{"threadId":"spoof"},"caller":{"connection":"spoof"}}}`, name, args)
}

type mailboxResponse struct {
	ID     json.RawMessage
	Error  *rpcError
	Result struct {
		Instructions string
		Tools        []struct {
			Name        string
			Description string
			InputSchema struct {
				Properties           map[string]map[string]any
				Required             []string
				AdditionalProperties bool
			}
		}
		IsError bool
		Content []struct{ Text string }
	}
}

func mailboxRun(t *testing.T, client string, lines ...string) ([]mailboxResponse, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	if Run(Options{Client: client, Stdin: strings.NewReader(strings.Join(lines, "\n")), Stdout: &out, Stderr: &stderr}) != 0 || stderr.Len() != 0 {
		t.Fatal("unexpected exit or stderr output")
	}
	var responses []mailboxResponse
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var resp mailboxResponse
		if json.Unmarshal([]byte(line), &resp) != nil {
			t.Fatal("invalid protocol output")
		}
		responses = append(responses, resp)
	}
	if len(responses) != len(lines) {
		t.Fatalf("got %d responses, want %d", len(responses), len(lines))
	}
	return responses, out.String()
}

func TestMailboxToolsAndCaller(t *testing.T) {
	t.Setenv("ORBIT_MCP_SESSION_ID", "spoof")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "spoof")
	seen := map[string]bool{}
	for _, client := range []string{"gemini", "cursor", "opencode", "copilot", "qwen", "gemini"} {
		t.Run(client, func(t *testing.T) {
			calls := mailboxDaemon(t, func(w http.ResponseWriter, call mailboxCall) {
				switch call.name {
				case "request_pairing":
					io.WriteString(w, syntheticPairing)
				case "read_inbox":
					io.WriteString(w, `{"messages":[{"id":"reply"}]}`)
				default:
					io.WriteString(w, "{}")
				}
			})
			// These fixtures reuse ID 1. Finish each request before reusing
			// the ID or closing stdin, which cancels outstanding waits.
			resps, out := mailboxRoundTrips(t, client,
				`{"id":1,"method":"initialize","params":{"clientInfo":{"name":"codex"}}}`,
				`{"id":2,"method":"tools/list"}`,
				mailboxRPC("request_pairing", "{}"),
				mailboxRPC("list_sessions", `{"inbox":"box-A"}`),
				mailboxRPC("send_message", `{"inbox":"box-A","text":"synthetic","reply_to":"m1","require_reply":true,"delivery":"queue","idempotency_key":"retry-1"}`),
				mailboxRPC("get_replies", `{"inbox":"box-A","id":"m1","again":true,"wait":20,"cursor":"reply-1"}`),
				mailboxRPC("read_inbox", `{"inbox":"box-A","limit":1,"wait":0}`),
				mailboxRPC("read_inbox", `{"inbox":"box-A","limit":10,"wait":20}`),
				mailboxRPC("read_inbox", `{"inbox":"box-A"}`),
			)
			for _, resp := range resps {
				if resp.Error != nil || resp.Result.IsError {
					t.Fatal("valid request refused")
				}
			}
			for _, want := range []string{"request_pairing", "8 位", "2 分钟", "8 小时", "私密", "其他会话", "address", "<agent>:<sessionId>", "idempotency_key", "cursor"} {
				if !strings.Contains(resps[0].Result.Instructions, want) {
					t.Errorf("missing guidance %q", want)
				}
			}
			for _, forbidden := range []string{"run_task", "get_task", "cancel_task", "close_mailboxes", "connection", "spoof"} {
				if strings.Contains(out, forbidden) {
					t.Errorf("unexpected output field %s", forbidden)
				}
			}
			tools := resps[1].Result.Tools
			names := []string{"request_pairing", "list_sessions", "send_message", "get_replies", "read_inbox"}
			if len(tools) != len(names) {
				t.Fatal("wrong tool count")
			}
			for i, tool := range tools {
				schema := tool.InputSchema
				var want []string
				if i != 0 {
					want = []string{"inbox"}
				}
				if tool.Name == "send_message" {
					want = append(want, "text")
				}
				if tool.Name != names[i] || schema.AdditionalProperties || !reflect.DeepEqual(schema.Required, want) ||
					(i == 0 && len(schema.Properties) != 0) || (i != 0 && schema.Properties["inbox"]["type"] != "string") {
					t.Errorf("unexpected tool schema at %d", i)
				}
			}
			to, _ := tools[2].InputSchema.Properties["to"]["description"].(string)
			for _, desc := range []string{tools[1].Description, tools[2].Description, to} {
				if !strings.Contains(desc, "address") || !strings.Contains(desc, "优先") {
					t.Error("missing address preference")
				}
			}
			limit := tools[4].InputSchema.Properties["limit"]
			if limit["type"] != "integer" || limit["minimum"] != float64(1) || limit["maximum"] != float64(10) {
				t.Fatal("bad limit schema")
			}
			wait := tools[4].InputSchema.Properties["wait"]
			if wait["type"] != "integer" || wait["minimum"] != float64(0) || wait["maximum"] != float64(20) || wait["default"] != float64(0) {
				t.Fatal("bad wait schema")
			}
			if resps[2].Result.Content[0].Text != syntheticPairing || !strings.Contains(resps[6].Result.Content[0].Text, "reply") {
				t.Fatal("tool result lost")
			}
			got := calls()
			want := append(names, "read_inbox", "read_inbox", "close_mailboxes")
			if len(got) != len(want) {
				t.Fatalf("got %d daemon calls", len(got))
			}
			key, _ := got[0].Caller["connection"].(string)
			raw, err := hex.DecodeString(key)
			if err != nil || len(raw) != 32 || seen[key] || strings.Contains(out, key) {
				t.Fatal("invalid, reused or disclosed connection")
			}
			seen[key] = true
			for i, call := range got {
				if call.name != want[i] || len(call.Caller) != 2 || call.Caller["client"] != client || call.Caller["connection"] != key {
					t.Fatalf("wrong route or caller at %d", i)
				}
				if i == 0 || i == len(got)-1 {
					if len(call.Arguments) != 0 {
						t.Fatal("expected empty arguments")
					}
				} else if call.Arguments["inbox"] != "box-A" {
					t.Fatal("inbox lost")
				}
			}
			if got[2].Arguments["reply_to"] != "m1" || got[2].Arguments["require_reply"] != true || got[3].Arguments["wait"] != float64(20) || got[3].Arguments["again"] != true || got[5].Arguments["limit"] != float64(10) {
				t.Fatal("messaging arguments lost")
			}
			if got[2].Arguments["idempotency_key"] != "retry-1" || got[3].Arguments["cursor"] != "reply-1" {
				t.Fatal("lost retry key or reply cursor")
			}
			if _, present := got[6].Arguments["wait"]; present || got[4].Arguments["wait"] != float64(0) || got[5].Arguments["wait"] != float64(20) {
				t.Fatal("read_inbox changed wait")
			}
		})
	}
}

func TestMailboxRefusesInvalidCalls(t *testing.T) {
	calls := mailboxDaemon(t, func(w http.ResponseWriter, call mailboxCall) {
		switch call.name {
		case "request_pairing":
			io.WriteString(w, syntheticPairing)
		case "list_sessions":
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":"unpaired","sessions":["hidden-session"]}`)
		case "read_inbox":
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"messages":["hidden-message"]}`)
		}
	})
	invalid := []string{
		mailboxRPC("run_task", "{}"), mailboxRPC("get_task", "{}"), mailboxRPC("cancel_task", "{}"), mailboxRPC("close_mailboxes", "{}"),
		mailboxRPC("request_pairing", `{"connection":"spoof"}`),
		mailboxRPC("list_sessions", `{"inbox":"box-A","client":"codex"}`),
		mailboxRPC("list_sessions", `{"inbox":"box-A","caller":{"connection":"spoof"}}`),
		mailboxRPC("send_message", `{"inbox":"box-A"}`),
		mailboxRPC("read_inbox", `{"inbox":"other"}`),
		mailboxRPC("send_message", `{"inbox":"box-A","text":"synthetic","idempotency_key":42}`),
		mailboxRPC("get_replies", `{"inbox":"box-A","cursor":true}`),
	}
	for _, name := range []string{"list_sessions", "send_message", "get_replies", "read_inbox"} {
		invalid = append(invalid, mailboxRPC(name, "{}"))
	}
	for _, limit := range []string{"0", "11", "-1", "2.5", `"5"`, "null"} {
		invalid = append(invalid, mailboxRPC("read_inbox", `{"inbox":"box-A","limit":`+limit+`}`))
	}
	for _, wait := range []string{"-1", "21", "0.5", `"2"`, "true", "null"} {
		invalid = append(invalid, mailboxRPC("read_inbox", `{"inbox":"box-A","wait":`+wait+`}`))
	}
	list := mailboxRPC("list_sessions", `{"inbox":"box-A"}`)
	read := mailboxRPC("read_inbox", `{"inbox":"box-A"}`)
	resps, out := mailboxRun(t, "cursor", append([]string{mailboxRPC("request_pairing", "{}"), list, read}, invalid...)...)
	if !resps[1].Result.IsError || resps[1].Result.Content[0].Text != "unpaired" || !resps[2].Result.IsError || strings.Contains(out, "hidden-") {
		t.Fatal("unpaired access not refused")
	}
	for i, resp := range resps[3:] {
		if resp.Error == nil || resp.Error.Code != -32602 {
			t.Errorf("invalid call %d not refused", i)
		}
	}
	// A new Run cannot use even a previously issued inbox or close it on EOF.
	resps, _ = mailboxRun(t, "cursor", list, mailboxRPC("request_pairing", `{"inbox":"box-A"}`))
	if resps[0].Error == nil || resps[1].Error == nil {
		t.Fatal("accepted foreign inbox")
	}
	got := calls()
	if len(got) != 4 || got[0].name != "request_pairing" || got[1].name != "list_sessions" || got[2].name != "read_inbox" || got[3].name != "close_mailboxes" {
		t.Fatal("invalid calls reached daemon or cleanup count wrong")
	}
}

func TestMailboxNoConnectionEcho(t *testing.T) {
	calls := mailboxDaemon(t, func(w http.ResponseWriter, call mailboxCall) {
		switch call.name {
		case "request_pairing":
			io.WriteString(w, syntheticPairing)
		case "list_sessions":
			json.NewEncoder(w).Encode(call.Caller)
		default:
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]any{"error": call.Caller["connection"]})
		}
	})
	resps, out := mailboxRun(t, "qwen", mailboxRPC("request_pairing", "{}"), mailboxRPC("list_sessions", `{"inbox":"box-A"}`), mailboxRPC("read_inbox", `{"inbox":"box-A"}`))
	if got := calls(); len(got) != 4 || strings.Contains(out, got[0].Caller["connection"].(string)) || !resps[1].Result.IsError || !resps[2].Result.IsError {
		t.Fatal("unsafe response handling")
	}
}

func TestMailboxCleanupAfterFailedPairing(t *testing.T) {
	release := make(chan struct{})
	calls := mailboxDaemon(t, func(w http.ResponseWriter, call mailboxCall) {
		if call.name == "close_mailboxes" {
			select {
			case <-release:
			case <-time.After(4 * time.Second):
				t.Error("close_mailboxes exceeded short timeout")
			}
			return
		}
		w.Header().Set("Location", "/api/agent-tools/unexpected")
		w.WriteHeader(http.StatusTemporaryRedirect)
	})
	resps, _ := mailboxRun(t, "copilot", mailboxRPC("request_pairing", "{}"))
	close(release)
	if got := calls(); !resps[0].Result.IsError || len(got) != 2 || got[1].name != "close_mailboxes" {
		t.Fatal("expected rejected redirect and short cleanup timeout")
	}
}

func TestMailboxOpenCodeHostSession(t *testing.T) {
	calls := mailboxDaemon(t, func(w http.ResponseWriter, call mailboxCall) {
		if call.name == "request_pairing" {
			io.WriteString(w, syntheticPairing)
		} else {
			io.WriteString(w, "{}")
		}
	})
	withHost := func(name, args, value string) string {
		return strings.Replace(mailboxRPC(name, args), `"_meta":{`, `"_meta":{"ai.opencode/sessionID":`+value+`,`, 1)
	}
	const host = `"ses_A-42"`
	const args = `{"inbox":"box-A"}`
	pair := withHost("request_pairing", "{}", host)
	list := withHost("list_sessions", args, host)
	lines := []string{
		pair, list,
		withHost("send_message", `{"inbox":"box-A","to":"codex:one","text":"synthetic"}`, host),
		withHost("get_replies", args, host),
		withHost("read_inbox", args, host),
		withHost("list_sessions", args, `"ses_B"`),
		strings.Replace(list, `"_meta"`, `"_META"`, 1),
		strings.Replace(list, `"ai.opencode/sessionID"`, `"ai.opencode/sessionId"`, 1),
		strings.Replace(mailboxRPC("list_sessions", args), `"meta":{`, `"meta":{"ai.opencode/sessionID":"ses_X",`, 1),
		`{"id":1,"method":"tools/call","params":{"name":"request_pairing","arguments":{},"hostSessionId":"ses_Y"}}`,
	}
	resps, _ := mailboxRun(t, "opencode", lines...)
	for i, resp := range resps {
		if resp.Error != nil || resp.Result.IsError {
			t.Fatalf("unexpected refusal at %d", i)
		}
	}
	got := calls()
	if len(got) != len(lines)+1 || got[2].Arguments["to"] != "codex:one" {
		t.Fatal("missing call or altered address")
	}
	for i, call := range got {
		want := ""
		if i < 5 {
			want = "ses_A-42"
		} else if i == 5 {
			want = "ses_B"
		}
		id, ok := call.Caller["hostSessionId"]
		if call.Caller["client"] != "opencode" || call.Caller["connection"] != got[0].Caller["connection"] ||
			(want == "" && (ok || len(call.Caller) != 2)) || (want != "" && (id != want || len(call.Caller) != 3)) {
			t.Errorf("unexpected host identity at %d", i)
		}
	}
	var invalid []string
	for _, value := range []string{`""`, `" "`, `"ses_X "`, `"_bad"`, `"bad/path"`, `"bad:id"`, `"null"`, `"Unknown"`, `"UNDEFINED"`, `"bad\n"`, `null`, `true`, `123`, `{}`, `[]`, `"` + strings.Repeat("x", 129) + `"`} {
		invalid = append(invalid, withHost("request_pairing", "{}", value))
	}
	invalid = append(invalid, mailboxRPC("request_pairing", `{"hostSessionId":"ses_X"}`))
	resps, _ = mailboxRun(t, "opencode", invalid...)
	for i, resp := range resps {
		if resp.Error == nil || resp.Error.Code != -32602 {
			t.Errorf("invalid host value accepted at %d", i)
		}
	}
	if len(calls()) != len(got) {
		t.Fatal("invalid host triggered daemon call or cleanup")
	}
	resps, _ = mailboxRun(t, "opencode", pair, withHost("read_inbox", args, `""`), list)
	got = calls()
	if resps[1].Error == nil || resps[1].Error.Code != -32602 || len(got) != len(lines)+4 || len(got[len(got)-1].Caller) != 2 {
		t.Fatal("invalid host reached inbox or EOF inherited a host session")
	}
	for _, client := range []string{"gemini", "cursor", "copilot", "qwen"} {
		mailboxRun(t, client, pair, list)
	}
	for _, call := range calls()[len(got):] {
		if _, ok := call.Caller["hostSessionId"]; ok {
			t.Error("forwarded OpenCode metadata for another client")
		}
	}
}

func TestMailboxBoundedRetention(t *testing.T) {
	m := newMailboxSession("cursor")
	before := time.Now()
	if !m.remember([]byte(syntheticPairing)) || m.inboxes["box-A"].Before(before.Add(8*time.Hour+2*time.Minute)) {
		t.Fatal("inbox would expire before a late-confirmed pairing ends")
	}
	for i := 1; i < maxRememberedInboxes; i++ {
		m.inboxes[fmt.Sprint(i)] = before.Add(time.Hour)
	}
	if m.validate("request_pairing", nil, nil) == nil || m.requested || m.remember([]byte(`{"inbox":"new"}`)) {
		t.Fatal("accepted another pairing at capacity")
	}
	schema := map[string]any{"properties": map[string]any{"inbox": map[string]any{"type": "string"}}}
	if err := m.validate("list_sessions", map[string]any{"inbox": "box-A"}, schema); err != nil {
		t.Fatal("lost live inbox at capacity")
	}
	m.inboxes["1"] = before
	if m.validate("request_pairing", nil, nil) != nil || !m.remember([]byte(`{"inbox":"new"}`)) || len(m.inboxes) != maxRememberedInboxes {
		t.Fatal("expired slot not reused")
	}
	if _, exists := m.inboxes["1"]; exists || m.inboxes["box-A"].IsZero() {
		t.Fatal("wrong inbox evicted")
	}
}

func TestMailboxIntegerSchema(t *testing.T) {
	m := newMailboxSession("gemini")
	m.remember([]byte(syntheticPairing))
	spec := map[string]any{"type": "integer", "minimum": float64(1), "maximum": float64(10)}
	schema := map[string]any{"properties": map[string]any{"inbox": map[string]any{"type": "string"}, "limit": spec}}
	args := map[string]any{"inbox": "box-A", "limit": float64(5)}
	if err := m.validate("read_inbox", args, schema); err != nil {
		t.Fatal("JSON numeric bounds rejected")
	}
	for _, bad := range []any{nil, "10", false, []any{}} {
		spec["maximum"] = bad
		if err := m.validate("read_inbox", args, schema); err == nil {
			t.Error("accepted invalid schema bound")
		}
	}
	delete(spec, "maximum")
	if err := m.validate("read_inbox", args, schema); err == nil {
		t.Error("accepted missing schema bound")
	}
}

func TestMailboxOnlyForExplicitClients(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	for _, client := range []string{"", "codex", "claude", "minimax-code", "deepseek", "zcode", "unknown"} {
		resps, out := mailboxRun(t, client, `{"id":1,"method":"initialize","params":{"clientInfo":{"name":"gemini"}}}`, `{"id":2,"method":"tools/list"}`)
		if len(resps[1].Result.Tools) != len(Tools()) || !strings.Contains(out, "run_task") || !strings.Contains(out, "get_task") || strings.Contains(out, "request_pairing") || strings.Contains(out, "inbox") {
			t.Errorf("unexpected tools for %q", client)
		}
	}
}
