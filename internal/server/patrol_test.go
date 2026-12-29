package server

import (
	"strings"
	"testing"
)

func TestPatrolIdentity(t *testing.T) {
	var a patrolLog
	ps := []workProject{{}, {}}
	ps[0].Name = "West"
	ps[0].ID = "1"
	ps[1].Name = "East"
	ps[1].ID = "2"
	report := "## 邮箱巡检\n- 🚩 12-12 11:20 *A*「subject」⇒ West III PE Confirmation：等 SG 回复\n- 🚩 12-12 11:21 A「subject」⇒ West IV PE Confirmation：待签字\n- 🚩 12-12 11:22 B「subject」⇒ East payroll：待放款"
	a.ingest("s", 1798500000000, report, ps)
	if len(a.Items) != 3 || a.Items[2].Project != "2" || a.Items[0].Project != "1" {
		t.Fatal(a)
	}
	id := a.Items[0].ID
	a.ingest("s", 1798500000001, report, ps)
	a.ingest("s", 1798500000002, strings.Replace(report, "等 SG 回复", "SG 已回复，请复核", 1), ps)
	a.ingest("s", 1798500000003, "邮箱巡检 无变化", ps)
	if len(a.Items) != 3 || len(a.Items[0].Events) != 2 || a.Items[0].ID != id || a.Items[0].Events[1].Status != "decision" || len(a.Items[1].Events) != 1 {
		t.Fatal(a)
	}
}
func TestPatrolFees(t *testing.T) {
	var a patrolLog
	ps := []workProject{{}}
	ps[0].ID = "a"
	report := "邮箱巡检\n🚩 12-07 11:20 A「summary」⇒ West admin fee：DBS HSBC 待放款\n🚩 12-07 11:21 B「leg」⇒ West admin fee DBS：待放款\n🚩 12-07 11:22 B「leg2」⇒ West admin fee HSBC：待放款"
	at := int64(1798500000000)
	a.ingest("s", at, report, ps)
	if len(a.Items) != 1 || len(a.Items[0].Checks) != 2 {
		t.Fatal(a)
	}
	x := historyRow{Key: "a", Project: "a", Agent: "minimax-code", Work: "a", historyEntry: historyEntry{Title: "付款", At: at}}
	ps[0].History = []historyRow{x}
	lookup := func(string) string { return "West admin fee DBS HSBC" }
	if flagMatch(a.Items[0], ps[0], lookup) != "a" || flagMatch(a.Items[0], ps[0], func(string) string { return "West setup fee DBS HSBC" }) != "" {
		t.Fatal("weak match")
	}
	x.Work = "b"
	ps[0].History = append(ps[0].History, x)
	if flagMatch(a.Items[0], ps[0], lookup) != "" {
		t.Fatal("ambiguous")
	}
}
