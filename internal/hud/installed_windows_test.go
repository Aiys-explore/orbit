package hud

import (
	"image"
	imgcolor "image/color"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestInstalledOnly(t *testing.T) {
	snap := model.Snapshot{
		Clients:  []model.ClientInfo{{Agent: "codex"}, {Agent: "gemini", Installed: true}, {Agent: "qwen", Installed: true}, {Agent: "other", Installed: true}},
		Sessions: []model.Session{{Agent: "codex", Status: model.StatusWorking}, {Agent: "gemini", Status: model.StatusWorking}}}
	got := DesktopAgents(snap)
	if len(got) != 2 || got[0].Agent != "gemini" || got[0].Count != 1 || got[1].Agent != "qwen" || got[1].Count != 0 || got[1].Status != model.StatusIdle {
		t.Fatal(got)
	}
	h := hudWindow{dock: DefaultDock(), haveSnap: true, view: hudView{marks: got}}
	h.dock.HiddenAgents = "qwen"
	if !slices.Equal(h.installedOrder(), []string{"gemini", "qwen"}) || !h.appearanceCommand(cmdRoleDown, time.Now()) || !slices.Equal(h.installedOrder(), []string{"qwen", "gemini"}) {
		t.Fatal(h.dock)
	}
	if !strings.Contains(h.dock.AgentOrder, "codex") {
		t.Fatal("lost preferences")
	}
	h.view.marks = nil
	if len(h.installedOrder()) != 0 {
		t.Fatal("phantom roles")
	}
}

func TestFullCatalog(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	now := time.Unix(1700000000, 0)
	d := DefaultDock()
	v := hudView{sum: Summary{Working: 9999}}
	for _, id := range catalogOrder {
		v.marks = append(v.marks, AgentMark{Agent: id, Status: model.StatusWorking, Count: 1})
	}
	for _, edge := range []string{"top", "bottom", "left", "right"} {
		for _, mode := range modes {
			for _, scale := range []float64{MinScale, 1, MaxScale} {
				for _, offset := range []float64{0.05, 0.95} {
					d.Edge, d.Mode, d.Scale, d.Offset = edge, mode, scale, offset
					l := computeLayout(te, v, d, Rect{-1920, -120, 1920, 1080})
					if d.compact() {
						if len(l.capHits) != 1 {
							t.Fatal(mode)
						}
						continue
					}
					r := l.capsule
					if len(l.marks) != 10 || r.x < 0 || r.y < 0 || r.x+r.w > CanvasW || r.y+r.h > CanvasH {
						t.Fatal(edge, mode, r)
					}
					for i, id := range catalogOrder {
						hit := l.capHits[i+1]
						got, ok := l.capsuleHitAt(hit.x+hit.w/2, hit.y+hit.h/2)
						if !ok || got.id != id || hit.x < 0 || hit.y < 0 || hit.x+hit.w > CanvasW || hit.y+hit.h > CanvasH {
							t.Fatal(edge, mode, scale, id, hit, got)
						}
					}
				}
			}
		}
	}
	d = DefaultDock()
	d.Scale = MaxScale
	v.sum.Working = 10
	l := computeLayout(te, v, d, Rect{0, 0, 1920, 1080})
	c := newCanvas(CanvasW, CanvasH)
	drawScene(c, te, &scene{view: v, lay: &l, theme: ThemeLight, start: now, now: now})
	for _, hit := range l.capHits {
		if hit.kind == capHitAgent && c.pix[int(hit.y+hit.h/2)*CanvasW+int(hit.x+hit.w/2)]>>24 == 0 {
			t.Fatal(hit)
		}
	}
	if path := os.Getenv("ORBIT_CATALOG_PREVIEW"); path != "" {
		img := image.NewRGBA(image.Rect(0, 0, CanvasW, 96))
		for j, p := range c.pix[:CanvasW*96] {
			img.SetRGBA(j%CanvasW, j/CanvasW, imgcolor.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), uint8(p >> 24)})
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
}
