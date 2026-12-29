package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"orbit/internal/model"
	"os"
	"strings"
	"testing"
	"time"
)

func enableJudge(t *testing.T, s *Server, enable bool) {
	t.Helper()
	p := s.desks["project-0000000000000000"]
	raw, _ := json.Marshal(map[string]any{"project": p.ID, "revision": p.Revision, "enabled": enable, "confirm": true, "agent": "codex"})
	req := httptest.NewRequest("POST", "/api/work-judge/settings", strings.NewReader(string(raw)))
	req.Header.Set("X-Orbit-Token", s.Token)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.handleAutoJudge(w, req)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestAutoJudgeRestart(t *testing.T) {
	s, a, b := workFixture(t)
	now := time.Now().Add(time.Minute)
	s.recordWorkSignal(workHook(s, b, "two", "不属于此项目"))
	s.recordWorkSignal(workHook(s, a, "one", "测试证据内容"))
	calls := 0
	s.judgeRunner = func(ctx context.Context, m string, lines []judgeLine) (string, error) {
		calls++
		if calls == 1 {
			if len(lines) != 1 || lines[0].Text != "测试证据内容" {
				t.Fatal("first batch")
			}
			return judged, nil
		}
		if len(lines) != 2 || lines[0].Role != "prior" || lines[1].Text != "核对已完成" || strings.Contains(lines[0].Text, "测试证据内容") {
			t.Fatal("delta not isolated")
		}
		return `{"works":[{"title":"核对","status":"done","progress":"已核对","evidence":[1],"depends":[]}]}`, nil
	}
	tick := func(at time.Time) { s.judgeTick(context.Background(), at) }
	tick(now)
	if calls != 0 {
		t.Fatal("disabled")
	}
	enableJudge(t, s, true)
	tick(time.Now())
	if calls != 0 {
		t.Fatal("debounce")
	}
	tick(now)
	if calls != 1 {
		t.Fatal("first")
	}
	raw, _ := os.ReadFile(judgeFilePath())
	if strings.Contains(string(raw), "测试证据内容") {
		t.Fatal("copied transcript")
	}
	s.autoJudge = autoJudgeState{}
	s.markJudge("project-0000000000000000")
	tick(now.Add(time.Hour))
	if calls != 1 {
		t.Fatal("replayed on restart")
	}
	time.Sleep(3 * time.Millisecond)
	s.recordWorkSignal(workHook(s, a, "one", "核对已完成"))
	tick(now.Add(2 * time.Minute))
	if calls != 1 {
		t.Fatal("cooldown")
	}
	tick(now.Add(6 * time.Minute))
	if calls != 2 {
		t.Fatal("delta")
	}
	p := workResult(t, s).Projects[0]
	if len(p.Analysis.Works) != 2 || p.Analysis.Works[0].Status != "decision" || p.Analysis.Works[0].Ready == "" || len(p.Analysis.Works[0].Depends) != 0 || p.Analysis.Last != 1 {
		t.Fatalf("unexpected %+v", p.Analysis)
	}
	enableJudge(t, s, false)
	s.recordWorkSignal(workHook(s, a, "three", "不要分析"))
	tick(now.Add(time.Hour))
	if calls != 2 {
		t.Fatal("disabled called")
	}
}
func TestAutoJudgeRetryLimits(t *testing.T) {
	s, a, _ := workFixture(t)
	enableJudge(t, s, true)
	s.recordWorkSignal(workHook(s, a, "one", "前置任务"))
	calls := 0
	s.judgeRunner = func(context.Context, string, []judgeLine) (string, error) { calls++; return "bad json", nil }
	now := time.Now().Add(time.Minute)
	s.judgeTick(context.Background(), now)
	s.judgeTick(context.Background(), now.Add(4*time.Minute))
	id := "project-0000000000000000"
	r := s.autoJudge.Entries[id]
	if calls != 1 || r.Floor != 0 || r.Failures != 1 {
		t.Fatal("retry")
	}
	r.Calls = judgeDaily
	r.Day = now.Add(10 * time.Minute).Format("2006-01-02")
	s.autoJudge.Entries[id] = r
	s.judgeTick(context.Background(), now.Add(10*time.Minute))
	if calls != 1 {
		t.Fatal("daily cap")
	}
	s.desks[id].Folders = []string{a + "-other"}
	s.judgeTick(context.Background(), now.Add(24*time.Hour))
	if calls != 1 || workResult(t, s).Projects[0].Analysis != nil {
		t.Fatal("changed scope")
	}
}
func TestAutoJudgeWallClock(t *testing.T) {
	if os.Getenv("ORBIT_WORKER_SOAK") != "yes" {
		t.Skip("wall clock soak")
	}
	s, a, _ := workFixture(t)
	enableJudge(t, s, true)
	results := make(chan int, 10)
	s.judgeRunner = func(ctx context.Context, m string, l []judgeLine) (string, error) {
		n := 0
		for _, x := range l {
			if x.N > 0 {
				n++
			}
		}
		results <- n
		return judged, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan bool)
	go func() { defer close(stopped); s.WatchJudgments(ctx) }()
	defer func() { cancel(); <-stopped }()
	start := time.Now()
	send := func(x string) { s.recordWorkSignal(workHook(s, a, "testwall", x)); time.Sleep(5 * time.Millisecond) }
	send("核对金额")
	send("确认回复金额")
	select {
	case n := <-results:
		if n != 2 {
			t.Fatal(n)
		}
		t.Log("initial", n, time.Since(start))
	case <-time.After(86 * time.Second):
		t.Fatal("first timeout")
	}
	time.Sleep(time.Second)
	send("核对完成")
	select {
	case n := <-results:
		if n != 1 || time.Since(start) < judgeInterval {
			t.Fatal(n)
		}
		t.Log("incremental", n, time.Since(start))
	case <-time.After(230 * time.Second):
		t.Fatal("delta timeout")
	}
	time.Sleep(time.Second)
	enableJudge(t, s, false)
	if workResult(t, s).Projects[0].Analysis.Calls != 2 {
		t.Fatal("unexpected calls")
	}
}
func TestAutoLiveDelta(t *testing.T) {
	path := os.Getenv("ORBIT_LIVE_DELTA")
	if path == "" {
		t.Skip("opt-in, local redacted data")
	}
	raw, err := os.ReadFile(path)
	var v []judgeLine
	if err != nil || json.Unmarshal(raw, &v) != nil || len(v) != 7 {
		t.Fatal("need 7 reviewed lines")
	}
	s, a, _ := workFixture(t)
	enableJudge(t, s, true)
	s.judgeRunner = func(ctx context.Context, _ string, l []judgeLine) (string, error) {
		out, err := runJudge(ctx, "gpt-6.3-astra", l)
		if err != nil {
			t.Fatal(err)
		}
		return out, err
	}
	for i, line := range v {
		time.Sleep(3 * time.Millisecond)
		ev := model.HookEvent{Agent: "codex", SessionID: "local-eval", Name: "Stop", CWD: a, LastMessage: line.Text}
		if line.Role == "user" {
			ev.Name = "UserPromptSubmit"
			ev.Prompt = line.Text
			ev.LastMessage = ""
		}
		key, _ := s.Store.ApplyHookEvent(ev)
		sess, _ := s.Store.GetSession(key)
		s.recordWorkSignal(sess)
		if i == 3 || i == 6 {
			s.judgeTick(context.Background(), time.Now().Add(time.Duration(i+1)*2*time.Minute))
			report := workResult(t, s).Projects[0].Analysis
			t.Logf("batch %d count %d state %s", i, report.Last, report.State)
			if report.Last != map[int]int{3: 4, 6: 3}[i] {
				t.Fatal("missing batch")
			}
			for _, w := range report.Works {
				t.Log(w.Title, w.Status, w.Depends)
			}
		}
	}
}
