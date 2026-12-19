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
	// stay clear while the center carries the ring and pulse artwork.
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

func TestLogoPNGHasBlueSatellite(t *testing.T) {
	img, err := png.Decode(bytes.NewReader(PNG()))
	if err != nil {
		t.Fatalf("decode logo.png: %v", err)
	}
	// The satellite sits at (55.75, 21.42) in the 64x64 mark grid.
	const scale = 512.0 / MarkGrid
	dotX, dotY, _ := MarkSatellite()
	c := color.NRGBAModel.Convert(img.At(int(dotX*scale), int(dotY*scale))).(color.NRGBA)
	if c.A < 200 {
		t.Fatalf("satellite alpha = %d, want opaque", c.A)
	}
	if int(c.B) <= int(c.R)+40 {
		t.Fatalf("satellite color = %+v, want blue (not red)", c)
	}
	// The whole brand mark must be free of red/pink accent pixels now.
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
	if d := MarkSDF(MarkCenter, MarkCenter); d > 0 {
		t.Fatalf("mark center SDF = %v, pulse should cross the center", d)
	}
	if d := MarkSDF(1, 1); d <= 0 {
		t.Fatalf("corner SDF = %v, want outside the mark", d)
	}
	if len(MarkRingArc()) < 30 || len(MarkPulse) < 4 {
		t.Fatal("mark geometry missing")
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
