//go:build windows

package hud

import (
	"fmt"
	"math"
	"time"

	"orbit/internal/model"
)

var (
	colCyan   = rgb(34, 211, 238)
	colBlue   = rgb(59, 130, 246)
	colViolet = rgb(139, 92, 246)
	colPink   = rgb(236, 72, 153)
	colAmber  = rgb(245, 158, 11)
	colGreen  = rgb(34, 197, 94)
	colRed    = rgb(239, 68, 68)
	colYellow = rgb(255, 207, 63)
	colWhite  = rgb(255, 255, 255)
	colText   = rgb(236, 242, 255)
	colMuted  = rgb(148, 163, 196)
	colDim    = rgb(110, 126, 160)
	colInk    = rgb(11, 16, 32)
)

type scene struct {
	view         hudView
	lay          *hudLayout
	theme        string // resolved palette key: dark | light | warm
	themeChoice  string // stored appearance choice: system | dark | light | warm
	quick        float64
	quickIdx     int
	pokeStart    time.Time
	pokeX, pokeY float64
	pokeMsg      string
	open         float64
	pinned       bool
	now          time.Time
	start        time.Time
	talking      map[string]bool
	hoverKey     string
	pressKey     string
	flash        string
	flashBad     bool
	flashUntil   time.Time
	dragging     bool
	pointerValid bool
	pointerX     float64
	pointerY     float64
}

func drawScene(c *canvas, te *textEngine, sc *scene) {
	c.clear()
	th := paletteFor(sc.theme)
	if sc.open > 0.01 {
		drawPanel(c, te, sc, th)
	}
	if sc.quick > 0.01 {
		drawQuick(c, te, sc, th)
	}
	drawCapsule(c, te, sc, th)
}

const pokeDurSecs = 1.3

func (sc *scene) pokeElapsed() float64 {
	if sc.pokeStart.IsZero() {
		return -1
	}
	d := sc.now.Sub(sc.pokeStart).Seconds()
	if d < 0 || d > pokeDurSecs {
		return -1
	}
	return d
}

func (sc *scene) pokeMessage() (string, float64) {
	if sc.pokeMsg == "" {
		return "", 0
	}
	if sc.pokeElapsed() < 0 {
		return "", 0
	}
	return sc.pokeMsg, 1
}

// pokeReactionPhase maps a click's elapsed time to the fixed mid-reaction
// frame painted while it is active. The reaction is a single static frame
// (no timed animation), so the very first tick after a click already shows
// the happy eyes and spark dots on every capsule slot, and the frame stays
// identical until the poke expires.
func pokeReactionPhase(elapsed float64) float64 {
	if elapsed < 0 {
		return -1
	}
	return pokeReactDur * 0.75
}

// drawLogo paints the Orbit mark directly from shared geometry so each HUD
// theme can color it, with a small red satellite dot as the comic accent.
// The mark has no background tile, so it sits cleanly on the capsule and
// panels.
func drawLogo(c *canvas, x, y, size float64, th *hudPalette) {
	if size <= 1 {
		return
	}
	if th == nil {
		th = &darkPalette
	}
	if len(th.logoStops) == 0 {
		return
	}
	drawOrbitMark(c, x, y, size, th.logoStops)
	if size >= 12 {
		r := size * 0.16
		cx, cy := x+size*0.84, y+size*0.16
		c.strokeArc(cx, cy, r, size*0.06, -math.Pi, math.Pi, th.outline, th.outlineAlpha)
		c.fillCircle(cx, cy, r, th.pop, 1)
	}
}

// drawHeadingPill paints the blue section pill with a red satellite dot used
// by the panel and quick-action headers.
func drawHeadingPill(c *canvas, te *textEngine, label string, x, cy float64, fontPx int, th *hudPalette) float64 {
	const pillH = 22.0
	tw := te.measure(label, fontPx, 400)
	pillW := 16 + float64(tw) + 12
	y := cy - pillH/2
	c.fillRoundRect(x+1.5, y+2, pillW, pillH, pillH/2, th.shadow, th.shadowAlpha)
	c.fillRoundRect(x, y, pillW, pillH, pillH/2, th.accent, 1)
	c.strokeRoundRect(x, y, pillW, pillH, pillH/2, 1.6, th.outline, th.outlineAlpha)
	c.fillCircle(x+10, cy, 3.2, th.pop, 1)
	te.drawLine(c, label, int(math.Round(x+17)), int(math.Round(cy)), fontPx, 400, th.onAccent, 1, tw+4)
	return x + pillW
}

func drawCapsule(c *canvas, te *textEngine, sc *scene, th *hudPalette) {
	s := sc.lay.scaleFactor()
	cap := sc.lay.capsule
	r := math.Min(cap.w, cap.h) / 2

	// Flat offset shadow and solid fill keep the capsule as crisp comic ink
	// instead of glass, glow or gradients.
	c.fillRoundRect(cap.x+1.5*s, cap.y+3.2*s, cap.w, cap.h, r, th.shadow, th.shadowAlpha)
	body, _ := sampleStops(th.capsuleBody, 0.5)
	c.fillRoundRect(cap.x, cap.y, cap.w, cap.h, r, body, 1)

	outline := th.outline
	outlineA := th.outlineAlpha
	thick := 2.4 * s
	poke := sc.pokeElapsed()
	reactPoke := pokeReactionPhase(poke)
	switch {
	case poke >= 0:
		outline = th.pop
		outlineA = 1
		thick = 3.6 * s
	case sc.pinned:
		thick = 3.2 * s
	}
	if thick < 1.5 {
		thick = 1.5
	}
	c.strokeRoundRect(cap.x, cap.y, cap.w, cap.h, r, thick, outline, outlineA)

	pad := capsulePad * s
	logo := capsuleLogo * s
	slot := botSlot * s
	bsize := botSize * s
	slots := len(sc.view.marks)
	if slots == 0 {
		slots = 1
	}
	var lx, ly, slotStartX, slotStartY float64
	if sc.lay.horizontal {
		lx = cap.x + pad
		ly = cap.y + (cap.h-logo)/2
		slotStartX = cap.x + pad + logo + 8*s + slot/2
		slotStartY = cap.y + cap.h/2
	} else {
		lx = cap.x + (cap.w-logo)/2
		ly = cap.y + 11*s
		slotStartX = cap.x + cap.w/2
		slotStartY = cap.y + 11*s + logo + 8*s + slot/2
	}
	drawLogo(c, lx, ly, logo, th)
	if !sc.lay.horizontal && sc.view.sum.Pending > 0 {
		bx, by := lx+logo-4*s, ly+4*s
		br := 8.5 * s
		c.fillCircle(bx+1*s, by+1.5*s, br, th.shadow, th.shadowAlpha)
		c.fillCircle(bx, by, br, th.yellow, 1)
		c.strokeArc(bx, by, br, 1.4*s, -math.Pi, math.Pi, th.outline, th.outlineAlpha)
		te.drawCentered(c, fmt.Sprintf("%d", sc.view.sum.Pending), bx, int(math.Round(by)),
			scaledFontPx(10, s), 400, th.onYellow, 1)
	}

	if len(sc.view.marks) == 0 {
		drawBot(c, "", model.StatusIdle, slotStartX, slotStartY, bsize, 0, botAnim{poke: reactPoke})
	} else {
		for i, m := range sc.view.marks {
			dx, dy := slotStartX+float64(i)*slot, slotStartY
			if !sc.lay.horizontal {
				dx, dy = slotStartX, slotStartY+float64(i)*slot
			}
			drawBot(c, m.Agent, m.Status, dx, dy, bsize, 0, botAnim{
				talking: sc.talking[m.Agent],
				poke:    reactPoke,
				index:   i,
			})
		}
	}

	if sc.lay.horizontal {
		text := capsuleStatus(sc.view.sum)
		if msg, a := sc.pokeMessage(); a > 0 {
			text = msg
		}
		statusCol := th.muted
		switch {
		case sc.view.sum.Pending > 0:
			statusCol = th.amberText
		case sc.view.sum.Working > 0:
			statusCol = th.cyanText
		case sc.view.sum.Error > 0:
			statusCol = th.redText
		case sc.view.sum.Done > 0:
			statusCol = th.greenText
		}
		botsEnd := slotStartX + float64(slots-1)*slot + slot/2
		dotX := botsEnd + 14*s
		dotY := cap.y + cap.h/2
		dotCol := statusCol
		if poke >= 0 {
			dotCol = th.pop
		}
		c.fillCircle(dotX, dotY, 3.8*s, dotCol, 1)
		textX := dotX + 9*s
		fontPx := statusFontPx(s)
		te.drawLine(c, text, int(math.Round(textX)), int(math.Round(dotY)), fontPx, 400, th.text, 1,
			te.measure(text, fontPx, 400)+4)
	}
}
