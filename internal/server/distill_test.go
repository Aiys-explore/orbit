package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDistillationSourcesAndScope(t *testing.T) {
	prompt, e := summaryPrompt([]memoryExcerpt{{"private-label", "redacted sentence", &deskRef{"private-session", "turn-id"}}})
	if e != nil || strings.Contains(prompt, "private-") || strings.Contains(prompt, "turn-id") || !strings.Contains(prompt, "redacted sentence") {
		t.Fatal("reference metadata exposed")
	}
	if _, e = summaryPrompt([]memoryExcerpt{{Label: "label", Text: strings.Repeat("x", 16000)}}); e == nil {
		t.Fatal("too long")
	}
	good := `{"ideas":[{"title":"T","body":"B","scope":"uncertain","reason":"conflict","evidence":[1,2]}]}`
	candidates, err := parseIdeas("```json\n"+good+"\n```", 2)
	if err != nil || len(candidates) != 1 || !projectNoteID.MatchString(candidates[0].ID) {
		t.Fatal(err)
	}
	for _, bad := range []string{"{}", "null", good + " extra", strings.Replace(good, "uncertain", "publish", 1), strings.Replace(good, "[1,2]", "[1,1]", 1), strings.Replace(good, "[1,2]", "[3]", 1), strings.Replace(good, "[1,2]", "[]", 1)} {
		if _, err := parseIdeas(bad, 2); err == nil {
			t.Fatal("accepted invalid output")
		}
	}
}
func TestDistillationDecisions(t *testing.T) {
	e := newTestEnv(t)
	post := func(url string, v any, code int) []byte {
		t.Helper()
		got, raw := e.do(t, "POST", url, v)
		if got != code {
			t.Fatalf("%s %d %s", url, got, raw)
		}
		return raw
	}
	var c struct{ Client string }
	if json.Unmarshal(post("/api/projects", projectNote{Kind: "client", Title: "Demo"}, 200), &c) != nil {
		t.Fatal("client")
	}
	newDesk := func(folder string) deskProject {
		t.Helper()
		dir := filepath.Join(e.dir, folder)
		if os.Mkdir(dir, 0700) != nil {
			t.Fatal("mkdir")
		}
		var res struct{ Project deskProject }
		if json.Unmarshal(post("/api/workspaces", deskInput{Client: c.Client, Name: folder, Action: "save", Folders: []string{dir}}, 200), &res) != nil {
			t.Fatal("project")
		}
		return res.Project
	}
	p, other := newDesk("reports"), newDesk("other")
	const url = "/api/workspaces/memory"
	req := memoryRequest{Client: c.Client, ID: p.ID, Action: "summarize", Agent: "codex", Revision: p.Revision}
	post(url, req, 409)
	req.Confirm = true
	req.Inputs = []memoryExcerpt{{"label", "text", &deskRef{"unknown", "turn-x"}}}
	post(url, req, 409)
	s := e.srv.desks[p.ID]
	r := memoryReview{Batch: "b", Inputs: []memoryExcerpt{{Label: "evidence"}}, Ideas: []memoryIdea{
		{ID: "note-0000000000000001", Scope: "uncertain", Evidence: []int{1}},
		{ID: "note-0000000000000002", Scope: "project", Evidence: []int{1}},
		{ID: "note-0000000000000003", Scope: "client", Evidence: []int{1}},
	}}
	raw, _ := json.Marshal(r)
	if os.WriteFile(s.reviewPath(), raw, 0600) != nil {
		t.Fatal("pending")
	}
	req = memoryRequest{Client: c.Client, ID: p.ID, Action: "approve", Batch: "b", Item: r.Ideas[0].ID, Title: "Edited", Body: "only here", Scope: "project"}
	post(url, req, 409)
	req.Confirm = true
	req.Scope = "uncertain"
	post(url, req, 409)
	req.Scope = "project"
	req.Batch = "stale"
	post(url, req, 409)
	req.Batch = "b"
	req.ID = other.ID
	post(url, req, 409)
	req.ID = p.ID
	post(url, req, 200)
	post(url, req, 409)
	check := func(n int) {
		t.Helper()
		_, raw := e.do(t, "GET", "/api/projects?client="+c.Client, nil)
		var v struct{ Notes []projectNote }
		if json.Unmarshal(raw, &v) != nil || len(v.Notes) != n || strings.Contains(string(raw), "only here") {
			t.Fatal("unexpected shared history")
		}
	}
	check(1)
	req.Item = r.Ideas[1].ID
	req.Scope = "client"
	req.Body = "shared"
	post(url, req, 200)
	check(2)
	req.Item = r.Ideas[2].ID
	req.Action = "dismiss"
	post(url, req, 200)
	check(2)
	saved, err := s.readReview()
	if err != nil || len(saved.Ideas) != 0 || len(saved.Local) != 1 || saved.Local[0].Title != "Edited" || len(saved.Inputs) != 0 {
		t.Fatal("approval persistence")
	}
	brief := func(p deskProject) deskBrief {
		t.Helper()
		var b deskBrief
		if json.Unmarshal(post("/api/workspaces/brief", map[string]string{"CWD": p.Folders[0]}, 200), &b) != nil {
			t.Fatal("bad preview")
		}
		return b
	}
	if brief(p).Text != "" {
		t.Fatal("carry must be opt-in")
	}
	enable := func(p deskProject) deskProject {
		var out struct{ Project deskProject }
		req := deskInput{Action: "save", Name: p.Name, ID: p.ID, Client: p.Client, Revision: p.Revision, Folders: p.Folders, Carry: true}
		if json.Unmarshal(post("/api/workspaces", req, 200), &out) != nil {
			t.Fatal("save")
		}
		return out.Project
	}
	p, other = enable(p), enable(other)
	a, b := brief(p), brief(other)
	if !strings.Contains(a.Text, "only here") || !strings.Contains(a.Text, "shared") || strings.Contains(a.Text, "evidence") || strings.Contains(b.Text, "only here") || !strings.Contains(b.Text, "shared") {
		t.Fatal("wrong carry scope")
	}
	if _, err := e.srv.attachBrief("hello", a.Revision, other.Folders[0], "", false); err == nil {
		t.Fatal("wrong target accepted")
	}
	post("/api/workspaces", deskInput{Action: "offer", ID: other.ID, Client: c.Client, Title: "active", Body: "only second"}, 200)
	post("/api/agent-tasks", map[string]string{"prompt": "hello", "agent": "codex", "cwd": other.Folders[0], "briefRevision": b.Revision}, 409)
	if !strings.Contains(brief(other).Text, "only second") || strings.Contains(brief(p).Text, "only second") {
		t.Fatal("progress crossed projects")
	}
	if got, err := e.srv.attachBrief("hello", a.Revision, p.Folders[0], "", false); err != nil || got != "hello\n\n"+a.Text {
		t.Fatal("preview mismatch")
	}
	post("/api/workspaces", deskInput{Action: "save", ID: p.ID, Name: p.Name, Client: c.Client, Revision: p.Revision, Folders: p.Folders}, 200)
	if _, err := e.srv.attachBrief("hello", a.Revision, p.Folders[0], "", false); err == nil {
		t.Fatal("opt-out ignored")
	}
}
