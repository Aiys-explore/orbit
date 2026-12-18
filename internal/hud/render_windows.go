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

// flightDur is how long a cross-agent message dot hops across the capsule
// icons.
const flightDur = 950 * time.Millisecond

// sceneFlight is one cross-agent message hop drawn over the capsule icons.
type sceneFlight struct {
	from, to string
	p        float64 // 0..1 progress
}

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
	flights      []sceneFlight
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

// elapsed is the animation clock in seconds since the HUD started. Scenes
// built in tests without a start time stay at t=0.
func (sc *scene) elapsed() float64 {
	if sc.start.IsZero() {
		return 0
	}
	d := sc.now.Sub(sc.start).Seconds()
	if d < 0 {
		return 0
	}
	return d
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

// pokeWaveDur is how long the staggered icon reaction lasts from the first
// slot starting to the last slot finishing.
func pokeWaveDur(slots int) float64 {
	if slots < 1 {
		return pokeReactDur
	}
	return pokeReactDur + float64(slots-1)*pokeReactStagger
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

// drawHeadingPill paints the blue section pill used by the panel and
// quick-action headers. It deliberately carries no decorative red dot:
// red dots in the capsule read as unread indicators, so the pill is just
// the label with symmetric padding.
func drawHeadingPill(c *canvas, te *textEngine, label string, x, cy float64, fontPx int, th *hudPalette) float64 {
	const pillH = 22.0
	tw := te.measure(label, fontPx, 400)
	pillW := float64(tw) + 24
	y := cy - pillH/2
	c.fillRoundRect(x+1.5, y+2, pillW, pillH, pillH/2, th.shadow, th.shadowAlpha)
	c.fillRoundRect(x, y, pillW, pillH, pillH/2, th.accent, 1)
	c.strokeRoundRect(x, y, pillW, pillH, pillH/2, 1.6, th.outline, th.outlineAlpha)
	te.drawLine(c, label, int(math.Round(x+12)), int(math.Round(cy)), fontPx, 400, th.onAccent, 1, tw+4)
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

	// Hover feedback for the capsule's hot zones: Logo, each Agent icon and
	// the trailing status area. The zones match the click targets exactly.
	hoverKind, hoverID := "", ""
	if sc.pointerValid && !sc.dragging {
		if z, ok := sc.lay.capsuleHitAt(sc.pointerX, sc.pointerY); ok {
			hoverKind, hoverID = z.kind, z.id
		}
	}
	if hoverKind == capHitLogo {
		c.fillCircle(lx+logo/2, ly+logo/2, logo*0.72, th.rowHover, th.rowHoverAlpha*1.8)
	}
	if hoverKind == capHitRest {
		for _, z := range sc.lay.capHits {
			if z.kind == capHitRest {
				c.fillRoundRect(z.x+2*s, z.y+5*s, z.w-4*s, z.h-10*s, (z.h-10*s)/2, th.rowHover, th.rowHoverAlpha*1.5)
				break
			}
		}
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

	botTime := sc.elapsed()
	reactPoke := sc.pokeElapsed()
	centers := make(map[string][2]float64, len(sc.view.marks))
	if len(sc.view.marks) == 0 {
		if hoverKind == capHitAgent && hoverID == "" {
			c.fillCircle(slotStartX, slotStartY, slot*0.44, th.rowHover, th.rowHoverAlpha*1.8)
		}
		drawBot(c, "", model.StatusIdle, slotStartX, slotStartY, bsize, botTime, botAnim{
			pokeOn:      reactPoke >= 0,
			pokeElapsed: reactPoke,
		})
	} else {
		for i, m := range sc.view.marks {
			dx, dy := slotStartX+float64(i)*slot, slotStartY
			if !sc.lay.horizontal {
				dx, dy = slotStartX, slotStartY+float64(i)*slot
			}
			if hoverKind == capHitAgent && hoverID == m.Agent {
				c.fillCircle(dx, dy, slot*0.44, th.rowHover, th.rowHoverAlpha*1.8)
			}
			centers[m.Agent] = [2]float64{dx, dy}
			drawBot(c, m.Agent, m.Status, dx, dy, bsize, botTime, botAnim{
				talking:     sc.talking[m.Agent],
				pokeOn:      reactPoke >= 0,
				pokeElapsed: reactPoke,
				index:       i,
			})
		}
	}

	if sc.lay.horizontal {
		status := capsuleStatus(sc.view.sum)
		text := status
		if msg, a := sc.pokeMessage(); a > 0 && msg != "" {
			text = msg
		}
		placeholder := text == ""
		if placeholder {
			text = "⋯"
		}
		statusCol := th.muted
		switch {
		case sc.view.sum.Pending > 0:
			statusCol = th.amberText
		case sc.view.sum.Working > 0:
			statusCol = th.cyanText
		}
		botsEnd := slotStartX + float64(slots-1)*slot + slot/2
		dotX := botsEnd + 14*s
		dotY := cap.y + cap.h/2
		dotCol := statusCol
		if poke >= 0 {
			dotCol = th.pop
		}
		if !placeholder || poke >= 0 {
			c.fillCircle(dotX, dotY, 3.8*s, dotCol, 1)
		}
		textX := dotX + 9*s
		fontPx := statusFontPx(s)
		textCol := th.text
		if placeholder {
			textCol = th.muted
		}
		te.drawLine(c, text, int(math.Round(textX)), int(math.Round(dotY)), fontPx, 400, textCol, 1,
			te.measure(text, fontPx, 400)+4)
	}

	// Cross-agent message hops travel between the matching Agent icons.
	for _, f := range sc.flights {
		from, okFrom := centers[f.from]
		to, okTo := centers[f.to]
		if !okFrom || !okTo || f.from == f.to {
			continue
		}
		drawCapsuleFlight(c, from, to, f.p, sc.lay.horizontal, charPaletteFor(f.from).main, th, s)
	}
}

// drawCapsuleFlight paints one cross-agent message dot hopping along a
// quadratic arc between two icon centres, with two fading trail dots and an
// ink outline so it reads on top of the icons.
func drawCapsuleFlight(c *canvas, a, b [2]float64, p float64, horizontal bool, col color, th *hudPalette, s float64) {
	if p < 0 || p > 1 {
		return
	}
	mx := (a[0] + b[0]) / 2
	my := (a[1] + b[1]) / 2
	var cx, cy float64
	if horizontal {
		cx, cy = mx, my-16*s
	} else {
		cx, cy = mx+15*s, my
	}
	at := func(t float64) (float64, float64) {
		q := 1 - t
		return q*q*a[0] + 2*q*t*cx + t*t*b[0], q*q*a[1] + 2*q*t*cy + t*t*b[1]
	}
	alpha := 1.0
	if p < 0.12 {
		alpha = p / 0.12
	}
	if p > 0.85 {
		alpha = (1 - p) / 0.15
	}
	if alpha <= 0 {
		return
	}
	r := 4.4 * s * (0.7 + 0.3*math.Sin(math.Pi*p))
	for i := 2; i >= 1; i-- {
		pp := p - float64(i)*0.08
		if pp <= 0 {
			continue
		}
		tx, ty := at(pp)
		c.fillCircle(tx, ty, r*(1-0.28*float64(i)), col, alpha*(0.45-0.15*float64(i)))
	}
	x, y := at(p)
	c.fillCircle(x+1*s, y+1.6*s, r, th.shadow, th.shadowAlpha*alpha)
	c.fillCircle(x, y, r, col, alpha)
	c.strokeArc(x, y, r, 1.6*s, -math.Pi, math.Pi, th.outline, alpha)
}
