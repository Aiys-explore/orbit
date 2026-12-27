package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"orbit/internal/hooks"
	"orbit/internal/model"
)

type pairedClient struct{ agent, key, conn, id, code string }

func setupMailbox(t *testing.T, e *testEnv, agent, sid, conn string) pairedClient {
	t.Helper()
	for _, ext := range []string{"", ".cmd"} {
		if err := os.WriteFile(filepath.Join(e.dir, agent+ext), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	e.st.ApplyHookEvent(model.HookEvent{Agent: agent, Name: "SessionStart", SessionID: sid})
	code, body := callAgentTool(t, e, "request_pairing", map[string]any{"client": agent, "connection": conn}, nil)
	if code != 200 {
		t.Fatal("request pairing failed", code)
	}
	return pairedClient{agent, agent + ":" + sid, conn, body["inbox"].(string), body["code"].(string)}
}

func (p pairedClient) bind(t *testing.T, e *testEnv, status int) {
	t.Helper()
	code, _ := e.do(t, "POST", "/api/mailbox/pair", map[string]string{"sessionKey": p.key, "code": p.code})
	if code != status {
		t.Fatal("pair", p.key, code, status)
	}
}
func (p pairedClient) tool(t *testing.T, e *testEnv, name string, args map[string]any, status int) map[string]any {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	args["inbox"] = p.id
	code, out := callAgentTool(t, e, name, map[string]any{"client": p.agent, "connection": p.conn, "metaClient": "codex", "metaSessionId": "spoof"}, args)
	if code != status {
		t.Fatal(p.agent, name, code, status)
	}
	return out
}

func TestMailboxIsolation(t *testing.T) {
	e := newTestEnv(t)
	a := setupMailbox(t, e, "cursor", "one", strings.Repeat("1", 64))
	b := setupMailbox(t, e, "cursor", "two", a.conn)
	q := setupMailbox(t, e, "qwen", "q", a.conn)
	a.tool(t, e, "list_sessions", nil, 403)
	wrong := a
	wrong.key = q.key
	wrong.bind(t, e, 409)
	a.bind(t, e, 200)
	wrong.key = b.key
	wrong.bind(t, e, 409)
	b.bind(t, e, 200)
	wrong = a
	wrong.conn = strings.Repeat("3", 64)
	wrong.tool(t, e, "list_sessions", nil, 403)
	wrong = a
	wrong.agent = "qwen"
	wrong.tool(t, e, "read_inbox", nil, 403)
	a.tool(t, e, "run_task", nil, 403)
	a.tool(t, e, "get_task", nil, 403)
	for _, bad := range []any{.25, 0, 11, "2"} {
		a.tool(t, e, "read_inbox", map[string]any{"limit": bad}, 400)
	}
	for _, bad := range []any{-1, 21, .25, "2", true, nil} {
		a.tool(t, e, "read_inbox", map[string]any{"wait": bad}, 400)
	}
	if status, _ := e.do(t, "POST", "/api/messages", map[string]string{"sessionKey": a.key, "text": "only one"}); status != 200 {
		t.Fatal(status)
	}
	if out := b.tool(t, e, "read_inbox", nil, 200); out["count"] != float64(0) {
		t.Fatal("crossed inbox")
	}
	if out := a.tool(t, e, "read_inbox", nil, 200); out["count"] != float64(1) {
		t.Fatal("missing panel message")
	}
	if out := a.tool(t, e, "read_inbox", nil, 200); out["count"] != float64(0) {
		t.Fatal("replayed")
	}
	if _, ok := e.st.GetSession("codex:spoof"); ok {
		t.Fatal("metadata changed identity")
	}
	_, raw := e.do(t, "GET", "/api/state", nil)
	for _, secret := range []string{a.id, a.conn, a.code, b.id, b.code} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("pairing detail leaked")
		}
	}
	if !bytes.Contains(raw, []byte(`"mailbox":true`)) {
		t.Fatal("no workbench indicator")
	}
	if code, _ := e.do(t, "POST", "/api/mailbox/revoke", map[string]string{"sessionKey": a.key}); code != 200 {
		t.Fatal(code)
	}
	a.tool(t, e, "read_inbox", nil, 403)
	b.tool(t, e, "list_sessions", nil, 200)
	b.tool(t, e, "close_mailboxes", nil, 200)
	b.tool(t, e, "read_inbox", nil, 403)
	q.bind(t, e, 200)
	if code, _ := e.do(t, "POST", "/api/hooks/qwen", map[string]string{"hook_event_name": "SessionEnd", "session_id": "q"}); code != 200 {
		t.Fatal(code)
	}
	q.tool(t, e, "read_inbox", nil, 403)
}

// Exercise the HTTP handler with an explicitly cancellable request. The
// recorder is only inspected after ServeHTTP (including cleanup) returns.
func (p pairedClient) startRead(t *testing.T, e *testEnv, ctx context.Context, wait, limit int) <-chan *httptest.ResponseRecorder {
	t.Helper()
	args := map[string]any{"inbox": p.id, "wait": wait}
	if limit != 0 {
		args["limit"] = limit
	}
	body, err := json.Marshal(agentToolRequest{Caller: agentCallerPayload{Client: p.agent, Connection: p.conn}, Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequestWithContext(ctx, "POST", e.ts.URL+"/api/agent-tools/read_inbox", bytes.NewReader(body))
	req.Header.Set("X-Orbit-Token", e.token)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		w := httptest.NewRecorder()
		e.srv.ServeHTTP(w, req)
		done <- w
	}()
	return done
}

func inboxResult(t *testing.T, done <-chan *httptest.ResponseRecorder, status, count int) []map[string]any {
	t.Helper()
	select {
	case w := <-done:
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("read_inbox status %d, want %d with no-store", w.Code, status)
		}
		var out struct {
			Messages []map[string]any
			Count    int
			Error    string
		}
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.Count != count || len(out.Messages) != count ||
			(status == 200 && out.Messages == nil) || (status != 200 && out.Error == "") {
			t.Fatal("unexpected inbox response")
		}
		return out.Messages
	case <-time.After(3 * time.Second):
		t.Fatal("read_inbox did not return promptly")
		return nil
	}
}

func waitForMailboxReaders(t *testing.T, e *testEnv, want int) {
	t.Helper()
	m := &e.srv.mailboxes
	waitFor(t, 3*time.Second, "mailbox readers", func() bool {
		m.Lock()
		defer m.Unlock()
		return m.waiters == want
	})
}

func (p pairedClient) queue(e *testEnv, text string) string {
	return e.st.AddMessage(model.Message{Agent: p.agent, SessionKey: p.key, Delivery: "mcp-inbox", Text: text}).ID
}

func TestMailboxWaitConcurrent(t *testing.T) {
	e := newTestEnv(t)
	a := setupMailbox(t, e, "cursor", "one", strings.Repeat("1", 64))
	b := setupMailbox(t, e, "cursor", "two", a.conn)
	a.bind(t, e, 200)
	b.bind(t, e, 200)
	first := a.startRead(t, e, t.Context(), 20, 1)
	second := a.startRead(t, e, t.Context(), 20, 1)
	waitForMailboxReaders(t, e, 2)
	other := b.queue(e, "other session")
	one := a.queue(e, "first")
	waitForMailboxReaders(t, e, 1)
	two := a.queue(e, "second")
	x := inboxResult(t, first, 200, 1)[0]["id"]
	y := inboxResult(t, second, 200, 1)[0]["id"]
	if !(x == one && y == two || x == two && y == one) || e.st.DeliveryStatus(other) != "queued" {
		t.Fatal("duplicate, missing or cross-session delivery")
	}
	inboxResult(t, a.startRead(t, e, t.Context(), 0, 0), 200, 0)
	waitForMailboxReaders(t, e, 0)
}

func TestMailboxWaitBatch(t *testing.T) {
	e := newTestEnv(t)
	a := setupMailbox(t, e, "cursor", "one", strings.Repeat("1", 64))
	a.bind(t, e, 200)
	var ids []string
	for i := 0; i < 16; i++ {
		ids = append(ids, a.queue(e, "batch"))
	}
	rows := inboxResult(t, a.startRead(t, e, t.Context(), 20, 0), 200, 5)
	rows = append(rows, inboxResult(t, a.startRead(t, e, t.Context(), 20, 10), 200, 10)...)
	rows = append(rows, inboxResult(t, a.startRead(t, e, t.Context(), 20, 10), 200, 1)...)
	for i, row := range rows {
		if row["id"] != ids[i] {
			t.Fatal("lost FIFO order")
		}
	}
}

func TestMailboxWaitReplies(t *testing.T) {
	e := newTestEnv(t)
	a := setupMailbox(t, e, "cursor", "one", strings.Repeat("1", 64))
	b := setupMailbox(t, e, "cursor", "two", a.conn)
	a.bind(t, e, 200)
	b.bind(t, e, 200)
	parent := a.tool(t, e, "send_message", map[string]any{"to": b.key, "text": "question"}, 200)["id"]
	b.tool(t, e, "read_inbox", nil, 200)
	first := a.startRead(t, e, t.Context(), 20, 1)
	second := a.startRead(t, e, t.Context(), 20, 1)
	waitForMailboxReaders(t, e, 2)
	want := make(map[any]bool)
	for _, text := range []string{"reply one", "reply two"} {
		reply := b.tool(t, e, "send_message", map[string]any{"reply_to": parent, "text": text}, 200)
		want[reply["id"]] = true
	}
	for _, done := range []<-chan *httptest.ResponseRecorder{first, second} {
		row := inboxResult(t, done, 200, 1)[0]
		if !want[row["id"]] || row["replyTo"] != parent || row["from"] != b.key {
			t.Fatal("duplicate or unrelated reply")
		}
		delete(want, row["id"])
	}
	out := a.tool(t, e, "get_replies", map[string]any{"id": parent}, 200)
	if out["messages"].([]any)[0].(map[string]any)["state"] != "read" {
		t.Fatal("reply available twice")
	}
}

func TestMailboxWaitTimeout(t *testing.T) {
	e := newTestEnv(t)
	a := setupMailbox(t, e, "cursor", "one", strings.Repeat("1", 64))
	a.bind(t, e, 200)
	start := time.Now()
	done := a.startRead(t, e, t.Context(), 1, 0)
	waitForMailboxReaders(t, e, 1)
	// Unrelated changes must neither finish the read nor restart its timer.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		tick := time.NewTicker(20 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				e.st.NotifyViews()
			case <-stop:
				return
			}
		}
	}()
	inboxResult(t, done, 200, 0)
	if time.Since(start) < time.Second {
		t.Fatal("unrelated change ended wait")
	}
	waitForMailboxReaders(t, e, 0)
}

func TestMailboxWaitInterrupted(t *testing.T) {
	for _, reason := range []string{"cancel", "revoke", "expire", "sessionEnd"} {
		t.Run(reason, func(t *testing.T) {
			e := newTestEnv(t)
			a := setupMailbox(t, e, "cursor", "one", strings.Repeat("1", 64))
			a.bind(t, e, 200)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := a.startRead(t, e, ctx, 20, 0)
			waitForMailboxReaders(t, e, 1)
			status := 403
			m := &e.srv.mailboxes
			if reason == "revoke" {
				e.srv.closeMailboxes(a.key, agentCallerPayload{})
			}
			// Make the notification and interruption visible together before
			// the reader can lock the registry to settle the message.
			m.Lock()
			id := a.queue(e, "preserve")
			switch reason {
			case "cancel":
				cancel()
				status = 408
			case "expire":
				m.entries[a.id].until = 0
			case "sessionEnd":
				e.st.ApplyHookEvent(model.HookEvent{Agent: a.agent, SessionID: "one", Name: "SessionEnd"})
			}
			m.Unlock()
			inboxResult(t, done, status, 0)
			waitForMailboxReaders(t, e, 0)
			if e.st.DeliveryStatus(id) != "queued" {
				t.Fatal("interrupted request consumed mail")
			}
			if reason == "cancel" {
				inboxResult(t, a.startRead(t, e, ctx, 0, 0), 408, 0)
				inboxResult(t, a.startRead(t, e, t.Context(), 0, 0), 200, 1)
			}
		})
	}
}

func TestMailboxWaitIdleExpiry(t *testing.T) {
	e := newTestEnv(t)
	a := setupMailbox(t, e, "cursor", "one", strings.Repeat("1", 64))
	a.bind(t, e, 200)
	e.srv.mailboxes.entries[a.id].until = time.Now().Add(500 * time.Millisecond).UnixMilli()
	done := a.startRead(t, e, t.Context(), 20, 0)
	waitForMailboxReaders(t, e, 1)
	inboxResult(t, done, 403, 0)
	waitForMailboxReaders(t, e, 0)
}

func TestMailboxWaitCapacity(t *testing.T) {
	e := newTestEnv(t)
	a := setupMailbox(t, e, "cursor", "one", strings.Repeat("1", 64))
	a.bind(t, e, 200)
	var reads []<-chan *httptest.ResponseRecorder
	for range maxMailboxes {
		reads = append(reads, a.startRead(t, e, t.Context(), 20, 1))
	}
	waitForMailboxReaders(t, e, maxMailboxes)
	inboxResult(t, a.startRead(t, e, t.Context(), 20, 1), 429, 0)
	inboxResult(t, a.startRead(t, e, t.Context(), 0, 1), 200, 0)
	e.srv.closeMailboxes(a.key, agentCallerPayload{})
	for _, done := range reads {
		inboxResult(t, done, 403, 0)
	}
	waitForMailboxReaders(t, e, 0)
}

func TestMailboxOpenCodeSessionCheck(t *testing.T) {
	e := newTestEnv(t)
	p := setupMailbox(t, e, "opencode", "ses_A", strings.Repeat("1", 64))
	caller := map[string]any{"client": "opencode", "connection": p.conn, "hostSessionId": "ses_B"}
	code, res := callAgentTool(t, e, "request_pairing", caller, nil)
	if code != 200 {
		t.Fatal(code)
	}
	p.code = res["code"].(string)
	p.bind(t, e, 409)
	e.st.ApplyHookEvent(model.HookEvent{Agent: "opencode", Name: "SessionStart", SessionID: "ses_B"})
	p.key = "opencode:ses_B"
	p.bind(t, e, 200)
	for _, tc := range []struct {
		id     string
		status int
	}{{"ses_B", 200}, {"ses_A", 403}, {"", 200}} {
		caller["hostSessionId"] = tc.id
		if status, _ := callAgentTool(t, e, "read_inbox", caller, map[string]any{"inbox": res["inbox"]}); status != tc.status {
			t.Fatal(status)
		}
	}
}

func TestMailboxFiveClients(t *testing.T) {
	e := newTestEnv(t)
	var list []pairedClient
	for i, id := range hooks.ExtendedAgents {
		a := setupMailbox(t, e, id, "same", strings.Repeat(string("abcd1"[i]), 64))
		a.bind(t, e, 200)
		list = append(list, a)
		status, raw := e.do(t, "GET", "/api/mailbox/config/"+id, nil)
		var result struct{ Snippet, Location string }
		if status != 200 || json.Unmarshal(raw, &result) != nil || !json.Valid([]byte(result.Snippet)) || !strings.Contains(result.Snippet, id) || result.Location == "" {
			t.Fatal("invalid fragment", id)
		}
	}
	e.st.ApplyHookEvent(model.HookEvent{Agent: "claude", SessionID: "older", Name: "UserPromptSubmit", Prompt: "SECRET_FIXTURE", CWD: "SECRET_FIXTURE"})
	for i, a := range list {
		b := list[(i+1)%len(list)]
		rows, _ := json.Marshal(a.tool(t, e, "list_sessions", nil, 200))
		if bytes.Contains(rows, []byte("SECRET_FIXTURE")) {
			t.Fatal("prompt title leaked")
		}
		if a.tool(t, e, "send_message", map[string]any{"text": "ambiguous", "to": "same"}, 200)["delivered"] != false {
			t.Fatal("ambiguous sid")
		}
		send := a.tool(t, e, "send_message", map[string]any{"text": "question", "to": b.key}, 200)
		id := send["id"]
		if id == nil || send["state"] != "queued" {
			t.Fatal("not queued")
		}
		res := b.tool(t, e, "read_inbox", nil, 200)
		item := res["messages"].([]any)[0].(map[string]any)
		if item["from"] != a.key || item["text"] != "question" || item["id"] != id {
			t.Fatal("wrong envelope")
		}
		if list[(i+2)%5].tool(t, e, "send_message", map[string]any{"reply_to": id, "text": "wrong"}, 200)["delivered"] != false {
			t.Fatal("third-party reply")
		}
		if b.tool(t, e, "send_message", map[string]any{"reply_to": id, "text": "answer"}, 200)["delivered"] != true {
			t.Fatal("no reply")
		}
		if i%2 == 0 {
			result, _ := json.Marshal(a.tool(t, e, "get_replies", map[string]any{"id": id}, 200))
			if !bytes.Contains(result, []byte("answer")) {
				t.Fatal("missing answer")
			}
			if a.tool(t, e, "read_inbox", nil, 200)["count"] != float64(0) {
				t.Fatal("reply consumed twice")
			}
		} else {
			if a.tool(t, e, "read_inbox", nil, 200)["count"] != float64(1) {
				t.Fatal("missing reply")
			}
			result, _ := json.Marshal(a.tool(t, e, "get_replies", map[string]any{"id": id}, 200))
			if bytes.Contains(result, []byte("answer")) {
				t.Fatal("replayed reply")
			}
		}
	}
	if len(e.srv.HudSnapshot().AgentMessages) != 5 {
		t.Fatal("missing HUD threads")
	}
}

func TestMailboxExpiryAndConcurrency(t *testing.T) {
	e := newTestEnv(t)
	a := setupMailbox(t, e, "opencode", "demo", strings.Repeat("a", 64))
	e.srv.mailboxes.entries[a.id].until = 0
	a.bind(t, e, 409)
	a = setupMailbox(t, e, "opencode", "demo", a.conn)
	a.bind(t, e, 200)
	for i := 0; i < 8; i++ {
		e.st.AddMessage(model.Message{Agent: a.agent, SessionKey: a.key, Delivery: "mcp-inbox", Text: "payload"})
	}
	var wg sync.WaitGroup
	got := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, row := range e.st.ReadInbox(a.key, 1) {
				got <- row["id"].(string)
			}
		}()
	}
	wg.Wait()
	close(got)
	ids := map[string]bool{}
	for id := range got {
		ids[id] = true
	}
	if len(ids) != 8 {
		t.Fatal("duplicated delivery")
	}
	e.srv.mailboxes.Lock()
	e.srv.mailboxes.entries[a.id].until = time.Now().Add(-time.Second).UnixMilli()
	e.srv.mailboxes.Unlock()
	e.srv.expireMailboxes()
	a.tool(t, e, "list_sessions", nil, 403)
	if e.srv.mailboxActive(a.key) {
		t.Fatal("expired mailbox")
	}
}
