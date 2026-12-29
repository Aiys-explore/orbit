package server

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRouteSecondBackground(t *testing.T) {
	s, folder, _ := workFixture(t)
	sess := workHook(s, folder, "deep001", "帮我整理项目资料并输出交付清单")
	ps, _ := s.workProjects(true)
	p := ps[0]
	scope := judgeScope(p)
	h := &s.history
	h.profiles = map[string]historyProfile{p.ID: {Scope: scope, Enabled: true}}
	h.scope = scope
	h.next = time.Now().Add(time.Hour)
	x := historyRow{Key: sess.Key, Agent: "codex", Folder: folder, Project: p.ID, historyEntry: historyEntry{Title: "整理交付清单", Review: "待确认"}}
	h.rows = map[string]historyRow{x.Key: x}
	s.autoJudge.load()
	s.autoJudge.Entries[defaultJudgeKey] = judgeFile{autoReport: autoReport{Enabled: true, Agent: "codex"}}
	s.reviewSettings()
	s.routing.book = reviewBook{Enabled: true, Learn: true, Scopes: map[string]string{p.ID: scope}}
	calls := 0
	s.routeRunner = func(_ context.Context, _ autoReport, q routeRequest) ([]routeAnswer, error) {
		calls++
		if calls == 1 {
			if len(q.Rows[0].Context) != 0 {
				t.Fatal("context leaked to first pass")
			}
			return []routeAnswer{{ID: 1, Action: "hold", Why: "项目不明", Confidence: 71}}, nil
		}
		if len(q.Rows[0].Context) == 0 || len(q.Existing) != 0 {
			t.Fatal("missing context or unsafe target")
		}
		return []routeAnswer{{ID: 1, Action: "new", Why: "明确要求清单", Goal: "交付清单", Evidence: 1, Confidence: 93}}, nil
	}
	now := time.Now()
	for i := 0; i < 3; i++ {
		s.reviewTick(context.Background(), now.Add(time.Duration(i)*time.Minute))
	}
	book, _ := s.reviewSettings()
	if d := book.Decisions[x.Key]; !d.Deep || d.Action != "new" || calls != 2 || book.Calls != 2 {
		t.Fatal(d, calls, book.Calls)
	}
}
func TestRouteSecondSafety(t *testing.T) {
	x := historyRow{historyEntry: historyEntry{Title: "已有项目资料", Group: "old"}}
	base := routeDecision{Action: "hold"}
	line := routeInput{Context: []string{"证据"}}
	a := routeAnswer{Action: "new", Why: "证据", Goal: "清单", Evidence: 1, Confidence: 98}
	for i := 0; i < 5; i++ {
		b := a
		switch i {
		case 0:
			b.Group = 1
		case 1:
			b.Target = 1
		case 2:
			b.Evidence = 2
		case 3:
			b.Confidence = 89
		case 4:
			b.Action = "notice"
		}
		if secondDecision(x, base, line, b).Action != "hold" {
			t.Fatal(i)
		}
	}
	if applyDecision(x, secondDecision(x, base, line, a)).Group != "" {
		t.Fatal("old group")
	}
	goal := compactGoal([]byte(`{"message":{"role":"compactionSummary","summary":"## Goal\n\n项目网站改版工作\n## Other\n不要发送"}}`))
	if goal != "项目网站改版工作" {
		t.Fatal(goal)
	}
	snippets := reviewSnippets([]transcriptItem{{Role: "tool", Text: "工具内容绝不发送"}, {Role: "user", Text: "password=private"}, {Role: "assistant", Text: "检查项目资料 https://example.com x@example.com"}}, "项目")
	if len(snippets) != 1 || strings.Contains(snippets[0], "example") {
		t.Fatal(snippets)
	}
}
