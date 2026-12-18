//go:build windows

package hud

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestLatestReplyText(t *testing.T) {
	got := latestReplyText([]model.Session{
		{Key: "a", LastMessage: "  旧的  回复 ", LastEventAt: 10},
		{Key: "b", LastMessage: "", LastEventAt: 99},
		{Key: "c", LastMessage: "最新\n回复", UpdatedAt: 50},
	})
	if got != "最新 回复" {
		t.Fatalf("latestReplyText = %q", got)
	}
	if got := latestReplyText(nil); got != "" {
		t.Fatalf("empty sessions reply = %q", got)
	}
}

func TestQuickLayoutAllEdges(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	view := sampleView()
	work := Rect{X: 0, Y: 0, W: 1920, H: 1040}
	full := computeLayout(te, view, Dock{Edge: "top", Offset: 0.5}, work)
	for _, edge := range []string{"top", "bottom", "left", "right"} {
		for _, scale := range []float64{MinScale, 1, MaxScale} {
			lay := computeLayout(te, view, Dock{Edge: edge, Offset: 0.5, Scale: scale}, work)
			q := lay.quick
			cap := lay.capsule
			if q.x < 0 || q.y < 0 || q.x+q.w > CanvasW || q.y+q.h > CanvasH {
				t.Fatalf("%s@%.2f: quick outside canvas: %+v", edge, scale, q)
			}
			if q.w != quickWidth || q.h != quickHeight(len(view.approvals)) {
				t.Fatalf("%s: quick size = %vx%v", edge, q.w, q.h)
			}
			switch edge {
			case "top":
				if q.y < cap.y+cap.h {
					t.Fatalf("top: quick should sit below capsule")
				}
			case "bottom":
				if q.y+q.h > cap.y {
					t.Fatalf("bottom: quick should sit above capsule")
				}
			case "left":
				if q.x < cap.x+cap.w {
					t.Fatalf("left: quick should sit right of capsule")
				}
			case "right":
				if q.x+q.w > cap.x {
					t.Fatalf("right: quick should sit left of capsule")
				}
			}
			if scale != 1 {
				continue
			}
			for _, kind := range []string{"q-open", "q-copy", "q-theme", "q-allow", "q-deny", "q-prev", "q-next"} {
				hit, ok := lay.hitByQuickKey(kind + ":" + quickHitID)
				if !ok {
					t.Fatalf("%s: quick hit %q missing", edge, kind)
				}
				if got, ok := lay.quickHitAt(hit.x+hit.w/2, hit.y+hit.h/2); !ok || got.key() != hit.key() {
					t.Fatalf("%s: quickHitAt %q = %+v %v", edge, kind, got, ok)
				}
			}
			if _, ok := lay.quickHitAt(cap.x+cap.w/2, cap.y+cap.h/2); ok {
				t.Fatalf("%s: capsule center should not hit quick items", edge)
			}
		}
	}
	empty := view
	empty.approvals = nil
	layEmpty := computeLayout(te, empty, Dock{Edge: "top", Offset: 0.5}, work)
	if layEmpty.quick.h >= full.quick.h {
		t.Fatalf("quick without approvals height = %v, want shorter than %v", layEmpty.quick.h, full.quick.h)
	}
	for _, kind := range []string{"q-allow", "q-deny", "q-prev", "q-next"} {
		if _, ok := layEmpty.hitByQuickKey(kind + ":" + quickHitID); ok {
			t.Fatalf("no approvals should not expose %q", kind)
		}
	}
}

func (lay *hudLayout) hitByQuickKey(key string) (hitArea, bool) {
	for _, h := range lay.quickHits {
		if h.key() == key {
			return h, true
		}
	}
	return hitArea{}, false
}

func TestQuickToggleAndActions(t *testing.T) {
	now := time.Unix(1000, 0)
	var resolvedID, resolvedDecision string
	var copied string
	opened := false
	h := &hudWindow{
		view: sampleView(),
		dock: DefaultDock(),
		opts: Options{
			Resolve: func(id, decision string) error {
				resolvedID, resolvedDecision = id, decision
				return nil
			},
			CopyText:   func(s string) error { copied = s; return nil },
			OpenPanel:  func() { opened = true },
			ConfigPath: filepath.Join(t.TempDir(), "hud.json"),
		},
	}
	h.toggleQuick(now)
	if !h.quickOn {
		t.Fatal("toggleQuick should open the quick panel")
	}
	h.toggleQuick(now)
	if h.quickOn {
		t.Fatal("second toggleQuick should close the quick panel")
	}
	h.toggleQuick(now)

	h.cycleQuickApproval(1)
	if h.quickIdx != 1 {
		t.Fatalf("quickIdx after next = %d, want 1", h.quickIdx)
	}
	h.activateHit(hitArea{kind: "q-allow", id: quickHitID}, now)
	if resolvedID != "a2" || resolvedDecision != "allow" || h.flash != "已允许" || h.flashBad {
		t.Fatalf("quick allow: id=%q decision=%q flash=%q bad=%v", resolvedID, resolvedDecision, h.flash, h.flashBad)
	}
	h.activateHit(hitArea{kind: "q-deny", id: quickHitID}, now)
	if resolvedID != "a2" || resolvedDecision != "reject" || h.flash != "已拒绝" {
		t.Fatalf("quick deny: id=%q decision=%q flash=%q", resolvedID, resolvedDecision, h.flash)
	}
	h.cycleQuickApproval(-1)
	if h.quickIdx != 0 {
		t.Fatalf("quickIdx after prev = %d, want 0", h.quickIdx)
	}

	h.activateHit(hitArea{kind: "q-copy", id: quickHitID}, now)
	if copied != "修复登录重定向" || h.flash != "已复制最近回复" || h.flashBad {
		t.Fatalf("quick copy: copied=%q flash=%q bad=%v", copied, h.flash, h.flashBad)
	}

	h.activateHit(hitArea{kind: "q-theme", id: quickHitID}, now)
	if h.dock.Theme != ThemeDark || !strings.Contains(h.flash, "暗夜") {
		t.Fatalf("quick theme: dock=%+v flash=%q", h.dock, h.flash)
	}

	h.activateHit(hitArea{kind: "q-open", id: quickHitID}, now)
	if !opened || h.quickOn {
		t.Fatalf("quick open: opened=%v quickOn=%v", opened, h.quickOn)
	}
}

func TestQuickApprovalEdgeCases(t *testing.T) {
	now := time.Unix(1000, 0)
	h := &hudWindow{view: sampleView(), opts: Options{Resolve: func(string, string) error { return errors.New("boom") }}}
	h.quickIdx = 2 // sampleView approval a3 is not resolvable
	h.activateHit(hitArea{kind: "q-allow", id: quickHitID}, now)
	if !h.flashBad || !strings.Contains(h.flash, "Agent 内") {
		t.Fatalf("non-resolvable flash = %q bad=%v", h.flash, h.flashBad)
	}
	h.demoMode = true
	h.quickIdx = 0
	h.activateHit(hitArea{kind: "q-deny", id: quickHitID}, now)
	if h.flashBad || !strings.Contains(h.flash, "演示模式") {
		t.Fatalf("demo flash = %q bad=%v", h.flash, h.flashBad)
	}
	h.demoMode = false
	h.activateHit(hitArea{kind: "q-allow", id: quickHitID}, now)
	if !h.flashBad || !strings.Contains(h.flash, "操作失败") {
		t.Fatalf("error flash = %q bad=%v", h.flash, h.flashBad)
	}
}

func TestQuickRenderScene(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	view := sampleView()
	work := Rect{X: 0, Y: 0, W: 1920, H: 1040}
	lay := computeLayout(te, view, Dock{Edge: "top", Offset: 0.5, Theme: ThemeDark}, work)
	start := time.Unix(100, 0)
	now := start.Add(1500 * time.Millisecond)
	c := newCanvas(CanvasW, CanvasH)
	sc := scene{
		view: view, lay: &lay, theme: ThemeDark, themeChoice: ThemeLight,
		quick: 1, quickIdx: 1, now: now, start: start,
		hoverKey: "q-copy:" + quickHitID,
		flash:    "已复制最近回复", flashUntil: now.Add(time.Second),
	}
	drawScene(c, te, &sc)
	q := lay.quick
	midX := int(q.x + q.w/2)
	midY := int(q.y + q.h/2)
	if c.pix[midY*CanvasW+midX] == 0 {
		t.Fatal("quick panel interior should be painted")
	}
	base := newCanvas(CanvasW, CanvasH)
	sc2 := scene{view: view, lay: &lay, theme: ThemeDark, now: now, start: start}
	drawScene(base, te, &sc2)
	if countOpaque(c) <= countOpaque(base) {
		t.Fatalf("quick scene pixels = %d, want more than base %d", countOpaque(c), countOpaque(base))
	}
	if base.pix[midY*CanvasW+midX] != 0 {
		t.Fatal("quick panel area should stay transparent when quick is closed")
	}
}
