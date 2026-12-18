package hud

import (
	"math"

	"orbit/internal/model"
)

const (
	// pokeReactDur is how long a character's click reaction lasts, and
	// pokeReactStagger delays each capsule slot so the reaction ripples
	// across the icons from left to right.
	pokeReactDur     = 0.62
	pokeReactStagger = 0.045
)

func agentPalette(agent string) (main, accent color) {
	switch agent {
	case "claude":
		return rgb(217, 119, 87), rgb(249, 214, 200)
	case "codex":
		return rgb(16, 163, 127), rgb(180, 236, 217)
	case "zcode":
		return rgb(118, 102, 255), rgb(214, 208, 255)
	case "minimax-code":
		return rgb(241, 61, 120), rgb(255, 190, 160)
	case "deepseek":
		return rgb(77, 107, 254), rgb(197, 210, 255)
	default:
		return rgb(84, 140, 200), rgb(198, 224, 250)
	}
}

func agentSeed(agent string) float64 {
	switch agent {
	case "claude":
		return 0.3
	case "codex":
		return 1.7
	case "zcode":
		return 3.1
	case "minimax-code":
		return 4.4
	case "deepseek":
		return 5.6
	default:
		return 0.9
	}
}

// botAnim carries the per-mark animation inputs beyond time and status.
type botAnim struct {
	talking bool
	// poke is the seconds elapsed since the last capsule click; values <= 0
	// mean no click reaction is playing.
	poke float64
	// index is the mark's slot in the capsule, used to stagger reactions.
	index int
}

// reaction returns the click reaction progress in 0..1, or -1 when inactive.
func (a botAnim) reaction() float64 {
	if a.poke <= 0 {
		return -1
	}
	q := a.poke - float64(a.index)*pokeReactStagger
	if q <= 0 || q >= pokeReactDur {
		return -1
	}
	return q / pokeReactDur
}

// drawBot renders one flat, inked logo-head mascot in a size x size box
// centered at (cx, cy). Status picks a static ring, expression and badge; a
// click reaction adds happy eyes and spark dots. Nothing is driven by
// wall-clock time, so an idle HUD only redraws when state changes.
func drawBot(c *canvas, agent string, status model.Status, cx, cy, size, t float64, anim botAnim) {
	if size <= 2 {
		return
	}
	main, _ := agentPalette(agent)
	u := size / 72.0
	react := anim.reaction()
	bx, by := cx, cy

	switch status {
	case model.StatusWaitingApproval:
		// Static amber ring instead of a breathing glow.
		c.strokeArc(bx, by, size*0.50, size*0.045, -math.Pi, math.Pi, colAmber, 0.95)
	case model.StatusWorking:
		// Three fixed thinking dots on the upper-left arc.
		for _, ang := range []float64{-2.55, -2.25, -1.95} {
			c.fillCircle(bx+math.Cos(ang)*size*0.50, by+math.Sin(ang)*size*0.50, size*0.05, main, 0.95)
		}
	}

	drawCharacter(c, agent, status, bx, by, size, u, t, 0, react, anim.talking)

	if react >= 0 {
		for i := 0; i < 2; i++ {
			ang := -math.Pi*0.78 + float64(i)*math.Pi*0.52
			rr := size * 0.52
			c.fillCircle(bx+math.Cos(ang)*rr, by+math.Sin(ang)*rr, size*0.05, colYellow, 1)
		}
	}

	switch status {
	case model.StatusWaitingApproval, model.StatusError:
		bcol := colAmber
		if status == model.StatusError {
			bcol = colRed
		}
		r := 10.5 * u
		bcx, bcy := bx+22*u, by-21*u
		c.fillCircle(bcx, bcy, r, bcol, 1)
		c.strokeArc(bcx, bcy, r, 2.0*u, -math.Pi, math.Pi, colInk, 0.9)
		c.strokeSegment(bcx, bcy-r*0.44, bcx, bcy+r*0.08, 2.4*u, colInk, 0.95)
		c.fillCircle(bcx, bcy+r*0.46, 1.45*u, colInk, 0.95)
	case model.StatusDone:
		bcx, bcy := bx+22*u, by-21*u
		r := 10.5 * u
		c.fillCircle(bcx, bcy, r, colGreen, 1)
		c.strokeArc(bcx, bcy, r, 2.0*u, -math.Pi, math.Pi, colInk, 0.9)
		c.strokeSegment(bcx-r*0.42, bcy, bcx-r*0.08, bcy+r*0.36, 2.4*u, colInk, 0.95)
		c.strokeSegment(bcx-r*0.08, bcy+r*0.36, bcx+r*0.48, bcy-r*0.36, 2.4*u, colInk, 0.95)
	}

	if anim.talking {
		bx0 := bx + 8*u
		by0 := by - 38*u
		bw, bh := 27*u, 16*u
		c.fillRoundRect(bx0+bw*0.14, by0+bh*0.82, 7*u, 7*u, 2.5*u, colWhite, 1)
		c.fillRoundRect(bx0, by0, bw, bh, 8*u, colWhite, 1)
		c.strokeRoundRect(bx0, by0, bw, bh, 8*u, 1.2*u, colInk, 0.75)
		for i := 0; i < 3; i++ {
			dx := bx0 + (6.5+float64(i)*6.5)*u
			c.fillCircle(dx, by0+8.2*u, 1.7*u, colInk, 0.9)
		}
	}
}
