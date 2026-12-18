package brand

import "math"

// Orbit mark geometry. Everything is expressed in a 64x64 design grid with
// the origin at the top-left; the mark is a transparent-background orbit ring
// with a satellite dot and a pulse waveform running through it.
const (
	MarkGrid    = 64.0
	MarkCenter  = 32.0
	MarkRingRX  = 26.0
	MarkRingRY  = 14.0
	MarkRingRot = -24 * math.Pi / 180 // radians, screen coordinates (y down)
	MarkRingGap = 0.62                // gap half-angle around the satellite
	MarkRingW   = 3.8
	MarkPulseW  = 4.0
	MarkDotR    = 4.8
)

// MarkPoint is one point in the 64x64 mark grid.
type MarkPoint struct {
	X, Y float64
}

// MarkPulse is the heartbeat-like waveform polyline in the 64x64 mark grid.
var MarkPulse = []MarkPoint{
	{18.0, 32.0},
	{22.8, 32.0},
	{26.0, 37.4},
	{29.8, 24.6},
	{34.2, 40.0},
	{38.2, 24.0},
	{41.8, 32.0},
	{46.0, 32.0},
}

func markEllipsePoint(theta float64) MarkPoint {
	lx := MarkRingRX * math.Cos(theta)
	ly := MarkRingRY * math.Sin(theta)
	c, s := math.Cos(MarkRingRot), math.Sin(MarkRingRot)
	return MarkPoint{
		X: MarkCenter + lx*c - ly*s,
		Y: MarkCenter + lx*s + ly*c,
	}
}

// MarkRingArc returns the orbit ring polyline with the satellite gap removed.
func MarkRingArc() []MarkPoint {
	const steps = 96
	pts := make([]MarkPoint, 0, steps+1)
	a0 := MarkRingGap
	a1 := 2*math.Pi - MarkRingGap
	for i := 0; i <= steps; i++ {
		theta := a0 + (a1-a0)*float64(i)/float64(steps)
		pts = append(pts, markEllipsePoint(theta))
	}
	return pts
}

// MarkSatellite returns the center and radius of the orbiting dot that sits
// in the ring gap.
func MarkSatellite() (cx, cy, r float64) {
	p := markEllipsePoint(0)
	return p.X, p.Y, MarkDotR
}

type markSeg struct{ x1, y1, x2, y2 float64 }

var (
	markRingSegs                      = markSegments(MarkRingArc())
	markPulseSegs                     = markSegments(MarkPulse)
	markDotX, markDotY, markDotRadius = MarkSatellite()
)

func markSegments(pts []MarkPoint) []markSeg {
	segs := make([]markSeg, 0, len(pts)-1)
	for i := 0; i+1 < len(pts); i++ {
		segs = append(segs, markSeg{pts[i].X, pts[i].Y, pts[i+1].X, pts[i+1].Y})
	}
	return segs
}

func minSegDist2(segs []markSeg, px, py float64) float64 {
	best := math.MaxFloat64
	for _, s := range segs {
		vx, vy := s.x2-s.x1, s.y2-s.y1
		wx, wy := px-s.x1, py-s.y1
		l2 := vx*vx + vy*vy
		t := 0.0
		if l2 > 1e-12 {
			t = (wx*vx + wy*vy) / l2
			if t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
		}
		dx, dy := wx-vx*t, wy-vy*t
		if d2 := dx*dx + dy*dy; d2 < best {
			best = d2
		}
	}
	return best
}

// MarkSDF returns the signed distance (in 64x64 grid units, negative inside)
// to the Orbit mark. Callers turn it into pixel coverage with the target pixel
// scale: cov = clamp(0.5 - sdf*scale).
func MarkSDF(x, y float64) float64 {
	if x < 2 || x > 62 || y < 10 || y > 54 {
		return 16
	}
	ring := math.Sqrt(minSegDist2(markRingSegs, x, y)) - MarkRingW/2
	pulse := math.Sqrt(minSegDist2(markPulseSegs, x, y)) - MarkPulseW/2
	dot := math.Hypot(x-markDotX, y-markDotY) - markDotRadius
	d := ring
	if pulse < d {
		d = pulse
	}
	if dot < d {
		d = dot
	}
	return d
}
