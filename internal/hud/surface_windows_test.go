package hud

import (
	"image"
	imgcolor "image/color"
	"image/png"
	"os"
	"testing"
	"time"
)

func TestFloatingSurfaceAndLinks(t *testing.T) {
	h := testFreeHUD(t)
	h.dock.Mode = "float"
	h.dock.Vertical = true
	h.dock.FreeX = .32
	h.dock.FreeY = .5
	h.rebuildLayout()
	var opened string
	h.opts.OpenView = func(view string) { opened = view }
	for _, item := range hoverLinks {
		z, ok := h.lay.hitByKey("view:" + item.view)
		if !ok {
			t.Fatal(item)
		}
		hit, ok := h.lay.hitAt(z.x+z.w/2, z.y+z.h/2, true)
		if !ok || hit.id != item.view {
			t.Fatal(item)
		}
		h.activateHit(hit, time.Now())
		if opened != item.view {
			t.Fatal("wrong view")
		}
	}
	c := newCanvas(CanvasW, CanvasH)
	for _, mode := range []string{"classic", "float", "glass"} {
		d := DefaultDock()
		d.Mode = mode
		cv := newCanvas(120, 120)
		drawSurface(cv, rectF{0, 0, 100, 100}, d, paletteFor(ThemeLight))
		a := cv.pix[50*120+50] >> 24
		if mode == "classic" && a != 255 || mode != "classic" && (a >= 255 || a < 170) {
			t.Fatalf("surface %s alpha %d", mode, a)
		}
	}
	if path := os.Getenv("ORBIT_FLOAT_PREVIEW"); path != "" {
		now := time.Unix(100, 0)
		sc := scene{lay: &h.lay, view: h.view, theme: ThemeLight, now: now, start: now, open: 1, hoverKey: "view:usage"}
		drawScene(c, h.te, &sc)
		img := image.NewRGBA(image.Rect(0, 0, CanvasW, CanvasH))
		for j, p := range c.pix {
			img.SetRGBA(j%CanvasW, j/CanvasW, imgcolor.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), uint8(p >> 24)})
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
}
