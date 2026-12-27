package hud

import "math"

// A closed envelope stays on the opposite side of the slot from flights.
// Anchor it to the slot so a sleeping recipient can keep sleeping. Reuse the
// idle clock without requesting faster frames or waking a quiet dock.
func drawQueuedMail(c *canvas, x, y, s, t float64, horizontal, moving bool) {
	pulse := 0.0
	if moving {
		pulse = 0.5 - 0.5*math.Cos(2*math.Pi*t/3)
	}
	if horizontal {
		x += 3 * s
		y += (19.25 - pulse) * s
	} else {
		x -= 17.5 * s
		y += (8.5 - 1.25*pulse) * s
	}
	ink, paper := rgb(66, 42, 20), rgb(255, 209, 88)
	if pulse > 0 {
		r := (0.8 + pulse) * s
		c.fillRoundRect(x-6.5*s-r, y-4.5*s-r, 13*s+2*r, 9*s+2*r, 2*s+r, colAmber, 0.34*pulse)
	}
	// Pale keyline for dark or transparent docks, dark fold for light ones.
	c.fillRoundRect(x-7*s, y-5*s, 14*s, 10*s, 2.3*s, colWhite, 0.95)
	c.fillRoundRect(x-6.5*s, y-4.5*s, 13*s, 9*s, 1.9*s, ink, 1)
	c.fillRoundRect(x-5.25*s, y-3.25*s, 10.5*s, 6.5*s, 0.8*s, paper, 1)
	thick := math.Max(1, 1.25*s)
	c.strokeSegment(x-5.5*s, y-3*s, x, y+0.65*s, thick, ink, 1)
	c.strokeSegment(x+5.5*s, y-3*s, x, y+0.65*s, thick, ink, 1)
}

// Use the current layout, including reordering and hidden roles. A missing
// endpoint must not cause a lone reaction on the other side.
func (sc *scene) visibleFlight() (sceneFlight, [2]float64, [2]float64) {
	for _, f := range sc.flights {
		if f.from == f.to || f.from == "" || f.to == "" || f.p < 0 || f.p >= 1 {
			continue
		}
		from, to := -1, -1
		for i, m := range sc.lay.marks {
			switch m.Agent {
			case f.from:
				from = i
			case f.to:
				to = i
			}
		}
		if from >= 0 && to >= 0 {
			ax, ay := sc.lay.markCenter(from)
			bx, by := sc.lay.markCenter(to)
			return f, [2]float64{ax, ay}, [2]float64{bx, by}
		}
	}
	return sceneFlight{}, [2]float64{}, [2]float64{}
}

func flightPalette(agent string) charPalette {
	if agent == "gemini" {
		return charPalette{main: rgb(67, 134, 255), soft: rgb(206, 225, 255), deep: rgb(44, 91, 215)}
	}
	return charPaletteFor(agent)
}

type flightPose struct {
	x, y, vx, vy              float64
	scale, alpha, tilt, trail float64
}

// Lift from the rim before travelling along the row. Keep a fixed clearance
// from intervening faces even on a ten-slot trip. Vertical docks use the
// right margin. Distances along the row are measured from the sender.
func sampleFlight(a, b [2]float64, p float64, horizontal bool, s float64) flightPose {
	dx, dy := b[0]-a[0], b[1]-a[1]
	length := math.Hypot(dx, dy)
	if length == 0 {
		return flightPose{}
	}
	f := flightPose{vx: dx / length, vy: dy / length, alpha: 1}
	inset := math.Min(7*s, length*0.18)
	var along, outward float64
	switch {
	case p < flightPullEnd:
		q := clamp01(p / flightPullEnd)
		lift := 1 - (1-q)*(1-q)
		along, outward = inset*lift, (14.5+6.5*lift)*s
		f.scale = 0.26 + 0.52*lift + 0.08*math.Sin(math.Pi*q)
		f.alpha = clamp01(4 * q)
	case p < flightDeliverStart:
		q := (p - flightPullEnd) / (flightDeliverStart - flightPullEnd)
		f.trail = math.Sin(math.Pi * q)
		along = inset + (length-2*inset)*q*q*(3-2*q)
		outward = (21 + 1.5*f.trail) * s
		f.scale = 0.78 + 0.04*f.trail
		f.tilt = -0.16 * (f.vx + f.vy) * math.Sin(2*math.Pi*q)
	default:
		q := clamp01((p - flightDeliverStart) / (1 - flightDeliverStart))
		land := clamp01(q / 0.62)
		land *= land
		along, outward = length-inset*(1-land), (21-6.5*land)*s
		f.scale = 0.78 - 0.52*land
		f.alpha = 1 - land
	}
	f.x, f.y = a[0]+along*f.vx, a[1]+along*f.vy
	if horizontal {
		f.y -= outward
	} else {
		// The bubble is wider than it is tall. Leave room for the
		// shadow at the outer edge of a right-docked canvas at 140%.
		f.x += outward - 1.6*s
	}
	return f
}

type flightGaze struct{ x, y, weight float64 }

func (f flightPose) gaze(x, y, p float64) flightGaze {
	dx, dy := f.x-x, f.y-y
	d := math.Hypot(dx, dy)
	if d == 0 {
		return flightGaze{}
	}
	// Blend back to pointer tracking as the recipient nods.
	w := clamp01(math.Min(p/0.14, (1-p)/0.17))
	return flightGaze{dx / d, dy / d, w * w * (3 - 2*w)}
}
