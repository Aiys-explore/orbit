package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCadenceAndNewSession(t *testing.T) {
	e := newTestEnv(t)
	post := func(path string, v any, want int) []byte {
		t.Helper()
		code, b := e.do(t, "POST", "/api/"+path, v)
		if code != want {
			t.Fatalf("%s %d %s", path, code, b)
		}
		return b
	}
	var c struct{ Client string }
	json.Unmarshal(post("projects", projectNote{Kind: "client", Title: "Fixture"}, 200), &c)
	dir := filepath.Join(e.dir, "test")
	os.Mkdir(dir, 0700)
	var v struct {
		Project deskProject
		Tasks   []deskEvent
	}
	apply := func(in deskInput) {
		t.Helper()
		in.Client = c.Client
		in.ID = v.Project.ID
		in.Revision = v.Project.Revision
		b := post("workspaces", in, 200)
		v.Tasks = nil
		if json.Unmarshal(b, &v) != nil {
			t.Fatal("json")
		}
	}
	apply(deskInput{Action: "save", Name: "Fixture", Folders: []string{dir}, Carry: true})
	apply(deskInput{Action: "rule", Title: "bank"})
	event := v.Project.Rules[0]
	apply(deskInput{Action: "rule", Title: "reports", Months: 1, When: "2028-01-31T09:00"})
	plan := v.Project.Rules[1]
	sent := 0
	remind := func(date string) { e.srv.notifyDue(moment(date), func(n int) bool { sent += n; return true }) }
	remind("2028-01-31T08:59")
	if sent != 0 {
		t.Fatal("early")
	}
	remind("2028-02-01T12:33")
	e.srv.desks = nil
	remind("2028-02-01T12:34")
	if sent != 1 {
		t.Fatal("duplicate after restart")
	}
	apply(deskInput{Action: "snooze", Rule: plan.ID, When: "2098-01-31T09:00"})
	remind("2028-02-01T12:35")
	if sent != 1 {
		t.Fatal("snoozed")
	}
	rev := v.Project.Revision
	apply(deskInput{Action: "occur", Rule: plan.ID, Body: "alpha"})
	post("workspaces", deskInput{Action: "occur", Client: c.Client, ID: v.Project.ID, Rule: plan.ID, Revision: rev}, 409)
	if v.Project.Rules[1].Next != "2028-02-29T09:00" {
		t.Fatal("month clamp")
	}
	apply(deskInput{Action: "skip", Rule: plan.ID})
	if v.Project.Rules[1].Next != "2028-03-31T09:00" {
		t.Fatal("month drift")
	}
	apply(deskInput{Action: "pause", Rule: plan.ID})
	remind("2030-03-31T09:00")
	if sent != 1 {
		t.Fatal("paused")
	}
	for _, id := range []string{"invoice1", "invoice2", "invoice3"} {
		apply(deskInput{Action: "occur", Rule: event.ID, Title: id})
	}
	if len(v.Tasks) != 4 || v.Project.Rules[0].Next != "" {
		t.Fatal("unexpected events")
	}
	task := v.Tasks[1]
	apply(deskInput{Action: "remind", Task: task.Task, When: "2090-01-31T15:40"})
	remind("2090-01-31T15:41")
	if sent != 2 {
		t.Fatal("missing reminder")
	}
	apply(deskInput{Action: "silence", Task: task.Task})
	if len(v.Project.Notices) != 0 {
		t.Fatal("cancel")
	}
	// Deliver a single, retryable notification after a long sleep. The
	// closed third bill must not be counted even if a reminder was set.
	for _, job := range v.Tasks[1:] {
		apply(deskInput{Action: "remind", Task: job.Task, When: "2091-02-03T09:00"})
	}
	last := v.Tasks[3]
	post("workspaces", deskInput{Action: "finish", Client: c.Client, ID: v.Project.ID, Task: last.Task, Revision: last.ID, Body: "done"}, 200)
	calls := 0
	for i := 0; i < 3; i++ {
		e.srv.desks = nil
		e.srv.notifyDue(moment("2091-03-01T10:00"), func(n int) bool {
			if n != 2 {
				t.Fatalf("expected two outstanding bills, got %d", n)
			}
			calls++
			return i > 0
		})
	}
	if calls != 2 {
		t.Fatalf("expected one failed send and one successful retry, got %d calls", calls)
	}
	for i, s := range []struct {
		source, dir string
		inject      bool
	}{{"startup", dir, true}, {"resume", dir, false}, {"compact", dir, false}, {"startup", e.dir, false}} {
		b := post("hooks/codex", map[string]string{"session_id": string(rune('a' + i)), "source": s.source, "hook_event_name": "SessionStart", "cwd": s.dir}, 200)
		if strings.Contains(string(b), "alpha") != s.inject {
			t.Fatalf("hook %d %s", i, b)
		}
	}
	apply(deskInput{Action: "save", Name: "Fixture", Folders: []string{dir}})
	b := post("hooks/codex", map[string]string{"session_id": "off", "source": "startup", "hook_event_name": "SessionStart", "cwd": dir}, 200)
	if strings.Contains(string(b), "alpha") {
		t.Fatal("disabled")
	}

}
func TestCycles(t *testing.T) {
	for _, tc := range []struct {
		start, end  string
		months, day int
	}{{"2028-02-29T10:00", "2029-02-28T10:00", 12, 29}, {"2026-11-30T11:00", "2027-02-28T11:00", 3, 30}} {
		r := workRule{Next: tc.start, Months: tc.months, Day: tc.day}
		r.advance()
		if r.Next != tc.end {
			t.Fatal(r.Next)
		}
	}
}
func TestMemoryConflicts(t *testing.T) {
	empty := []byte("{\"id\":3,\"result\":{\"content\":[{\"text\":\"Nothing is remembered here yet. (looked in: project test)\"}]}}")
	if rows, _, e := readEntries(empty, map[int]string{3: "test"}); e != nil || len(rows) != 0 {
		t.Fatal("empty project", e)
	}
	entries := []reference{{"项目", "支付申请不得附原始账单"}, {"全局", "交付日期每月15日"}, {"全局", "其他无关内容"}}
	notes := []projectNote{{Title: "发票", Body: "支付申请必须附原始账单"}, {Title: "日期", Body: "交付日期每月10日"}}
	got := compareNotes(notes, entries, false)
	if len(got.Pairs) != 2 || got.Pairs[0].Reason != "要求可能相反" || got.Pairs[1].Reason != "日期或数字有差异" {
		t.Fatal(got)
	}
	if reason("同样的规则", "同样的规则") != "可能重复" {
		t.Fatal("dup")
	}
	b, _ := json.Marshal(map[string]any{"id": 2, "result": map[string]any{"content": []map[string]string{{"text": "[m_a] rule, everywhere, 2026-12-28T15:26+08:00: 交付日期每月15日 (why: example)"}}}})
	rows, _, err := readEntries(b, map[int]string{2: "全局"})
	if err != nil || len(rows) != 1 || rows[0].Text != entries[1].Text {
		t.Fatal(rows, err)
	}
}
