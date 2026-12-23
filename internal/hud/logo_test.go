package hud

import (
	"testing"

	"orbit/internal/model"
)

func TestAgentCharactersPaintAndKeepBrandColors(t *testing.T) {
	tests := []struct {
		agent string
		want  string
		ok    func(r, g, b float64) bool
	}{
		{"claude", "orange", func(r, g, b float64) bool { return r > 180 && r > g && g > b }},
		{"codex", "green", func(r, g, b float64) bool { return g > 130 && g > r && g > b }},
		{"zcode", "violet", func(r, g, b float64) bool { return b > 160 && r > 90 && r < b && g < r }},
		{"minimax-code", "pink", func(r, g, b float64) bool { return r > 200 && r > g*1.5 && b > 55 && g < 140 }},
		{"deepseek", "blue", func(r, g, b float64) bool { return b > 180 && b > r && b > g }},
		{"generic-unknown", "slate", func(r, g, b float64) bool { return b > 120 && r < 180 && g < 180 }},
	}
	for _, tc := range tests {
		agent := tc.agent
		if agent == "generic-unknown" {
			agent = "unknown-agent"
		}
		c := newCanvas(96, 96)
		drawBot(c, agent, model.StatusIdle, 48, 48, 72, 1.2, botAnim{})
		if countOpaque(c) < 300 {
			t.Fatalf("%s: drawBot painted %d pixels", tc.agent, countOpaque(c))
		}
		r, g, b, ok := canvasDominantColor(c)
		if !ok || !tc.ok(r, g, b) {
			t.Fatalf("%s: dominant color = (%.0f, %.0f, %.0f) ok=%v, want %s", tc.agent, r, g, b, ok, tc.want)
		}
	}
}

func TestAgentCharactersAllStatusesAndReactionsPaint(t *testing.T) {
	for _, agent := range AgentOrder {
		for _, st := range []model.Status{
			model.StatusIdle, model.StatusWorking, model.StatusWaitingApproval,
			model.StatusDone, model.StatusError,
		} {
			c := newCanvas(120, 120)
			drawBot(c, agent, st, 60, 60, 64, 2.3, botAnim{talking: st == model.StatusWorking})
			if countOpaque(c) < 400 {
				t.Fatalf("%s %s: painted %d pixels", agent, st, countOpaque(c))
			}
			// Click reaction frames paint differently from resting frames.
			base := newCanvas(120, 120)
			drawBot(base, agent, model.StatusIdle, 60, 60, 64, 2.3, botAnim{})
			react := newCanvas(120, 120)
			drawBot(react, agent, model.StatusIdle, 60, 60, 64, 2.3, botAnim{pokeOn: true, pokeElapsed: 0.2, index: 0})
			if countOpaque(react) <= 0 || pixelsEqual(base, react) {
				t.Fatalf("%s: click reaction did not change pixels", agent)
			}
		}
	}
}

func TestBotReactionStaggerAndExpiry(t *testing.T) {
	// The zero value keeps the bot in its normal idle animation.
	if got := (botAnim{}).reaction(); got >= 0 {
		t.Fatalf("zero-value animation should not react, got %v", got)
	}
	// Every slot already holds the first reaction frame at elapsed 0.
	for i := 0; i < len(AgentOrder); i++ {
		if got := (botAnim{pokeOn: true, pokeElapsed: 0, index: i}).reaction(); got != 0 {
			t.Fatalf("slot %d at elapsed 0 = %v, want first reaction frame 0", i, got)
		}
	}
	// Slots wait at the first frame until their stagger time, then hop while
	// earlier slots are further along.
	if got := (botAnim{pokeOn: true, pokeElapsed: 0.1, index: 3}).reaction(); got != 0 {
		t.Fatalf("staggered slot 3 = %v, want held first frame 0", got)
	}
	slot0 := (botAnim{pokeOn: true, pokeElapsed: 0.1, index: 0}).reaction()
	if slot0 <= 0 || slot0 >= 1 {
		t.Fatalf("slot 0 reaction = %v, want 0..1", slot0)
	}
	later := (botAnim{pokeOn: true, pokeElapsed: 0.2, index: 3}).reaction()
	if later <= 0 || later >= 1 {
		t.Fatalf("slot 3 after stagger = %v, want 0..1", later)
	}
	if got := (botAnim{pokeOn: true, pokeElapsed: pokeReactDur + 0.01, index: 0}).reaction(); got >= 0 {
		t.Fatalf("expired poke should be inactive, got %v", got)
	}
	if wave := pokeWaveDur(len(AgentOrder)); wave <= pokeReactDur {
		t.Fatalf("poke wave duration = %v, want longer than one slot", wave)
	}
}

func pixelsEqual(a, b *canvas) bool {
	if a.w != b.w || a.h != b.h {
		return false
	}
	for i := range a.pix {
		if a.pix[i] != b.pix[i] {
			return false
		}
	}
	return true
}

func TestBrandMarkPaintAndThemes(t *testing.T) {
	dark := paletteFor(ThemeDark)
	mark := newCanvas(64, 64)
	drawOrbitMark(mark, 0, 0, 64, dark.logoPalette)
	for _, pt := range [][2]int{{0, 0}, {63, 0}, {0, 63}, {63, 63}} {
		if mark.pix[pt[1]*64+pt[0]] != 0 {
			t.Fatalf("corner %v must stay transparent: mark has no background tile", pt)
		}
	}
	if countOpaque(mark) < 250 {
		t.Fatalf("brand mark painted %d pixels, want a visible bubble mascot", countOpaque(mark))
	}
	if r, g, b, ok := canvasDominantColor(mark); !ok || r+g+b < 150 {
		t.Fatalf("brand mark dominant color = (%.0f, %.0f, %.0f) ok=%v", r, g, b, ok)
	}

	themePixels := map[string]*canvas{}
	for _, key := range []string{ThemeDark, ThemeLight, ThemeWarm} {
		th := paletteFor(key)
		c := newCanvas(64, 64)
		drawLogo(c, 0, 0, 64, th)
		if countOpaque(c) < 250 {
			t.Fatalf("%s: drawLogo painted %d pixels", key, countOpaque(c))
		}
		// The body below the eyes stays the theme's brand blue.
		body := c.pix[40*64+32]
		ba := float64(body>>24) / 255
		if ba < 0.9 {
			t.Fatalf("%s: body pixel alpha = %.2f, want opaque", key, ba)
		}
		br := float64((body>>16)&0xff) / ba
		bb := float64(body&0xff) / ba
		if bb <= br+40 {
			t.Fatalf("%s: body color r=%.0f b=%.0f, want blue", key, br, bb)
		}
		// The left capsule eye is dark ink on the blue body.
		eye := c.pix[27*64+25]
		ea := float64(eye>>24) / 255
		if ea < 0.9 || float64((eye>>16)&0xff)/ea > 90 {
			t.Fatalf("%s: eye pixel = %#x, want dark ink", key, eye)
		}
		// The new-message dot at (56.2, 10.6) is yellow in every theme.
		dot := c.pix[10*64+56]
		da := float64(dot>>24) / 255
		if da < 0.9 {
			t.Fatalf("%s: dot pixel alpha = %.2f, want opaque", key, da)
		}
		dr := float64((dot>>16)&0xff) / da
		dg := float64((dot>>8)&0xff) / da
		db := float64(dot&0xff) / da
		if dr < 200 || dg < 160 || db > 150 {
			t.Fatalf("%s: dot color (%.0f, %.0f, %.0f), want yellow", key, dr, dg, db)
		}
		themePixels[key] = c
	}
	if pixelsEqual(themePixels[ThemeDark], themePixels[ThemeLight]) ||
		pixelsEqual(themePixels[ThemeDark], themePixels[ThemeWarm]) {
		t.Fatal("logo should adapt to the active theme palette")
	}
}

func canvasDominantColor(c *canvas) (r, g, b float64, ok bool) {
	var sr, sg, sb, n float64
	for _, p := range c.pix {
		a := float64(p>>24) / 255
		if a < 0.6 {
			continue
		}
		sr += float64((p>>16)&0xff) / a
		sg += float64((p>>8)&0xff) / a
		sb += float64(p&0xff) / a
		n++
	}
	if n == 0 {
		return 0, 0, 0, false
	}
	return sr / n, sg / n, sb / n, true
}
