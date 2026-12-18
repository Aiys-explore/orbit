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
		return rgb(124, 138, 165), rgb(203, 213, 245)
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

// drawBot renders one animated logo-head agent mascot in a size x size box
// centered at (cx, cy). Status drives the aura, motion, expression and badges
// around the mark; click reactions add a staggered hop and logo wiggle.
func drawBot(c *canvas, agent string, status model.Status, cx, cy, size, t float64, anim botAnim) {
	if size <= 2 {
		return
	}
	main, accent := agentPalette(agent)
	seed := agentSeed(agent)
	u := size / 72.0
	react := anim.reaction()

	bob, hop, shake := 0.0, 0.0, 0.0
	switch status {
	case model.StatusWorking:
		bob = math.Sin(t*7.5+seed*2) * size * 0.055
	case model.StatusWaitingApproval:
		hop = math.Abs(math.Sin(t*4.4+seed)) * size * 0.07
		bob = math.Sin(t*2.2+seed) * size * 0.02
	case model.StatusDone:
		bob = math.Sin(t*2.2+seed) * size * 0.03
	case model.StatusError:
		shake = math.Sin(t*26+seed*3) * size * 0.035
	default:
		bob = math.Sin(t*1.7+seed) * size * 0.035
	}
	if anim.talking {
		bob += math.Sin(t*10+seed) * size * 0.025
	}
	if react >= 0 {
		hop += size * 0.16 * math.Sin(math.Pi*react)
		shake += size * 0.022 * math.Sin(t*18+seed)
	}
	bx := cx + shake
	by := cy + bob - hop

	auraAlpha := 0.20 + 0.08*math.Sin(t*2.4+seed)
	switch status {
	case model.StatusWorking:
		auraAlpha = 0.32 + 0.12*math.Sin(t*5.2+seed)
	case model.StatusWaitingApproval:
		auraAlpha = 0.32 + 0.16*math.Sin(t*4.4+seed)
	case model.StatusDone:
		auraAlpha = 0.28
	case model.StatusError:
		auraAlpha = 0.24
	}
	if react >= 0 {
		auraAlpha += 0.18 * math.Sin(math.Pi*react)
	}
	c.glowCircle(bx, by, size*0.36, size*0.44, main, auraAlpha)

	if status == model.StatusWaitingApproval {
		ringA := 0.28 + 0.30*(0.5+0.5*math.Sin(t*4.4+seed))
		c.strokeArc(bx, by, size*0.485, size*0.035, -math.Pi, math.Pi, colAmber, ringA)
	}
	if status == model.StatusWorking {
		a := t*2.6 + seed
		for i := 0; i < 3; i++ {
			ang := a + float64(i)*2*math.Pi/3
			c.fillCircle(bx+math.Cos(ang)*size*0.47, by+math.Sin(ang)*size*0.47, size*0.042, accent, 0.85)
		}
	}

	drawCharacter(c, agent, status, bx, by, size, u, t, seed, react, anim.talking)

	if react >= 0 {
		a := math.Sin(math.Pi * react)
		for i := 0; i < 2; i++ {
			ang := -math.Pi*0.78 + float64(i)*math.Pi*0.52 + seed
			rr := size * (0.45 + 0.08*a)
			c.fillCircle(bx+math.Cos(ang)*rr, by+math.Sin(ang)*rr, size*0.04*a, main, 0.9)
		}
	}

	switch status {
	case model.StatusWaitingApproval, model.StatusError:
		bcol := colAmber
		if status == model.StatusError {
			bcol = colRed
		}
		r := 10.5 * u
		if status == model.StatusWaitingApproval {
			r *= 1 + 0.08*math.Sin(t*6+seed)
		}
		bcx, bcy := bx+22*u, by-21*u
		c.glowCircle(bcx, bcy, r*0.8, r*1.4, bcol, 0.5)
		c.fillCircle(bcx, bcy, r, bcol, 0.98)
		c.strokeSegment(bcx, bcy-r*0.44, bcx, bcy+r*0.08, 2.4*u, colInk, 0.95)
		c.fillCircle(bcx, bcy+r*0.46, 1.45*u, colInk, 0.95)
	case model.StatusDone:
		bcx, bcy := bx+22*u, by-21*u
		r := 10.5 * u
		c.glowCircle(bcx, bcy, r*0.8, r*1.3, colGreen, 0.45)
		c.fillCircle(bcx, bcy, r, colGreen, 0.98)
		c.strokeSegment(bcx-r*0.42, bcy, bcx-r*0.08, bcy+r*0.36, 2.4*u, colInk, 0.95)
		c.strokeSegment(bcx-r*0.08, bcy+r*0.36, bcx+r*0.48, bcy-r*0.36, 2.4*u, colInk, 0.95)
	}

	if anim.talking {
		bx0 := bx + 8*u
		by0 := by - 38*u
		bw, bh := 27*u, 16*u
		c.fillRoundRect(bx0, by0, bw, bh, 8*u, colWhite, 0.94)
		c.strokeRoundRectGrad(bx0, by0, bw, bh, 8*u, 1.2*u,
			[]gradStop{{0, colInk, 1}, {1, colInk, 1}}, 0, 0.22)
		c.strokeSegment(bx0+bw*0.2, by0+bh*0.86, bx0+bw*0.12, by0+bh*1.2, 3.0*u, colWhite, 0.9)
		for i := 0; i < 3; i++ {
			dx := bx0 + (6.5+float64(i)*6.5)*u
			pulse := 0.5 + 0.5*math.Sin(t*10+float64(i)*1.6+seed)
			c.fillCircle(dx, by0+8.2*u-pulse*u, (1.2+0.6*pulse)*u, colInk, 0.85)
		}
	}
}
