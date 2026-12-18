// Command orbit-logo renders the Orbit brand mark (transparent PNG, multi-size
// Windows ICO and SVG) from the shared geometry in internal/brand.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	"orbit/internal/brand"
)

type markStop struct {
	pos     float64
	r, g, b float64
}

func hexStop(pos float64, hex string) markStop {
	var v uint32
	_, _ = fmt.Sscanf(strings.TrimPrefix(hex, "#"), "%06x", &v)
	return markStop{pos, float64((v >> 16) & 0xff), float64((v >> 8) & 0xff), float64(v & 0xff)}
}

var (
	universalStops = []markStop{
		hexStop(0.00, "#06b6d4"),
		hexStop(0.38, "#3b82f6"),
		hexStop(0.68, "#8b5cf6"),
		hexStop(1.00, "#ec4899"),
	}
	darkStops = []markStop{
		hexStop(0.00, "#22d3ee"),
		hexStop(0.38, "#3b82f6"),
		hexStop(0.68, "#8b5cf6"),
		hexStop(1.00, "#ec4899"),
	}
	lightStops = []markStop{
		hexStop(0.00, "#0891b2"),
		hexStop(0.38, "#2563eb"),
		hexStop(0.68, "#7c3aed"),
		hexStop(1.00, "#db2777"),
	}
	warmStops = []markStop{
		hexStop(0.00, "#0f766e"),
		hexStop(0.38, "#b45309"),
		hexStop(0.68, "#9a5b2f"),
		hexStop(1.00, "#b0506a"),
	}
)

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func sampleMark(stops []markStop, t float64) (r, g, b float64) {
	if t <= stops[0].pos {
		return stops[0].r, stops[0].g, stops[0].b
	}
	for i := 1; i < len(stops); i++ {
		if t <= stops[i].pos {
			a, c := stops[i-1], stops[i]
			f := (t - a.pos) / (c.pos - a.pos)
			return a.r + (c.r-a.r)*f, a.g + (c.g-a.g)*f, a.b + (c.b-a.b)*f
		}
	}
	last := stops[len(stops)-1]
	return last.r, last.g, last.b
}

func renderMark(size int, stops []markStop) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	pxScale := float64(size) / brand.MarkGrid
	for py := 0; py < size; py++ {
		v := (float64(py) + 0.5) / pxScale
		for px := 0; px < size; px++ {
			u := (float64(px) + 0.5) / pxScale
			cov := clamp01(0.5 - brand.MarkSDF(u, v)*pxScale)
			if cov <= 0 {
				continue
			}
			t := clamp01((u - 8) / 48)
			r, g, b := sampleMark(stops, t)
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(math.Round(r)),
				G: uint8(math.Round(g)),
				B: uint8(math.Round(b)),
				A: uint8(math.Round(cov * 255)),
			})
		}
	}
	return img
}

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeICO(sizes []int, stops []markStop) ([]byte, error) {
	type frame struct {
		size int
		data []byte
	}
	frames := make([]frame, 0, len(sizes))
	for _, size := range sizes {
		data, err := encodePNG(renderMark(size, stops))
		if err != nil {
			return nil, err
		}
		frames = append(frames, frame{size, data})
	}
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.LittleEndian, uint16(0))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(len(frames)))
	offset := 6 + 16*len(frames)
	for _, f := range frames {
		w := byte(f.size)
		if f.size >= 256 {
			w = 0
		}
		buf.Write([]byte{w, w, 0, 0})
		_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
		_ = binary.Write(&buf, binary.LittleEndian, uint16(32))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(len(f.data)))
		_ = binary.Write(&buf, binary.LittleEndian, uint32(offset))
		offset += len(f.data)
	}
	for _, f := range frames {
		buf.Write(f.data)
	}
	return buf.Bytes(), nil
}

func num(v float64) string {
	s := fmt.Sprintf("%.2f", v)
	s = strings.TrimRight(s, "0")
	s = strings.TrimRight(s, ".")
	if s == "-0" {
		return "0"
	}
	return s
}

func svgMark(stops []markStop) string {
	arc := brand.MarkRingArc()
	start, end := arc[0], arc[len(arc)-1]
	dotX, dotY, dotR := brand.MarkSatellite()
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="512" height="512">` + "\n")
	b.WriteString("  <defs>\n")
	b.WriteString(`    <linearGradient id="orbit-logo" gradientUnits="userSpaceOnUse" x1="8" y1="32" x2="56" y2="32">` + "\n")
	for _, s := range stops {
		fmt.Fprintf(&b, "      <stop offset=\"%s\" stop-color=\"#%02x%02x%02x\"/>\n",
			num(s.pos), int(math.Round(s.r)), int(math.Round(s.g)), int(math.Round(s.b)))
	}
	b.WriteString("    </linearGradient>\n  </defs>\n")
	fmt.Fprintf(&b, "  <path d=\"M%s %s A%s %s -24 1 1 %s %s\" fill=\"none\" stroke=\"url(#orbit-logo)\" stroke-width=\"%s\" stroke-linecap=\"round\"/>\n",
		num(start.X), num(start.Y), num(brand.MarkRingRX), num(brand.MarkRingRY), num(end.X), num(end.Y), num(brand.MarkRingW))
	pts := brand.MarkPulse
	fmt.Fprintf(&b, "  <path d=\"M%s %s", num(pts[0].X), num(pts[0].Y))
	for _, p := range pts[1:] {
		fmt.Fprintf(&b, " L%s %s", num(p.X), num(p.Y))
	}
	fmt.Fprintf(&b, "\" fill=\"none\" stroke=\"url(#orbit-logo)\" stroke-width=\"%s\" stroke-linecap=\"round\" stroke-linejoin=\"round\"/>\n", num(brand.MarkPulseW))
	fmt.Fprintf(&b, "  <circle cx=\"%s\" cy=\"%s\" r=\"%s\" fill=\"url(#orbit-logo)\"/>\n", num(dotX), num(dotY), num(dotR))
	b.WriteString("</svg>\n")
	return b.String()
}

func parseBG(hex string) color.NRGBA {
	std := hexStop(0, hex)
	return color.NRGBA{uint8(std.r), uint8(std.g), uint8(std.b), 255}
}

func composite(dst *image.NRGBA, img *image.NRGBA, x0, y0 int) {
	b := img.Bounds()
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			c := img.NRGBAAt(b.Min.X+x, b.Min.Y+y)
			a := float64(c.A) / 255
			i := dst.PixOffset(x0+x, y0+y)
			for k := 0; k < 3; k++ {
				bg := float64(dst.Pix[i+k])
				src := []uint8{c.R, c.G, c.B}[k]
				dst.Pix[i+k] = uint8(math.Round(float64(src)*a + bg*(1-a)))
			}
		}
	}
}

func renderPreview() *image.NRGBA {
	rows := []struct {
		bg    string
		stops []markStop
	}{
		{"#0b1020", darkStops},
		{"#f2f6fd", lightStops},
		{"#f4efe6", warmStops},
	}
	sizes := []int{16, 24, 32, 48, 64, 96}
	const rowH = 120
	const width = 460
	sheet := image.NewNRGBA(image.Rect(0, 0, width, rowH*len(rows)))
	for ri, row := range rows {
		bg := parseBG(row.bg)
		for y := 0; y < rowH; y++ {
			for x := 0; x < width; x++ {
				sheet.SetNRGBA(x, ri*rowH+y, bg)
			}
		}
		x := 18
		for _, size := range sizes {
			img := renderMark(size, row.stops)
			composite(sheet, img, x, ri*rowH+(rowH-size)/2)
			x += size + 18
		}
	}
	return sheet
}

func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func main() {
	pngOut := flag.String("png", "internal/brand/logo.png", "512x512 PNG output")
	icoOut := flag.String("ico", "internal/brand/orbit.ico", "multi-size ICO output")
	docsDir := flag.String("docs", "docs/brand", "brand docs directory")
	previewOut := flag.String("preview", "", "optional preview sheet PNG output")
	flag.Parse()

	logoPNG, err := encodePNG(renderMark(512, universalStops))
	if err != nil {
		fail(err)
	}
	if err := writeFile(*pngOut, logoPNG); err != nil {
		fail(err)
	}
	if *docsDir != "" {
		if err := writeFile(filepath.Join(*docsDir, "orbit-icon.png"), logoPNG); err != nil {
			fail(err)
		}
		if err := writeFile(filepath.Join(*docsDir, "orbit-icon.svg"), []byte(svgMark(universalStops))); err != nil {
			fail(err)
		}
	}
	ico, err := encodeICO([]int{16, 24, 32, 48, 64, 128, 256}, universalStops)
	if err != nil {
		fail(err)
	}
	if err := writeFile(*icoOut, ico); err != nil {
		fail(err)
	}
	if *previewOut != "" {
		sheet, err := encodePNG(renderPreview())
		if err != nil {
			fail(err)
		}
		if err := writeFile(*previewOut, sheet); err != nil {
			fail(err)
		}
	}
	fmt.Printf("logo.png %d bytes, orbit.ico %d bytes\n", len(logoPNG), len(ico))
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
