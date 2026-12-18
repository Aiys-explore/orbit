package hud

import (
	"math"
	"testing"
)

func TestCanvasBlendPremultiplied(t *testing.T) {
	c := newCanvas(8, 8)
	c.fillRoundRect(0, 0, 8, 8, 0, rgb(255, 0, 0), 1)
	px := c.pix[0]
	if px != 0xFFFF0000 {
		t.Fatalf("opaque red pixel = %#x, want 0xFFFF0000", px)
	}
	c2 := newCanvas(4, 4)
	c2.fillRoundRect(0, 0, 4, 4, 0, rgb(255, 255, 255), 0.5)
	v := c2.pix[0]
	a := v >> 24
	r := (v >> 16) & 0xff
	g := (v >> 8) & 0xff
	b := v & 0xff
	if a != 128 || r != 128 || g != 128 || b != 128 {
		t.Fatalf("half white pixel = %#x, want premultiplied 0x80808080", v)
	}
	// Composite 50% blue over 50% white.
	c2.fillRoundRect(0, 0, 4, 4, 0, rgb(0, 0, 255), 0.5)
	v = c2.pix[0]
	r = (v >> 16) & 0xff
	b = v & 0xff
	if a2 := v >> 24; a2 < 190 || a2 > 193 {
		t.Fatalf("composited alpha = %d, want ~191", a2)
	}
	if r < 60 || r > 68 || b < 188 || b > 196 {
		t.Fatalf("composited channels r=%d b=%d, want ~64/~191", r, b)
	}
}

func TestCanvasGradientAndClip(t *testing.T) {
	c := newCanvas(20, 6)
	stops := []gradStop{{0, rgb(255, 0, 0), 1}, {1, rgb(0, 0, 255), 1}}
	c.fillRoundRectGrad(0, 0, 20, 6, 0, stops, 0, 1)
	left := c.pix[1*20+0]
	if (left>>16)&0xff < 230 || left&0xff > 25 {
		t.Fatalf("left pixel = %#x, want red", left)
	}
	right := c.pix[1*20+19]
	if (right>>16)&0xff > 25 || right&0xff < 230 {
		t.Fatalf("right pixel = %#x, want blue", right)
	}
	// Drawing outside the canvas must be clipped silently.
	c.fillRoundRect(-10, -10, 5, 5, 1, colWhite, 1)
	c.glowRoundRect(18, 4, 10, 10, 4, 8, stops, 0, 1)
	c.drawMask(18, 4, &bitmapMask{w: 4, h: 4, a: []uint8{255, 0, 0, 255, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}}, colWhite, 1)
}

func TestCanvasShapesSmoke(t *testing.T) {
	c := newCanvas(120, 120)
	c.fillCircle(30, 30, 12, colCyan, 1)
	c.glowCircle(30, 30, 10, 12, colCyan, 0.8)
	c.fillRoundRectRot(80, 30, 30, 30, 10, 0.3, colViolet, 1)
	c.strokeSegment(20, 70, 60, 90, 5, colGreen, 1)
	c.strokeArc(80, 80, 16, 4, 0.25*math.Pi, 0.75*math.Pi, colAmber, 1)
	c.sweepRoundRect(10, 50, 100, 12, 6, 50, 20, 0, colWhite, 0.8)
	c.strokeRoundRectGrad(10, 10, 100, 100, 16, 1.5, []gradStop{{0, colCyan, 1}, {1, colPink, 1}}, 0, 0.9)
	c.glowRoundRect(10, 10, 100, 100, 16, 6, []gradStop{{0, colCyan, 1}}, 0, 0.6)
	nonZero := 0
	for _, p := range c.pix {
		if p != 0 {
			nonZero++
		}
	}
	if nonZero == 0 {
		t.Fatal("expected visible pixels after drawing shapes")
	}
}

func TestCanvasGlowFadesOut(t *testing.T) {
	c := newCanvas(100, 100)
	c.glowRoundRect(40, 40, 20, 20, 6, 10, []gradStop{{0, colCyan, 1}, {1, colCyan, 1}}, 0, 1)
	if c.pix[50*100+50] == 0 {
		t.Fatal("glow interior should be painted")
	}
	if c.pix[5*100+5] != 0 {
		t.Fatalf("far pixel should stay transparent, got %#x", c.pix[5*100+5])
	}
	if c.pix[50*100+47] == 0 {
		t.Fatal("pixel just outside the rect should receive glow")
	}
}
