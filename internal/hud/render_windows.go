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

// flightDur is how long one cross-agent message hand-off takes: pull the
// bubble out of the sender icon, fly it across, and land it in the receiver.
const flightDur = 1500 * time.Millisecond

// Flight stage boundaries in normalised progress (0..1).
const (
	flightPullEnd      = 0.26
	flightDeliverStart = 0.80
)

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

// pokeWaveDur is how long the staggered icon reaction lasts from the first
// slot starting to the last slot finishing.
func pokeWaveDur(slots int) float64 {
	if slots < 1 {
		return pokeReactDur
	}
	return pokeReactDur + float64(slots-1)*pokeReactStagger
}

// drawLogo paints the Orbit bubble-buddy mark directly from shared geometry
// so each HUD theme can color it (blue bubble body, theme ink outline and
// capsule eyes, yellow new-message dot). The mark has no background tile, so
// it sits cleanly on the capsule and panels.
func drawLogo(c *canvas, x, y, size float64, th *hudPalette) {
	if size <= 1 {
		return
	}
	if th == nil {
		th = &darkPalette
	}
	drawOrbitMark(c, x, y, size, th.logoPalette)
}

// drawHeadingPill paints the blue section pill used by the panel and
// quick-action headers. It deliberately carries no decorative red dot:
// red dots in the capsule read as unread indicators, so the pill is just
// the label with symmetric padding.
func drawHeadingPill(c *canvas, te *textEngine, label string, x, cy float64, fontPx int, th *hudPalette) float64 {
	const pillH = 24.0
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
			scaledFontPx(11, s), 400, th.onYellow, 1)
	}

	botTime := sc.elapsed()
	reactPoke := sc.pokeElapsed()
	present := make(map[string]bool, len(sc.view.marks))
	for _, m := range sc.view.marks {
		present[m.Agent] = true
	}
	// While a message is being handed off, the sender and receiver icons
	// play the pull/landing reaction instead of talking bubbles.
	sendP := make(map[string]float64)
	recvP := make(map[string]float64)
	for _, f := range sc.flights {
		if f.from == f.to || !present[f.from] || !present[f.to] {
			continue
		}
		if cur, ok := sendP[f.from]; !ok || f.p < cur {
			sendP[f.from] = f.p
		}
		if cur, ok := recvP[f.to]; !ok || f.p < cur {
			recvP[f.to] = f.p
		}
	}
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
			sP, sending := sendP[m.Agent]
			rP, receiving := recvP[m.Agent]
			drawBot(c, m.Agent, m.Status, dx, dy, bsize, botTime, botAnim{
				talking:     sc.talking[m.Agent] && !sending && !receiving,
				pokeOn:      reactPoke >= 0,
				pokeElapsed: reactPoke,
				index:       i,
				sendOn:      sending,
				sendP:       sP,
				recvOn:      receiving,
				recvP:       rP,
			})
		}
	}

	if sc.lay.horizontal {
		text := capsuleStatus(sc.view.sum)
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

	// Cross-agent messages are pulled out of the sender icon, arc over to the
	// receiver icon and drop in with a landing pulse.
	for _, f := range sc.flights {
		from, okFrom := centers[f.from]
		to, okTo := centers[f.to]
		if !okFrom || !okTo || f.from == f.to {
			continue
		}
		drawCapsuleFlight(c, from, to, f.p, sc.lay.horizontal, charPaletteFor(f.from), th, s)
	}
}

// bubbleTail returns the centre of the small round tail dot attached to the
// bottom-left of a message bubble at (x, y) rotated by tilt.
func bubbleTail(x, y, bw, bh, tilt float64) (float64, float64) {
	lx := -bw * 0.24
	ly := bh * 0.676
	cos, sin := math.Cos(tilt), math.Sin(tilt)
	return x + lx*cos - ly*sin, y + lx*sin + ly*cos
}

// drawCapsuleFlight animates one cross-agent message in three stages: the
// message bubble is pulled out of the sender icon with a short tether, arcs
// over the capsule icons with fading trail dots, then shrinks into the
// receiver icon. The receiver's landing pulse is drawn by drawBot.
func drawCapsuleFlight(c *canvas, a, b [2]float64, p float64, horizontal bool, pal charPalette, th *hudPalette, s float64) {
	if p < 0 || p > 1 {
		return
	}
	mx, my := (a[0]+b[0])/2, (a[1]+b[1])/2
	var cx, cy float64
	if horizontal {
		// Quadratic peak reaches 18*s above the icon centres, staying just
		// inside the capsule silhouette.
		cx, cy = mx, my-36*s
	} else {
		// Quadratic peak reaches 16*s to the right of the icon centres.
		cx, cy = mx+32*s, my
	}
	at := func(t float64) (float64, float64) {
		q := 1 - t
		return q*q*a[0] + 2*q*t*cx + t*t*b[0], q*q*a[1] + 2*q*t*cy + t*t*b[1]
	}

	stage := 0 // 0 pull-out, 1 flight, 2 delivery
	var t, scale, alpha float64
	switch {
	case p < flightPullEnd:
		stage = 0
		q := p / flightPullEnd
		ease := 1 - (1-q)*(1-q)
		t = 0.16 * ease
		scale = 0.25 + 0.75*ease + 0.10*math.Sin(math.Pi*q)
		alpha = 1
	case p < flightDeliverStart:
		stage = 1
		q := (p - flightPullEnd) / (flightDeliverStart - flightPullEnd)
		ease := q * q * (3 - 2*q)
		t = 0.16 + 0.72*ease
		scale = 1 + 0.06*math.Sin(math.Pi*q)
		alpha = 1
	default:
		stage = 2
		q := (p - flightDeliverStart) / (1 - flightDeliverStart)
		t = 0.88 + 0.12*q
		scale = 1 - 0.78*clamp01(q*1.1)
		alpha = 1 - clamp01((q-0.55)/0.45)
	}
	if alpha <= 0 || scale <= 0.01 {
		return
	}
	x, y := at(t)

	tilt := 0.0
	if stage == 1 {
		x2, y2 := at(math.Min(1, t+0.04))
		x1, y1 := at(math.Max(0, t-0.04))
		tilt = math.Atan2(y2-y1, x2-x1) * 0.18
		if tilt > 0.28 {
			tilt = 0.28
		} else if tilt < -0.28 {
			tilt = -0.28
		}
	}

	bw, bh := 19*s*scale, 14*s*scale
	ow := 2.0 * s
	rad := bh * 0.42

	// Fading trail dots mark the path during the flight stage.
	if stage == 1 {
		for i := 2; i >= 1; i-- {
			tt := t - float64(i)*0.065
			if tt <= 0.04 {
				continue
			}
			tx, ty := at(tt)
			tr := 2.5 * s * scale * (1 - 0.22*float64(i))
			c.fillCircle(tx+0.7*s, ty+1.1*s, tr, th.shadow, th.shadowAlpha*alpha*0.5)
			c.fillCircle(tx, ty, tr, pal.main, alpha*(0.46-0.17*float64(i)))
		}
	}

	// Pull-out tether: a slightly curved string still linking the bubble to
	// the sender icon while it is being dragged out.
	tailX, tailY := bubbleTail(x, y, bw, bh, tilt)
	if stage == 0 {
		q := p / flightPullEnd
		// Start on the sender icon's rim so the string reads as attached to
		// the icon rather than crossing its face.
		startX, startY := a[0], a[1]
		if dx, dy := tailX-a[0], tailY-a[1]; math.Hypot(dx, dy) > 13*s {
			dist := math.Hypot(dx, dy)
			startX, startY = a[0]+dx/dist*13*s, a[1]+dy/dist*13*s
		}
		midx, midy := (startX+tailX)/2+(cx-mx)*0.25, (startY+tailY)/2+(cy-my)*0.25
		const steps = 7
		prevX, prevY := startX, startY
		for i := 1; i <= steps; i++ {
			f := float64(i) / steps
			u := 1 - f
			px := u*u*startX + 2*u*f*midx + f*f*tailX
			py := u*u*startY + 2*u*f*midy + f*f*tailY
			c.strokeSegment(prevX, prevY, px, py, 2.0*s, pal.main, (1-q)*0.9)
			prevX, prevY = px, py
		}
	}

	// Round tail dot tucked under the bubble body.
	tailR := 2.7 * s * scale
	c.fillCircle(tailX+0.6*s, tailY+0.9*s, tailR+ow*0.5, th.shadow, th.shadowAlpha*alpha*0.7)
	c.fillCircle(tailX, tailY, tailR+ow*0.5, th.outline, alpha*th.outlineAlpha)
	c.fillCircle(tailX, tailY, tailR, pal.soft, alpha)

	// Bubble body: pastel agent fill + ink outline.
	c.fillRoundRectRot(x+1.0*s*scale, y+1.6*s*scale, bw+2*ow, bh+2*ow, rad+ow, tilt, th.shadow, th.shadowAlpha*alpha*0.8)
	c.fillRoundRectRot(x, y, bw+2*ow, bh+2*ow, rad+ow, tilt, th.outline, alpha*th.outlineAlpha)
	c.fillRoundRectRot(x, y, bw, bh, rad, tilt, pal.soft, alpha)

	// Two short rotated text lines inside the bubble.
	line := func(ly, halfLen float64) {
		cos, sin := math.Cos(tilt), math.Sin(tilt)
		ax := x + (-halfLen*cos-ly*sin)*s*scale
		ay := y + (-halfLen*sin+ly*cos)*s*scale
		bx := x + (halfLen*cos-ly*sin)*s*scale
		by := y + (halfLen*sin+ly*cos)*s*scale
		c.strokeSegment(ax, ay, bx, by, 1.7*s*scale, pal.deep, alpha*0.9)
	}
	line(-2.2, 4.8)
	line(2.2, 4.0)
}
