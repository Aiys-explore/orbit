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

func paletteStops(marks []AgentMark) []gradStop {
	if len(marks) == 0 {
		return []gradStop{{0, colCyan, 1}, {0.5, colViolet, 1}, {1, colPink, 1}}
	}
	stops := make([]gradStop, 0, len(marks))
	for i, m := range marks {
		main, _ := agentPalette(m.Agent)
		pos := 0.0
		if len(marks) > 1 {
			pos = float64(i) / float64(len(marks)-1)
		}
		stops = append(stops, gradStop{pos: pos, col: main, a: 1})
	}
	if len(stops) == 1 {
		s := stops[0]
		stops = []gradStop{{0, s.col, 1}, {1, s.col, 1}}
	}
	return stops
}

func drawScene(c *canvas, te *textEngine, sc *scene) {
	c.clear()
	t := sc.now.Sub(sc.start).Seconds()
	pal := paletteStops(sc.view.marks)
	th := paletteFor(sc.theme)
	drawCapsuleGlow(c, sc, t, pal, th)
	if sc.open > 0.01 {
		drawPanel(c, te, sc, t, pal, th)
	}
	if sc.quick > 0.01 {
		drawQuick(c, te, sc, t, pal, th)
	}
	drawCapsule(c, te, sc, t, pal, th)
	drawPokeRipple(c, sc, th)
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
	p := sc.pokeElapsed()
	if p < 0 {
		return "", 0
	}
	a := 1.0
	if p > 0.85 {
		a = clamp01(1 - (p-0.85)/(pokeDurSecs-0.85))
	}
	return sc.pokeMsg, a
}

func pokedCapsule(sc *scene, s float64) rectF {
	cap := sc.lay.capsule
	p := sc.pokeElapsed()
	if p < 0 || p >= 0.55 {
		return cap
	}
	cap.y -= 5 * s * math.Sin(p/0.55*math.Pi)
	return cap
}

func drawPokeRipple(c *canvas, sc *scene, th *hudPalette) {
	p := sc.pokeElapsed()
	if p < 0 {
		return
	}
	s := sc.lay.scaleFactor()
	for i := 0; i < 2; i++ {
		q := p - float64(i)*0.14
		if q <= 0 || q >= 0.6 {
			continue
		}
		f := q / 0.6
		radius := (7 + 26*f) * s
		alpha := 0.55 * (1 - f)
		thick := (2.4*(1-f) + 0.6) * s
		c.strokeArc(sc.pokeX, sc.pokeY, radius, thick, -math.Pi, math.Pi, th.cyanText, alpha)
	}
}

func drawCapsuleGlow(c *canvas, sc *scene, t float64, pal []gradStop, th *hudPalette) {
	s := sc.lay.scaleFactor()
	cap := pokedCapsule(sc, s)
	axis := 0
	if !sc.lay.horizontal {
		axis = 1
	}
	r := math.Min(cap.w, cap.h) / 2
	sweep := 0.5 + 0.5*math.Sin(t*1.9)
	shadow := []gradStop{{0, color{}, 1}, {1, color{}, 1}}
	c.glowRoundRect(cap.x, cap.y, cap.w, cap.h, r, 14*s, shadow, axis, th.capsuleShadow)
	base := (0.26 + 0.12*sweep) * th.capsuleGlowScale
	if sc.open > 0.01 {
		base *= 1 - 0.35*sc.open
	}
	if sc.dragging {
		base += 0.12 * th.capsuleGlowScale
	}
	c.glowRoundRect(cap.x, cap.y, cap.w, cap.h, r, 18*s, pal, axis, base)
	if sc.view.sum.Pending > 0 {
		p := 0.5 + 0.5*math.Sin(t*4.6)
		amber := []gradStop{{0, rgb(255, 196, 84), 1}, {0.5, colAmber, 1}, {1, rgb(251, 113, 133), 1}}
		c.glowRoundRect(cap.x-s, cap.y-s, cap.w+2*s, cap.h+2*s, r+s, 21*s, amber, axis, 0.18+0.26*p)
	}
}

// drawLogo paints the Orbit mark (orbit ring, satellite and pulse waveform)
// directly from shared geometry so each HUD theme can color it. The mark has
// no background tile, so it sits cleanly on dark, light and warm capsules.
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
	if th.logoGlowSize > 0 {
		c.glowCircle(x+size/2, y+size/2, size*0.40, size*0.55, th.logoGlow, th.logoGlowSize)
	}
	drawOrbitMark(c, x, y, size, th.logoStops)
}

func drawCapsule(c *canvas, te *textEngine, sc *scene, t float64, pal []gradStop, th *hudPalette) {
	s := sc.lay.scaleFactor()
	cap := pokedCapsule(sc, s)
	axis := 0
	if !sc.lay.horizontal {
		axis = 1
	}
	r := math.Min(cap.w, cap.h) / 2

	c.fillRoundRectGrad(cap.x, cap.y, cap.w, cap.h, r, th.capsuleBody, axis, 1)

	if sc.lay.horizontal {
		sr := rectF{cap.x + 8*s, cap.y + 1.2*s, cap.w - 16*s, cap.h * 0.46}
		c.fillRoundRectGrad(sr.x, sr.y, sr.w, sr.h, math.Min(sr.w, sr.h)/2,
			[]gradStop{{0, colWhite, th.capsuleSheenAlpha}, {1, colWhite, 0}}, axis, 1)
	} else {
		sr := rectF{cap.x + 1.2*s, cap.y + 8*s, cap.w * 0.46, cap.h - 16*s}
		c.fillRoundRectGrad(sr.x, sr.y, sr.w, sr.h, math.Min(sr.w, sr.h)/2,
			[]gradStop{{0, colWhite, th.capsuleSheenAlpha}, {1, colWhite, 0}}, axis, 1)
	}

	borderA := 0.82 + 0.12*math.Sin(t*2.1)
	if sc.pinned {
		borderA = 1
	}
	borderThick := 1.5 * s
	if borderThick < 1 {
		borderThick = 1
	}
	c.strokeRoundRectGrad(cap.x, cap.y, cap.w, cap.h, r, borderThick, pal, axis, borderA)

	phase := math.Mod(t*0.27, 1.0)
	if sc.lay.horizontal {
		center := cap.x - 70*s + (cap.w+140*s)*phase
		c.sweepRoundRect(cap.x, cap.y, cap.w, cap.h, r, center, 48*s, 0, colWhite, th.sweepAlpha)
	} else {
		center := cap.y - 90*s + (cap.h+180*s)*phase
		c.sweepRoundRect(cap.x, cap.y, cap.w, cap.h, r, center, 56*s, 1, colWhite, th.sweepAlpha)
	}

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
		c.fillCircle(bx, by, 8.5*s, colAmber, 0.98)
		te.drawCentered(c, fmt.Sprintf("%d", sc.view.sum.Pending), bx, int(math.Round(by)),
			scaledFontPx(10, s), 400, th.ink, 1)
	}

	poke := sc.pokeElapsed()
	if len(sc.view.marks) == 0 {
		drawBot(c, "", model.StatusIdle, slotStartX, slotStartY, bsize, t, botAnim{poke: poke})
	} else {
		for i, m := range sc.view.marks {
			dx, dy := slotStartX+float64(i)*slot, slotStartY
			if !sc.lay.horizontal {
				dx, dy = slotStartX, slotStartY+float64(i)*slot
			}
			drawBot(c, m.Agent, m.Status, dx, dy, bsize, t, botAnim{
				talking: sc.talking[m.Agent],
				poke:    poke,
				index:   i,
			})
		}
	}

	if sc.lay.horizontal {
		text := capsuleStatus(sc.view.sum)
		textAlpha := 1.0
		if msg, a := sc.pokeMessage(); a > 0 {
			text = msg
			textAlpha = a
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
		glowA := 0.45
		if sc.view.sum.Pending > 0 || sc.view.sum.Working > 0 || sc.view.sum.Error > 0 {
			glowA = 0.35 + 0.35*(0.5+0.5*math.Sin(t*4.2))
		}
		c.glowCircle(dotX, dotY, 2.5*s, 6.5*s, statusCol, glowA)
		c.fillCircle(dotX, dotY, 3.2*s, statusCol, 0.98)
		textX := dotX + 8.5*s
		fontPx := statusFontPx(s)
		te.drawLine(c, text, int(math.Round(textX)), int(math.Round(dotY)), fontPx, 400, th.text, textAlpha,
			te.measure(text, fontPx, 400)+4)
	}
}
