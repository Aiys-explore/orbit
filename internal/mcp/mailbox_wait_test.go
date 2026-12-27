package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/acp"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/server"
	"orbit/internal/store"
)

type rpcLines chan string

func (out rpcLines) Write(p []byte) (int, error) {
	out <- string(p)
	return len(p), nil
}

type mailboxPipe struct {
	in   *io.PipeWriter
	out  rpcLines
	done chan struct{}
}

func openMailboxPipe(t *testing.T, client string) *mailboxPipe {
	t.Helper()
	r, w := io.Pipe()
	p := &mailboxPipe{w, make(rpcLines, maxMailboxWaits+8), make(chan struct{})}
	go func() {
		defer close(p.done)
		defer r.Close()
		var stderr bytes.Buffer
		if Run(Options{Client: client, Stdin: r, Stdout: p.out, Stderr: &stderr}) != 0 || stderr.Len() != 0 {
			t.Error("unexpected exit or stderr")
		}
	}()
	t.Cleanup(func() { p.close(t) })
	return p
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for MCP or loopback daemon")
		var zero T
		return zero
	}
}

func (p *mailboxPipe) send(t *testing.T, line string) {
	t.Helper()
	if _, err := io.WriteString(p.in, line+"\n"); err != nil {
		t.Fatal(err)
	}
}

func (p *mailboxPipe) read(t *testing.T, id string) mailboxResponse {
	t.Helper()
	var resp mailboxResponse
	line := receive(t, p.out)
	if !strings.HasSuffix(line, "\n") || json.Unmarshal([]byte(line), &resp) != nil || string(resp.ID) != id {
		t.Fatalf("expected a single response for %s, got id %s", id, resp.ID)
	}
	return resp
}

func (p *mailboxPipe) close(t *testing.T) {
	t.Helper()
	p.in.Close()
	receive(t, p.done)
	if len(p.out) != 0 {
		t.Error("unexpected extra response")
	}
}

func mailboxRoundTrips(t *testing.T, client string, lines ...string) ([]mailboxResponse, string) {
	t.Helper()
	p := openMailboxPipe(t, client)
	var responses []mailboxResponse
	var out strings.Builder
	for _, line := range lines {
		p.send(t, line)
		raw := receive(t, p.out)
		var resp mailboxResponse
		if json.Unmarshal([]byte(raw), &resp) != nil {
			t.Fatal("invalid protocol output")
		}
		responses = append(responses, resp)
		out.WriteString(raw)
	}
	p.close(t)
	return responses, out.String()
}

func rpcWithID(id, name, args string) string {
	return strings.Replace(mailboxRPC(name, args), `"id":1`, `"id":`+id, 1)
}

func TestMailboxWaitMultiplex(t *testing.T) {
	started := make(chan string, 2)
	first, second := make(chan struct{}), make(chan struct{})
	calls := mailboxDaemon(t, func(w http.ResponseWriter, c mailboxCall) {
		if c.name == "request_pairing" {
			box := strings.TrimPrefix(c.Caller["hostSessionId"].(string), "session")
			io.WriteString(w, strings.Replace(syntheticPairing, "box-A", "box-"+box, 1))
			return
		}
		if c.Arguments["wait"] == float64(20) {
			started <- c.name
			release := first
			if c.name == "get_replies" {
				release = second
			}
			select {
			case <-release:
			case <-c.done:
				return
			}
		}
		fmt.Fprintf(w, `{"tool":%q,"box":%q}`, c.name, c.Arguments["inbox"])
	})
	p := openMailboxPipe(t, "opencode")
	send := func(box, id, name, args string) {
		line := rpcWithID(id, name, args)
		p.send(t, strings.Replace(line, `"_meta":{`, `"_meta":{"ai.opencode/sessionID":"session`+box+`",`, 1))
	}
	send("A", "1", "request_pairing", "{}")
	p.read(t, "1")
	const big = "9007199254740993"
	const str = `"9007199254740993"`
	send("A", big, "read_inbox", `{"inbox":"box-A","wait":20}`)
	if receive(t, started) != "read_inbox" {
		t.Fatal("missing first wait")
	}
	p.send(t, `{"id":"ping","method":"ping"}`)
	if p.read(t, `"ping"`).Error != nil {
		t.Fatal("ping failed")
	}
	send("B", "2", "request_pairing", "{}")
	p.read(t, "2")
	send("B", str, "get_replies", `{"inbox":"box-B","wait":20}`)
	if receive(t, started) != "get_replies" {
		t.Fatal("missing second wait")
	}
	send("B", "3", "send_message", `{"inbox":"box-B","to":"cursor:other","text":"synthetic"}`)
	send("B", "4", "read_inbox", `{"inbox":"box-B"}`)
	check := func(id, name, box string) {
		t.Helper()
		resp := p.read(t, id)
		want := fmt.Sprintf(`{"tool":%q,"box":%q}`, name, box)
		if resp.Error != nil || resp.Result.IsError || len(resp.Result.Content) != 1 || resp.Result.Content[0].Text != want {
			t.Fatal("wrong result or crossed inbox")
		}
	}
	check("3", "send_message", "box-B")
	check("4", "read_inbox", "box-B")
	close(second)
	check(str, "get_replies", "box-B")
	close(first)
	check(big, "read_inbox", "box-A")
	p.close(t)
	got := calls()
	if len(got) != 7 || got[6].name != "close_mailboxes" || len(got[6].Caller) != 2 {
		t.Fatal("wrong call count or cleanup identity")
	}
	for _, c := range got[0:6] {
		if c.Caller["connection"] != got[0].Caller["connection"] ||
			(c.name != "request_pairing" && c.Caller["hostSessionId"] != "session"+strings.TrimPrefix(c.Arguments["inbox"].(string), "box-")) {
			t.Fatal("lost connection or host session")
		}
	}
}

func TestMailboxWaitCancel(t *testing.T) {
	for _, name := range []string{"read_inbox", "get_replies"} {
		t.Run(name, func(t *testing.T) {
			started, cancelled := make(chan struct{}), make(chan struct{})
			mail := make(chan string, 1)
			mailboxDaemon(t, func(w http.ResponseWriter, c mailboxCall) {
				switch c.name {
				case "request_pairing":
					io.WriteString(w, syntheticPairing)
				case name:
					if c.Arguments["wait"] != nil {
						close(started)
						defer close(cancelled)
					}
					select {
					case <-c.done:
					case text := <-mail:
						io.WriteString(w, text)
					}
				}
			})
			p := openMailboxPipe(t, "cursor")
			p.send(t, mailboxRPC("request_pairing", "{}"))
			p.read(t, "1")
			p.send(t, rpcWithID(`"7"`, name, `{"inbox":"box-A","wait":20}`))
			receive(t, started)
			p.send(t, `{"method":"notifications/cancelled","params":{"requestId":7}}`)
			p.send(t, `{"id":2,"method":"ping"}`)
			p.read(t, "2")
			select {
			case <-cancelled:
				t.Fatal("numeric ID cancelled string ID")
			default:
			}
			p.send(t, `{"method":"notifications/cancelled","params":{"requestId":"\u0037"}}`)
			receive(t, cancelled)
			mail <- "new mail"
			p.send(t, rpcWithID("3", name, `{"inbox":"box-A"}`))
			if resp := p.read(t, "3"); len(resp.Result.Content) != 1 || resp.Result.Content[0].Text != "new mail" {
				t.Fatal("cancelled request consumed a later message")
			}
		})
	}
}

func TestMailboxWaitLimitAndEOF(t *testing.T) {
	started := make(chan struct{}, maxMailboxWaits+2)
	cancelled := make(chan struct{}, cap(started))
	calls := mailboxDaemon(t, func(w http.ResponseWriter, c mailboxCall) {
		if c.name == "request_pairing" {
			io.WriteString(w, syntheticPairing)
		} else if c.Arguments["wait"] != nil {
			started <- struct{}{}
			<-c.done
			cancelled <- struct{}{}
		}
	})
	p := openMailboxPipe(t, "gemini")
	p.send(t, mailboxRPC("request_pairing", "{}"))
	p.read(t, "1")
	const args = `{"inbox":"box-A","wait":20}`
	for i := range maxMailboxWaits {
		p.send(t, rpcWithID(fmt.Sprint(i+10), "read_inbox", args))
	}
	for range maxMailboxWaits {
		receive(t, started)
	}
	p.send(t, rpcWithID("10", "read_inbox", args))
	if err := p.read(t, "10").Error; err == nil || err.Code != -32600 {
		t.Fatal("duplicate request replaced active wait")
	}
	p.send(t, rpcWithID("2", "get_replies", args))
	if err := p.read(t, "2").Error; err == nil || err.Code != -32000 {
		t.Fatal("wait limit not shared")
	}
	p.send(t, rpcWithID("3", "read_inbox", `{"inbox":"box-A"}`))
	if resp := p.read(t, "3"); resp.Error != nil || resp.Result.IsError {
		t.Fatal("immediate read blocked at capacity")
	}
	p.close(t)
	for range maxMailboxWaits {
		receive(t, cancelled)
	}
	if got := calls(); len(got) != maxMailboxWaits+3 || got[len(got)-1].name != "close_mailboxes" {
		t.Fatal("unexpected calls or missing cleanup")
	}
}

func newMailboxTestServer(t *testing.T) *server.Server {
	t.Helper()
	dir := t.TempDir()
	for _, key := range []string{"ORBIT_DATA_DIR", "HOME", "USERPROFILE", "LOCALAPPDATA", "APPDATA", "XDG_CONFIG_HOME", "COPILOT_HOME", "GEMINI_CLI_HOME", "QWEN_HOME", "PATH"} {
		t.Setenv(key, dir)
	}
	marker := filepath.Join(dir, "Cursor", "User", "settings.json")
	if err := os.MkdirAll(filepath.Dir(marker), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(marker, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	st := store.New("")
	return server.New(st, "synthetic", "fake", "test", acp.NewManager(st))
}

func pairTestMailbox(t *testing.T, srv *server.Server, p *mailboxPipe, sid string) string {
	t.Helper()
	srv.Store.ApplyHookEvent(model.HookEvent{Agent: "cursor", Name: "SessionStart", SessionID: sid})
	p.send(t, mailboxRPC("request_pairing", "{}"))
	var pair struct{ Code, Inbox string }
	res := p.read(t, "1")
	if len(res.Result.Content) != 1 || json.Unmarshal([]byte(res.Result.Content[0].Text), &pair) != nil || pair.Inbox == "" {
		t.Fatal("missing test pairing")
	}
	req := httptest.NewRequest("POST", "http://127.0.0.1/api/mailbox/pair", strings.NewReader(fmt.Sprintf(`{"sessionKey":"cursor:%s","code":%q}`, sid, pair.Code)))
	req.Header.Set("X-Orbit-Token", "synthetic")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("test pairing failed with HTTP %d", rec.Code)
	}
	return pair.Inbox
}

// Run through the real HTTP handler and Store, with a private daemon and a
// synthetic client marker. Observe handler exit before delivering new mail.
func TestMailboxWaitCancelThroughDaemon(t *testing.T) {
	srv := newMailboxTestServer(t)
	st := srv.Store
	started := make(chan struct{}, 2)
	finished := make(chan int, 2)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/agent-tools/read_inbox" {
			srv.ServeHTTP(w, r)
			return
		}
		started <- struct{}{}
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, r)
		finished <- rec.Code
		w.WriteHeader(rec.Code)
		w.Write(rec.Body.Bytes())
	}))
	t.Cleanup(ts.Close)
	if err := config.WriteDaemonInfo(model.DaemonInfo{URL: ts.URL, Port: 1, Token: "synthetic"}); err != nil {
		t.Fatal(err)
	}
	p := openMailboxPipe(t, "cursor")
	inbox := pairTestMailbox(t, srv, p, "test")
	p.send(t, rpcWithID("42", "read_inbox", fmt.Sprintf(`{"inbox":%q,"wait":20}`, inbox)))
	receive(t, started)
	p.send(t, `{"method":"notifications/cancelled","params":{"requestId":42}}`)
	if code := receive(t, finished); code != http.StatusRequestTimeout {
		t.Fatalf("cancelled handler returned %d", code)
	}
	msg := st.AddMessage(model.Message{Agent: "cursor", SessionKey: "cursor:test", Text: "after cancel", Delivery: "mcp-inbox"})
	p.send(t, rpcWithID("43", "read_inbox", fmt.Sprintf(`{"inbox":%q}`, inbox)))
	res := p.read(t, "43")
	if len(res.Result.Content) != 1 || !strings.Contains(res.Result.Content[0].Text, msg.ID) || st.DeliveryStatus(msg.ID) != "delivered" {
		t.Fatal("next read missed mail")
	}
}

// Exercise both tool surfaces together: a paired idle reader takes the
// question once, then the sender can safely retry the send and replay replies.
func TestMailboxReliableReplies(t *testing.T) {
	srv := newMailboxTestServer(t)
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	if err := config.WriteDaemonInfo(model.DaemonInfo{URL: ts.URL, Port: 1, Token: "synthetic"}); err != nil {
		t.Fatal(err)
	}
	a, b := openMailboxPipe(t, "cursor"), openMailboxPipe(t, "cursor")
	from := pairTestMailbox(t, srv, a, "a")
	to := pairTestMailbox(t, srv, b, "b")
	srv.Store.UpdateSession("cursor:b", func(s *model.Session) { s.Title = "PRIVATE_TITLE" })
	type result struct {
		ID, Cursor string
		Idempotent bool
		Messages   []struct {
			ID, Text, State string
			Replies         []struct{ ID, Text string }
		}
	}
	read := func(p *mailboxPipe, id string) result {
		t.Helper()
		resp := p.read(t, id)
		var v result
		if resp.Error != nil || resp.Result.IsError || len(resp.Result.Content) != 1 ||
			strings.Contains(resp.Result.Content[0].Text, "PRIVATE_TITLE") ||
			json.Unmarshal([]byte(resp.Result.Content[0].Text), &v) != nil {
			t.Fatalf("unexpected or unredacted tool response for %s", id)
		}
		return v
	}
	b.send(t, rpcWithID("2", "read_inbox", fmt.Sprintf(`{"inbox":%q,"wait":20}`, to)))
	args := fmt.Sprintf(`{"inbox":%q,"to":"cursor:b","text":"question","idempotency_key":"send-1"}`, from)
	a.send(t, rpcWithID("3", "send_message", args))
	parent := read(a, "3").ID
	items := read(b, "2").Messages
	if parent == "" || len(items) != 1 || items[0].ID != parent || items[0].Text != "question" {
		t.Fatal("idle reader missed or duplicated question")
	}
	a.send(t, rpcWithID("4", "send_message", args))
	if retry := read(a, "4"); !retry.Idempotent || retry.ID != parent {
		t.Fatal("retry did not return original message")
	}
	b.send(t, rpcWithID("5", "read_inbox", fmt.Sprintf(`{"inbox":%q}`, to)))
	if len(read(b, "5").Messages) != 0 {
		t.Fatal("retry queued a duplicate")
	}

	query := fmt.Sprintf(`{"inbox":%q,"id":%q,"cursor":"","wait":20}`, from, parent)
	a.send(t, rpcWithID("6", "get_replies", query))
	b.send(t, rpcWithID("7", "send_message", fmt.Sprintf(`{"inbox":%q,"reply_to":%q,"text":"answer"}`, to, parent)))
	reply := read(b, "7").ID
	for _, id := range []string{"6", "8"} {
		if id == "8" {
			a.send(t, rpcWithID(id, "get_replies", query))
		}
		v := read(a, id)
		if reply == "" || v.Cursor != reply || len(v.Messages) != 1 || len(v.Messages[0].Replies) != 1 ||
			v.Messages[0].Replies[0].ID != reply || v.Messages[0].Replies[0].Text != "answer" {
			t.Fatal("cursor replay lost the reply")
		}
	}
	a.send(t, rpcWithID("9", "get_replies", fmt.Sprintf(`{"inbox":%q,"id":%q,"cursor":%q}`, from, parent, reply)))
	if rows := read(a, "9").Messages; len(rows) != 1 || rows[0].State != "read" || len(rows[0].Replies) != 0 {
		t.Fatal("advanced cursor returned the same reply")
	}
	a.send(t, rpcWithID("10", "read_inbox", fmt.Sprintf(`{"inbox":%q}`, from)))
	if len(read(a, "10").Messages) != 0 {
		t.Fatal("reply consumed by both get_replies and read_inbox")
	}
}
