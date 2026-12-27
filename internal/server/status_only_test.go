package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"orbit/internal/model"
	"os"
	"path/filepath"
	"testing"
)

func TestStatusOnly(t *testing.T) {
	e := newTestEnv(t)
	t.Setenv("PATH", e.dir)
	for _, name := range []string{"gemini.cmd", "gemini"} {
		if err := os.WriteFile(filepath.Join(e.dir, name), nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	get := func(count int) {
		t.Helper()
		code, body := e.do(t, "GET", "/api/companion", nil)
		var res struct {
			Agents []struct {
				Agent     string
				Count     int
				Connected bool
			}
		}
		if code != 200 || json.Unmarshal(body, &res) != nil || len(res.Agents) != 6 {
			t.Fatalf("%d %s", code, body)
		}
		a := res.Agents[5]
		if a.Agent != "gemini" || a.Count != count || a.Connected {
			t.Fatal(a)
		}
	}
	e.st.ApplyHookEvent(model.HookEvent{Agent: "future", SessionID: "old", Name: "UserPromptSubmit"})
	if len(e.srv.HudSnapshot().Sessions) != 0 {
		t.Fatal("unrecognized legacy session counted")
	}
	get(0)
	post := func(agent, name string, want int) {
		t.Helper()
		code, body := e.do(t, "POST", "/api/hooks/"+agent, map[string]string{"session_id": "fixture", "hook_event_name": name, "prompt": "sentinel", "cwd": "sentinel", "tool_name": "sentinel"})
		if code != want || bytes.Contains(body, []byte("sentinel")) || want == 200 && string(bytes.TrimSpace(body)) != "{}" {
			t.Fatalf("%s %d %s", name, code, body)
		}
	}
	post("future", "SessionStart", 400)
	post("gemini", "PermissionRequest", 400)
	post("gemini", "BeforeAgent", 200)
	get(1)
	key := "gemini:fixture"
	sess, ok := e.st.GetSession(key)
	if !ok || sess.Status != model.StatusWorking {
		t.Fatal(sess)
	}
	if can, _ := e.srv.agentReachability(sess); can != false {
		t.Fatal(can)
	}
	if code, _ := e.do(t, http.MethodPost, "/api/messages", map[string]string{"sessionKey": key, "text": "sentinel"}); code != 400 {
		t.Fatal(code)
	}
	e.st.AddMessage(model.Message{Agent: "gemini", SessionKey: key, SessionID: "fixture", Text: "queued"})
	post("gemini", "AfterAgent", 200)
	snap := e.srv.HudSnapshot()
	data, _ := json.Marshal(snap)
	if bytes.Contains(data, []byte("sentinel")) || len(snap.Approvals) > 0 || len(snap.Sessions) != 1 || snap.Sessions[0].Status != model.StatusDone {
		t.Fatal(string(data))
	}
	if _, ok := e.st.ClaimMessage("gemini", key); !ok {
		t.Fatal("status callback consumed message")
	}
}
