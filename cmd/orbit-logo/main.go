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

func renderMark(size int, pal brand.MarkPalette) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	pxScale := float64(size) / brand.MarkGrid
	for py := 0; py < size; py++ {
		v := (float64(py) + 0.5) / pxScale
		for px := 0; px < size; px++ {
			u := (float64(px) + 0.5) / pxScale
			c := brand.MarkSample(u, v, pxScale, pal)
			if c.A == 0 {
				continue
			}
			img.SetNRGBA(px, py, c)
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

func encodeICO(sizes []int, pal brand.MarkPalette) ([]byte, error) {
	type frame struct {
		size int
		data []byte
	}
	frames := make([]frame, 0, len(sizes))
	for _, size := range sizes {
		data, err := encodePNG(renderMark(size, pal))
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

func hexRGB(c brand.MarkRGB) string {
	return fmt.Sprintf("#%02x%02x%02x", int(math.Round(c.R)), int(math.Round(c.G)), int(math.Round(c.B)))
}

func svgMark(pal brand.MarkPalette) string {
	ink := hexRGB(pal.Ink)
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" width="512" height="512">` + "\n")
	fmt.Fprintf(&b, "  <path d=\"%s\" fill=\"%s\" stroke=\"%s\" stroke-width=\"%s\" stroke-linejoin=\"round\" paint-order=\"stroke\"/>\n",
		brand.MarkBodyPath, hexRGB(pal.Body), ink, num(brand.MarkBodyStrokeW))
	for _, e := range brand.MarkEyes {
		fmt.Fprintf(&b, "  <rect x=\"%s\" y=\"%s\" width=\"%s\" height=\"%s\" rx=\"%s\" fill=\"%s\"/>\n",
			num(e.X), num(e.Y), num(e.W), num(e.H), num(e.RX), ink)
	}
	fmt.Fprintf(&b, "  <circle cx=\"%s\" cy=\"%s\" r=\"%s\" fill=\"%s\" stroke=\"%s\" stroke-width=\"%s\" paint-order=\"stroke\"/>\n",
		num(brand.MarkDotCX), num(brand.MarkDotCY), num(brand.MarkDotR), hexRGB(pal.Dot), ink, num(brand.MarkDotStrokeW))
	b.WriteString("</svg>\n")
	return b.String()
}

func parseBG(hex string) color.NRGBA {
	var v uint32
	_, _ = fmt.Sscanf(strings.TrimPrefix(hex, "#"), "%06x", &v)
	return color.NRGBA{R: uint8((v >> 16) & 0xff), G: uint8((v >> 8) & 0xff), B: uint8(v & 0xff), A: 255}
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
		bg  string
		pal brand.MarkPalette
	}{
		{"#0b1020", brand.DefaultMarkPalette},
		{"#f2f6fd", brand.DefaultMarkPalette},
		{"#f4efe6", brand.DefaultMarkPalette},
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
			img := renderMark(size, row.pal)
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

	pal := brand.DefaultMarkPalette
	logoPNG, err := encodePNG(renderMark(512, pal))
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
		if err := writeFile(filepath.Join(*docsDir, "orbit-icon.svg"), []byte(svgMark(pal))); err != nil {
			fail(err)
		}
	}
	ico, err := encodeICO([]int{16, 24, 32, 48, 64, 128, 256}, pal)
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
