package server

import (
	"orbit/internal/model"
	"testing"
	"time"
)

func TestNativeHistoryClassification(t *testing.T) {
	x := classifyNative("客户", "", "清理C盘", 12, historyEntry{})
	if x.Review != "建议仅提示" {
		t.Fatal(x)
	}
	if classifyNative("工作", "个人", "11月账单核实", 4, historyEntry{}).Review == "" {
		t.Fatal("cross project leak")
	}
	a := classifyNative("日报", "", "核对日报 2026年11月 客户出资明细", 11, historyEntry{})
	if a.Review != "" || a.Group == "" {
		t.Fatal(a)
	}
	if a.Group == nativeGroup("核对日报 2026年10月 客户出资明细") {
		t.Fatal("mixed months")
	}
	if nativeGroup("制作第十七集发布素材与封面") != nativeGroup("复核第十七集发布素材与封面") {
		t.Fatal("stage split")
	}
	if nativeBatch("英文百课初稿 · B01") != "英文百课制作" || nativeBatch("英文百课制作接续 · B06 与 B07") != "英文百课制作" || nativeBatch("英文百课独立文字复核 · 甲") != "英文百课独立文字复核" || nativeBatch("客户付款 · B01") != "" {
		t.Fatal("unsafe batch grouping")
	}
	a.Status = "done"
	if classifyNative("日报", "", "标题已变化", 13, a).Status == "done" {
		t.Fatal("stale completion")
	}
}
func TestNativeHistoryOverlay(t *testing.T) {
	s, dir, _ := workFixture(t)
	sess := workHook(s, dir, "native-test", "不发送旧历史")
	snap, _ := s.workSnapshot()
	p := snap.Projects[0]
	h := &s.history
	h.profiles = map[string]historyProfile{p.ID: {Scope: judgeScope(p), Enabled: true}}
	h.scope = judgeScope(p)
	h.next = time.Now().Add(time.Hour)
	x := historyRow{Key: sess.Key, Project: p.ID, Agent: "codex", historyEntry: historyEntry{Title: "待定", Review: "待确认"}}
	h.rows = map[string]historyRow{x.Key: x}
	snap, _ = s.workSnapshot()
	if len(snap.Sessions) > 0 || len(snap.Projects[0].Signals) > 0 {
		t.Fatal("pending turned into model input")
	}
	b := &boardData{Links: map[string]sessionLink{x.Key: {Project: p.ID, Work: p.ID + ":existing"}}}
	snap.Board = b
	s.attachHistory(&snap)
	if len(snap.Projects[0].History) != 1 || snap.Projects[0].History[0].Work != p.ID+":existing" {
		t.Fatal("pin lost")
	}
	b.Choices = map[string]string{x.Key: "exclude"}
	snap.Projects[0].History = nil
	s.attachHistory(&snap)
	if len(snap.Sessions) != 0 || len(snap.Projects[0].History) != 0 {
		t.Fatal("exclusion lost")
	}
	h.profiles[p.ID] = historyProfile{Scope: "changed", Enabled: true}
	snap.Sessions = []model.Session{}
	if m, _ := s.nativeRows(snap.Projects); len(m) != 0 {
		t.Fatal("scope leak")
	}

}
