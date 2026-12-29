//go:build windows

package hud

import (
	"math"

	"orbit/internal/model"
)

// charPalette holds the colors of one agent's logo-block mascot.
type charPalette struct {
	main color
	soft color
	deep color
}

func charPaletteFor(agent string) charPalette {
	switch agent {
	case "claude":
		return charPalette{main: rgb(217, 119, 87), soft: rgb(249, 214, 200), deep: rgb(183, 90, 62)}
	case "codex":
		return charPalette{main: rgb(16, 163, 127), soft: rgb(180, 236, 217), deep: rgb(11, 120, 94)}
	case "zcode":
		return charPalette{main: rgb(118, 102, 255), soft: rgb(214, 208, 255), deep: rgb(82, 66, 204)}
	case "minimax-code":
		return charPalette{main: rgb(241, 61, 120), soft: rgb(255, 190, 160), deep: rgb(205, 44, 118)}
	case "deepseek":
		return charPalette{main: rgb(77, 107, 254), soft: rgb(197, 210, 255), deep: rgb(45, 72, 204)}
	default:
		return charPalette{main: rgb(84, 140, 200), soft: rgb(198, 224, 250), deep: rgb(56, 102, 156)}
	}
}

// blinkClosed reports whether an agent's eyes are mid-blink at time t. The
// blink window is long enough to land on at least one animation frame at the
// idle frame rate, and each agent has its own phase so icons never blink in
// lockstep.
func blinkClosed(t, seed float64) bool {
	return blinkClosure(t, seed) == 1
}

// Ease the lids into the closed pose, then reopen a little more slowly.
func blinkClosure(t, seed float64) float64 {
	period := 3.4 + 0.35*math.Sin(seed*1.7)
	phase := math.Mod(t+seed*0.61, period)
	if phase < 0 {
		phase += period
	}
	if phase < 0.18 {
		return 1
	}
	if phase < 0.32 {
		return idleBeat(phase, 0.18, 0.14)
	}
	return idleBeat(phase, period, 0.09)
}

// drawGrokEyes paints the minimal pill/arch eyes used on every logo block.
// Expressions live in the eyes: open vertical pills at rest, tilted narrow
// pills while working, tall pills while waiting, up-arched happy eyes when
// done or clicked, and × marks on error. Idle/working/waiting eyes blink
// closed briefly every few seconds; happy and error eyes stay fixed.
func drawGrokEyes(c *canvas, X, Y func(float64) float64, u, fx, fy, fs, gap float64, ink color, status model.Status, t, seed, react float64, anim botAnim) {
	s := fs * u
	if !anim.sleeping {
		gx, gy := 3.2, 2.4
		if anim.tracking {
			gx, gy = 5.35, 3.8
		}
		fx += gx * fs * anim.lookX
		fy += gy * fs * anim.lookY
	}
	exL, exR := X(fx-gap), X(fx+gap)
	cy := Y(fy)
	if anim.sleeping {
		for _, ex := range []float64{exL, exR} {
			c.strokeArc(ex, cy-2*s, 3.7*s, 2.6*s, 0.18*math.Pi, 0.82*math.Pi, ink, 0.96)
		}
		return
	}
	happy := react >= 0 || status == model.StatusDone
	if status == model.StatusError && react < 0 {
		d := 2.4 * s
		th := 2.6 * s
		for _, ex := range []float64{exL, exR} {
			c.strokeSegment(ex-d, cy-d, ex+d, cy+d, th, ink, 0.96)
			c.strokeSegment(ex-d, cy+d, ex+d, cy-d, th, ink, 0.96)
		}
		return
	}
	if happy {
		r := 3.3 * s
		th := 2.9 * s
		ay := cy + 1.5*s
		c.strokeArc(exL, ay, r, th, -math.Pi*0.88, -math.Pi*0.12, ink, 0.96)
		c.strokeArc(exR, ay, r, th, -math.Pi*0.88, -math.Pi*0.12, ink, 0.96)
		return
	}
	w, h, tilt := 5.2*s, 9.4*s, 0.0
	switch status {
	case model.StatusWorking:
		w, h, tilt = 5.0*s, 7.2*s, 0.16
	case model.StatusWaitingApproval:
		w, h = 6.0*s, 11.6*s
	}
	if anim.talking {
		h = 10.2 * s
	}
	if anim.hovered {
		h += 1.6 * s
	}
	h *= 1 + anim.eyeOpen
	if !anim.still {
		// A spontaneous blink should not turn a one-eyed greeting into a long squint.
		closed := blinkClosure(t, seed) * (1 - anim.attention) * (1 - anim.greeting.wink)
		h += (2.6*s - h) * closed
		w += (8.4*s - w) * closed
		tilt *= 1 - closed
	}
	roll := anim.pose.tilt * gap * u
	wink := anim.pose.wink
	c.fillRoundRectRot(exL, cy-roll, w+(8.4*s-w)*wink, h+(2.6*s-h)*wink, w/2, tilt+anim.pose.tilt, ink, 0.96)
	c.fillRoundRectRot(exR, cy+roll, w, h, w/2, -tilt+anim.pose.tilt, ink, 0.96)
}

// drawCharacter paints one head-only logo-block mascot inside a 72x72 box
// centered at (bx, by). Each agent fuses its logo into a solid colour block
// that leaves a clean centre for the eyes; status keeps its small size
// change for done/error/click states and time adds a slight breathing scale.
func drawCharacter(c *canvas, agent string, status model.Status, bx, by, u, t, seed, react float64, anim botAnim) {
	pal := charPaletteFor(agent)
	scale := 1.0
	if !anim.still {
		amp, period := 0.021, 3.0+0.16*seed
		switch status {
		case model.StatusWorking:
			amp, period = 0.035, 1.15
		case model.StatusWaitingApproval:
			amp, period = 0.030, 1.45
		case model.StatusDone:
			amp, period = 0.020, 2.8
		case model.StatusError:
			amp, period = 0.015, 2.8
		}
		if anim.sleeping {
			amp, period = 0.02, 4
		}
		scale += amp * math.Sin(t*2*math.Pi/period+seed)
		if anim.talking {
			scale += 0.045 * math.Sin(t*2*math.Pi*2.2+seed)
		}
		if anim.hovered && !anim.dragging {
			scale += 0.07
		}
	}
	u *= scale
	X := func(v float64) float64 { return bx + (v-36)*u }
	Y := func(v float64) float64 { return by + (v-36)*u }
	fx, fy, fs, gap := 36.0, 36.0, 1.0, 5.4
	switch agent {
	case "orbit":
		th := anim.theme
		if th == nil {
			th = &lightPalette
		}
		c.drawLogoSpriteXform(orbitBody(th.logoPalette), bx, by, 60*u, 0, 1, 1, 1)
		fy, gap = 31.8, 6.1
	case "claude":
		drawClaudeHead(c, X, Y, u, pal, status, react, anim.pose)
	case "codex":
		drawCodexHead(c, X, Y, u, pal, status, react, anim.pose)
	case "zcode":
		drawZCodeHead(c, X, Y, u, pal, status, react, anim.pose)
		fy, fs, gap = 36.3, 0.86, 4.8
		// Keep both eyes on the narrow diagonal, even at the corners.
		across := 0.5 * (anim.lookX + anim.lookY)
		anim.lookX -= 0.75 * across
		anim.lookY -= 0.75 * across
	case "minimax-code":
		drawMiniMaxHead(c, X, Y, u, pal, status, react, anim.pose)
		fs, gap = 0.97, 5.3
	case "deepseek":
		drawDeepSeekHead(c, X, Y, u, pal, status, react, anim.pose)
		fx, fy, fs, gap = 35.6, 32.2, 0.92, 4.85
	case "gemini", "cursor", "opencode", "copilot", "qwen":
		fy, fs = drawExtendedHead(c, agent, X, Y, u, anim.pose)
	default:
		drawGenericHead(c, X, Y, u, pal, status, react)
		fy = 38.5
	}
	drawGrokEyes(c, X, Y, u, fx, fy, fs, gap, colInk, status, t, seed, react, anim)
}

// Claude rays keep the brand's slightly uneven lengths so the fused starburst
// still reads as the Claude spark.
var claudeRayLen = [12]float64{25.5, 23.0, 27.4, 24.2, 28.0, 23.4, 27.0, 22.8, 27.6, 24.0, 28.2, 24.6}

func drawClaudeHead(c *canvas, X, Y func(float64) float64, u float64, pal charPalette, status model.Status, react float64, pose idlePose) {
	boost := 0.0
	switch status {
	case model.StatusDone:
		boost = 1.0
	case model.StatusError:
		boost = -1.2
	}
	if react >= 0 {
		boost = 2.4
	}
	for i := 0; i < 12; i++ {
		ang := -math.Pi/2 + float64(i)*2*math.Pi/12 + pose.tilt
		r0 := 3.0
		// The upper rays fan out with the glance. Keep a solid centre.
		r1 := claudeRayLen[i] + boost + pose.flex*(2.4-3.2*math.Sin(ang))
		mid := (r0 + r1) / 2
		c.fillRoundRectRot(X(36+math.Cos(ang)*mid), Y(36+math.Sin(ang)*mid),
			(r1-r0)*u, 7.4*u, 3.7*u, ang, pal.main, 1)
	}
	c.fillCircle(X(36), Y(36), 14.0*u, pal.main, 1)
}

func drawCodexHead(c *canvas, X, Y func(float64) float64, u float64, pal charPalette, status model.Status, react float64, pose idlePose) {
	sx, sy := 1.0, 1.0
	switch status {
	case model.StatusDone:
		sx, sy = 1.03, 1.03
	case model.StatusError:
		sy = 0.97
	}
	if react >= 0 {
		sx, sy = 1.06, 1.06
	}
	sx += 0.07 * pose.flex
	sy -= 0.16 * pose.flex
	rs := math.Sqrt(sx * sy)
	for i := 0; i < 6; i++ {
		a := math.Pi/2 + float64(i)*math.Pi/3 + pose.tilt
		lx, ly := 15*math.Cos(a)*sx, 15*math.Sin(a)*sy
		c.fillCircle(X(36+lx), Y(36+ly), 13.2*u*rs, pal.main, 1)
	}
	c.fillCircle(X(36), Y(36), 17.0*u*rs, pal.main, 1)
}

// zDiagAngle points the Z diagonal from the bottom-left join to the top-right
// join so its rounded ends coincide with the bar caps.
var zDiagAngle = math.Atan2(16.8-55.2, 54.7-17.3)

func drawZCodeHead(c *canvas, X, Y func(float64) float64, u float64, pal charPalette, status model.Status, react float64, pose idlePose) {
	sc := 1.0
	switch status {
	case model.StatusDone:
		sc = 1.02
	}
	if react >= 0 {
		sc = 1.06
	}
	bh := 17.5 * sc
	r := 8.75 * sc
	// Pivot the bars and keep the diagonal joined to both rounded caps.
	sin, cos := math.Sincos(pose.tilt)
	half := 19.2 - 5.5*pose.flex
	for _, dy := range [2]float64{-half * sc, half * sc} {
		c.fillRoundRectRot(X(36-dy*sin), Y(36+dy*cos), 54*sc*u, bh*u, r*u, pose.tilt, pal.main, 1)
	}
	length, angle := 53.6, zDiagAngle
	if pose.flex != 0 {
		length, angle = 2*math.Hypot(18.7, half), math.Atan2(-half, 18.7)
	}
	c.fillRoundRectRot(X(36), Y(36), length*sc*u, bh*u, r*u, angle+pose.tilt, pal.main, 1)
}

// MiniMax's waveform fused into five overlapping rounded columns so the
// silhouette keeps its wave bumps while the centre becomes a solid block.
var minimaxBars = [5]struct{ cx, cy, h float64 }{
	{14.5, 39, 26}, {25.25, 32, 48}, {36, 45, 42}, {46.75, 33, 48}, {57.5, 35, 30},
}

var minimaxStops = []gradStop{
	{0, rgb(232, 44, 122), 1},
	{0.55, rgb(248, 62, 100), 1},
	{1, rgb(255, 122, 60), 1},
}

func fillMiniMaxBlob(c *canvas, X, Y func(float64) float64, u, sx, sy float64, pose idlePose) {
	bars := minimaxBars
	for i := range bars {
		bars[i].cy += pose.bars[i]
	}
	x0, y0, x1, y1 := c.bounds(X(2), Y(2), X(70), Y(70))
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			fx := float64(px) + 0.5
			gx := (fx-X(36))/(u*sx) + 36
			gy := (fy-Y(36))/(u*sy) + 36
			cov := 0.0
			for _, b := range bars {
				d := sdfRoundRect(gx, gy, b.cx-5.75, b.cy-b.h/2, 11.5, b.h, 5.75)
				if cv := clamp01(0.5 - d); cv > cov {
					cov = cv
				}
			}
			if cov <= 0 {
				continue
			}
			col, _ := sampleStops(minimaxStops, clamp01((gx-8.75)/(63.25-8.75)))
			c.blendAt(px, py, col, cov*0.99)
		}
	}
}

func drawMiniMaxHead(c *canvas, X, Y func(float64) float64, u float64, pal charPalette, status model.Status, react float64, pose idlePose) {
	sx, sy := 1.0, 1.0
	switch status {
	case model.StatusDone:
		sx, sy = 1.02, 1.02
	case model.StatusError:
		sy = 0.97
	}
	if react >= 0 {
		sx, sy = 1.06, 1.06
	}
	fillMiniMaxBlob(c, X, Y, u, sx+0.05*pose.flex, sy-0.12*pose.flex, pose)
}

func drawDeepSeekHead(c *canvas, X, Y func(float64) float64, u float64, pal charPalette, status model.Status, react float64, pose idlePose) {
	sx, sy := 1.0, 1.0
	switch status {
	case model.StatusDone:
		sx, sy = 1.03, 1.03
	case model.StatusError:
		sy = 0.96
	}
	if react >= 0 {
		sx, sy = 1.06, 1.06
	}
	// A gentle roll lifts the tail as the nose dips. Rotate the original
	// eye cutout's cover with the sprite so it never shows through.
	angle := pose.tilt - 0.08*pose.flex
	if r := agentHeadRaster("deepseek"); r != nil {
		c.drawLogoSpriteXform(r, X(36), Y(36), 68*u, angle, sx, sy, 1)
	} else {
		c.fillCircle(X(36), Y(38), 24*u*math.Sqrt(sx*sy), pal.main, 1)
	}
	// Plug the mark's original eye cutout with body blue so the grok eyes sit
	// on a solid block.
	dx, dy := (42.2-36)*sx, (34.9-36)*sy
	sin, cos := math.Sincos(angle)
	dx, dy = dx*cos-dy*sin, dx*sin+dy*cos
	c.fillCircle(X(36+dx), Y(36+dy), 7.1*u*math.Sqrt(sx*sy), pal.main, 1)
}

func drawGenericHead(c *canvas, X, Y func(float64) float64, u float64, pal charPalette, status model.Status, react float64) {
	sx, sy := 1.0, 1.0
	switch status {
	case model.StatusDone:
		sx, sy = 1.03, 1.03
	case model.StatusError:
		sy = 0.97
	}
	if react >= 0 {
		sx, sy = 1.06, 1.06
	}
	rs := math.Sqrt(sx * sy)
	c.fillRoundRectRot(X(36), Y(36+(14.5-36)*sy), 6.4*u*rs, 13*u*rs, 3.2*u*rs, 0, pal.main, 1)
	c.fillCircle(X(36), Y(36+(7.6-36)*sy), 4.6*u*rs, pal.main, 1)
	c.fillRoundRect(X(36-26.5*sx), Y(36+(38.5-36)*sy-26.5*sy), 53*u*sx, 53*u*sy, 18*u*rs, pal.main, 1)
}
