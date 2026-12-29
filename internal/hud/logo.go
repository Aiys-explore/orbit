package hud

import (
	"bytes"
	stdcolor "image/color"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"

	"orbit/internal/agentlogo"
	"orbit/internal/brand"
)

const logoRasterSize = 128

// logoRaster is a small premultiplied 0xAARRGGBB copy of an agent logo that
// the canvas can sample with bilinear filtering for any draw size.
type logoRaster struct {
	w, h  int
	pix   []uint32
	small *logoRaster
}

// drawOrbitMark rasterizes the brand mark into a canvas box. The shared
// geometry keeps the HUD mark identical to the exported PNG, ICO and SVG
// while the body, ink and dot colors come from the active HUD theme.
func drawOrbitMark(c *canvas, x, y, size float64, pal brand.MarkPalette) {
	paintMark(c, x, y, size, pal, false)
}
func paintMark(c *canvas, x, y, size float64, pal brand.MarkPalette, animated bool) {
	sample := brand.MarkSample
	if animated {
		sample = brand.MarkBodySample
	}
	if size <= 1 {
		return
	}
	scale := size / brand.MarkGrid
	x0, y0, x1, y1 := c.bounds(x, y, x+size, y+size)
	for py := y0; py < y1; py++ {
		v := (float64(py) + 0.5 - y) / scale
		for px := x0; px < x1; px++ {
			u := (float64(px) + 0.5 - x) / scale
			s := sample(u, v, scale, pal)
			if s.A == 0 {
				continue
			}
			c.blendAt(px, py, color{float64(s.R), float64(s.G), float64(s.B)}, float64(s.A)/255)
		}
	}
}

// The HUD uses a fixed set of palettes. Rasterize the bubble once per
// palette, not once per animated frame. The eyes stay independent.
var orbitBodies sync.Map // brand.MarkPalette -> *logoRaster

func orbitBody(pal brand.MarkPalette) *logoRaster {
	if cached, ok := orbitBodies.Load(pal); ok {
		return cached.(*logoRaster)
	}
	const n = logoRasterSize
	c := newCanvas(n, n)
	paintMark(c, 0, 0, n, pal, true)
	r := &logoRaster{w: n, h: n, pix: c.pix}
	r.small = r.half()
	r.small.small = r.small.half()
	cached, _ := orbitBodies.LoadOrStore(pal, r)
	return cached.(*logoRaster)
}

var agentRasterCache struct {
	mu sync.Mutex
	m  map[string]*logoRaster
}

// agentHeadRaster returns a cached mark or original Orbit character, recolored with
// the provider's display tint when the source art is a monochrome template.
func agentHeadRaster(agent string) *logoRaster {
	agentRasterCache.mu.Lock()
	defer agentRasterCache.mu.Unlock()
	if r, ok := agentRasterCache.m[agent]; ok {
		return r
	}
	if agentRasterCache.m == nil {
		agentRasterCache.m = make(map[string]*logoRaster)
	}
	data, ok := agentlogo.PNG(agent)
	if !ok {
		return nil
	}
	tint := ""
	if spec, ok := agentlogo.SpecFor(agent); ok {
		tint = spec.Tint
	}
	r := decodePNGRaster(data, tint)
	// Tiny diagonal folds need an area filter before bilinear sampling.
	// Cache two fixed sizes per new character, never per frame or scale.
	if r != nil && isMonitor(agent) {
		r.small = r.half()
		r.small.small = r.small.half()
	}
	agentRasterCache.m[agent] = r
	return r
}

func (r *logoRaster) half() *logoRaster {
	w, h := r.w/2, r.h/2
	dst := &logoRaster{w: w, h: h, pix: make([]uint32, w*h)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*r.w + x) * 2
			a, b, c, d := r.pix[i], r.pix[i+1], r.pix[i+r.w], r.pix[i+r.w+1]
			var pixel uint32
			for shift := 0; shift < 32; shift += 8 {
				sum := (a >> shift & 255) + (b >> shift & 255) + (c >> shift & 255) + (d >> shift & 255)
				pixel |= ((sum + 2) / 4) << shift
			}
			dst.pix[y*w+x] = pixel
		}
	}
	return dst
}

func decodePNGRaster(data []byte, tintHex string) *logoRaster {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	tint, hasTint := parseHexColor(tintHex)
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 {
		return nil
	}
	const n = logoRasterSize
	out := &logoRaster{w: n, h: n, pix: make([]uint32, n*n)}
	for dy := 0; dy < n; dy++ {
		y0 := dy * sh / n
		y1 := (dy + 1) * sh / n
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for dx := 0; dx < n; dx++ {
			x0 := dx * sw / n
			x1 := (dx + 1) * sw / n
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var sa, sr, sg, sb float64
			count := 0
			for sy := y0; sy < y1 && sy < sh; sy++ {
				for sx := x0; sx < x1 && sx < sw; sx++ {
					c := stdcolor.NRGBAModel.Convert(img.At(b.Min.X+sx, b.Min.Y+sy)).(stdcolor.NRGBA)
					a := float64(c.A) / 255
					r, g, bl := float64(c.R), float64(c.G), float64(c.B)
					if hasTint {
						r, g, bl = tint[0], tint[1], tint[2]
					}
					sa += a
					sr += r * a
					sg += g * a
					sb += bl * a
					count++
				}
			}
			if count == 0 || sa <= 0 {
				continue
			}
			inv := 1 / float64(count)
			sa *= inv
			sr *= inv
			sg *= inv
			sb *= inv
			out.pix[dy*n+dx] = packPixel(sa, sr, sg, sb)
		}
	}
	return out
}

func parseHexColor(s string) ([3]float64, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return [3]float64{}, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return [3]float64{}, false
	}
	return [3]float64{
		float64((v >> 16) & 0xff),
		float64((v >> 8) & 0xff),
		float64(v & 0xff),
	}, true
}

func (r *logoRaster) texel(x, y int) (a, pr, pg, pb float64) {
	if x < 0 {
		x = 0
	} else if x >= r.w {
		x = r.w - 1
	}
	if y < 0 {
		y = 0
	} else if y >= r.h {
		y = r.h - 1
	}
	v := r.pix[y*r.w+x]
	return float64(v>>24) / 255,
		float64((v>>16)&0xff) / 255,
		float64((v>>8)&0xff) / 255,
		float64(v&0xff) / 255
}

func (r *logoRaster) sample(u, v float64) (a, pr, pg, pb float64) {
	x := int(math.Floor(u))
	y := int(math.Floor(v))
	fx := u - float64(x)
	fy := v - float64(y)
	if fx < 0 {
		fx = 0
	}
	if fy < 0 {
		fy = 0
	}
	a00, r00, g00, b00 := r.texel(x, y)
	a10, r10, g10, b10 := r.texel(x+1, y)
	a01, r01, g01, b01 := r.texel(x, y+1)
	a11, r11, g11, b11 := r.texel(x+1, y+1)
	w00 := (1 - fx) * (1 - fy)
	w10 := fx * (1 - fy)
	w01 := (1 - fx) * fy
	w11 := fx * fy
	return a00*w00 + a10*w10 + a01*w01 + a11*w11,
		r00*w00 + r10*w10 + r01*w01 + r11*w11,
		g00*w00 + g10*w10 + g01*w01 + g11*w11,
		b00*w00 + b10*w10 + b01*w01 + b11*w11
}

// drawLogoSprite draws a logo centered at (cx, cy) into a size x size box.
func (c *canvas) drawLogoSprite(r *logoRaster, cx, cy, size, alpha float64) {
	c.drawLogoSpriteXform(r, cx, cy, size, 0, 1, 1, alpha)
}

// drawLogoSpriteXform draws a logo centered at (cx, cy) with a clockwise
// rotation (radians) and independent x/y scale factors, used for mascot
// breathing, tilting and click wiggles.
func (c *canvas) drawLogoSpriteXform(r *logoRaster, cx, cy, size, angle, sx, sy, alpha float64) {
	if r == nil || size <= 1 || alpha <= 0 || sx <= 0 || sy <= 0 {
		return
	}
	for r.small != nil && size*math.Max(sx, sy) < 1.14*float64(r.small.w) {
		r = r.small
	}
	half := size / 2
	rad := math.Hypot(half*sx, half*sy) + 1
	cos, sin := math.Cos(angle), math.Sin(angle)
	bx0, by0, bx1, by1 := c.bounds(cx-rad, cy-rad, cx+rad, cy+rad)
	scaleX := float64(r.w) / size
	scaleY := float64(r.h) / size
	for py := by0; py < by1; py++ {
		fy := float64(py) + 0.5 - cy
		for px := bx0; px < bx1; px++ {
			fx := float64(px) + 0.5 - cx
			lx := fx*cos + fy*sin
			ly := -fx*sin + fy*cos
			if lx < -half*sx || lx > half*sx || ly < -half*sy || ly > half*sy {
				continue
			}
			u := (lx/sx+half)*scaleX - 0.5
			v := (ly/sy+half)*scaleY - 0.5
			sa, sr, sg, sb := r.sample(u, v)
			if sa <= 0.003 {
				continue
			}
			// sample returns premultiplied channels in 0..1; blendPremul takes
			// premultiplied color in 0..255.
			c.blendPremul(px, py, sa*alpha, sr*255*alpha, sg*255*alpha, sb*255*alpha)
		}
	}
}

// blendPremul composites premultiplied source channels (0..1 alpha, 0..255
// premultiplied color) over a canvas pixel.
func (c *canvas) blendPremul(x, y int, sa, sr, sg, sb float64) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h || sa <= 0 {
		return
	}
	if sa > 1 {
		sa = 1
	}
	i := y*c.w + x
	dst := c.pix[i]
	da := float64(dst>>24) / 255
	inv := 1 - sa
	oa := sa + da*inv
	or := sr + float64((dst>>16)&0xff)*inv
	og := sg + float64((dst>>8)&0xff)*inv
	ob := sb + float64(dst&0xff)*inv
	c.pix[i] = packPixel(oa, or, og, ob)
}
