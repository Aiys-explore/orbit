package brand

import (
	"image/color"
	"math"
)

// Orbit mark geometry. Everything is expressed in a 64x64 design grid with
// the origin at the top-left; the mark is a blue chat-bubble buddy with two
// capsule eyes and a yellow new-message dot.
const (
	MarkGrid        = 64.0
	MarkBodyStrokeW = 4.0
	MarkDotCX       = 56.2
	MarkDotCY       = 10.6
	MarkDotR        = 4.6
	MarkDotStrokeW  = 3.2
)

// MarkBodyPath is the SVG path of the bubble body in the 64x64 grid. The
// rasterizer flattens these same curves, so PNG, ICO and SVG stay identical.
const MarkBodyPath = "M21.5 7.5 H42.5 C51.9 7.5 59 14.6 59 24 V30.5 C59 39.9 51.9 47 42.5 47 H27 L14.5 56.8 Q12.5 58.2 12.5 55.8 V43.7 C8.1 40.4 5 35.6 5 30.5 V24 C5 14.6 12.1 7.5 21.5 7.5 Z"

// MarkRect is a rounded rectangle in the 64x64 mark grid.
type MarkRect struct {
	X, Y, W, H, RX float64
}

// MarkEyes are the two vertical capsule eyes inside the bubble.
var MarkEyes = [2]MarkRect{
	{X: 22.4, Y: 22.2, W: 5.8, H: 10.6, RX: 2.9},
	{X: 35.4, Y: 22.2, W: 5.8, H: 10.6, RX: 2.9},
}

// MarkRGB is a straight 0..255 color used by the mark palette.
type MarkRGB struct{ R, G, B float64 }

// MarkPalette holds the three flat inks of the bubble-buddy mark.
type MarkPalette struct {
	Body, Ink, Dot MarkRGB
}

// DefaultMarkPalette is the Orbit app icon palette: Orbit blue bubble body,
// deep-blue ink outline and eyes, yellow new-message dot.
var DefaultMarkPalette = MarkPalette{
	Body: MarkRGB{R: 0x3a, G: 0xa5, B: 0xf2},
	Ink:  MarkRGB{R: 0x16, G: 0x29, B: 0x4a},
	Dot:  MarkRGB{R: 0xff, G: 0xd3, B: 0x5c},
}

// MarkPoint is one point in the 64x64 mark grid.
type MarkPoint struct {
	X, Y float64
}

func flattenCubic(p0, c1, c2, p3 MarkPoint, steps int) []MarkPoint {
	pts := make([]MarkPoint, 0, steps)
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		mt := 1 - t
		pts = append(pts, MarkPoint{
			X: mt*mt*mt*p0.X + 3*mt*mt*t*c1.X + 3*mt*t*t*c2.X + t*t*t*p3.X,
			Y: mt*mt*mt*p0.Y + 3*mt*mt*t*c1.Y + 3*mt*t*t*c2.Y + t*t*t*p3.Y,
		})
	}
	return pts
}

func flattenQuad(p0, c, p1 MarkPoint, steps int) []MarkPoint {
	pts := make([]MarkPoint, 0, steps)
	for i := 1; i <= steps; i++ {
		t := float64(i) / float64(steps)
		mt := 1 - t
		pts = append(pts, MarkPoint{
			X: mt*mt*p0.X + 2*mt*t*c.X + t*t*p1.X,
			Y: mt*mt*p0.Y + 2*mt*t*c.Y + t*t*p1.Y,
		})
	}
	return pts
}

// buildMarkBodyPoly flattens MarkBodyPath (minus the closing point) into a
// polygon matching the SVG curve.
func buildMarkBodyPoly() []MarkPoint {
	const steps = 14
	pts := make([]MarkPoint, 0, 80)
	add := func(p ...MarkPoint) { pts = append(pts, p...) }

	cur := MarkPoint{X: 21.5, Y: 7.5}
	add(cur, MarkPoint{X: 42.5, Y: 7.5})

	cur = MarkPoint{X: 42.5, Y: 7.5}
	add(flattenCubic(cur, MarkPoint{51.9, 7.5}, MarkPoint{59, 14.6}, MarkPoint{59, 24}, steps)...)
	add(MarkPoint{59, 30.5})

	cur = MarkPoint{X: 59, Y: 30.5}
	add(flattenCubic(cur, MarkPoint{59, 39.9}, MarkPoint{51.9, 47}, MarkPoint{42.5, 47}, steps)...)
	add(MarkPoint{27, 47}, MarkPoint{14.5, 56.8})

	cur = MarkPoint{X: 14.5, Y: 56.8}
	add(flattenQuad(cur, MarkPoint{12.5, 58.2}, MarkPoint{12.5, 55.8}, 6)...)
	add(MarkPoint{12.5, 43.7})

	cur = MarkPoint{X: 12.5, Y: 43.7}
	add(flattenCubic(cur, MarkPoint{8.1, 40.4}, MarkPoint{5, 35.6}, MarkPoint{5, 30.5}, steps)...)
	add(MarkPoint{5, 24})

	cur = MarkPoint{X: 5, Y: 24}
	add(flattenCubic(cur, MarkPoint{5, 14.6}, MarkPoint{12.1, 7.5}, MarkPoint{21.5, 7.5}, steps)...)

	// Drop the closing point when it repeats the start.
	last := pts[len(pts)-1]
	if math.Abs(last.X-pts[0].X) < 1e-9 && math.Abs(last.Y-pts[0].Y) < 1e-9 {
		pts = pts[:len(pts)-1]
	}
	return pts
}

var markBodyPoly = buildMarkBodyPoly()

// polygonSDF returns the signed distance (negative inside) from (x, y) to a
// simple polygon.
func polygonSDF(poly []MarkPoint, x, y float64) float64 {
	minD2 := math.MaxFloat64
	inside := false
	n := len(poly)
	for i := 0; i < n; i++ {
		a := poly[i]
		b := poly[(i+1)%n]
		vx, vy := b.X-a.X, b.Y-a.Y
		wx, wy := x-a.X, y-a.Y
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
		if d2 := dx*dx + dy*dy; d2 < minD2 {
			minD2 = d2
		}
		if (a.Y > y) != (b.Y > y) {
			if x < a.X+(y-a.Y)*(b.X-a.X)/(b.Y-a.Y) {
				inside = !inside
			}
		}
	}
	d := math.Sqrt(minD2)
	if inside {
		return -d
	}
	return d
}

func roundRectSDF(px, py, x, y, w, h, r float64) float64 {
	if r > w/2 {
		r = w / 2
	}
	if r > h/2 {
		r = h / 2
	}
	if r < 0 {
		r = 0
	}
	qx := math.Abs(px-(x+w/2)) - (w/2 - r)
	qy := math.Abs(py-(y+h/2)) - (h/2 - r)
	ax, ay := math.Max(qx, 0), math.Max(qy, 0)
	return math.Hypot(ax, ay) + math.Min(math.Max(qx, qy), 0) - r
}

func markEyesSDF(x, y float64) float64 {
	best := math.MaxFloat64
	for _, e := range MarkEyes {
		if d := roundRectSDF(x, y, e.X, e.Y, e.W, e.H, e.RX); d < best {
			best = d
		}
	}
	return best
}

func markClamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// MarkSample returns the straight-alpha color of the mark at grid point
// (x, y), rasterized at pxScale pixels per grid unit. Layers composite in
// the same order as the SVG: body ink stroke, body fill, capsule eyes, dot
// ink ring, dot fill.
func MarkSample(x, y, pxScale float64, pal MarkPalette) color.NRGBA {
	return sampleMark(x, y, pxScale, pal, true)
}

// MarkBodySample leaves the eyes to the animated HUD.
func MarkBodySample(x, y, pxScale float64, pal MarkPalette) color.NRGBA {
	return sampleMark(x, y, pxScale, pal, false)
}

func sampleMark(x, y, pxScale float64, pal MarkPalette, eyes bool) color.NRGBA {
	// Body stroke spans x 3..61, y 5.5..59; the dot stroke reaches x 62.4,
	// y 4.4. Reject everything outside that envelope.
	if x < 2 || x > 63 || y < 3 || y > 61 {
		return color.NRGBA{}
	}
	var pr, pg, pb, pa float64
	over := func(c MarkRGB, cov float64) {
		if cov <= 0 {
			return
		}
		if cov > 1 {
			cov = 1
		}
		inv := 1 - cov
		pr = c.R/255*cov + pr*inv
		pg = c.G/255*cov + pg*inv
		pb = c.B/255*cov + pb*inv
		pa = cov + pa*inv
	}
	covAt := func(sdf float64) float64 { return markClamp01(0.5 - sdf*pxScale) }

	body := polygonSDF(markBodyPoly, x, y)
	over(pal.Ink, covAt(body-MarkBodyStrokeW/2))
	over(pal.Body, covAt(body))
	if eyes {
		over(pal.Ink, covAt(markEyesSDF(x, y)))
	}

	dot := math.Hypot(x-MarkDotCX, y-MarkDotCY) - MarkDotR
	over(pal.Ink, covAt(dot-MarkDotStrokeW/2))
	over(pal.Dot, covAt(dot))

	if pa <= 0 {
		return color.NRGBA{}
	}
	return color.NRGBA{
		R: uint8(math.Round(pr / pa * 255)),
		G: uint8(math.Round(pg / pa * 255)),
		B: uint8(math.Round(pb / pa * 255)),
		A: uint8(math.Round(pa * 255)),
	}
}
