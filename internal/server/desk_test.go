package server

import (
	"encoding/json"
	"orbit/internal/model"
	"os"
	"path/filepath"
	"testing"
)

func TestDeskOwnershipAndStorage(t *testing.T) {
	e := newTestEnv(t)
	post := func(action string, in deskInput, want int) deskData {
		t.Helper()
		in.Action = action
		code, b := e.do(t, "POST", "/api/workspaces", in)
		if code != want {
			t.Fatalf("%s status %d %s", action, code, b)
		}
		var res struct {
			Project deskProject
			Events  []deskEvent
			Changes []deskEvent
		}
		if want == 200 && json.Unmarshal(b, &res) != nil {
			t.Fatal("read desk")
		}
		return deskData{res.Project, deskLog{res.Events, res.Changes}}
	}
	client := func() string {
		code, b := e.do(t, "POST", "/api/projects", map[string]string{"Kind": "client", "Title": "Report"})
		var c struct{ Client string }
		if code != 200 || json.Unmarshal(b, &c) != nil {
			t.Fatal(code)
		}
		return c.Client
	}
	a, b := client(), client()
	root := filepath.Join(e.dir, "reports")
	outside := root + "-private"
	child := filepath.Join(root, "nested")
	for _, dir := range []string{child, outside} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	cfg := deskInput{Client: a, Name: "desk", Folders: []string{root}}
	p := post("save", cfg, 200)
	cfg.ID, cfg.Revision = p.ID, p.Revision
	post("save", deskInput{Client: b, Name: "overlap", Folders: []string{child}}, 400)
	post("save", deskInput{Client: b, Name: "network", Folders: []string{"//remote/test"}}, 400)
	post("read", deskInput{Client: b, ID: p.ID}, 404)
	for _, x := range []struct{ sid, dir string }{{"a", root}, {"b", child}, {"c", outside}} {
		e.st.ApplyHookEvent(model.HookEvent{Agent: "codex", SessionID: x.sid, Name: "UserPromptSubmit", Prompt: "private chat", CWD: x.dir})
	}
	call := func(sid, action string, job deskEvent, ok bool) deskEvent {
		t.Helper()
		r, err := e.srv.agentProject(agentCallerPayload{Client: "codex", MetaSessionID: sid}, map[string]any{"action": action, "task": job.Task, "revision": job.ID, "body": "audit"})
		if (err == "") != ok {
			t.Fatalf("%s %s %s", sid, action, err)
		}
		ev, _ := r.(deskEvent)
		return ev
	}
	call("a", "list", deskEvent{}, false)
	cfg.Agents = true
	p = post("save", cfg, 200)
	post("save", cfg, 400)
	cfg.Revision = p.Revision
	call("c", "list", deskEvent{}, false)
	if len(p.Changes) != 2 {
		t.Fatalf("changes %#v", p.Changes)
	}
	job := post("offer", deskInput{Client: a, ID: p.ID, Title: "test", Body: "check"}, 200).Events[0]
	claimed := call("a", "claim", job, true)
	call("b", "claim", job, false)
	call("b", "claim", claimed, false)
	call("b", "progress", claimed, false)
	call("a", "finish", claimed, false)
	call("a", "merge", claimed, false)
	next := call("a", "handoff", claimed, true)
	done := call("b", "claim", next, true)
	e.srv.desks = nil // reload immutable handoff notes from disk
	p = post("read", cfg, 200)
	if got := p.tasks()[0]; got.ID != done.ID || got.Session != "codex:b" || got.Body != "audit" || len(p.Changes) != 2 {
		t.Fatalf("reload %+v", got)
	}
	post("finish", deskInput{Client: a, ID: p.ID, Task: done.Task, Revision: done.ID, Body: "final"}, 200)
	call("b", "progress", done, false)
	cfg.Folders = nil
	post("save", cfg, 200)
	call("a", "list", deskEvent{}, false)
	post("turns", deskInput{Client: a, ID: p.ID, Session: "codex:a"}, 409)
}
func TestDeskFileScope(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "handoff"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"AGENTS.md", "other.md", "handoff/todo.md", "handoff/ignore.exe", "handoff.md"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("note"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(outside, "private.md"), []byte("out of scope"), 0600); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(filepath.Join(outside, "private.md"), filepath.Join(dir, "handoff", "link.md"))
	path, err := deskFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := deskFiles(&deskData{deskProject: deskProject{Folders: []string{path}}})
	if len(files) != 3 {
		t.Fatalf("scope %v", files)
	}
	for _, f := range files {
		if f.Text != "note" {
			t.Fatal("unexpected external content")
		}
	}
}
