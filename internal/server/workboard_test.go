package server

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func boardRequest(t *testing.T, s *Server, p map[string]any, code int) {
	t.Helper()
	raw, _ := json.Marshal(p)
	r := httptest.NewRequest("POST", "/api/work-board", bytes.NewReader(raw))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Orbit-Token", s.Token)
	w := httptest.NewRecorder()
	s.handleBoard(w, r)
	if w.Code != code {
		t.Fatalf("got %d, wanted %d", w.Code, code)
	}
}
func TestOnlyAlerts(t *testing.T) {
	s, a, _ := workFixture(t)
	one := workHook(s, a, "temp", "临时卸载")
	two := workHook(s, a, "primary", "正式工作")
	before := workResult(t, s)
	p := before.Projects[0]
	var works []judgeWork
	for i, row := range p.Signals {
		if row.Kind == "user" {
			works = append(works, judgeWork{Title: row.Text, Status: "active", Evidence: []int{i + 1}})
		}
	}
	if len(works) != 2 {
		t.Fatal("fixture")
	}
	hist := mergeUpdates(judgeFile{}, p.Signals, judgeResult{Works: works}, time.Now())
	boardRequest(t, s, map[string]any{"Action": "session", "Key": one.Key, "Choice": "exclude"}, 200)
	workHook(s, a, "temp", "不应进入识别")
	snap := workResult(t, s)
	rows := nextJudge(snap.Projects[0], judgeFile{})
	if len(rows) != 1 || rows[0].Session != two.Key || len(snap.Sessions) != 1 {
		t.Fatal("wrong scope")
	}
	if len(s.Store.Sessions()) != 2 {
		t.Fatal("session removed")
	}
	h := allowedHistory(hist, snap.Projects[0], s.boardRead())
	payload, _ := json.Marshal(deltaLines(rows, h))
	if len(h.Works) != 1 || strings.Contains(string(payload), "临时卸载") {
		t.Fatal("old hint leaked")
	}
	boardRequest(t, s, map[string]any{"Action": "default", "Manual": true, "Revision": 1}, 200)
	if len(workResult(t, s).Sessions) != 0 {
		t.Fatal("default deny")
	}
	boardRequest(t, s, map[string]any{"Action": "session", "Revision": 2, "Key": one.Key, "Choice": "include"}, 200)
	if v := workResult(t, s); len(v.Sessions) != 1 || v.Sessions[0].Key != one.Key {
		t.Fatal("explicit include")
	}
	reload := &Server{}
	if reload.boardRead().allowed(two.Key) || !reload.boardRead().allowed(one.Key) {
		t.Fatal("restart")
	}
}
func TestBoardConflictAndCycle(t *testing.T) {
	s, _, _ := workFixture(t)
	title := "手动编辑"
	p := map[string]any{"Action": "cards", "Cards": map[string]boardCard{"x": {Project: "p", Title: &title}}}
	boardRequest(t, s, p, 200)
	boardRequest(t, s, p, 409)
	p["Revision"] = 1
	p["Cards"] = map[string]boardCard{"x": {Project: "p", Merged: "y"}, "y": {Project: "p", Merged: "x"}}
	boardRequest(t, s, p, 400)
	restart := &Server{}
	if *restart.boardRead().Cards["x"].Title != title {
		t.Fatal("bad persisted title")
	}
}
