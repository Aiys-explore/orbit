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
	// pokeOn reports whether a capsule click reaction is playing and
	// pokeElapsed is how many seconds ago it started. The zero value keeps
	// the bot in its normal idle animation.
	pokeOn      bool
	pokeElapsed float64
	// index is the mark's slot in the capsule, used to stagger the reaction
	// wave. Slots before their stagger time hold the first reaction frame.
	index int
	// sendOn/sendP and recvOn/recvP drive the cross-agent message hand-off:
	// the sender tugs upward while its bubble is pulled out, and the
	// receiver hops with an expanding ring when the bubble lands. P is the
	// parent flight's progress in 0..1.
	sendOn bool
	sendP  float64
	recvOn bool
	recvP  float64
}

// sendTug returns the sender's pull-out progress in 0..1, or -1 when the
// flight is not in its pull-out stage.
func (a botAnim) sendTug() float64 {
	if !a.sendOn || a.sendP < 0 || a.sendP > flightPullEnd {
		return -1
	}
	return a.sendP / flightPullEnd
}

// recvLanding returns the receiver's landing progress in 0..1, or -1 when
// the flight is not in its delivery stage.
func (a botAnim) recvLanding() float64 {
	if !a.recvOn || a.recvP < flightDeliverStart || a.recvP > 1 {
		return -1
	}
	return (a.recvP - flightDeliverStart) / (1 - flightDeliverStart)
}

// reaction returns the click reaction progress in 0..1, or -1 when inactive.
// At elapsed 0 every slot reports 0 (happy eyes, anticipation pose) so the
// very first frame after a click already reacts on all icons; the hop then
// ripples slot by slot.
func (a botAnim) reaction() float64 {
	if !a.pokeOn {
		return -1
	}
	q := a.pokeElapsed - float64(a.index)*pokeReactStagger
	if q < 0 {
		q = 0
	}
	if q >= pokeReactDur {
		return -1
	}
	return q / pokeReactDur
}

// botBob is the vertical offset (in CSS pixels) of the mascot at time t.
// Idle/done icons float gently, working and waiting icons bob faster, a
// talking icon adds a quick excited bounce and the click reaction hops once
// per wave slot.
func botBob(status model.Status, t, seed, react float64, talking bool, u float64) float64 {
	if react >= 0 {
		return -math.Sin(math.Pi*react)*4.8*u + math.Sin(2*math.Pi*react)*0.7*u
	}
	amp, period := 2.6, 2.4
	switch status {
	case model.StatusWorking:
		amp, period = 3.0, 1.15
	case model.StatusWaitingApproval:
		amp, period = 3.0, 1.45
	case model.StatusError:
		amp, period = 1.4, 2.8
	case model.StatusDone:
		amp, period = 2.0, 2.8
	}
	bob := math.Sin(t*2*math.Pi/period+seed) * amp * u
	if talking {
		bob += math.Sin(t*2*math.Pi/0.42+seed) * 1.8 * u
	}
	return bob
}

// drawBot renders one flat, inked logo-head mascot in a size x size box
// centered at (cx, cy). t is the animation clock in seconds; status picks
// the ring, expression and badge, while time drives the light idle float,
// blinking eyes, pulsing work dots, breathing approval ring, talking bubble
// dots and the click reaction wave.
func drawBot(c *canvas, agent string, status model.Status, cx, cy, size, t float64, anim botAnim) {
	if size <= 2 {
		return
	}
	main, _ := agentPalette(agent)
	u := size / 72.0
	seed := agentSeed(agent)
	react := anim.reaction()
	bob := botBob(status, t, seed, react, anim.talking, u)
	// Sender tugs upward while the message is pulled out; receiver hops and
	// rings when the message lands.
	if q := anim.sendTug(); q >= 0 {
		bob -= math.Sin(math.Pi*q) * 4.2 * u
	}
	landing := anim.recvLanding()
	if landing >= 0 {
		bob -= math.Sin(math.Pi*landing) * 4.6 * u
	}
	bx, by := cx, cy+bob

	switch status {
	case model.StatusWaitingApproval:
		// Amber ring breathes slowly by scaling its radius around the icon.
		pulse := 0.5 + 0.5*math.Sin(t*2*math.Pi/1.45+seed)
		r := size * 0.50 * (1 + 0.035*pulse)
		c.strokeArc(bx, by, r, size*0.045, -math.Pi, math.Pi, colAmber, 0.95)
	case model.StatusWorking:
		// Three thinking dots on the upper-left arc pulse in sequence.
		for i, ang := range []float64{-2.55, -2.25, -1.95} {
			pulse := 0.5 + 0.5*math.Sin(t*2*math.Pi*1.5-float64(i)*1.05)
			r := size * (0.036 + 0.034*pulse)
			c.fillCircle(bx+math.Cos(ang)*size*0.50, by+math.Sin(ang)*size*0.50, r, main, 0.95)
		}
	}

	if landing >= 0 {
		// Expanding agent-colored ring around the receiver icon.
		r := size * (0.48 + 0.30*landing)
		c.strokeArc(bx, by, r, size*0.055*(1-0.4*landing), -math.Pi, math.Pi, main, (1-landing)*0.9)
	}

	drawCharacter(c, agent, status, bx, by, size, u, t, seed, react, anim.talking)

	if react >= 0 {
		// Two spark dots twinkle while the reaction wave is active.
		for i := 0; i < 2; i++ {
			ang := -math.Pi*0.78 + float64(i)*math.Pi*0.52
			rr := size * (0.52 + 0.025*math.Sin(math.Pi*react))
			tw := 0.5 + 0.5*math.Sin(t*2*math.Pi*4+float64(i)*2.2)
			c.fillCircle(bx+math.Cos(ang)*rr, by+math.Sin(ang)*rr, size*0.05*(0.75+0.4*tw), colYellow, 0.7+0.3*tw)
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
			// Typing-indicator dots bounce one after another.
			lift := math.Max(0, math.Sin(t*2*math.Pi*3.2-float64(i)*0.95)) * 1.7 * u
			c.fillCircle(dx, by0+8.2*u-lift, 1.7*u, colInk, 0.9)
		}
	}
}
