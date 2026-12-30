package server

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLibraryMoveAndBatch(t *testing.T) {
	s, a, _ := workFixture(t)
	x := workHook(s, a, "keep-a", "核对报表")
	s.recordWorkSignal(x)
	y := workHook(s, a, "also-a", "记录一项新的需求")
	s.recordWorkSignal(y)
	z := workHook(s, t.TempDir(), "else", "目录外的对话")
	s.recordWorkSignal(z)
	target := "project-0000000000000001"
	keys := []string{x.Key, z.Key}
	in := map[string]any{"Action": "batch", "Choice": "include", "Keys": keys, "Project": target, "Work": target + ":abc", "Label": "月报"}
	boardRequest(t, s, in, 200)
	out := workResult(t, s)
	if len(out.Projects[1].Linked) != 2 || len(out.Projects[0].Signals) != 2 {
		t.Fatal("wrong scope")
	}
	for _, v := range out.Projects[0].Signals {
		if v.Session != y.Key {
			t.Fatal("leaked")
		}
	}
	if key, _ := s.Store.GetSession(x.Key); key.CWD != a || s.desks[target].matches(key) || !s.boardRead().matches(s.desks[target], key) {
		t.Fatal("folder or permission changed")
	}
	old := judgeFile{Floor: time.Now().Add(time.Hour).UnixMilli()}
	rows := nextJudge(out.Projects[1], old)
	if len(rows) != 2 {
		t.Fatal("backfill", len(rows))
	}
	old.Imported = map[string]int64{x.Key: time.Now().Add(time.Hour).UnixMilli(), z.Key: time.Now().Add(time.Hour).UnixMilli()}
	if len(nextJudge(out.Projects[1], old)) != 0 {
		t.Fatal("repeated backfill")
	}
	req := httptest.NewRequest("GET", "/api/session-library", nil)
	req.Header.Set("X-Orbit-Token", s.Token)
	w := httptest.NewRecorder()
	s.handleLibrary(w, req)
	var lib struct {
		Rows []struct{ Key, Project, Work string }
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &lib) != nil || len(lib.Rows) != 3 {
		t.Fatal("library")
	}
	boardRequest(t, s, map[string]any{"Action": "batch", "Revision": 1, "Choice": "exclude", "Keys": []string{x.Key, "bad"}}, 409)
	if !s.boardRead().allowed(x.Key) {
		t.Fatal("partial write")
	}
	boardRequest(t, s, map[string]any{"Action": "batch", "Revision": 1, "Choice": "exclude", "Keys": keys}, 200)
	if len(workResult(t, s).Sessions) != 1 {
		t.Fatal("exclude")
	}
	boardRequest(t, s, map[string]any{"Action": "batch", "Revision": 2, "Choice": "auto", "Keys": keys}, 200)
	if len(workResult(t, s).Sessions) != 2 {
		t.Fatal("restore")
	}
	lines := deltaLines(rows, judgeFile{})
	applyLinkHints(lines, rows, out.Projects[1])
	if lines[0].Text == rows[0].Text {
		t.Fatal("missing manual hint")
	}
}
func TestJudgeDefaultEffort(t *testing.T) {
	s, a, _ := workFixture(t)
	t.Setenv("CODEX_HOME", a)
	t.Setenv("MINIMAX_DATA_DIR", t.TempDir())
	os.WriteFile(filepath.Join(a, "models_cache.json"), []byte(`{"models":[{"slug":"demo","visibility":"list","supported_reasoning_levels":[{"effort":"low"},{"effort":"high"}]}]}`), 0600)
	if !validEffort("codex", "demo", "low") || validEffort("codex", "demo", "xhigh") || !validEffort("minimax-code", miniModels[0], "high") || validEffort("minimax-code", miniModels[0], "ultra") {
		t.Fatal("bad effort constraints")
	}
	enableJudge(t, s, false)
	ps, _ := s.workProjects(true)
	w := httptest.NewRecorder()
	s.setJudgeDefaults(w, ps, autoReport{Agent: "codex", Model: "demo", Effort: "high", Enabled: true})
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	r := &Server{}
	if r.judgeDefaults().Effort != "high" {
		t.Fatal("restart")
	}
	for _, p := range ps {
		v := r.judgeReport(p)
		if v == nil || v.Enabled != (p.Name == "b") || v.Inherited != v.Enabled {
			t.Fatal("overrode project")
		}
	}
}
