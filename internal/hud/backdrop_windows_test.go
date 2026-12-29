package hud

import (
	"math"
	"testing"
)

func TestGlassShapes(t *testing.T) {
	h := hudWindow{}
	h.dock.Mode = "glass"
	h.dock.Opacity = 20
	h.lay.capsule = rectF{10, 10, 140, 48}
	h.lay.panel = rectF{10, 80, 290, 150}
	h.lay.quick = rectF{15, 100, 300, 160}
	if h.glassShape() != (glassGeometry{}) {
		t.Fatal("enabled by default")
	}
	h.dock.Backdrop = true
	h.open = 1
	shape := h.glassShape()
	for _, vertical := range []bool{true, false} {
		box := shape.capsule
		if vertical {
			box.w, box.h = box.h, box.w
		}
		shape.capsule = box
		shape.origin = point{-600, 10}
		for i, b := range shape.bounds() {
			if b.R <= b.L || b.B <= b.T {
				t.Fatal("empty region", i)
			}
			if i == 5 {
				continue
			}
			for _, x := range []int32{b.L, b.R} {
				for _, y := range []int32{b.T, b.B} {
					dx := math.Max(0, math.Abs(float64(x-shape.origin.X)-box.x-box.w/2)-box.w/2+24)
					dy := math.Max(0, math.Abs(float64(y-shape.origin.Y)-box.y-box.h/2)-box.h/2+24)
					if dx*dx+dy*dy > 24*24 {
						t.Fatal("blur outside capsule", b)
					}
				}
			}
		}
		shape.capsule = h.lay.capsule
	}
	h.dock.Mode = "float"
	if h.glassShape().capsule != (rectF{}) {
		t.Fatal("float mode acquired a plate")
	}
	h.open = 0
	if h.glassShape() != (glassGeometry{}) {
		t.Fatal("left a hover backdrop")
	}
	h.quickVis = 1
	if h.glassShape().panel != h.lay.quick {
		t.Fatal("quick geometry")
	}
	for _, v := range []*bool{&h.dock.Still, &h.dragging, &h.invisible, &h.transparent} {
		*v = true
		if h.glassShape() != (glassGeometry{}) {
			t.Fatal("blur should be suppressed")
		}
		*v = false
	}
}
