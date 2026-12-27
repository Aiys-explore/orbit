package hud

import (
	"context"
	"math"
	"orbit/internal/model"
	"path/filepath"
	"testing"
	"time"
)

func TestCaptureAndReleaseAcrossDisplays(t *testing.T) {
	d := DefaultDock()
	d.Mode = "edge"
	d.Scale = 1.4
	d.Theme = ThemeWarm
	d.Monitor = "main"
	main := monitor{Screen: Screen{ID: "main"}, primary: true, bounds: rect{0, 0, 1920, 1080}, work: Rect{0, 0, 1872, 1080}}
	side := monitor{Screen: Screen{ID: "left"}, bounds: rect{-2560, -360, 0, 1080}, work: Rect{-2560, -320, 2560, 1400}}
	h := hudWindow{dock: d, beforeDrag: d, displays: []monitor{main, side}, work: main.work, lmbDown: true, lmbDownOnCapsule: true, downX: 960, downY: 10}
	h.lay.originX = 640
	// A quick drop before the first drag timer, with a negative client coordinate.
	want := point{-2560, 30}
	pt := h.buttonPoint(uintptr(uint16(want.X-640)) | uintptr(uint16(want.Y))<<16)
	if pt != want {
		t.Fatal(pt)
	}
	h.updateDrag(pt)
	if !h.dragging || h.dock.Monitor != "left" || h.dock.Edge != "left" || h.dock.Offset != .25 {
		t.Fatal(h.dock)
	}
	h.cancelPress()
	if h.dock != d || h.work != main.work || h.lmbDown || h.dragging {
		t.Fatal("capture loss", h.dock)
	}
	h.lmbDown, h.lmbDownOnCapsule = true, true
	h.updateDrag(point{960, 12})
	if h.dragging {
		t.Fatal("click jitter")
	}
	h.updateDrag(point{-1280, -350})
	h.updateDrag(point{-640, 1079})
	if h.dock.Edge != "bottom" || h.dock.Offset != .75 || h.dock.Scale != d.Scale || h.dock.Mode != d.Mode || h.dock.Theme != d.Theme {
		t.Fatal(h.dock)
	}
	path := filepath.Join(t.TempDir(), "hud.json")
	if err := SaveDock(path, h.dock); err != nil {
		t.Fatal(err)
	}
	saved := h.dock
	h.dock = LoadDock(path)
	h.displays = []monitor{main}
	h.refreshWork()
	if h.work != main.work || h.dock != saved {
		t.Fatal("fallback must keep preference")
	}
	h.displays = []monitor{side, main}
	h.refreshWork()
	if h.work != side.work || h.dock != saved {
		t.Fatal("reconnect", h.dock)
	}
}

func TestPhysicalPixelDockGeometry(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	for _, work := range []Rect{{-2560, -320, 2560, 1400}, {0, 0, 1872, 1080}, {-3840, -2160, 3840, 2080}, {0, 40, 640, 520}} {
		for _, edge := range []string{"top", "right", "bottom", "left"} {
			for _, scale := range []float64{.7, 1, 1.25, 1.4} {
				for _, offset := range []float64{.05, .5, .95} {
					d := DefaultDock()
					d.Mode, d.Edge, d.Scale, d.Offset = "edge", edge, scale, offset
					l := computeLayout(te, sampleView(), d, work)
					c := l.capsule
					x, y := l.originX+c.x, l.originY+c.y
					w := math.Min(work.X+work.W, x+c.w) - math.Max(work.X, x)
					h := math.Min(work.Y+work.H, y+c.h) - math.Max(work.Y, y)
					if !l.horizontal {
						w, h = h, w
					}
					if math.Abs(h-18*scale) > .001 || math.Abs(w-46*scale) > .001 {
						t.Fatalf("%v %s %.2f %.2f visible %.2fx%.2f", work, edge, scale, offset, w, h)
					}
				}
			}
		}
	}
}

func TestFullscreenAltAndManualHide(t *testing.T) {
	b := rect{-1920, 0, 0, 1080}
	for _, tc := range []struct {
		r     rect
		class string
		style uintptr
		want  bool
	}{
		{b, "Game", 0, true}, {rect{-1920, 0, 1920, 1080}, "Video", 0, true},
		{b, "WorkerW", 0, false}, {b, hudClassName, 0, false}, {b, "Game", 0x20000000, false},
		{rect{-1928, -8, 8, 1088}, "Editor", 0xc00000, false}, {rect{0, 0, 1920, 1080}, "Game", 0, false},
	} {
		if fullscreenWindow(tc.r, b, tc.class, tc.style) != tc.want {
			t.Fatal(tc)
		}
	}
	h := hudWindow{dock: DefaultDock()}
	h.dock.Through = true
	check := func(alt, hidden, through bool) {
		t.Helper()
		a, b := h.interactionPolicy(alt)
		if a != hidden || b != through {
			t.Fatalf("hide %v through %v", a, b)
		}
	}
	check(false, false, true)
	check(true, false, false)
	h.lmbDown = true
	check(false, false, false)
	h.lmbDown = false
	h.fullscreen = true
	check(false, true, true)
	h.dock.HideFullscreen = false
	check(false, false, true)
	h.dock.Hidden = true
	h.fullscreen = false
	check(true, true, false)
	h.dock.Hidden = false
	check(false, false, true)
}

func TestTrayRestoreWhenStorageUnavailable(t *testing.T) {
	c := NewController()
	h := hudWindow{dock: DefaultDock(), opts: Options{Control: c, ConfigPath: filepath.Join(t.TempDir(), "absent", "hud.json")}}
	h.dock.Hidden, h.dock.Through = true, true
	done := make(chan struct{})
	go func() { c.Restore(); close(done) }()
	for {
		h.controlTick(time.Now())
		select {
		case <-done:
			if h.dock.Hidden || h.dock.Through || !h.flashBad {
				t.Fatal("tray must still restore input and show save error")
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			if _, err := c.Update(ctx, Patch{}); err == nil {
				t.Fatal("cancelled request")
			}
			return
		default:
			time.Sleep(time.Millisecond)
		}
	}
}

func TestQuietPacing(t *testing.T) {
	now := time.Now()
	h := hudWindow{dock: DefaultDock(), start: now.Add(-2 * time.Minute)}
	if h.animStep(now) <= idleAnimStep || h.snapshotInterval() <= snapEvery {
		t.Fatal("long idle")
	}
	h.overCapsule = true
	if h.animStep(now) > activeAnimStep || h.snapshotInterval() != snapEvery {
		t.Fatal("hover")
	}
	h.dock.Still = true
	if h.animKey(now) != h.animKey(now.Add(time.Hour)) {
		t.Fatal("static scene")
	}
	h.dock.Still = false
	h.overCapsule = false
	h.dock.QuietIdle = true
	if h.animKey(now) != "quiet" {
		t.Fatal("idle must pause")
	}
	h.view.marks = []AgentMark{{Agent: "codex", Status: model.StatusWorking}}
	if h.animKey(now) == h.animKey(now.Add(time.Second)) {
		t.Fatal("work must wake a quiet capsule")
	}
	h.lay.dock.Mode = "edge"
	if h.animKey(now) != h.animKey(now.Add(time.Hour)) {
		t.Fatal("retracted tab")
	}
}

func TestFirstAgentKeepsPaintAndClickInSync(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	view := hudView{marks: []AgentMark{{Agent: "claude"}, {Agent: "codex"}, {Agent: "deepseek"}}}
	d := DefaultDock()
	unknown := "unknown"
	if _, err := (Patch{FirstAgent: &unknown}).apply(d); err == nil {
		t.Fatal("invalid agent")
	}
	d.FirstAgent = "deepseek"
	for _, edge := range []string{"top", "bottom", "left", "right"} {
		d.Edge = edge
		lay := computeLayout(te, view, d, Rect{0, 0, 1920, 1080})
		for i, agent := range []string{"deepseek", "claude", "codex"} {
			h := lay.capHits[i+1]
			if lay.marks[i].Agent != agent || h.id != agent {
				t.Fatal(edge, i, agent, h)
			}
		}
	}
	if view.marks[0].Agent != "claude" {
		t.Fatal("snapshot mutated")
	}
}
