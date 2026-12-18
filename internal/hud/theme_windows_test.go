//go:build windows

package hud

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestThemeMenuCommands(t *testing.T) {
	seen := map[uintptr]bool{}
	for _, opt := range themeChoices() {
		cmd := themeCommand(opt.Key)
		if seen[cmd] {
			t.Fatalf("duplicate command %d for %s", cmd, opt.Key)
		}
		seen[cmd] = true
		key, ok := themeKeyForCommand(cmd)
		if !ok || key != opt.Key {
			t.Fatalf("cmd %d -> %q/%v, want %q", cmd, key, ok, opt.Key)
		}
	}
	if _, ok := themeKeyForCommand(9999); ok {
		t.Fatal("unknown command should not map to a theme")
	}
}

func TestRefreshThemeAndSetChoice(t *testing.T) {
	now := time.Unix(500, 0)
	h := &hudWindow{dock: Dock{Edge: "top", Offset: 0.5, Scale: 1, Theme: ThemeSystem}, themeCheck: now, systemLight: true}
	h.refreshTheme(now.Add(100 * time.Millisecond))
	if h.themeKey != ThemeLight {
		t.Fatalf("system light themeKey = %q, want light", h.themeKey)
	}
	h.systemLight = false
	h.refreshTheme(now.Add(200 * time.Millisecond))
	if h.themeKey != ThemeDark {
		t.Fatalf("system dark themeKey = %q, want dark", h.themeKey)
	}

	cfg := filepath.Join(t.TempDir(), "hud.json")
	w := &hudWindow{opts: Options{ConfigPath: cfg}, dock: DefaultDock()}
	w.setThemeChoice(ThemeLight, now)
	if w.dock.Theme != ThemeLight || w.themeKey != ThemeLight {
		t.Fatalf("setThemeChoice light: dock=%+v key=%q", w.dock, w.themeKey)
	}
	if got := LoadDock(cfg).Theme; got != ThemeLight {
		t.Fatalf("persisted theme = %q, want light", got)
	}
	if !strings.Contains(w.flash, "日光") || w.flashBad {
		t.Fatalf("flash = %q bad=%v", w.flash, w.flashBad)
	}
	w.setThemeChoice(ThemeWarm, now)
	if w.themeKey != ThemeWarm || LoadDock(cfg).Theme != ThemeWarm {
		t.Fatalf("setThemeChoice warm: key=%q", w.themeKey)
	}
	w.setThemeChoice(ThemeSystem, now)
	if w.dock.Theme != ThemeSystem || (w.themeKey != ThemeDark && w.themeKey != ThemeLight) {
		t.Fatalf("setThemeChoice system: dock=%+v key=%q", w.dock, w.themeKey)
	}
	w.setThemeChoice("bogus", now)
	if w.dock.Theme != ThemeSystem {
		t.Fatalf("bogus choice should normalize to system, got %q", w.dock.Theme)
	}
}

func averageOpaqueLum(c *canvas) float64 {
	var sum float64
	var n int
	for _, p := range c.pix {
		a := float64(p >> 24)
		if a == 0 {
			continue
		}
		scale := 255 / a
		r := float64((p>>16)&0xff) * scale
		g := float64((p>>8)&0xff) * scale
		b := float64(p&0xff) * scale
		sum += 0.2126*r + 0.7152*g + 0.0722*b
		n++
	}
	if n == 0 {
		return 0
	}
	return sum / float64(n)
}

func TestRenderThemes(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	view := sampleView()
	work := Rect{X: 0, Y: 0, W: 1920, H: 1040}
	start := time.Unix(100, 0)
	now := start.Add(1500 * time.Millisecond)
	avgs := map[string]float64{}
	for _, key := range []string{ThemeDark, ThemeLight, ThemeWarm} {
		lay := computeLayout(te, view, Dock{Edge: "top", Offset: 0.5, Theme: key}, work)
		open := newCanvas(CanvasW, CanvasH)
		sc := scene{view: view, lay: &lay, theme: resolveTheme(key, false), open: 1, pinned: true, now: now, start: start}
		drawScene(open, te, &sc)
		if got := countOpaque(open); got < 5000 {
			t.Fatalf("%s open scene pixels = %d", key, got)
		}
		midX := int(lay.panel.x + lay.panel.w/2)
		midY := int(lay.panel.y + lay.panel.h/2)
		if open.pix[midY*CanvasW+midX] == 0 {
			t.Fatalf("%s panel interior should be painted", key)
		}
		avgs[key] = averageOpaqueLum(open)

		closed := newCanvas(CanvasW, CanvasH)
		sc2 := scene{view: view, lay: &lay, theme: resolveTheme(key, false), open: 0, now: now, start: start}
		drawScene(closed, te, &sc2)
		if got := countOpaque(closed); got < 200 {
			t.Fatalf("%s closed capsule pixels = %d", key, got)
		}
	}
	if avgs[ThemeDark] >= 120 {
		t.Fatalf("dark scene avg lum = %.1f, expected a dark surface", avgs[ThemeDark])
	}
	if avgs[ThemeLight] <= 160 || avgs[ThemeWarm] <= 150 {
		t.Fatalf("light/warm scene avg lum = %.1f/%.1f, expected bright surfaces", avgs[ThemeLight], avgs[ThemeWarm])
	}
	if avgs[ThemeLight]-avgs[ThemeDark] < 60 {
		t.Fatalf("light/dark contrast too small: %.1f vs %.1f", avgs[ThemeLight], avgs[ThemeDark])
	}
	if math.Abs(avgs[ThemeLight]-avgs[ThemeWarm]) < 1 {
		t.Fatalf("light and warm scenes look identical: %.2f vs %.2f", avgs[ThemeLight], avgs[ThemeWarm])
	}
}
