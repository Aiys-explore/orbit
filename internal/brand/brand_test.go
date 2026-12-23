package brand

import (
	"bytes"
	"encoding/binary"
	"image/color"
	"image/png"
	"testing"
)

func TestLogoPNG(t *testing.T) {
	data := PNG()
	if len(data) < 100 || data[0] != 0x89 || string(data[1:4]) != "PNG" {
		t.Fatalf("logo.png is not a PNG (%d bytes)", len(data))
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode logo.png: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 512 || b.Dy() != 512 {
		t.Fatalf("logo.png size = %dx%d, want 512x512", b.Dx(), b.Dy())
	}
	// The mark is a transparent-background symbol: corners and a margin ring
	// stay clear while the center carries the bubble mascot.
	for _, pt := range [][2]int{{0, 0}, {511, 0}, {0, 511}, {511, 511}, {256, 0}, {0, 256}} {
		c := color.NRGBAModel.Convert(img.At(pt[0], pt[1])).(color.NRGBA)
		if c.A != 0 {
			t.Fatalf("logo pixel %v alpha = %d, want transparent background", pt, c.A)
		}
	}
	opaque := 0
	var bounds = img.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y += 4 {
		for x := bounds.Min.X; x < bounds.Max.X; x += 4 {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0x8000 {
				opaque++
			}
		}
	}
	if opaque < 200 {
		t.Fatalf("logo opaque samples = %d, want visible artwork", opaque)
	}
}

func TestLogoPNGColors(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(PNG()))
	if err != nil {
		t.Fatalf("decode logo.png: %v", err)
	}
	const scale = 512.0 / MarkGrid
	at := func(gx, gy float64) color.NRGBA {
		return color.NRGBAModel.Convert(img.At(int(gx*scale), int(gy*scale))).(color.NRGBA)
	}

	// Bubble body below the eyes stays Orbit blue (#3aa5f2).
	body := at(32, 40)
	if body.A < 250 {
		t.Fatalf("body alpha = %d, want opaque", body.A)
	}
	if int(body.B) <= int(body.R)+100 || int(body.G) < 120 {
		t.Fatalf("body color = %+v, want Orbit blue", body)
	}

	// Left capsule eye center is deep-blue ink (#16294a).
	eye := at((MarkEyes[0].X + MarkEyes[0].W/2), (MarkEyes[0].Y + MarkEyes[0].H/2))
	if eye.A < 250 || int(eye.R) > 80 || int(eye.B) > 130 {
		t.Fatalf("eye color = %+v, want deep-blue ink", eye)
	}
	rightEye := at((MarkEyes[1].X + MarkEyes[1].W/2), (MarkEyes[1].Y + MarkEyes[1].H/2))
	if rightEye.A < 250 || int(rightEye.R) > 80 || int(rightEye.B) > 130 {
		t.Fatalf("right eye color = %+v, want deep-blue ink", rightEye)
	}

	// The new-message dot is yellow (#ffd35c) with a deep-blue ink ring.
	dot := at(MarkDotCX, MarkDotCY)
	if dot.A < 250 {
		t.Fatalf("dot alpha = %d, want opaque", dot.A)
	}
	if int(dot.R) < 230 || int(dot.G) < 170 || int(dot.B) > 150 {
		t.Fatalf("dot color = %+v, want yellow", dot)
	}
	ring := at(MarkDotCX, MarkDotCY-MarkDotR-MarkDotStrokeW/2)
	if ring.A < 200 || int(ring.R) > 110 {
		t.Fatalf("dot ring color = %+v, want deep-blue ink outline", ring)
	}

	// The whole brand mark must be free of red/pink accent pixels.
	for y := 0; y < 512; y += 4 {
		for x := 0; x < 512; x += 4 {
			p := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			if p.A > 128 && int(p.R) > int(p.G)+60 && int(p.R) > int(p.B)+60 {
				t.Fatalf("logo pixel (%d,%d) = %+v looks red", x, y, p)
			}
		}
	}
}

func TestMarkGeometry(t *testing.T) {
	if len(markBodyPoly) < 40 {
		t.Fatalf("flattened body polygon has %d points, want a smooth curve", len(markBodyPoly))
	}
	if d := polygonSDF(markBodyPoly, 32, 40); d > 0 {
		t.Fatalf("body interior SDF = %v, want inside the bubble", d)
	}
	if d := polygonSDF(markBodyPoly, 1, 1); d <= 0 {
		t.Fatalf("corner SDF = %v, want outside the mark", d)
	}

	// MarkSample layers body, eyes and dot like the SVG.
	body := MarkSample(32, 40, 8, DefaultMarkPalette)
	if body.A < 250 || int(body.B) <= int(body.R)+100 {
		t.Fatalf("MarkSample body = %+v, want opaque blue", body)
	}
	eye := MarkSample(MarkEyes[0].X+MarkEyes[0].W/2, MarkEyes[0].Y+MarkEyes[0].H/2, 8, DefaultMarkPalette)
	if eye.A < 250 || int(eye.R) > 80 {
		t.Fatalf("MarkSample eye = %+v, want dark ink", eye)
	}
	dot := MarkSample(MarkDotCX, MarkDotCY, 8, DefaultMarkPalette)
	if dot.A < 250 || int(dot.R) < 230 || int(dot.B) > 150 {
		t.Fatalf("MarkSample dot = %+v, want yellow", dot)
	}
	if empty := MarkSample(1, 1, 8, DefaultMarkPalette); empty.A != 0 {
		t.Fatalf("MarkSample corner = %+v, want transparent", empty)
	}
}

func TestIconICO(t *testing.T) {
	data := ICO()
	if len(data) < 6 || binary.LittleEndian.Uint16(data[0:2]) != 0 || binary.LittleEndian.Uint16(data[2:4]) != 1 {
		t.Fatalf("orbit.ico header invalid (%d bytes)", len(data))
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count < 5 {
		t.Fatalf("orbit.ico entries = %d, want multiple sizes", count)
	}
}
