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
	case "gemini":
		return rgb(67, 134, 255), rgb(245, 77, 81)
	case "cursor":
		return rgb(112, 122, 134), rgb(215, 219, 224)
	case "opencode":
		return rgb(123, 118, 112), rgb(224, 218, 210)
	case "copilot":
		return rgb(100, 123, 152), rgb(199, 211, 231)
	case "qwen":
		return rgb(110, 75, 244), rgb(199, 185, 255)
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
		for i, id := range catalogOrder {
			if id == agent {
				// Offset the extra cast between the original five beats.
				return 0.98 + 1.31*float64(i-len(AgentOrder))
			}
		}
		return 0.9
	}
}

// botAnim carries the per-mark animation inputs beyond time and status.
type botAnim struct {
	theme    *hudPalette
	tracking bool
	talking  bool
	action   string
	pose     idlePose
	greeting greetingPose
	// Fraction of an ongoing idle gesture retained while the gaze fades in.
	idleBlend float64
	// Gaze is relative to the mark in screen axes, each in [-1, 1].
	lookX, lookY                       float64
	hovered, dragging, sleeping, still bool
	// Fractional eye height change and message emphasis for this frame.
	eyeOpen, attention float64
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
	// receiver nods with an expanding ring when the bubble lands. P is the
	// parent flight's progress in 0..1.
	flight flightGaze
	sendOn bool
	sendP  float64
	recvOn bool
	recvP  float64
}

// A response changes the face and posture only, never the role's status.
type greetingPose struct {
	lift, wink, nod float64
	turn, x, y      float64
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

// A gesture is sampled from the scene clock. No timers, random state or
// frame history are needed when rendering resumes after a long pause.
type idleGesture struct {
	dx, dy       float64 // in 72-unit character coordinates
	lookX, lookY float64
	eyeOpen      float64
	pose         idlePose
}

// Shape changes are local to the head. No extra canvas, hit area or timer.
type idlePose struct {
	flex, tilt, wink float64
	bars             [5]float64
}

// idleBeat eases from zero to one at center, then back to zero.
func idleBeat(phase, center, width float64) float64 {
	q := math.Abs(phase-center) / width
	if q >= 1 {
		return 0
	}
	return 1 - q*q*(3-2*q)
}

func botGesture(agent string, t, seed float64) idleGesture {
	return idleActionGesture(agent, actionDefault, t, seed)
}

func idleActionGesture(agent, action string, t, seed float64) idleGesture {
	if action == actionCalm {
		return idleGesture{}
	}
	// Stagger the first glances, then drift apart over successive cycles.
	elapsed := t - 1 - 1.6*seed
	if elapsed < 0 {
		return idleGesture{}
	}
	phase := math.Mod(elapsed, 10+0.63*seed)
	if phase >= 2.4 {
		return idleGesture{}
	}
	if action == actionAlt {
		return alternateGesture(agent, phase)
	}
	switch agent {
	case "claude": // Curious double take. Eyes lead the head.
		peek := idleBeat(phase, 0.65, 0.65) + 0.6*idleBeat(phase, 1.55, 0.55)
		lift := idleBeat(phase, 0.91, 0.9)
		return idleGesture{dx: 1.6 * lift, dy: -2 * lift, lookX: 0.85 * peek, lookY: -0.7 * peek, eyeOpen: 0.24 * peek,
			pose: idlePose{flex: peek, tilt: 0.11 * lift}}
	case "codex": // Scan a line, then nod.
		scan := idleBeat(phase, 0.5, 0.5) - idleBeat(phase, 1.28, 0.72)
		nod := idleBeat(phase, 1.68, 0.64)
		return idleGesture{dy: 2.3 * nod, lookX: -0.9 * scan, lookY: 0.55 * nod, eyeOpen: -0.32 * nod,
			pose: idlePose{flex: nod, tilt: -0.19 * scan}}
	case "zcode": // A sideways squint along the diagonal.
		lean := idleBeat(phase, 1, 1)
		return idleGesture{dx: -2.6 * lean, dy: 1.2 * lean, lookX: -lean, lookY: 0.8 * lean, eyeOpen: -0.45 * lean,
			pose: idlePose{tilt: -0.15 * lean}}
	case "minimax-code": // A two-beat bounce, softer on the return.
		beat := idleBeat(phase, 0.48, 0.48) + 0.65*idleBeat(phase, 1.34, 0.48)
		spring := idleBeat(phase, 0.95, 0.36)
		return idleGesture{dy: -3.6 * beat, lookY: -0.8 * beat, eyeOpen: 0.28 * beat,
			pose: idlePose{flex: spring, bars: [5]float64{4 * beat, -2 * beat, -5 * beat, -2 * beat, 4 * beat}}}
	case "deepseek": // Surface slowly, then drift back down.
		rise := idleBeat(phase, 1.2, 1.2)
		return idleGesture{dx: -2.4 * rise, dy: -3 * rise, lookX: -0.8 * rise, lookY: -rise, eyeOpen: -0.2 * rise,
			pose: idlePose{tilt: 0.20*idleBeat(phase, 0.85, 0.85) - 0.09*idleBeat(phase, 1.8, 0.6)}}
	}
	return monitorGesture(agent, phase, false)
}

// botBob is the vertical offset (in CSS pixels) of the mascot at time t.
// Idle/done icons float gently, working and waiting icons bob faster, a
// talking icon adds a quick excited bounce and the click reaction hops once
// per wave slot.
func botBob(status model.Status, t, seed, react float64, talking bool, u float64) float64 {
	if react >= 0 {
		return -math.Sin(math.Pi*react)*4.8*u + math.Sin(2*math.Pi*react)*0.7*u
	}
	amp, period := 1.7, 3.0+0.16*seed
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
	wave := math.Sin(t*2*math.Pi/period + seed)
	bob := wave * amp * u
	if status == model.StatusDone {
		// A short celebratory hop at the top of each slow float.
		lift := math.Max(0, -wave)
		bob -= 3.2 * lift * lift * lift * lift * u
	}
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
	if anim.still {
		// Freeze both the local clock and independently timed interactions.
		t = 0
		anim = botAnim{theme: anim.theme, still: true, sleeping: anim.sleeping, talking: anim.talking || anim.sendOn || anim.recvOn}
	}
	react := anim.reaction()
	anim.sleeping = anim.sleeping && (status == model.StatusIdle || status == model.StatusDone) &&
		!anim.hovered && !anim.dragging && !anim.talking && !anim.sendOn && !anim.recvOn && react < 0
	if status != model.StatusIdle || anim.action == actionCalm || anim.sleeping || anim.dragging ||
		anim.talking || anim.sendOn || anim.recvOn || react >= 0 {
		anim.greeting = greetingPose{}
	}
	bx, by := cx, cy
	tug, landing := anim.sendTug(), anim.recvLanding()
	pull, catch, nod := 0.0, 0.0, 0.0
	if tug >= 0 {
		pull = math.Sin(math.Pi * tug)
	}
	if landing >= 0 {
		catch = idleBeat(landing, 0.23, 0.23)
		nod = idleBeat(landing, 0.63, 0.37)
	}
	// Hold off idle gestures through the transition from lift to nod.
	anim.attention = math.Max(anim.flight.weight, math.Max(pull, idleBeat(landing, 0.5, 0.5)))
	switch {
	case anim.still:
		// Keep the neutral pose and the status artwork.
	case anim.sleeping:
		by += (2 + math.Sin(t*2*math.Pi/4+seed)) * u
	case anim.dragging:
		sway := math.Sin(t*2*math.Pi/0.75 + seed)
		bx += 3.2 * sway * u
		by += (1.5 - 1.8*sway*sway) * u
	default:
		by += botBob(status, t, seed, react, anim.talking, u)
		// Keep fine movements near the nose legible, easing into the limit
		// on diagonals where both pointer components may be saturated.
		d := anim.lookX*anim.lookX + anim.lookY*anim.lookY
		blend := 1.0
		if d > 0 || anim.hovered {
			blend = anim.idleBlend
			gain := 1.5 / (1 + 0.5*d)
			if anim.tracking {
				gain = 1
			}
			anim.lookX *= gain
			anim.lookY *= gain
			if !anim.tracking {
				bx += 1.3 * anim.lookX * u
				by += 0.85 * anim.lookY * u
			}
		}
		if blend > 0 && status == model.StatusIdle && react < 0 && !anim.talking {
			g := idleActionGesture(agent, anim.action, t, seed)
			rest := blend * (1 - anim.attention)
			anim.pose = g.pose
			if rest < 1 {
				anim.pose.flex *= rest
				anim.pose.tilt *= rest
				anim.pose.wink *= rest
				for i := range anim.pose.bars {
					anim.pose.bars[i] *= rest
				}
			}
			bx += g.dx * rest * u
			by += g.dy * rest * u
			if !anim.tracking {
				anim.lookX += g.lookX * rest
				anim.lookY += g.lookY * rest
			}
			anim.eyeOpen = g.eyeOpen * rest
		}
		if anim.hovered {
			by -= 3 * u
		}
		if p := anim.greeting; p != (greetingPose{}) {
			// Ease away from pointer tracking, then turn back to the cursor.
			// A tiny follow-through from the body keeps the two gazes readable at 32 px.
			anim.lookX = anim.lookX*(1-p.turn) + p.x
			anim.lookY = anim.lookY*(1-p.turn) + p.y
			anim.eyeOpen += 0.28*p.lift - 0.44*p.nod
			bx += 1.6 * p.x * u
			by += (1.4*p.y - 4.5*p.lift + 3*p.nod) * u
			anim.pose.tilt += 0.14*p.x - 0.12*p.lift
			anim.pose.wink = p.wink
			switch agent {
			case "claude":
				anim.pose.flex += 0.70 * p.lift
			case "codex":
				anim.pose.flex += 0.7 * p.nod
			case "zcode":
				anim.pose.flex += 0.44 * p.nod
			case "minimax-code":
				anim.pose.bars = [5]float64{-4 * p.lift, -2 * p.lift, 2 * p.lift, 0, -3 * p.lift}
			case "deepseek":
				anim.pose.flex -= 0.6 * p.lift
			}
		}
		if status == model.StatusError && react < 0 {
			// Shake twice, then rest between alerts.
			q := math.Mod(t+seed, 2.8) / 0.6
			if q < 1 {
				bx += 3 * math.Sin(4*math.Pi*q) * math.Sin(math.Pi*q) * u
			}
		}
	}
	// Follow the bubble with the eyes and a smaller head turn. A short lift
	// precedes the nod, with the eyes dipping as the bubble disappears.
	if anim.attention > 0 && !anim.dragging && react < 0 {
		g := anim.flight
		anim.lookX += (g.x - anim.lookX) * g.weight
		anim.lookY += (g.y - anim.lookY) * g.weight
		anim.lookY += (1 - anim.lookY) * nod
		bx += 2.5 * g.x * g.weight * u
		by += (1.5*g.y*g.weight - pull*4.2 - catch*2.2 + nod*5.5) * u
		if status == model.StatusIdle || status == model.StatusWorking {
			anim.eyeOpen += 0.16*catch - 0.52*nod
		}
	}

	if status == model.StatusWaitingApproval {
		// Amber ring breathes slowly by scaling its radius around the icon.
		pulse := 0.5 + 0.5*math.Sin(t*2*math.Pi/1.45+seed)
		r := size * 0.50 * (1 + 0.035*pulse)
		c.strokeArc(bx, by, r, size*0.045, -math.Pi, math.Pi, colAmber, 0.95)
	}

	if landing >= 0 && status != model.StatusWaitingApproval && status != model.StatusError {
		// Expanding agent-colored ring around the receiver icon.
		r := size * (0.45 + 0.16*landing)
		c.strokeArc(bx, by, r, size*0.055*(1-0.4*landing), -math.Pi, math.Pi, main, (1-landing)*0.85)
	}

	drawCharacter(c, agent, status, bx, by, u, t, seed, react, anim)

	// Work indicators are foreground marks. A square head covers the
	// middle dot at the low point of its pulse when painted on top.
	if status == model.StatusWorking {
		// Three thinking dots on the upper-left arc pulse in sequence.
		for i, ang := range []float64{-2.55, -2.25, -1.95} {
			pulse := 0.5
			if !anim.still {
				pulse += 0.5 * math.Sin(t*2*math.Pi*1.5-float64(i)*1.6)
			}
			r := size * (0.036 + 0.034*pulse)
			orbit := size * (0.465 + 0.075*pulse)
			ink, border := main, 0.0
			if agent == "opencode" {
				// Clear the square corner and separate the pulse from both
				// the pale rim and the dark face, including at minimum scale.
				orbit += .035 * size
				ink = rgb(135, 209, 255)
				r = math.Max(r, 1.05)
				border = math.Max(.75, .020*size)
			}
			x, y := bx+math.Cos(ang)*orbit, by+math.Sin(ang)*orbit
			if border > 0 {
				c.fillCircle(x, y, r+border, colInk, 1)
			}
			c.fillCircle(x, y, r, ink, 0.95)
		}
	}

	if anim.sleeping {
		// Float a small z opposite the status badge.
		x, y := bx-32*u, by-(32+2*math.Sin(t*2*math.Pi/3+seed))*u
		d := 11 * u
		if agent == "zcode" {
			// The wide top bar reaches into the normal sleep marker.
			x, y, d = bx-36*u, y-3*u, 8*u
		}
		c.strokeSegment(x, y, x+d, y, 3.5*u, colMuted, 1)
		c.strokeSegment(x+d, y, x, y+d, 3.5*u, colMuted, 1)
		c.strokeSegment(x, y+d, x+d, y+d, 3.5*u, colMuted, 1)
	}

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
		tail := 0.14
		switch status {
		case model.StatusWaitingApproval, model.StatusError, model.StatusDone:
			// Leave the upper right corner clear for the badge.
			bx0, tail = bx-8*u-bw, 0.60
		}
		c.fillRoundRect(bx0+bw*tail, by0+bh*0.82, 7*u, 7*u, 2.5*u, colWhite, 1)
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
