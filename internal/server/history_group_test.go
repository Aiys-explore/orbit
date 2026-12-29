package server

import (
	"testing"
	"time"
)

func TestRouteJoint(t *testing.T) {
	for _, c := range []struct {
		left, right, goal string
		ok                bool
	}{
		{"课程 百课初稿 · B02", "课程 百课制作接续 · B06 与 B07", "百课制作", true},
		{"Course123 独立文字复核 · 甲", "Course123 独立文字复核 · 乙", "文字复核", true},
		{"第十七集修改节奏", "准备17集在平台的发布", "第十七集剪辑和发布准备", true},
		{"第十七集修改节奏", "准备18集在平台的发布", "第十七集剪辑和发布准备", false},
		{"复核未上线课程", "完成学员端修改", "课程动画", false},
		{"甲客户2026年10月底稿", "甲客户2026年11月底稿", "复核底稿", false},
	} {
		rows := []historyRow{{Project: "p", Key: "a", historyEntry: historyEntry{Title: c.left}}, {Project: "p", Key: "b", historyEntry: historyEntry{Title: c.right}}}
		changes := map[string]routeDecision{}
		a := routeAnswer{Action: "new", Group: 1, Goal: c.goal, Confidence: 96, Why: "合并建议"}
		for _, x := range rows {
			changes[x.Key] = checkRoute(x, a, nil, "p")
		}
		groupAnswers(rows, []routeAnswer{a, a}, changes)
		x := applyDecision(rows[0], changes["a"]).resolve(&boardData{})
		y := applyDecision(rows[1], changes["b"]).resolve(&boardData{})
		if (x.Work != "" && x.Work == y.Work) != c.ok {
			t.Fatal(c, x, y)
		}
	}
	if _, e := parseRouting(`{"rows":[{"id":1,"action":"new","goal":"a","why":"b","group":2,"confidence":99}]}`, 1, 0); e == nil {
		t.Fatal("invalid leader")
	}
}
func TestProgressClosureGuard(t *testing.T) {
	u := workSignal{At: 1, Text: "改完直接切换让我试用", Kind: "user", Session: "a"}
	a := workSignal{At: 2, Text: "已经完成，已切换", Kind: "assistant", Session: "a"}
	p := workProject{Signals: []workSignal{a, u}}
	r := judgeFile{Seen: []string{judgeHash(u), judgeHash(a)}}
	r.Works = []savedWork{{judgeWork: judgeWork{Title: "旧版", Status: "active"}, Refs: []string{judgeHash(u)}}}
	rows := missingReceipts(p, r)
	if len(rows) != 2 || rows[0] != u {
		t.Fatal(rows)
	}
	w := judgeWork{Title: "新版", Evidence: []int{1, 2}, Status: "done"}
	accept := func() judgeResult { return acceptReceipts(rows, r, judgeResult{Works: []judgeWork{w}}) }
	if len(accept().Works) != 0 {
		t.Fatal("wrong title")
	}
	w.Title = "旧版"
	w.Evidence = []int{2}
	if len(accept().Works) != 0 {
		t.Fatal("no request")
	}
	w.Evidence = []int{1, 2}
	if len(accept().Works) != 1 || len(missingReceipts(p, mergeUpdates(r, rows, accept(), time.Now()))) != 0 {
		t.Fatal("lost or repeated receipt")
	}
	a.Session = "b"
	p.Signals[0] = a
	r.Seen = append(r.Seen, judgeHash(a))
	if len(missingReceipts(p, r)) != 0 {
		t.Fatal("cross-thread")
	}
}
