package hud

import (
	"image"
	imgcolor "image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestRoleMigrationAndMenu(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hud.json")
	if err := os.WriteFile(path, []byte(`{"firstAgent":"deepseek","theme":"warm","edge":"left"}`), 0600); err != nil {
		t.Fatal(err)
	}
	h := hudWindow{dock: LoadDock(path), opts: Options{ConfigPath: path}}
	if h.dock.roleOrder()[0] != "deepseek" {
		t.Fatal(h.dock)
	}
	for _, cmd := range []uintptr{cmdRoleDown, cmdRoleUp + 4, cmdToggleRole + 1} {
		if !h.appearanceCommand(cmd, time.Now()) || LoadDock(path) != h.dock {
			t.Fatal(cmd, h.dock)
		}
	}
	if h.dock.AgentOrder != "claude,deepseek,codex,minimax-code,zcode" || h.dock.FirstAgent != "" || h.dock.HiddenAgents != "deepseek" {
		t.Fatal(h.dock)
	}
	if h.appearanceCommand(cmdRoleDown+4, time.Now()) || h.appearanceCommand(cmdRoleUp, time.Now()) {
		t.Fatal("boundary move")
	}
	h.appearanceCommand(cmdResetRoles, time.Now())
	want := DefaultDock()
	want.Theme = "warm"
	want.Edge = "left"
	if h.dock != want {
		t.Fatal(h.dock)
	}
}

func TestRoleLayout(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	v := sampleView()
	orig := slices.Clone(v.marks)
	d := DefaultDock()
	d.AgentOrder = "deepseek,minimax-code,zcode,codex,claude"
	d.HiddenAgents = strings.Join(AgentOrder, ",")
	for _, edge := range []string{"top", "bottom", "left", "right"} {
		for _, mode := range modes {
			for _, scale := range []float64{MinScale, MaxScale} {
				d.Edge, d.Mode, d.Scale = edge, mode, scale
				l := computeLayout(te, v, d, Rect{0, 0, 1920, 1080})
				if len(l.marks) != 4 || !slices.Equal(orig, v.marks) || len(l.spec.sessionRel) != 4 || len(v.sessions) != 6 {
					t.Fatal(l.marks)
				}
				if d.compact() {
					if len(l.capHits) != 1 || l.capHits[0].kind != capHitLogo {
						t.Fatal(l.capHits)
					}
					continue
				}
				for i, id := range []string{"deepseek", "minimax-code", "codex", "claude"} {
					hit := l.capHits[i+1]
					got, ok := l.capsuleHitAt(hit.x+hit.w/2, hit.y+hit.h/2)
					if !ok || got.id != id || l.marks[i].Agent != id || i > 0 && l.marks[i].Status != model.StatusWaitingApproval {
						t.Fatal(edge, mode, got, l.marks)
					}
				}
			}
		}
	}
}

func TestRoleRender(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	now := time.Unix(1700000000, 0)
	img := image.NewRGBA(image.Rect(0, 0, CanvasW, 300))
	for i := 0; i < 3; i++ {
		d := DefaultDock()
		d.Scale = MaxScale
		d.AgentOrder = "deepseek,codex,zcode,minimax-code,claude"
		v := demoViewForPhase(1, now)
		d.HiddenAgents = "zcode,minimax-code"
		if i > 0 {
			d.HiddenAgents = strings.Join(AgentOrder, ",")
		}
		if i == 1 {
			v = sampleView()
		}
		l := computeLayout(te, v, d, Rect{0, 0, 1920, 1080})
		if i == 2 && (len(l.marks) != 0 || len(l.capHits) != 3 || l.capHits[1].id != "" || l.capHits[1].kind != capHitAgent) {
			t.Fatal(l.capHits)
		}
		c := newCanvas(CanvasW, CanvasH)
		drawScene(c, te, &scene{view: v, lay: &l, theme: ThemeLight, start: now, now: now})
		for _, hit := range l.capHits {
			if hit.kind != capHitAgent {
				continue
			}
			x, y := int(hit.x+hit.w/2), int(hit.y+hit.h/2)
			if c.pix[y*CanvasW+x]>>24 == 0 {
				t.Fatal("empty hit", hit)
			}
		}
		for j, p := range c.pix[:CanvasW*100] {
			img.SetRGBA(j%CanvasW, i*100+j/CanvasW, imgcolor.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), uint8(p >> 24)})
		}
	}
	if path := os.Getenv("ORBIT_ROLE_PREVIEW"); path != "" {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
}
