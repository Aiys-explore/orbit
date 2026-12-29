package hud

import "math"

var hoverLinks = [...]struct{ view, label string }{
	{"tasks", "协作"}, {"usage", "用量"}, {"extension", "扩展"}, {"appearance", "外观"},
}

// Keep text and controls readable against arbitrary desktop backgrounds.
func drawSurface(c *canvas, p rectF, d Dock, th *hudPalette) {
	body, _ := sampleStops(th.panelBody, .5)
	if d.Mode != "glass" && d.Mode != "float" {
		c.fillRoundRect(p.x+4, p.y+4, p.w, p.h, 22, th.shadow, th.shadowAlpha)
		c.fillRoundRect(p.x, p.y, p.w, p.h, 22, body, 1)
		c.strokeRoundRect(p.x, p.y, p.w, p.h, 22, 2.4, th.outline, th.outlineAlpha)
		return
	}
	// A bright top lip and a cooler lower edge read as a single sheet.
	alpha := .80 + .17*float64(d.Opacity)/100
	if d.Mode == "float" {
		alpha = .79
	}
	if d.Backdrop {
		alpha -= .19
	}
	c.fillRoundRect(p.x, p.y+4, p.w, p.h, 22, th.shadow, .10)
	glassFill(c, p, 22, body, th, alpha)
	glassRim(c, p, 22, th, 1)
}

func glassMode(d Dock) bool { return d.Mode == "glass" || d.Mode == "float" }

func tint(base, light color, mix float64) color {
	return color{base.r + (light.r-base.r)*mix, base.g + (light.g-base.g)*mix, base.b + (light.b-base.b)*mix}
}

func glassFill(c *canvas, r rectF, radius float64, base color, th *hudPalette, alpha float64) {
	if alpha <= 0 {
		return
	}
	highlight := .12
	if base.r > 140 {
		highlight = .52
	}
	stops := []gradStop{
		{0, tint(base, rgb(255, 255, 255), highlight), 1},
		{.26, tint(base, th.accentSoft, .25), 1},
		{.63, base, 1},
		{1, tint(base, th.accentSoft, .35), 1},
	}
	c.fillRoundRectGrad(r.x, r.y, r.w, r.h, radius, stops, 1, alpha)
}

func glassRim(c *canvas, r rectF, radius float64, th *hudPalette, a float64) {
	white := rgb(255, 255, 255)
	stops := []gradStop{{0, white, .97}, {.18, white, .32}, {.54, th.accentSoft, .2}, {.86, th.accent, .26}, {1, white, .67}}
	c.strokeRoundRectGrad(r.x+1, r.y+1, r.w-2, r.h-2, radius-1, 1.5, stops, 1, a)
	c.strokeRoundRect(r.x, r.y, r.w, r.h, radius, 1, th.outline, .24*a)
}

// Cover the compositor's stepped edges with one continuous frosted rim.
// The inner shading uses the distance to the pill, not individual HWNDs.
func lensEdge(c *canvas, box rectF, r float64, body color, opacity float64) {
	if opacity <= 0 || opacity >= 1 || r < 4 {
		return
	}
	x0, y0, x1, y1 := c.bounds(box.x, box.y, box.x+box.w, box.y+box.h)
	vertical := box.h > box.w
	strength := math.Min(1, opacity*6)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			px, py := float64(x)+.5, float64(y)+.5
			depth := -sdfRoundRect(px, py, box.x, box.y, box.w, box.h, r)
			if depth < 0 {
				continue
			}
			pos, length := px-box.x, box.w
			if vertical {
				pos, length = py-box.y, box.h
			}
			end := clamp01((r*1.25 - math.Min(pos, length-pos)) / r)
			t := clamp01((depth/r - .025 - .16*end) / .34)
			if t == 1 {
				continue
			}
			a := strength * (.49 + .37*end) * (1 - t*t*(3-2*t))
			c.blendAt(x, y, body, a)
		}
	}
}
