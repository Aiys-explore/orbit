package hud

import "math"

// color is a straight (non-premultiplied) RGB color with channels in 0..255.
type color struct {
	r, g, b float64
}

func rgb(r, g, b uint8) color { return color{float64(r), float64(g), float64(b)} }

type gradStop struct {
	pos float64
	col color
	a   float64
}

func sampleStops(stops []gradStop, t float64) (color, float64) {
	if len(stops) == 0 {
		return color{}, 0
	}
	if t <= stops[0].pos {
		return stops[0].col, stops[0].a
	}
	for i := 1; i < len(stops); i++ {
		if t <= stops[i].pos {
			a, b := stops[i-1], stops[i]
			span := b.pos - a.pos
			f := 0.0
			if span > 1e-9 {
				f = (t - a.pos) / span
			}
			return color{
				r: a.col.r + (b.col.r-a.col.r)*f,
				g: a.col.g + (b.col.g-a.col.g)*f,
				b: a.col.b + (b.col.b-a.col.b)*f,
			}, a.a + (b.a-a.a)*f
		}
	}
	last := stops[len(stops)-1]
	return last.col, last.a
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// canvas is a premultiplied 0xAARRGGBB pixel buffer that maps directly onto a
// top-down 32bpp Windows DIB section.
type canvas struct {
	w, h int
	pix  []uint32
	// Reused only within one drawScene, never shared across windows.
	iconBackdrop []uint32
	avatar       *canvas
}

func newCanvas(w, h int) *canvas {
	return &canvas{w: w, h: h, pix: make([]uint32, w*h)}
}

func (c *canvas) clear() {
	for i := range c.pix {
		c.pix[i] = 0
	}
}

func packPixel(a, r, g, b float64) uint32 {
	if a < 0 {
		a = 0
	} else if a > 1 {
		a = 1
	}
	maxC := a * 255
	if r < 0 {
		r = 0
	} else if r > maxC {
		r = maxC
	}
	if g < 0 {
		g = 0
	} else if g > maxC {
		g = maxC
	}
	if b < 0 {
		b = 0
	} else if b > maxC {
		b = maxC
	}
	return uint32(a*255+0.5)<<24 | uint32(r+0.5)<<16 | uint32(g+0.5)<<8 | uint32(b+0.5)
}

// blendAt composites a straight color with alpha a over a premultiplied pixel.
func (c *canvas) blendAt(x, y int, col color, a float64) {
	if a <= 0 {
		return
	}
	if a > 1 {
		a = 1
	}
	i := y*c.w + x
	dst := c.pix[i]
	da := float64(dst>>24) / 255
	inv := 1 - a
	oa := a + da*inv
	or := col.r*a + float64((dst>>16)&0xff)*inv
	og := col.g*a + float64((dst>>8)&0xff)*inv
	ob := col.b*a + float64(dst&0xff)*inv
	c.pix[i] = packPixel(oa, or, og, ob)
}

func (c *canvas) blend(x, y int, col color, a float64) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	c.blendAt(x, y, col, a)
}

func (c *canvas) bounds(x0, y0, x1, y1 float64) (int, int, int, int) {
	return clampInt(int(math.Floor(x0)), 0, c.w),
		clampInt(int(math.Floor(y0)), 0, c.h),
		clampInt(int(math.Ceil(x1)), 0, c.w),
		clampInt(int(math.Ceil(y1)), 0, c.h)
}

func sdfRoundRect(px, py, x, y, w, h, r float64) float64 {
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

func (c *canvas) fillRoundRect(x, y, w, h, r float64, col color, alpha float64) {
	if w <= 0 || h <= 0 || alpha <= 0 {
		return
	}
	x0, y0, x1, y1 := c.bounds(x-1, y-1, x+w+1, y+h+1)
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			d := sdfRoundRect(float64(px)+0.5, fy, x, y, w, h, r)
			cov := clamp01(0.5 - d)
			if cov > 0 {
				c.blendAt(px, py, col, cov*alpha)
			}
		}
	}
}

// fillRoundRectGrad fills a rounded rectangle with a linear gradient. axis 0
// runs left to right, axis 1 runs top to bottom.
func (c *canvas) fillRoundRectGrad(x, y, w, h, r float64, stops []gradStop, axis int, alpha float64) {
	if w <= 0 || h <= 0 || alpha <= 0 || len(stops) == 0 {
		return
	}
	x0, y0, x1, y1 := c.bounds(x-1, y-1, x+w+1, y+h+1)
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			fx := float64(px) + 0.5
			d := sdfRoundRect(fx, fy, x, y, w, h, r)
			cov := clamp01(0.5 - d)
			if cov <= 0 {
				continue
			}
			t := 0.0
			if axis == 1 {
				t = (fy - y) / h
			} else {
				t = (fx - x) / w
			}
			col, sa := sampleStops(stops, t)
			c.blendAt(px, py, col, cov*sa*alpha)
		}
	}
}

// strokeRoundRectGrad draws an inner border of thickness thick.
func (c *canvas) strokeRoundRectGrad(x, y, w, h, r, thick float64, stops []gradStop, axis int, alpha float64) {
	if w <= 0 || h <= 0 || thick <= 0 || alpha <= 0 || len(stops) == 0 {
		return
	}
	x0, y0, x1, y1 := c.bounds(x-1, y-1, x+w+1, y+h+1)
	half := thick / 2
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			fx := float64(px) + 0.5
			d := sdfRoundRect(fx, fy, x, y, w, h, r)
			if d > 0.5 {
				continue
			}
			band := math.Abs(d+half) - half
			cov := clamp01(0.5 - band)
			if cov <= 0 {
				continue
			}
			t := 0.0
			if axis == 1 {
				t = (fy - y) / h
			} else {
				t = (fx - x) / w
			}
			col, sa := sampleStops(stops, t)
			c.blendAt(px, py, col, cov*sa*alpha)
		}
	}
}

// glowRoundRect paints a soft outer glow that fades out over spread pixels.
func (c *canvas) glowRoundRect(x, y, w, h, r, spread float64, stops []gradStop, axis int, alpha float64) {
	if w <= 0 || h <= 0 || spread <= 0 || alpha <= 0 || len(stops) == 0 {
		return
	}
	x0, y0, x1, y1 := c.bounds(x-spread-1, y-spread-1, x+w+spread+1, y+h+spread+1)
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			fx := float64(px) + 0.5
			d := sdfRoundRect(fx, fy, x, y, w, h, r)
			if d >= spread {
				continue
			}
			fall := 1.0
			if d > 0 {
				f := 1 - d/spread
				fall = f * f
			}
			t := 0.0
			if axis == 1 {
				t = (fy - y) / h
			} else {
				t = (fx - x) / w
			}
			col, sa := sampleStops(stops, t)
			c.blendAt(px, py, col, fall*sa*alpha)
		}
	}
}

// strokeRoundRect draws a solid inner border of thickness thick.
func (c *canvas) strokeRoundRect(x, y, w, h, r, thick float64, col color, alpha float64) {
	c.strokeRoundRectGrad(x, y, w, h, r, thick, []gradStop{{0, col, 1}}, 0, alpha)
}

// fillDots paints a small halftone dot grid inside a box.
func (c *canvas) fillDots(x, y, w, h, radius, step float64, col color, alpha float64) {
	if radius <= 0 || step <= 0 || alpha <= 0 || w <= 0 || h <= 0 {
		return
	}
	for dy := 0.0; dy <= h; dy += step {
		for dx := 0.0; dx <= w; dx += step {
			c.fillCircle(x+dx, y+dy, radius, col, alpha)
		}
	}
}

func (c *canvas) fillCircle(cx, cy, r float64, col color, alpha float64) {
	if r <= 0 || alpha <= 0 {
		return
	}
	x0, y0, x1, y1 := c.bounds(cx-r-1, cy-r-1, cx+r+1, cy+r+1)
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			d := math.Hypot(float64(px)+0.5-cx, fy-cy) - r
			cov := clamp01(0.5 - d)
			if cov > 0 {
				c.blendAt(px, py, col, cov*alpha)
			}
		}
	}
}

func (c *canvas) glowCircle(cx, cy, r, spread float64, col color, alpha float64) {
	if spread <= 0 || alpha <= 0 {
		return
	}
	outer := r + spread
	x0, y0, x1, y1 := c.bounds(cx-outer-1, cy-outer-1, cx+outer+1, cy+outer+1)
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			d := math.Hypot(float64(px)+0.5-cx, fy-cy) - r
			if d >= spread {
				continue
			}
			fall := 1.0
			if d > 0 {
				f := 1 - d/spread
				fall = f * f
			}
			c.blendAt(px, py, col, fall*alpha)
		}
	}
}

// fillRoundRectRot draws a rounded rectangle rotated clockwise by angle radians.
func (c *canvas) fillRoundRectRot(cx, cy, w, h, r, angle float64, col color, alpha float64) {
	if w <= 0 || h <= 0 || alpha <= 0 {
		return
	}
	cos, sin := math.Cos(angle), math.Sin(angle)
	radius := math.Hypot(w, h)/2 + 1
	x0, y0, x1, y1 := c.bounds(cx-radius, cy-radius, cx+radius, cy+radius)
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			dx, dy := float64(px)+0.5-cx, fy-cy
			lx := dx*cos + dy*sin
			ly := -dx*sin + dy*cos
			d := sdfRoundRect(lx, ly, -w/2, -h/2, w, h, r)
			cov := clamp01(0.5 - d)
			if cov > 0 {
				c.blendAt(px, py, col, cov*alpha)
			}
		}
	}
}

// sweepRoundRect paints a soft moving light band clipped to a rounded rect.
func (c *canvas) sweepRoundRect(x, y, w, h, r, center, halfWidth float64, axis int, col color, alpha float64) {
	if halfWidth <= 0 || alpha <= 0 {
		return
	}
	x0, y0, x1, y1 := c.bounds(x-1, y-1, x+w+1, y+h+1)
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			fx := float64(px) + 0.5
			pos := fx
			if axis == 1 {
				pos = fy
			}
			dx := math.Abs(pos - center)
			if dx >= halfWidth {
				continue
			}
			cov := clamp01(0.5 - sdfRoundRect(fx, fy, x, y, w, h, r))
			if cov <= 0 {
				continue
			}
			band := math.Cos(dx / halfWidth * math.Pi / 2)
			c.blendAt(px, py, col, cov*band*band*alpha)
		}
	}
}

// strokeSegment draws a round-capped line.
func (c *canvas) strokeSegment(x1, y1, x2, y2, thick float64, col color, alpha float64) {
	if thick <= 0 || alpha <= 0 {
		return
	}
	half := thick / 2
	x0, y0, x1i, y1i := c.bounds(
		math.Min(x1, x2)-half-1, math.Min(y1, y2)-half-1,
		math.Max(x1, x2)+half+1, math.Max(y1, y2)+half+1)
	vx, vy := x2-x1, y2-y1
	l2 := vx*vx + vy*vy
	for py := y0; py < y1i; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1i; px++ {
			fx := float64(px) + 0.5
			t := 0.0
			if l2 > 1e-9 {
				t = clamp01(((fx-x1)*vx + (fy-y1)*vy) / l2)
			}
			d := math.Hypot(fx-(x1+vx*t), fy-(y1+vy*t)) - half
			cov := clamp01(0.5 - d)
			if cov > 0 {
				c.blendAt(px, py, col, cov*alpha)
			}
		}
	}
}

// strokeArc draws a round-capped arc between angles a0 and a1 (radians,
// screen coordinates where positive angles turn downward).
func (c *canvas) strokeArc(cx, cy, r, thick, a0, a1 float64, col color, alpha float64) {
	if r <= 0 || thick <= 0 || alpha <= 0 || a1 <= a0 {
		return
	}
	half := thick / 2
	outer := r + half + 1
	x0, y0, x1, y1 := c.bounds(cx-outer, cy-outer, cx+outer, cy+outer)
	ex0, ey0 := cx+r*math.Cos(a0), cy+r*math.Sin(a0)
	ex1, ey1 := cx+r*math.Cos(a1), cy+r*math.Sin(a1)
	for py := y0; py < y1; py++ {
		fy := float64(py) + 0.5
		for px := x0; px < x1; px++ {
			fx := float64(px) + 0.5
			dx, dy := fx-cx, fy-cy
			dist := math.Hypot(dx, dy)
			th := math.Atan2(dy, dx)
			var d float64
			if th >= a0 && th <= a1 {
				d = math.Abs(dist-r) - half
			} else {
				d = math.Min(math.Hypot(fx-ex0, fy-ey0), math.Hypot(fx-ex1, fy-ey1)) - half
			}
			cov := clamp01(0.5 - d)
			if cov > 0 {
				c.blendAt(px, py, col, cov*alpha)
			}
		}
	}
}

// bitmapMask holds coverage values (0..255) for a cached text glyph mask.
type bitmapMask struct {
	w, h int
	a    []uint8
}

func (c *canvas) drawMask(x, y int, m *bitmapMask, col color, alpha float64) {
	if m == nil || alpha <= 0 {
		return
	}
	for my := 0; my < m.h; my++ {
		py := y + my
		if py < 0 || py >= c.h {
			continue
		}
		row := my * m.w
		for mx := 0; mx < m.w; mx++ {
			cov := m.a[row+mx]
			if cov == 0 {
				continue
			}
			px := x + mx
			if px < 0 || px >= c.w {
				continue
			}
			c.blendAt(px, py, col, float64(cov)/255*alpha)
		}
	}
}
