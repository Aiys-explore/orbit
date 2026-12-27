package hud

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAppearanceSurface(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	cv := newCanvas(CanvasW, CanvasH)
	view := sampleView()
	now := time.Now()
	for _, edge := range []string{"top", "bottom", "left", "right"} {
		for _, mode := range modes {
			d := DefaultDock()
			d.Edge = edge
			d.Mode = mode
			d.Icons = 70
			l := computeLayout(te, view, d, Rect{-1920, 0, 1920, 1080})
			sc := scene{lay: &l, view: view, theme: ThemeLight, now: now, start: now}
			drawScene(cv, te, &sc)
			n := 0
			for _, p := range cv.pix {
				if p>>24 > 0 {
					n++
				}
			}
			if n < 15 || (d.compact() && len(l.capHits) != 1) || len(l.hits) == 0 {
				t.Fatalf("invalid %s %s layout (%d)", mode, edge, n)
			}
			if edge == "top" && !d.compact() {
				if !d.showStatus() && l.capHits[len(l.capHits)-1].kind != capHitAgent {
					t.Fatal("invisible trailing status zone", mode)
				}
				x, y := int(l.capsule.x+30), int(l.capsule.y+5)
				a := cv.pix[y*CanvasW+x] >> 24
				if mode == "float" && a != 0 || mode == "glass" && (a < 58 || a > 65) || mode == "classic" && a != 255 {
					t.Fatalf("%s alpha %d", mode, a)
				}
			}
		}
	}
	h := hudWindow{dock: DefaultDock(), work: Rect{0, 0, 1920, 1080}, te: te}
	h.dock.Mode = "edge"
	h.rebuildLayout()
	h.updateEdge(now, true)
	if h.lay.dock.Mode != "glass" {
		t.Fatal("hover should reveal")
	}
	if !h.capsuleHover(CanvasW/2, 0) || h.capsuleHover(CanvasW/2, -1) {
		t.Fatal("edge reveal hit zone")
	}
	h.updateEdge(now.Add(2*time.Second), false)
	if h.lay.dock.Mode != "edge" {
		t.Fatal("should retract")
	}
	h.view = view
	h.updateEdge(now.Add(3*time.Second), false)
	if h.lay.dock.Mode != "glass" {
		t.Fatal("pending approval must reveal")
	}
}
func TestAppearanceStorage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hud.json")
	d := DefaultDock()
	d.Mode = "glass"
	d.Opacity = 0
	d.Outline = 0
	d.Monitor = "test"
	d.Through = true
	d = d.repositioned(Dock{Edge: "left", Offset: .63})
	if err := SaveDock(p, d); err != nil {
		t.Fatal(err)
	}
	if got := LoadDock(p); got != d || got.Mode != "glass" || got.Opacity != 0 || !got.Through || got.Monitor != "test" {
		t.Fatal(got)
	}
}
