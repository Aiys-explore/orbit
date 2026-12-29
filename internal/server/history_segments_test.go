package server

import "testing"

func TestSegmentInterleave(t *testing.T) {
	x := historyRow{Key: "codex:abc123", Project: "p", historyEntry: historyEntry{Title: "原工作", At: 5}}
	q := segmentInput{Project: "p"}
	appendThread(&q, x, []segmentLine{{Role: "user", At: 1, Text: "做报告"}, {Role: "user", At: 2, Text: "做演示"}, {Role: "assistant", At: 3, Text: "暂缺图片"}, {Role: "assistant", At: 4, Text: "报告已交付"}})
	r := segmentOutput{Works: []segmentWork{{"报告", "done", "报告已交付", []int{1, 4}}, {"演示", "blocked", "暂缺图片", []int{2, 3}}}}
	record := segmentRecords([]historyRow{x}, q, auditedOutput(q, r, auditResult{[][]int{{1}, {2}}}), "p")[x.Key]
	if len(record.Parts) != 2 || record.Parts[0].Points[1].At != 4 || record.Parts[1].Status != "blocked" || record.Parts[0].Status != "done" {
		t.Fatal(record)
	}
	x.At++
	if record.Stamp == segmentStamp("p", x) {
		t.Fatal("stale")
	}
	if segmentEligible(x, &boardData{Choices: map[string]string{x.Key: "exclude"}}, patterns{}) || segmentEligible(x, &boardData{}, patterns{protected: map[string]bool{x.Key: true}}) {
		t.Fatal("manual override")
	}
}
func TestSegmentNoCrossLeak(t *testing.T) {
	rows := []historyRow{{Key: "a", historyEntry: historyEntry{Title: "十一月底稿"}}, {Key: "b", historyEntry: historyEntry{Title: "十二月底稿"}}}
	q := segmentInput{}
	for _, x := range rows {
		appendThread(&q, x, []segmentLine{{Role: "user", Text: x.Title}})
	}
	r := segmentOutput{Works: []segmentWork{{"十一月", "done", "仅请求", []int{1}}, {"十二月", "active", "准备", []int{2}}}}
	v := segmentRecords(rows, q, auditedOutput(q, r, auditResult{[][]int{{1, 2}}}), "s")
	if len(v["a"].Parts) != 1 || len(v["b"].Parts) != 1 || v["a"].Parts[0].Status != "unknown" {
		t.Fatal(v)
	}
	r.Works[0].Refs = []int{1, 2}
	r.Works = r.Works[:1]
	if len(segmentRecords(rows, q, r, "s")["a"].Parts) != 0 {
		t.Fatal("invalid join")
	}
}
