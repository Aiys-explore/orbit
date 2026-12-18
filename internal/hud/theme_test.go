package hud

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"orbit/internal/model"
)

func colorLum(c color) float64 {
	return 0.2126*c.r + 0.7152*c.g + 0.0722*c.b
}

func srgbLinear(v float64) float64 {
	v /= 255
	if v <= 0.04045 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func relativeLuminance(c color) float64 {
	return 0.2126*srgbLinear(c.r) + 0.7152*srgbLinear(c.g) + 0.0722*srgbLinear(c.b)
}

func contrastRatio(a, b color) float64 {
	la, lb := relativeLuminance(a), relativeLuminance(b)
	if la < lb {
		la, lb = lb, la
	}
	return (la + 0.05) / (lb + 0.05)
}

func blendColor(fg, bg color, a float64) color {
	return color{
		r: fg.r*a + bg.r*(1-a),
		g: fg.g*a + bg.g*(1-a),
		b: fg.b*a + bg.b*(1-a),
	}
}

// TestThemeTextContrast keeps every text token readable against the surfaces
// it is painted on (capsule, hover panel and cards), targeting WCAG AA with
// margin for the small HUD sizes.
func TestThemeTextContrast(t *testing.T) {
	tokens := []struct {
		name string
		pick func(*hudPalette) color
		min  float64
	}{
		{"text", func(p *hudPalette) color { return p.text }, 10.0},
		{"muted", func(p *hudPalette) color { return p.muted }, 6.0},
		{"dim", func(p *hudPalette) color { return p.dim }, 5.8},
		{"amberText", func(p *hudPalette) color { return p.amberText }, 5.2},
		{"cyanText", func(p *hudPalette) color { return p.cyanText }, 5.2},
		{"greenText", func(p *hudPalette) color { return p.greenText }, 5.2},
		{"redText", func(p *hudPalette) color { return p.redText }, 5.2},
		{"denyText", func(p *hudPalette) color { return p.denyText }, 5.2},
	}
	for _, key := range []string{ThemeDark, ThemeLight, ThemeWarm} {
		p := paletteFor(key)
		surfaces := map[string][]gradStop{
			"capsule": p.capsuleBody,
			"panel":   p.panelBody,
			"card":    p.cardBody,
		}
		for _, tok := range tokens {
			col := tok.pick(p)
			for sname, stops := range surfaces {
				for i, st := range stops {
					if r := contrastRatio(col, st.col); r < tok.min {
						t.Fatalf("%s %s vs %s stop %d: contrast %.2f < %.1f", key, tok.name, sname, i, r, tok.min)
					}
				}
			}
		}
		for i, st := range p.cardBody {
			bg := blendColor(p.pillBG, st.col, p.pillAlpha)
			if r := contrastRatio(p.pillText, bg); r < 5.5 {
				t.Fatalf("%s pillText on card stop %d: contrast %.2f < 5.5", key, i, r)
			}
		}
		for _, stops := range [][]gradStop{p.denyBG, p.denyHoverBG} {
			for i, st := range stops {
				if r := contrastRatio(p.denyText, st.col); r < 4.5 {
					t.Fatalf("%s denyText on deny button stop %d: contrast %.2f < 4.5", key, i, r)
				}
			}
		}
	}
	for i, st := range allowButtonStops {
		if r := contrastRatio(colWhite, st.col); r < 4.5 {
			t.Fatalf("white allow label on button stop %d: contrast %.2f < 4.5", i, r)
		}
	}
}

func TestNextThemeChoiceCycle(t *testing.T) {
	got := ThemeSystem
	want := []string{ThemeDark, ThemeLight, ThemeWarm, ThemeSystem}
	for i, w := range want {
		got = nextThemeChoice(got)
		if got != w {
			t.Fatalf("step %d: nextThemeChoice = %q, want %q", i, got, w)
		}
	}
}

func TestThemeNormalizeAndResolve(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ThemeSystem},
		{"system", ThemeSystem},
		{"dark", ThemeDark},
		{"light", ThemeLight},
		{"warm", ThemeWarm},
		{"neon", ThemeSystem},
	}
	for _, tc := range cases {
		if got := normalizeTheme(tc.in); got != tc.want {
			t.Fatalf("normalizeTheme(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := resolveTheme(ThemeSystem, true); got != ThemeLight {
		t.Fatalf("system light = %q, want light", got)
	}
	if got := resolveTheme(ThemeSystem, false); got != ThemeDark {
		t.Fatalf("system dark = %q, want dark", got)
	}
	if got := resolveTheme(ThemeWarm, true); got != ThemeWarm {
		t.Fatalf("warm must stay warm: %q", got)
	}
	if got := resolveTheme(ThemeDark, true); got != ThemeDark {
		t.Fatalf("explicit dark = %q", got)
	}
	if got := resolveTheme(ThemeLight, false); got != ThemeLight {
		t.Fatalf("explicit light = %q", got)
	}
	if themeLabel(ThemeLight) != "日光" || themeLabel("weird") != "暗夜" {
		t.Fatalf("themeLabel = %q / %q", themeLabel(ThemeLight), themeLabel("weird"))
	}
	if len(themeChoices()) != 4 {
		t.Fatalf("themeChoices len = %d", len(themeChoices()))
	}
}

func TestThemePalettes(t *testing.T) {
	dark, light, warm := paletteFor(ThemeDark), paletteFor(ThemeLight), paletteFor(ThemeWarm)
	if paletteFor("") != dark || paletteFor(ThemeSystem) != dark {
		t.Fatal("empty/system palette should fall back to dark")
	}
	if dark == light || light == warm || dark == warm {
		t.Fatal("palettes must be distinct instances")
	}
	bodyLum := func(p *hudPalette) float64 {
		c, _ := sampleStops(p.capsuleBody, 0.5)
		return colorLum(c)
	}
	if !(bodyLum(dark) < 80 && bodyLum(light) > 180 && bodyLum(warm) > 180) {
		t.Fatalf("capsule body lum dark/light/warm = %.1f/%.1f/%.1f", bodyLum(dark), bodyLum(light), bodyLum(warm))
	}
	lc, _ := sampleStops(light.capsuleBody, 0.5)
	wc, _ := sampleStops(warm.capsuleBody, 0.5)
	if lc == wc {
		t.Fatal("light and warm capsule bodies should differ")
	}
	if !(colorLum(dark.text) > 150 && colorLum(light.text) < 90 && colorLum(warm.text) < 90) {
		t.Fatalf("text lum dark/light/warm = %.1f/%.1f/%.1f",
			colorLum(dark.text), colorLum(light.text), colorLum(warm.text))
	}
	if !(colorLum(dark.text) > colorLum(dark.muted) && colorLum(light.text) < colorLum(light.muted)) {
		t.Fatal("text/muted contrast hierarchy broken")
	}
	for _, p := range []*hudPalette{dark, light, warm} {
		for _, s := range []model.Status{
			model.StatusWaitingApproval, model.StatusWorking, model.StatusDone, model.StatusError,
		} {
			col := p.statusColor(s)
			if col == (color{}) {
				t.Fatalf("empty status color for %s", s)
			}
			if colorLum(col) < 40 {
				t.Fatalf("status color too dark for %s: %.1f", s, colorLum(col))
			}
		}
		if p.statusColor(model.StatusIdle) != p.muted {
			t.Fatal("idle status should use muted")
		}
		if len(p.capsuleBody) < 2 || len(p.panelBody) < 2 || len(p.cardBody) < 2 ||
			len(p.denyBG) == 0 || len(p.denyHoverBG) == 0 {
			t.Fatal("palette gradients are incomplete")
		}
		if p.dividerAlpha <= 0 || p.rowHoverAlpha <= 0 || p.pillAlpha <= 0 {
			t.Fatal("palette alphas must be positive")
		}
	}
}

func TestDockThemePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hud.json")
	if err := os.WriteFile(path, []byte(`{"edge":"left","offset":0.3,"scale":1.1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := LoadDock(path)
	if legacy.Edge != "left" || legacy.Scale != 1.1 || legacy.Theme != ThemeSystem {
		t.Fatalf("legacy hud.json load = %+v", legacy)
	}
	if err := SaveDock(path, Dock{Edge: "bottom", Offset: 0.4, Scale: 1.05, Theme: ThemeWarm}); err != nil {
		t.Fatal(err)
	}
	loaded := LoadDock(path)
	if loaded.Theme != ThemeWarm || loaded.Edge != "bottom" || loaded.Scale != 1.05 {
		t.Fatalf("themed load = %+v", loaded)
	}
	moved := loaded.repositioned(Dock{Edge: "right", Offset: 0.6})
	if moved.Edge != "right" || moved.Theme != ThemeWarm || moved.Scale != 1.05 {
		t.Fatalf("repositioned must keep theme and scale: %+v", moved)
	}
	if err := SaveDock(path, Dock{Edge: "top", Offset: 0.5, Theme: "bogus"}); err != nil {
		t.Fatal(err)
	}
	if got := LoadDock(path).Theme; got != ThemeSystem {
		t.Fatalf("bogus theme should normalize to system, got %q", got)
	}
	if got := DockFromPoint(500, 40, Rect{X: 0, Y: 0, W: 1000, H: 800}).Theme; got != ThemeSystem {
		t.Fatalf("DockFromPoint theme = %q, want system", got)
	}
}
