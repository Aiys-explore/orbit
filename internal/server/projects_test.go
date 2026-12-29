package server

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestProjectChronology(t *testing.T) {
	e := newTestEnv(t)
	var snapshot struct {
		Client string
		Notes  []projectNote
	}
	submit := func(kind, client, branch, revision string, status int) {
		t.Helper()
		code, data := e.do(t, http.MethodPost, "/api/projects", map[string]string{
			"Client": client, "Kind": kind, "Title": "Report", "Agent": "A", "Body": "Checked", "Branch": branch, "Revision": revision,
		})
		if code != status {
			t.Fatalf("%s: got %d, want %d (%s)", kind, code, status, data)
		}
		if code == 200 {
			if err := json.Unmarshal(data, &snapshot); err != nil {
				t.Fatal(err)
			}
		}
	}
	last := func() projectNote { return snapshot.Notes[len(snapshot.Notes)-1] }
	submit("client", "", "", "", 200)
	first := snapshot.Client
	start := last().ID
	submit("open", first, "", start, 200)
	branch := last().Branch
	submit("handoff", first, branch, start, 409)
	submit("next", first, branch, last().ID, 409)
	submit("claim", first, branch, last().ID, 200)
	submit("close", first, branch, last().ID, 200)
	submit("merge", first, branch, last().ID, 409)
	submit("claim", first, "../outside", last().ID, 409)
	submit("note", "../bad", "", "", 400)
	submit("client", "", "", "", 200)
	submit("review", snapshot.Client, branch, last().ID, 409)
	submit("cycle", snapshot.Client, "", last().ID, 200)
	recurring := last().Branch
	submit("next", snapshot.Client, recurring, last().ID, 200)
	submit("merge", snapshot.Client, recurring, last().ID, 200)
	status, data := e.do(t, "GET", "/api/projects?client="+first, nil)
	if status != 200 || json.Unmarshal(data, &snapshot) != nil || len(snapshot.Notes) != 4 || last().Kind != "close" {
		t.Fatal("different clients or history mixed")
	}
}
