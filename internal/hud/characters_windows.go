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
		return charPalette{main: rgb(124, 138, 165), soft: rgb(203, 213, 245), deep: rgb(83, 96, 122)}
	}
}

// drawGrokEyes paints the minimal pill/arch eyes used on every logo block.
// Expressions live entirely in the eyes: open vertical pills at rest, tilted
// narrow pills while working, tall wide pills while waiting, up-arched happy
// eyes when done or clicked, and × marks on error.
func drawGrokEyes(c *canvas, X, Y func(float64) float64, u, fx, fy, fs, gap float64, ink color, status model.Status, t, seed, react float64, talking bool) {
	if gap <= 0 {
		gap = 5.4 * fs
	}
	s := fs * u
	exL, exR := X(fx-gap), X(fx+gap)
	cy := Y(fy)
	happy := react >= 0 || status == model.StatusDone
	blink := math.Mod(t*0.82+seed*0.37, 3.6) < 0.09 &&
		status != model.StatusWaitingApproval && status != model.StatusDone &&
		status != model.StatusError && !talking && react < 0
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
	if blink {
		h = 2.2 * s
	}
	if talking {
		h = 9.6*s + 1.0*s*math.Sin(t*12+seed)
		if h < 4*s {
			h = 4 * s
		}
	}
	c.fillRoundRectRot(exL, cy, w, h, w/2, tilt, ink, 0.96)
	c.fillRoundRectRot(exR, cy, w, h, w/2, -tilt, ink, 0.96)
}

// drawCharacter paints one head-only logo-block mascot inside a 72x72 box
// centered at (bx, by). Each agent fuses its logo into a solid colour block
// that leaves a clean centre for the eyes.
func drawCharacter(c *canvas, agent string, status model.Status, bx, by, size, u float64, t, seed, react float64, talking bool) {
	pal := charPaletteFor(agent)
	X := func(v float64) float64 { return bx + (v-36)*u }
	Y := func(v float64) float64 { return by + (v-36)*u }
	switch agent {
	case "claude":
		drawClaudeHead(c, X, Y, u, size, pal, status, t, seed, react, talking)
	case "codex":
		drawCodexHead(c, X, Y, u, size, pal, status, t, seed, react, talking)
	case "zcode":
		drawZCodeHead(c, X, Y, u, size, pal, status, t, seed, react, talking)
	case "minimax-code":
		drawMiniMaxHead(c, X, Y, u, size, pal, status, t, seed, react, talking)
	case "deepseek":
		drawDeepSeekHead(c, X, Y, u, size, pal, status, t, seed, react, talking)
	default:
		drawGenericHead(c, X, Y, u, size, pal, status, t, seed, react, talking)
	}
}

// Claude rays keep the brand's slightly uneven lengths so the fused starburst
// still reads as the Claude spark.
var claudeRayLen = [12]float64{25.5, 23.0, 27.4, 24.2, 28.0, 23.4, 27.0, 22.8, 27.6, 24.0, 28.2, 24.6}

func drawClaudeHead(c *canvas, X, Y func(float64) float64, u, size float64, pal charPalette, status model.Status, t, seed, react float64, talking bool) {
	spin := 0.05 * math.Sin(t*2.2+seed)
	switch status {
	case model.StatusWorking:
		spin = 0.12 * math.Sin(t*6+seed)
	case model.StatusError:
		spin = 0.035 * math.Sin(t*20+seed)
	}
	if react >= 0 {
		spin = 0.34 * math.Sin(react*math.Pi*2)
	}
	for i := 0; i < 12; i++ {
		ang := -math.Pi/2 + float64(i)*2*math.Pi/12 + spin
		pulse := 0.55 * math.Sin(t*2.6+seed+float64(i)*0.7)
		switch status {
		case model.StatusWorking:
			pulse = 1.3 * math.Sin(t*7.5+seed+float64(i)*1.05)
		case model.StatusDone:
			pulse = 0.9
		case model.StatusError:
			pulse = -1.2 + 0.4*math.Sin(t*24+float64(i))
		}
		boost := 0.0
		if react >= 0 {
			pulse = 1.5 * math.Sin(react*math.Pi*3+float64(i)*0.8)
			boost = 3.0 * math.Sin(math.Pi*react)
		}
		r0 := 3.0
		r1 := claudeRayLen[i] + pulse + boost
		mid := (r0 + r1) / 2
		c.fillRoundRectRot(X(36+math.Cos(ang)*mid), Y(36+math.Sin(ang)*mid),
			(r1-r0)*u, 7.4*u, 3.7*u, ang, pal.main, 1)
	}
	c.fillCircle(X(36), Y(36), 14.0*u, pal.main, 1)
	drawGrokEyes(c, X, Y, u, 36, 36, 1.0, 5.4, colInk, status, t, seed, react, talking)
}

func drawCodexHead(c *canvas, X, Y func(float64) float64, u, size float64, pal charPalette, status model.Status, t, seed, react float64, talking bool) {
	angle := 0.045 * math.Sin(t*1.9+seed)
	sx, sy := 1.0, 1.0
	switch status {
	case model.StatusWorking:
		angle = 0.085 * math.Sin(t*5.2+seed)
		b := 0.022 * math.Sin(t*6+seed)
		sx, sy = 1+b, 1-b
	case model.StatusDone:
		angle = 0.055 * math.Sin(t*2.4+seed)
		sx, sy = 1.03, 1.03
	case model.StatusError:
		angle = 0.05 * math.Sin(t*22+seed)
		sx, sy = 1.0, 0.97
	}
	if react >= 0 {
		angle = 0.22 * math.Sin(react*math.Pi*2)
		sc := 1 + 0.08*math.Sin(math.Pi*react)
		sx, sy = sc, sc
	}
	cs, sn := math.Cos(angle), math.Sin(angle)
	rs := math.Sqrt(sx * sy)
	for i := 0; i < 6; i++ {
		a := math.Pi/2 + float64(i)*math.Pi/3
		lx, ly := 15*math.Cos(a)*sx, 15*math.Sin(a)*sy
		px := lx*cs - ly*sn
		py := lx*sn + ly*cs
		c.fillCircle(X(36+px), Y(36+py), 13.2*u*rs, pal.main, 1)
	}
	c.fillCircle(X(36), Y(36), 17.0*u*rs, pal.main, 1)
	drawGrokEyes(c, X, Y, u, 36, 36, 1.0, 5.4, colInk, status, t, seed, react, talking)
}

// zDiagAngle points the Z diagonal from the bottom-left join to the top-right
// join so its rounded ends coincide with the bar caps.
var zDiagAngle = math.Atan2(16.8-55.2, 54.7-17.3)

func drawZCodeHead(c *canvas, X, Y func(float64) float64, u, size float64, pal charPalette, status model.Status, t, seed, react float64, talking bool) {
	angle := 0.045 * math.Sin(t*2.0+seed)
	sc := 1.0
	switch status {
	case model.StatusWorking:
		angle = 0.075 * math.Sin(t*5.5+seed)
	case model.StatusDone:
		sc = 1.0 + 0.02*math.Sin(t*2.6+seed)
	case model.StatusError:
		angle = 0.032 * math.Sin(t*22+seed)
	}
	if react >= 0 {
		angle = 0.24 * math.Sin(react*math.Pi*2)
		sc = 1 + 0.08*math.Sin(math.Pi*react)
	}
	rot := func(px, py float64) (float64, float64) {
		dx, dy := (px-36)*sc, (py-36)*sc
		cs, sn := math.Cos(angle), math.Sin(angle)
		return 36 + dx*cs - dy*sn, 36 + dx*sn + dy*cs
	}
	bh := 17.5 * sc
	r := 8.75 * sc
	for _, cy0 := range []float64{16.8, 55.2} {
		cx, cy := rot(36, cy0)
		c.fillRoundRectRot(X(cx), Y(cy), 54*sc*u, bh*u, r*u, angle, pal.main, 1)
	}
	cx, cy := rot(36, 36)
	c.fillRoundRectRot(X(cx), Y(cy), 53.6*sc*u, bh*u, r*u, zDiagAngle+angle, pal.main, 1)
	drawGrokEyes(c, X, Y, u, 36, 36.3, 0.86, 4.8, colInk, status, t, seed, react, talking)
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

func fillMiniMaxBlob(c *canvas, X, Y func(float64) float64, u, angle, sx, sy float64) {
	cs, sn := math.Cos(angle), math.Sin(angle)
	x0, y0, x1, y1 := c.bounds(X(2), Y(2), X(70), Y(70))
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			fx := float64(px) + 0.5
			lx := (fx - X(36)) / (u * sx)
			ly := (fy - Y(36)) / (u * sy)
			gx := lx*cs + ly*sn + 36
			gy := -lx*sn + ly*cs + 36
			cov := 0.0
			for _, b := range minimaxBars {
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

func drawMiniMaxHead(c *canvas, X, Y func(float64) float64, u, size float64, pal charPalette, status model.Status, t, seed, react float64, talking bool) {
	angle := 0.035 * math.Sin(t*2.1+seed)
	sx, sy := 1.0, 1.0
	switch status {
	case model.StatusWorking:
		angle = 0.05 * math.Sin(t*5.4+seed)
		b := 0.035 * math.Sin(t*8.5+seed)
		sx, sy = 1-b*0.6, 1+b
	case model.StatusDone:
		angle = 0.03 * math.Sin(t*2.6+seed)
		sx, sy = 1.02, 1.02
	case model.StatusError:
		angle = 0.03 * math.Sin(t*23+seed)
		sy = 0.97
	}
	if react >= 0 {
		angle = 0.2 * math.Sin(react*math.Pi*2)
		sc := 1 + 0.08*math.Sin(math.Pi*react)
		sx, sy = sc, sc
	}
	fillMiniMaxBlob(c, X, Y, u, angle, sx, sy)
	drawGrokEyes(c, X, Y, u, 36, 36, 0.97, 5.3, colInk, status, t, seed, react, talking)
}

func drawDeepSeekHead(c *canvas, X, Y func(float64) float64, u, size float64, pal charPalette, status model.Status, t, seed, react float64, talking bool) {
	angle := 0.035 * math.Sin(t*2.0+seed)
	sx, sy := 1.0, 1.0
	switch status {
	case model.StatusWorking:
		angle = 0.06 * math.Sin(t*5.2+seed)
		b := 0.03 * math.Sin(t*7.5+seed)
		sx, sy = 1-b*0.5, 1+b
	case model.StatusDone:
		angle = 0.045 * math.Sin(t*2.4+seed)
		sx, sy = 1.03, 1.03
	case model.StatusError:
		angle = 0.04 * math.Sin(t*22+seed)
		sy = 0.96
	}
	if react >= 0 {
		angle = 0.2 * math.Sin(react*math.Pi*2)
		sc := 1 + 0.08*math.Sin(math.Pi*react)
		sx, sy = sc, sc
	}
	cs, sn := math.Cos(angle), math.Sin(angle)
	if r := agentHeadRaster("deepseek"); r != nil {
		c.drawLogoSpriteXform(r, X(36), Y(36), 68*u, angle, sx, sy, 1)
	} else {
		c.fillCircle(X(36), Y(38), 24*u, pal.main, 1)
	}
	// Plug the mark's original eye cutout with body blue so the grok eyes sit
	// on a solid block; the plug follows the whale's tilt and breathing.
	dx, dy := (42.2-36)*sx, (34.9-36)*sy
	px := 36 + dx*cs - dy*sn
	py := 36 + dx*sn + dy*cs
	c.fillCircle(X(px), Y(py), 7.1*u*math.Sqrt(sx*sy), pal.main, 1)
	drawGrokEyes(c, X, Y, u, 35.6, 32.2, 0.92, 4.85, colInk, status, t, seed, react, talking)
}

func drawGenericHead(c *canvas, X, Y func(float64) float64, u, size float64, pal charPalette, status model.Status, t, seed, react float64, talking bool) {
	angle := 0.045 * math.Sin(t*1.8+seed)
	sx, sy := 1.0, 1.0
	switch status {
	case model.StatusWorking:
		angle = 0.07 * math.Sin(t*5+seed)
		b := 0.025 * math.Sin(t*6.5+seed)
		sx, sy = 1+b, 1-b
	case model.StatusDone:
		angle = 0.05 * math.Sin(t*2.6+seed)
		sx, sy = 1.03, 1.03
	case model.StatusError:
		angle = 0.04 * math.Sin(t*22+seed)
		sy = 0.97
	}
	if react >= 0 {
		angle = 0.24 * math.Sin(react*math.Pi*2)
		sc := 1 + 0.08*math.Sin(math.Pi*react)
		sx, sy = sc, sc
	}
	cs, sn := math.Cos(angle), math.Sin(angle)
	txf := func(px, py float64) (float64, float64) {
		dx, dy := (px-36)*sx, (py-36)*sy
		return 36 + dx*cs - dy*sn, 36 + dx*sn + dy*cs
	}
	rs := math.Sqrt(sx * sy)
	stx, sty := txf(36, 14.5)
	c.fillRoundRectRot(X(stx), Y(sty), 6.4*u*rs, 13*u*rs, 3.2*u*rs, angle, pal.main, 1)
	ax, ay := txf(36, 7.6)
	c.fillCircle(X(ax), Y(ay), 4.6*u*rs, pal.main, 1)
	bx, by := txf(36, 38.5)
	c.fillRoundRectRot(X(bx), Y(by), 53*u*sx, 53*u*sy, 18*u*rs, angle, pal.main, 1)
	drawGrokEyes(c, X, Y, u, 36, 38.5, 1.0, 5.4, colInk, status, t, seed, react, talking)
}
