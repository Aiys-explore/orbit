package hud

import (
	"fmt"
	"image"
	imgcolor "image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Export the exact native rendering with deterministic synthetic sessions.
func TestExportShowcase(t *testing.T) {
	dir := os.Getenv("ORBIT_SHOWCASE_DIR")
	if dir == "" {
		t.Skip("set ORBIT_SHOWCASE_DIR for release media")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	cv := newCanvas(CanvasW, CanvasH)
	start := time.Unix(1700000000, 0)
	for _, mode := range []string{"classic", "glass", "float", "mini", "edge", "panel", "crew"} {
		d := DefaultDock()
		d.Mode = mode
		d.Scale = MaxScale
		phase, frames := 1, 60
		if mode == "panel" {
			phase = 2
			d.Mode = "glass"
			frames = 1
		}
		if mode == "crew" {
			phase = 0
			d.Mode = "float"
			frames = 1
		}
		if mode == "edge" {
			phase = 0
			frames = 1
		}
		v := demoViewForPhase(phase, start)
		l := computeLayout(te, v, d, Rect{0, 0, 1920, 1080})
		xpad := int(math.Ceil(l.capsule.w/2)) + 9
		bounds := image.Rect(CanvasW/2-xpad, 0, CanvasW/2+xpad, int(l.capsule.h)+24)
		if mode == "panel" {
			bounds = image.Rect(0, 0, CanvasW, CanvasH)
		}
		for n := 0; n < frames; n++ {
			s := scene{view: v, lay: &l, theme: ThemeLight, start: start, now: start.Add(time.Duration(n) * time.Second / 24), pointerValid: true, pointerX: 320 + 160*math.Sin(float64(n)/10), pointerY: 80}
			if mode == "panel" {
				s.open = 1
			}
			drawScene(cv, te, &s)
			img := image.NewRGBA(bounds)
			for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
				for x := bounds.Min.X; x < bounds.Max.X; x++ {
					p := cv.pix[y*CanvasW+x]
					img.SetRGBA(x, y, imgcolor.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), uint8(p >> 24)})
				}
			}
			f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%03d.png", mode, n)))
			if err != nil {
				t.Fatal(err)
			}
			err = png.Encode(f, img)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
}
