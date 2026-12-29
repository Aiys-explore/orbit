package hud

import (
	"math"
	"path/filepath"
	"testing"
)

func testFreeHUD(t *testing.T) *hudWindow {
	t.Helper()
	te, e := newTextEngine()
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(te.close)
	a := monitor{Screen: Screen{ID: "a"}, primary: true, bounds: rect{0, 0, 1920, 1080}, work: Rect{0, 0, 1920, 1040}}
	b := monitor{Screen: Screen{ID: "b"}, bounds: rect{-1600, -100, 0, 800}, work: Rect{-1600, -100, 1600, 860}}
	h := &hudWindow{dock: DefaultDock(), displays: []monitor{a, b}, work: a.work, te: te, view: sampleView(), opts: Options{ConfigPath: filepath.Join(t.TempDir(), "hud.json")}}
	h.dock.Placement = "free"
	h.rebuildLayout()
	return h
}
func capsuleCenter(h *hudWindow) (float64, float64) {
	c := h.lay.capsule
	return h.lay.originX + c.x + c.w/2, h.lay.originY + c.y + c.h/2
}
func TestFreeDragAndRestore(t *testing.T) {
	h := testFreeHUD(t)
	h.lmbDown, h.lmbDownOnCapsule = true, true
	h.beforeDrag = h.dock
	h.gripX, h.gripY = 35, -5
	h.updateDrag(point{-600, 280})
	x, y := capsuleCenter(h)
	if math.Abs(x+635) > 1 || math.Abs(y-285) > 1 || h.dock.Monitor != "b" || h.dock.Placement != "free" {
		t.Fatal(x, y, h.dock)
	}
	if SaveDock(h.opts.ConfigPath, h.dock) != nil || LoadDock(h.opts.ConfigPath) != h.dock {
		t.Fatal("free anchor not saved")
	}
	h.cancelPress()
	if h.dock != h.beforeDrag || h.work != h.displays[0].work {
		t.Fatal("cancelled drag did not restore original monitor")
	}
}
func TestPlacementModes(t *testing.T) {
	h := testFreeHUD(t)
	d := DefaultDock()
	if d.Placement != "" {
		t.Fatal("must be opt-in")
	}
	d.Mode = "edge"
	f := "free"
	d, e := (Patch{Placement: &f}).apply(d)
	if e != nil || d.Mode != "mini" || d.Placement != "free" {
		t.Fatal(e, d)
	}
	edge := "edge"
	d, e = (Patch{Mode: &edge}).apply(d)
	if e != nil || d.Placement != "" {
		t.Fatal(e, d)
	}
	invalid := "follow"
	if _, e = (Patch{Placement: &invalid}).apply(d); e == nil {
		t.Fatal("unknown placement")
	}
	h.displays = append(h.displays, monitor{work: Rect{0, 0, 768, 1024}})
	for _, vertical := range []bool{true, false} {
		for _, m := range h.displays {
			for _, fx := range []float64{.001, .5, .999} {
				for _, fy := range []float64{.001, .5, .999} {
					d = DefaultDock()
					d.Placement = "free"
					d.Vertical = vertical
					d.FreeX = fx
					d.FreeY = fy
					d.Scale = MaxScale
					l := computeLayout(h.te, h.view, d, m.work)
					if l.horizontal == vertical {
						t.Fatal("orientation")
					}
					for _, box := range []rectF{l.capsule, l.quick, l.panel} {
						x, y := box.x+l.originX, box.y+l.originY
						if x < m.work.X || y < m.work.Y || x+box.w > m.work.X+m.work.W || y+box.h > m.work.Y+m.work.H {
							t.Fatal("clipped", m.work, x, y, box, fx, fy)
						}
					}
				}
			}
		}
	}
}
