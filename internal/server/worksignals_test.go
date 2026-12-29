package server

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"orbit/internal/model"
	"orbit/internal/store"
)

func workFixture(t testing.TB) (*Server, string, string) {
	t.Helper()
	root := t.TempDir()
	t.Setenv("ORBIT_DATA_DIR", root)
	s := &Server{Store: store.New(""), Token: "test-token", desks: map[string]*deskData{}}
	for i, name := range []string{"a", "b"} {
		client := fmt.Sprintf("client-%016x", i)
		id := fmt.Sprintf("project-%016x", i)
		dir := filepath.Join(root, name)
		profile := filepath.Join(root, "projects", client)
		for _, path := range []string{dir, profile} {
			if err := os.MkdirAll(path, 0700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(profile, "README.md"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		s.desks[id] = &deskData{deskProject: deskProject{ID: id, Client: client, Name: name, Folders: []string{dir}}}
	}
	return s, filepath.Join(root, "a"), filepath.Join(root, "b")
}

func workHook(s *Server, dir, id, text string) model.Session {
	key, _ := s.Store.ApplyHookEvent(model.HookEvent{Agent: "codex", SessionID: id, CWD: dir, Name: "UserPromptSubmit", Prompt: text})
	sess, _ := s.Store.GetSession(key)
	return sess
}
func workRead(s *Server) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/api/work-signals", nil)
	req.Header.Set("X-Orbit-Token", s.Token)
	w := httptest.NewRecorder()
	s.handleWorkSignals(w, req)
	return w
}
func workResult(t *testing.T, s *Server) workSnapshot {
	t.Helper()
	w := workRead(s)
	var v workSnapshot
	if w.Code != 200 || w.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(w.Body.Bytes(), &v) != nil || len(v.Projects) != 2 || v.Sessions == nil || v.Projects[0].Signals == nil {
		t.Fatal(w.Code, w.Body.String())
	}
	return v
}

func TestWorkSignalsPermissions(t *testing.T) {
	s, _, _ := workFixture(t)
	for _, tc := range []struct {
		method, token string
		code          int
	}{{"GET", "", 401}, {"GET", "bad", 401}, {"POST", s.Token, 405}} {
		req := httptest.NewRequest(tc.method, "/api/work-signals?token="+s.Token, nil)
		req.Header.Set("X-Orbit-Token", tc.token)
		w := httptest.NewRecorder()
		s.handleWorkSignals(w, req)
		if w.Code != tc.code {
			t.Fatal(w.Code)
		}
	}
	workResult(t, s)
}

func TestWorkSignalsScope(t *testing.T) {
	s, a, b := workFixture(t)
	outside := a + "-else"
	if err := os.Mkdir(outside, 0700); err != nil {
		t.Fatal(err)
	}
	for _, sess := range []model.Session{workHook(s, outside, "x", "outside"), workHook(s, a, "unknown", "anonymous"), workHook(s, a, "internal", "## memory writing agent"), workHook(s, "", "global", "global")} {
		s.recordWorkSignal(sess)
	}
	first := workHook(s, a, "same", "only in A")
	s.recordWorkSignal(first)
	s.recordWorkSignal(first)
	s.Store.ApplyHookEvent(model.HookEvent{Agent: "codex", SessionID: "same", Name: "PreToolUse", ToolName: "private tool"})
	v := workResult(t, s)
	if len(v.Sessions) != 1 || len(v.Projects[0].Signals) != 2 || len(v.Projects[1].Signals) != 0 {
		t.Fatal(v)
	}
	for _, sig := range v.Projects[0].Signals {
		if sig.Session != "codex:same" || sig.Agent != "codex" || sig.At < first.LastEventAt || (sig.Kind == "user" && sig.Text != "only in A") {
			t.Fatal(sig)
		}
	}
	second := workHook(s, b, "same", "only in B")
	s.recordWorkSignal(second)
	v = workResult(t, s)
	raw := workRead(s).Body.String()
	if strings.Contains(raw, "only in A") || strings.Contains(raw, "private tool") || !strings.Contains(raw, "only in B") || len(v.Projects[0].Signals) != 0 || len(v.Projects[1].Signals) != 2 {
		t.Fatal(raw)
	}
	s.desks["project-0000000000000000"].Folders = []string{b}
	if len(workResult(t, s).Sessions) != 0 {
		t.Fatal("overlapping roots")
	}
}

func TestWorkSignalsHistory(t *testing.T) {
	s, a, _ := workFixture(t)
	old := workHook(s, a, "one", "历史内容")
	p := s.desks["project-0000000000000000"]
	p.Changes = []deskEvent{{Session: old.Key, At: old.LastEventAt, Kind: "working"}}
	time.Sleep(3 * time.Millisecond)
	s.Store.ApplyHookEvent(model.HookEvent{Agent: "codex", SessionID: "one", Name: "Stop", LastMessage: strings.Repeat("好", 600)})
	s.recordWorkSignal(workHook(s, a, "two", "password=never-show"))
	v := workResult(t, s)
	seen := map[string]string{}
	for _, sig := range v.Projects[0].Signals {
		if sig.Kind != "status" {
			seen[sig.Kind] = sig.Text
		}
	}
	if seen["user"] != "历史内容" || utf8.RuneCountInString(seen["assistant"]) != store.TurnPreviewRunes+1 || strings.Contains(workRead(s).Body.String(), "never-show") {
		t.Fatal(seen)
	}
	s.Store.PruneTurns(time.Now().UnixMilli() + store.TurnRetentionMs + 1000)
	if len(workResult(t, s).Projects[0].Signals) != 2 {
		t.Fatal("pruned text retained")
	}
}

func TestWorkSignalsConcurrent(t *testing.T) {
	s, a, _ := workFixture(t)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				s.recordWorkSignal(workHook(s, a, fmt.Sprintf("%d-%d", i, j), "update"))
				if workRead(s).Code != 200 {
					t.Error("read failed")
				}
			}
		}()
	}
	wg.Wait()
	if len(workResult(t, s).Projects[0].Signals) != 120 {
		t.Fatal("signal limit")
	}
}

func BenchmarkWorkSignals(b *testing.B) {
	s, a, _ := workFixture(b)
	for i := 0; i < 100; i++ {
		s.recordWorkSignal(workHook(s, a, fmt.Sprint(i), "update"))
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		workRead(s)
	}
}

func TestWorkSignalsHTTP(t *testing.T) {
	e := newTestEnv(t)
	code, body := e.do(t, "POST", "/api/projects", map[string]string{"Kind": "client", "Title": "Synthetic"})
	var profile struct{ Client string }
	if code != 200 || json.Unmarshal(body, &profile) != nil {
		t.Fatal(code, string(body))
	}
	dir := t.TempDir()
	code, body = e.do(t, "POST", "/api/workspaces", deskInput{Action: "save", Name: "Fixture", Client: profile.Client, Folders: []string{dir}})
	if code != 200 {
		t.Fatal(code, string(body))
	}
	for _, name := range []string{"UserPromptSubmit", "Stop", "SessionEnd"} {
		code, body = e.do(t, "POST", "/api/hooks/zcode", map[string]string{
			"hook_event_name": name, "session_id": "fixture", "cwd": dir, "prompt": "synthetic question", "last_assistant_message": "synthetic answer",
		})
		if code != 200 {
			t.Fatal(code, string(body))
		}
	}
	code, body = e.do(t, "GET", "/api/work-signals", nil)
	var got workSnapshot
	if code != 200 || json.Unmarshal(body, &got) != nil || len(got.Projects) != 1 || len(got.Sessions) != 1 {
		t.Fatal(code, string(body))
	}
	kinds := map[string]string{}
	for _, signal := range got.Projects[0].Signals {
		if signal.Session != "zcode:fixture" || signal.At < 1_000_000_000_000 {
			t.Fatal(signal)
		}
		kinds[signal.Kind] = signal.Text
	}
	if kinds["user"] != "synthetic question" || kinds["assistant"] != "synthetic answer" || kinds["status"] != "idle" {
		t.Fatal(string(body))
	}
}

func TestWorkSignalsReassign(t *testing.T) {
	s, a, _ := workFixture(t)
	dir := t.TempDir()
	s.recordWorkSignal(workHook(s, dir, "unmapped", "prior global prompt"))
	s.recordWorkSignal(workHook(s, a, "mapped", "prior project prompt"))
	s.desks["project-0000000000000000"].Folders = nil
	s.desks["project-0000000000000001"].Folders = []string{dir, a}
	got := workResult(t, s)
	if len(got.Sessions) != 2 || len(got.Projects[1].Signals) != 2 || strings.Contains(workRead(s).Body.String(), "prior") {
		t.Fatal(got)
	}
}
