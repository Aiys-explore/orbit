package server

import (
	"slices"
	"testing"
	"time"
)

func TestTurnDeliveryBoundary(t *testing.T) {
	before := judgeWork{Title: "核对报告", Status: "done", Progress: "报告已交付", Depends: []string{}}
	update := func(q string, prev judgeWork) judgeWork {
		result := judgeResult{[]judgeWork{{Title: prev.Title, Progress: q, Status: "active", Depends: []string{}, Evidence: []int{1}}}}
		return guardTurns(result, []judgeWork{prev}, []workSignal{{Kind: "user", Text: q}}).Works[0]
	}
	f := update("打开系统页面并告诉我路径", before)
	if f.Status != "done" || f.Progress != before.Progress || f.Follow == nil || f.Follow.Status != "active" {
		t.Fatal(f)
	}
	r := update("修改报告，把截图精简并标出差异", f)
	if r.Change != "rework" || r.Status != "active" || r.Follow != nil {
		t.Fatal(r)
	}
}
func TestTurnDependencyReady(t *testing.T) {
	for _, wait := range []string{"等待验收和复核", "等待验收和复核，还要客户签字"} {
		r := judgeFile{}
		r.Works = []savedWork{{judgeWork: judgeWork{Title: "推出准备", Status: "blocked", Depends: []string{"验收", "复核"}, Wait: wait}}}
		for i, title := range []string{"验收", "复核"} {
			r = mergeUpdates(r, nil, judgeResult{[]judgeWork{{Title: title, Status: "done"}}}, time.Now())
			w := r.Works[slices.IndexFunc(r.Works, func(x savedWork) bool { return x.Title == "推出准备" })]
			ready := wait == "等待验收和复核" && i == 1
			if (w.Status == "decision") != ready || (w.Ready != "") != ready || len(w.Depends) != 1-i {
				t.Fatal(w)
			}
		}
	}
}
