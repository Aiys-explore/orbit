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
	tracks       map[string]eyeTrack
	cursorMoved  time.Time
	greeting     greetingAnimation
	glance       Glance
	showQuota    bool
	quiet        bool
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

	dock := sc.lay.dock
	dock.Still = dock.Still || sc.quiet
	body, _ := sampleStops(th.capsuleBody, 0.5)
	fill, border := 1.0, 1.0
	switch dock.Mode {
	case "glass", "mini", "edge":
		fill, border = float64(dock.Opacity)/100, float64(dock.Outline)/100
	case "float":
		fill, border = 0, 0
	default:
		c.fillRoundRect(cap.x+1.5*s, cap.y+3.2*s, cap.w, cap.h, r, th.shadow, th.shadowAlpha)
	}
	if dock.Mode == "glass" {
		glassFill(c, cap, r, body, th, fill)
		if dock.Backdrop {
			lensEdge(c, cap, r, body, fill)
		}
		glassRim(c, cap, r, th, border)
	} else {
		c.fillRoundRect(cap.x, cap.y, cap.w, cap.h, r, body, fill)
	}

	outline := th.outline
	outlineA := th.outlineAlpha
	if dock.Mode == "glass" {
		outlineA *= .4
	}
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
	if dock.Mode != "classic" {
		thick = math.Max(1, thick*0.48)
	}
	c.strokeRoundRect(cap.x, cap.y, cap.w, cap.h, r, thick, outline, outlineA*border)
	finishIcons := iconLayer(c, cap, dock.Icons)

	pad := capsulePad * s
	logo := capsuleLogo * s
	slot := botSlot * s
	bsize := botSize * s
	slots := len(sc.lay.marks)
	if slots == 0 {
		slots = 1
	}
	var lx, ly float64
	slotStartX, slotStartY := sc.lay.markCenter(0)
	if sc.lay.horizontal {
		lx = cap.x + pad
		ly = cap.y + (cap.h-logo)/2
	} else {
		lx = cap.x + (cap.w-logo)/2
		ly = cap.y + 11*s
	}

	// Hover feedback for the capsule's hot zones: Logo, each Agent icon and
	// the trailing status area. The zones match the click targets exactly.
	hoverKind, hoverID := "", ""
	if sc.pointerValid && !sc.dragging {
		if z, ok := sc.lay.capsuleHitAt(sc.pointerX, sc.pointerY); ok {
			hoverKind, hoverID = z.kind, z.id
		}
	}
	if dock.compact() {
		lx, ly = cap.x+(cap.w-logo)/2, cap.y+(cap.h-logo)/2
		if dock.Mode == "edge" {
			// Position the eyes inside the exposed tab.
			switch dock.Edge {
			case "top":
				ly = -6 * s
			case "bottom":
				ly = CanvasH - 23*s
			case "left":
				lx = -7 * s
			case "right":
				lx = CanvasW - 23*s
			}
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
	status := sc.view.orbitStatus(sc.now)
	cx, cy := lx+logo/2, ly+logo/2
	gx, gy := sc.gaze("orbit", cx, cy-logo*.05, logo)
	orbitAnim := botAnim{theme: th, tracking: true, lookX: gx, lookY: gy, still: dock.Still || dock.Mode == "edge", hovered: hoverKind == capHitLogo, dragging: sc.dragging}
	if dock.QuietIdle {
		orbitAnim.action = actionCalm
	}
	drawCapsuleBot(c, "orbit", status, cx, cy, logo, sc.elapsed(), orbitAnim)
	if (!sc.lay.horizontal || !dock.showStatus()) && sc.view.sum.Pending > 0 {
		bx, by := lx+logo-4*s, ly+4*s
		if status == model.StatusError {
			by = ly + logo - 4*s
		}
		br := 8.5 * s
		c.fillCircle(bx+1*s, by+1.5*s, br, th.shadow, th.shadowAlpha)
		c.fillCircle(bx, by, br, th.yellow, 1)
		c.strokeArc(bx, by, br, 1.4*s, -math.Pi, math.Pi, th.outline, th.outlineAlpha)
		te.drawCentered(c, fmt.Sprintf("%d", sc.view.sum.Pending), bx, int(math.Round(by)),
			scaledFontPx(11, s), 400, th.onYellow, 1)
	} else if (status == model.StatusIdle || status == model.StatusWorking) && sc.view.sum.Pending == 0 && sc.glance.Level > 0 && dock.Mode != "float" && dock.Mode != "edge" {
		col := th.yellow
		if sc.glance.Level == 2 {
			col = th.redText
		}
		c.fillCircle(lx+logo-3*s, ly+3*s, 5*s, th.ink, 1)
		c.fillCircle(lx+logo-3*s, ly+3*s, 3.7*s, col, 1)
	}

	if dock.compact() {
		finishIcons()
		return
	}
	botTime := sc.elapsed()
	reactPoke := sc.pokeElapsed()
	if dock.Still {
		botTime, reactPoke = 0, -1
	}
	// Keep the bubble behind all faces, badges and work indicators. Both
	// participants track the exact point painted this frame.
	f, src, dst := sc.visibleFlight()
	moving := !dock.Still && !dock.QuietIdle
	var bubble flightPose
	if moving && f.from != "" {
		bubble = sampleFlight(src, dst, f.p, sc.lay.horizontal, s)
		drawCapsuleFlight(c, src, bubble, f.p, sc.lay.horizontal, flightPalette(f.from), th, s)
	}
	if len(sc.lay.marks) == 0 {
		if hoverKind == capHitAgent && hoverID == "" {
			c.fillCircle(slotStartX, slotStartY, slot*0.44, th.rowHover, th.rowHoverAlpha*1.8)
		}
		gx, gy := sc.gaze("", slotStartX, slotStartY, bsize)
		drawCapsuleBot(c, "", model.StatusIdle, slotStartX, slotStartY, bsize, botTime, botAnim{
			tracking: true, lookX: gx, lookY: gy, pokeOn: reactPoke >= 0,
			pokeElapsed: reactPoke,
			still:       dock.Still, hovered: hoverKind == capHitAgent, sleeping: botTime > 60 && hoverKind == "" && sc.now.Sub(sc.cursorMoved) > time.Minute,
		})
	} else {
		for i, m := range sc.lay.marks {
			dx, dy := sc.lay.markCenter(i)
			if hoverKind == capHitAgent && hoverID == m.Agent {
				c.fillCircle(dx, dy, slot*0.44, th.rowHover, th.rowHoverAlpha*1.8)
			}
			sending, receiving := f.from != "" && f.from == m.Agent, f.to != "" && f.to == m.Agent
			participant := sending || receiving
			var gaze flightGaze
			if moving && participant && !sc.dragging {
				gaze = bubble.gaze(dx, dy, f.p)
			}
			lookX, lookY := sc.gaze(m.Agent, dx, dy, bsize)
			idleBlend := 0.0
			if sc.pointerValid && !sc.dragging {
				_, _, idleBlend = pointerGaze((sc.pointerX-dx)/s, (sc.pointerY-dy)/s)
			}
			if m.Status == model.StatusDone {
				m.Status = sc.view.completionStatus(m.Agent, sc.now)
			}
			sleeping := false
			if m.Status == model.StatusIdle && hoverKind == "" && !sc.talking[m.Agent] && !participant {
				if session, ok := preferredSession(sc.view.sessions, m.Agent); ok {
					sleeping = sc.now.Sub(sc.cursorMoved) > time.Minute && sc.now.UnixMilli()-sessionActivity(session) > 60000
				}
			}
			action := dock.IdleActions.choice(m.Agent)
			// Suppress decorative gestures even if a neighbouring active mark
			// keeps the scene clock running, or approval status is still in flight.
			if dock.QuietIdle || sc.view.sum.Pending > 0 || len(sc.view.approvals) > 0 {
				action = actionCalm
			}
			drawCapsuleBot(c, m.Agent, m.Status, dx, dy, bsize, botTime, botAnim{
				tracking:    true,
				greeting:    sc.greeting.sample(m.Agent, sc.now, sc.lay.horizontal),
				idleBlend:   idleBlend,
				action:      action,
				lookX:       lookX,
				lookY:       lookY,
				hovered:     hoverKind == capHitAgent && hoverID == m.Agent,
				dragging:    sc.dragging,
				sleeping:    sleeping,
				still:       dock.Still || dock.QuietIdle && participant,
				talking:     sc.talking[m.Agent] && !participant || !moving && participant,
				pokeOn:      reactPoke >= 0,
				pokeElapsed: reactPoke,
				index:       i,
				flight:      gaze,
				sendOn:      moving && sending,
				sendP:       f.p,
				recvOn:      moving && receiving,
				recvP:       f.p,
			})
			if sc.view.queued[m.Agent] {
				drawQueuedMail(c, dx, dy, s, botTime, sc.lay.horizontal, moving && !participant)
			}
		}
	}

	finishIcons()
	if sc.lay.horizontal && dock.showStatus() {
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
		te.drawLine(c, text, int(math.Round(textX)), int(math.Round(dotY)), fontPx, 400, textCol, float64(dock.Text)/100,
			te.measure(text, fontPx, 400)+4)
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

func drawCapsuleFlight(c *canvas, a [2]float64, pose flightPose, p float64, horizontal bool, pal charPalette, th *hudPalette, s float64) {
	x, y, tilt, scale, alpha := pose.x, pose.y, pose.tilt, pose.scale, pose.alpha
	if alpha <= 0 {
		return
	}
	bw, bh := 19*s*scale, 14*s*scale
	ow := 1.8 * s * scale
	rad := bh * 0.42

	// Space the trail in pixels so it stays legible even one slot away.
	if p >= flightPullEnd && p < flightDeliverStart {
		for i := 1; i <= 2; i++ {
			d := (7.5 + float64(i)*4.5) * s
			if math.Hypot(x-a[0], y-a[1]) < d {
				continue
			}
			tx, ty := x-pose.vx*d, y-pose.vy*d
			c.fillCircle(tx, ty, (2.45-0.45*float64(i))*s, pal.main, pose.trail*(1-0.31*float64(i)))
		}
	}

	// Pull-out tether: a slightly curved string still linking the bubble to
	// the sender icon while it is being dragged out.
	tailX, tailY := bubbleTail(x, y, bw, bh, tilt)
	if p < flightPullEnd {
		q := p / flightPullEnd
		// Start on the sender icon's rim so the string reads as attached to
		// the icon rather than crossing its face.
		dx, dy := tailX-a[0], tailY-a[1]
		rim := 12 * s / math.Max(1, math.Hypot(dx, dy))
		startX, startY := a[0]+dx*rim, a[1]+dy*rim
		midx, midy := (startX+tailX)/2, (startY+tailY)/2
		if horizontal {
			midx -= 3 * s
		} else {
			midy += 3 * s
		}
		const steps = 7
		prevX, prevY := startX, startY
		for i := 1; i <= steps; i++ {
			f := float64(i) / steps
			u := 1 - f
			px := u*u*startX + 2*u*f*midx + f*f*tailX
			py := u*u*startY + 2*u*f*midy + f*f*tailY
			c.strokeSegment(prevX, prevY, px, py, 2.0*s, pal.main, (1-q)*0.9*alpha)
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
