package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"
)

func TestRoutePrepareReplay(t *testing.T) {
	dir := os.Getenv("ORBIT_ROUTE_FIXTURE")
	if dir == "" {
		t.Skip("explicit replay only")
	}
	t.Setenv("ORBIT_DATA_DIR", dir)
	s := &Server{}
	ps, e := s.workProjects(true)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := s.nativeRows(ps)
	var keys []string
	data, _ := os.ReadFile(filepath.Join(dir, "keys.json"))
	if json.Unmarshal(data, &keys) != nil || len(keys) != 21 {
		t.Fatal("missing keys")
	}
	sort.Strings(keys)
	v := reviewBook{Enabled: true, Learn: true, Scopes: map[string]string{}, Day: time.Now().Format("2006-01-02"), Calls: 3, Last: time.Now().UnixMilli(), State: "已复核", Decisions: map[string]routeDecision{}}
	for _, p := range ps {
		if !p.HistoryEnabled {
			continue
		}
		scope := judgeScope(p)
		v.Scopes[p.ID] = scope
		body, err := os.ReadFile(filepath.Join(dir, p.Name+".result"))
		if err != nil {
			t.Fatal("no results")
		}
		var q routeRequest
		d, _ := os.ReadFile(filepath.Join(dir, p.Name+".json"))
		if json.Unmarshal(d, &q) != nil {
			t.Fatal("invalid fixture")
		}
		answers, e := parseRouting(`{"rows":`+string(body)+`}`, len(q.Rows), len(q.Existing))
		if e != nil {
			t.Fatal(e)
		}
		n := 0
		for _, key := range keys {
			x := raw[key]
			if x.Project != p.ID {
				continue
			}
			if n >= len(q.Rows) || x.Title != q.Rows[n].Title || x.Review != q.Rows[n].Hint {
				t.Fatal("mismatched evidence", p.Name, n)
			}
			answer := answers[n]
			if answer.Action == "merge" {
				t.Fatal("needs target validation")
			}
			d := checkRoute(x, answer, nil, scope)
			v.Decisions[key] = d
			t.Log(p.Name, n+1, answer.Action, d.Action, x.Empty)
			n++
		}
		if n != len(answers) {
			t.Fatal(n, len(answers))
		}
	}
	if len(v.Decisions) != 21 || len(v.Scopes) != 3 {
		t.Fatal(len(v.Decisions), len(v.Scopes))
	}
	s.reviewSettings()
	if !s.routing.save(v) {
		t.Fatal("failed to stage")
	}
	other := &Server{}
	m, _ := other.effectiveRows(ps, &boardData{})
	for _, k := range keys {
		if m[k].Via == "" {
			t.Fatal("not recovered")
		}
	}
}

func TestRouteSafeIdentity(t *testing.T) {
	p := workProject{}
	p.ID = "p"
	p.Folders = []string{"a"}
	ps := []workProject{p}
	title := "复核甲基金2026年11月费用底稿"
	a, z := routeKeys(title)
	b := &boardData{Examples: map[string]boardExample{"one": {judgeScope(p), a, z}}, Choices: map[string]string{"one": "include"}, Links: map[string]sessionLink{"one": {Project: "p", Work: "p:fees", Label: "11月费用"}}}
	x := historyRow{Key: "two", Project: "p", historyEntry: historyEntry{Title: "继续核对甲基金2026年11月费用底稿", Review: "待确认"}}
	m := learnPatterns(ps, nil, b)
	y, ok := m.apply(x, b)
	if !ok || y.Work != "p:fees" {
		t.Fatalf("did not learn %+v", y)
	}
	x.Title = "甲基金2026年12月费用底稿"
	y, ok = m.apply(x, b)
	if !ok || y.Work != "" || y.Project != "p" {
		t.Fatal("mixed periods", ok, y)
	}
	x.Title = "乙基金2026年11月费用底稿"
	if _, ok = m.apply(x, b); ok {
		t.Fatal("mixed clients")
	}
	x.Title = title
	b.Choices[x.Key] = "exclude"
	if _, ok = m.apply(x, b); ok {
		t.Fatal("manual overwritten")
	}
	delete(b.Choices, x.Key)
	b.Examples["other"] = b.Examples["one"]
	b.Choices["other"] = "exclude"
	y, ok = learnPatterns(ps, nil, b).apply(x, b)
	if !ok || y.Review == "" || y.Work != "" {
		t.Fatal("must defer conflict")
	}
	b.Choices = nil
	b.Examples = nil
	b.Links = nil
	b.Cards = map[string]boardCard{"p:one": {Project: "p", Original: title, Merged: "p:fees"}}
	y, ok = learnPatterns(ps, nil, b).apply(x, b)
	if !ok || y.Work != "p:fees" {
		t.Fatal("missing merge")
	}
	b.Cards = nil
	if _, ok = learnPatterns(ps, nil, b).apply(x, b); ok {
		t.Fatal("undo must forget")
	}
}
func TestRouteRejectInvalid(t *testing.T) {
	if _, err := parseRouting(`{"rows":[{"id":1,"action":"merge","target":3,"why":"repeat"}]}`, 1, 2); err == nil {
		t.Fatal("unknown target")
	}
	if _, err := parseRouting(`{"rows":[{"id":1,"action":"hold","why":"x"},{"id":1,"action":"hold","why":"y"}]}`, 2, 0); err == nil {
		t.Fatal("duplicate")
	}
	x := historyRow{Key: "a", Project: "p", historyEntry: historyEntry{Title: "基金2026年11月费用核对"}}
	y := x
	y.Title = "基金2026年12月费用核对"
	y.Work = "p:b"
	a := routeAnswer{Action: "merge", Target: 1, Confidence: 99, Why: "同项"}
	if checkRoute(x, a, []historyRow{y}, "").Action != "hold" {
		t.Fatal("period mismatch")
	}
	y.Title = x.Title
	if checkRoute(x, a, []historyRow{y}, "").Action != "merge" {
		t.Fatal("same evidence")
	}
}
func TestRouteBackground(t *testing.T) {
	s, _, _ := workFixture(t)
	ps, _ := s.workProjects(true)
	p := ps[0]
	scope := judgeScope(p)
	h := &s.history
	h.profiles = map[string]historyProfile{p.ID: {Scope: scope, Enabled: true}}
	h.scope = scope
	h.next = time.Now().Add(time.Hour)
	x := historyRow{Key: "codex:tmp0001", Agent: "codex", Project: p.ID, historyEntry: historyEntry{Title: "基金月报复核工作", Review: "待确认"}}
	h.rows = map[string]historyRow{x.Key: x}
	s.autoJudge.load()
	s.autoJudge.Entries[defaultJudgeKey] = judgeFile{autoReport: autoReport{Enabled: true, Agent: "codex"}}
	s.reviewSettings()
	s.routing.book = reviewBook{Enabled: true, Learn: true, Scopes: map[string]string{p.ID: scope}}
	calls := 0
	s.routeRunner = func(context.Context, autoReport, routeRequest) ([]routeAnswer, error) {
		calls++
		return []routeAnswer{{ID: 1, Action: "new", Goal: "基金月报复核", Why: "明确交付", Confidence: 95}}, nil
	}
	now := time.Now()
	for i := 0; i < 2; i++ {
		s.reviewTick(context.Background(), now.Add(time.Duration(i)*time.Minute))
	}
	m, _ := s.effectiveRows(ps, s.boardRead())
	if calls != 1 || m[x.Key].Goal != "基金月报复核" {
		t.Fatal("repeated or missed", calls)
	}
	x.At = 1
	h.rows[x.Key] = x
	s.reviewTick(context.Background(), now.Add(3*time.Minute))
	if calls != 2 {
		t.Fatal("missed change")
	}
}
