//go:build windows

package hud

import (
	"image"
	imgcolor "image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGlanceExpiry(t *testing.T) {
	var g GlanceStore
	now := time.Date(2026, 1, 2, 23, 59, 30, 0, time.Local)
	value := func(x float64) *float64 { return &x }
	n := int64(0)
	s := GlanceSample{TodayAt: now.UnixMilli(), Calls: &n, Cost: value(0), Used: value(79.999), ReadAt: now.UnixMilli(), ResetAt: now.Add(time.Minute).UnixMilli()}
	if !g.Publish(s, now) {
		t.Fatal("publish")
	}
	a := g.Read(now)
	if a.Level != 0 || strings.Contains(a.Primary, "Token") || !strings.Contains(a.Primary, "0 次") || !strings.Contains(a.Detail, "79.9%") {
		t.Fatal(a)
	}
	s.Used = value(80)
	g.Publish(s, now)
	if a := g.Read(now.Add(30 * time.Second)); a.Level != 1 || strings.Contains(a.Primary, "今日") || a.Detail != "" {
		t.Fatal(a)
	}
	if a := g.Read(now.Add(time.Minute)); a != (Glance{}) {
		t.Fatal(a)
	}
	s.Used = value(100)
	s.ResetAt = 0
	g.Publish(s, now)
	if g.Read(now).Level != 2 || g.Read(now.Add(90*time.Second)) != (Glance{}) {
		t.Fatal("threshold or receipt TTL")
	}
	s.ReadAt = now.Add(-24 * time.Hour).UnixMilli()
	g.Publish(s, now)
	if g.Read(now).Detail != "" {
		t.Fatal("old quota")
	}
	g.Publish(GlanceSample{}, now)
	if g.Read(now) != (Glance{}) {
		t.Fatal("clearing")
	}
}

func TestDesktopGlance(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	now := time.Date(2026, 2, 2, 15, 30, 0, 0, time.Local)
	var g GlanceStore
	i, o, n, c, u := int64(126700), int64(13030), int64(142), 1.72, 85.0
	g.Publish(GlanceSample{TodayAt: now.UnixMilli(), Calls: &n, Input: &i, Output: &o, Cost: &c, Used: &u, ReadAt: now.Add(-2 * time.Minute).UnixMilli(), ResetAt: now.Add(135 * time.Minute).UnixMilli()}, now)
	h := hudWindow{te: te, view: demoViewForPhase(1, now), dock: DefaultDock(), work: Rect{0, 0, 1920, 1080}, opts: Options{Usage: g.Read}}
	h.dock.AgentOrder = "codex,claude,deepseek,zcode,minimax-code"
	h.pollSnapshot(now)
	if !strings.Contains(h.glance.Primary, "139.7K") || !strings.Contains(h.glance.Detail, "2时15分") {
		t.Fatal(h.glance)
	}
	l := &h.lay
	hit, ok := l.hitAt(l.panel.x+45, l.panel.y+l.spec.footerRel+10, true)
	if !ok || hit.kind != "glance" {
		t.Fatal("panel footer", hit)
	}
	q, ok := l.quickHitAt(l.quick.x+60, l.quick.y+l.quick.h-quickPad-10)
	if !ok || q.kind != "glance" {
		t.Fatal("quick footer", q)
	}
	h.activateHit(hit, now)
	if !h.showQuota {
		t.Fatal("switch")
	}
	h.activateHit(q, now)
	if h.showQuota {
		t.Fatal("return")
	}
	h.flash = "test"
	h.flashUntil = now.Add(time.Second)
	h.activateHit(hit, now)
	if h.showQuota {
		t.Fatal("flash interception")
	}
	if dir := os.Getenv("ORBIT_GLANCE_PREVIEW"); dir != "" {
		for _, mode := range []string{"today", "quota"} {
			cv := newCanvas(CanvasW, CanvasH)
			sc := scene{lay: l, view: h.view, theme: ThemeLight, now: now, start: now, glance: h.glance, open: 1}
			if mode == "quota" {
				sc.showQuota = true
				sc.theme = ThemeDark
				sc.quick = 1
				sc.open = 0
				sc.hoverKey = hit.key()
			}
			drawScene(cv, te, &sc)
			img := image.NewRGBA(image.Rect(0, 0, CanvasW, CanvasH))
			for j, p := range cv.pix {
				img.SetRGBA(j%CanvasW, j/CanvasW, imgcolor.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), uint8(p >> 24)})
			}
			f, err := os.Create(filepath.Join(dir, mode+".png"))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, img)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	h.pollSnapshot(now.Add(91 * time.Second))
	if _, ok := l.hitAt(hit.x+2, hit.y+2, true); ok {
		t.Fatal("detail hit remains after expiry")
	}
}
