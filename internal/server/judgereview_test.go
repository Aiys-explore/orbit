package server

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRecheckPreservesEvidence(t *testing.T) {
	s, a, _ := workFixture(t)
	text := strings.Repeat("这是一项工作", 35) + "请核实待签字"
	s.recordWorkSignal(workHook(s, a, "at", text))
	enableJudge(t, s, true)
	calls := 0
	s.judgeRunner = func(ctx context.Context, m string, lines []judgeLine) (string, error) {
		calls++
		if len(lines) != 1 || !strings.Contains(lines[0].Text, "待签字") {
			t.Fatalf("missing end or leaked old hints: %d", len(lines))
		}
		if calls == 1 {
			return judged, nil
		}
		if calls == 2 {
			return `{"works":[]}`, nil
		}
		return `{"works":[{"title":"月报","status":"active","progress":"复核","depends":[],"evidence":[1]}]}`, nil
	}
	now := time.Now().Add(time.Minute)
	tick := func() { s.judgeTick(context.Background(), now); now = now.Add(time.Hour) }
	tick()
	id := "project-0000000000000000"
	for i := 0; i < 2; i++ {
		rev := ""
		for _, p := range workResult(t, s).Projects {
			if p.ID == id {
				rev = p.Revision
			}
		}
		req := httptest.NewRequest("POST", "/api/work-judge/settings", strings.NewReader(`{"project":"project-0000000000000000","confirm":true,"recheck":true,"revision":"`+rev+`"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Orbit-Token", s.Token)
		w := httptest.NewRecorder()
		s.handleAutoJudge(w, req)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		tick()
		r := s.autoJudge.Entries[id]
		if len(r.Works) != 2-i || r.Recheck {
			t.Fatal(i, len(r.Works), r.State)
		}
	}
	time.Sleep(3 * time.Millisecond)
	workHook(s, a, "at", "下一轮未分析请求")
	restarted := &Server{Store: s.Store, Token: s.Token, desks: s.desks}
	snap := workResult(t, restarted)
	for _, p := range snap.Projects {
		if p.ID == id {
			if p.Analysis.Works[0].Title != "月报" || len(p.Analysis.Covered) != 1 {
				t.Fatal("not reconciled")
			}
			p.Signals = nil
			if reviewBatch(p, s.autoJudge.Entries[id]) != nil {
				t.Fatal("should preserve missing evidence")
			}
		}
	}
}
