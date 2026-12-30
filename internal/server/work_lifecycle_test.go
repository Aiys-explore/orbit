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
func TestTurnStatusNormalization(t *testing.T) {
	for _, c := range []struct{ name, progress, wait, want, wantWait string }{
		{"external wait", "已派发修复，等待 MiniMax 修复结果回传。", "", "blocked", "等待 MiniMax 修复结果回传"},
		{"user sends", "回复草稿已保存；待用户发送。", "", "decision", ""},
		{"ledger preparing", "已收到三只基金 Entries，待复核 JE；Linear V 账本仍在编制。", "", "blocked", "Linear V 账本仍在编制"},
		{"agent can continue", "中文 Teams 草稿尚无交付记录，需补齐。", "", "active", ""},
		{"explicit wait", "仍在处理", "等待材料", "blocked", "等待材料"},
	} {
		w := judgeWork{Title: "核对", Status: "active", Progress: c.progress, Wait: c.wait, Evidence: []int{1}, Depends: []string{}}
		normalizeWorkStatus(&w)
		if w.Status != c.want || c.wantWait != "" && w.Wait != c.wantWait {
			t.Fatalf("%s: %+v", c.name, w)
		}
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
