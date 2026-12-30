package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const judged = `{"works":[{"title":"核对","status":"active","progress":"进行中","evidence":[1],"depends":[]},{"title":"交付","status":"blocked","progress":"仍缺核对","wait":"等待核对","depends":["核对"],"evidence":[1]}]}`

func TestWorkJudgeEvidence(t *testing.T) {
	if _, e := validateJudge(judged, 1); e != nil {
		t.Fatal(e)
	}
	for _, bad := range []string{"{}", strings.Replace(judged, "[1]", "[2]", 1), strings.Replace(judged, "[1]", "[1,1]", 1), strings.Replace(judged, "核对", "未知", 1), strings.Replace(judged, "blocked", "done", 1), strings.Replace(judged, "active", "bogus", 1), strings.Replace(strings.Replace(judged, "active", "blocked", 1), "[]", `["交付"]`, 1)} {
		if _, e := validateJudge(bad, 1); e == nil {
			t.Fatal(bad)
		}
	}
}
func TestWorkJudgeNextField(t *testing.T) {
	ok := `{"works":[{"title":"核对","status":"active","progress":"已安排核对","next":"打开付款页核对收款账户","evidence":[1],"depends":[]}]}`
	r, e := validateJudge(ok, 1)
	if e != nil || r.Works[0].Next != "打开付款页核对收款账户" {
		t.Fatal(r, e)
	}
	if _, e := validateJudge(strings.Replace(ok, "打开付款页核对收款账户", strings.Repeat("长", 121), 1), 1); e == nil {
		t.Fatal("oversized next accepted")
	}
}
func TestWorkJudgeRequest(t *testing.T) {
	s, a, _ := workFixture(t)
	t.Setenv("CODEX_HOME", a)
	if e := os.WriteFile(filepath.Join(a, "models_cache.json"), []byte(`{"models":[{"slug":"valid-1","visibility":"list"},{"slug":"hidden","visibility":"hide"},{"slug":"-m","visibility":"list"}]}`), 0600); e != nil {
		t.Fatal(e)
	}
	if models := judgeModels(); len(models) != 1 || models[0] != "valid-1" {
		t.Fatal(models)
	}
	sess := workHook(s, a, "test-123", "核对后再交付")
	s.recordWorkSignal(sess)
	snap, _ := s.workSnapshot()
	p := snap.Projects[0]
	signals := judgeExcerpt(p)
	if len(signals) != 1 {
		t.Fatal("no signals")
	}
	calls := 0
	s.judgeRunner = func(ctx context.Context, m string, lines []judgeLine) (string, error) {
		calls++
		if m != "valid-1" || len(lines) != 1 || lines[0].Thread != 1 || lines[0].Text != "核对后再交付" {
			t.Fatal("wrong prompt")
		}
		return judged, nil
	}
	send := func(in judgeInput, auth bool) int {
		data, _ := json.Marshal(in)
		req := httptest.NewRequest("POST", "/api/work-judge", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		if auth {
			req.Header.Set("X-Orbit-Token", s.Token)
		}
		w := httptest.NewRecorder()
		s.handleJudge(w, req)
		return w.Code
	}
	in := judgeInput{Project: p.ID, Model: "valid-1", Signals: signals, Confirm: true}
	if send(in, false) != 401 || send(in, true) != 200 {
		t.Fatal("authentication or normal request")
	}
	in.Confirm = false
	if send(in, true) != 400 {
		t.Fatal("confirm")
	}
	in.Confirm = true
	in.Model = "hidden"
	if send(in, true) != 400 {
		t.Fatal("hidden model")
	}
	in.Model = "valid-1"
	in.Project = snap.Projects[1].ID
	if send(in, true) != 409 {
		t.Fatal("cross-project")
	}
	in.Project = p.ID
	in.Signals[0].Text = "伪造"
	if send(in, true) != 409 || calls != 1 {
		t.Fatal("unreviewed text")
	}
}
func TestWorkJudgeAnonymize(t *testing.T) {
	rows := []workSignal{{Session: "private", Kind: "user", Text: "a"}, {Session: "other", Kind: "assistant", Text: "b"}, {Session: "private", Kind: "user", Text: "c"}}
	v, ok := judgeLines(rows, rows)
	b, _ := json.Marshal(v)
	if !ok || v[2].Thread != 1 || v[1].Thread != 2 || strings.Contains(string(b), "private") {
		t.Fatal("thread aliases")
	}
	if _, ok := judgeLines(rows, []workSignal{rows[1], rows[0]}); ok {
		t.Fatal("order")
	}
}
