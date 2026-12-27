//go:build windows

package hud

import (
	"errors"
	"math"
	"strings"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	gdi32DLL  = syscall.NewLazyDLL("gdi32.dll")
	user32DLL = syscall.NewLazyDLL("user32.dll")

	procCreateCompatibleDC    = gdi32DLL.NewProc("CreateCompatibleDC")
	procCreateDIBSection      = gdi32DLL.NewProc("CreateDIBSection")
	procSelectObject          = gdi32DLL.NewProc("SelectObject")
	procDeleteObject          = gdi32DLL.NewProc("DeleteObject")
	procDeleteDC              = gdi32DLL.NewProc("DeleteDC")
	procCreateFontW           = gdi32DLL.NewProc("CreateFontW")
	procSetBkMode             = gdi32DLL.NewProc("SetBkMode")
	procSetTextColor          = gdi32DLL.NewProc("SetTextColor")
	procDrawTextW             = user32DLL.NewProc("DrawTextW")
	procGetTextExtentPoint32W = gdi32DLL.NewProc("GetTextExtentPoint32W")
	procGdiFlush              = gdi32DLL.NewProc("GdiFlush")
)

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type bitmapInfo struct {
	header bitmapInfoHeader
	colors [3]uint32
}

// createDIBSection creates a top-down 32bpp DIB selected into a fresh memory DC.
// The returned bits pointer is the top-left pixel of the bitmap.
func createDIBSection(w, h int) (dc, bmp uintptr, bits unsafe.Pointer, old uintptr, err error) {
	dc, _, _ = procCreateCompatibleDC.Call(0)
	if dc == 0 {
		return 0, 0, nil, 0, errors.New("CreateCompatibleDC failed")
	}
	bi := bitmapInfo{}
	bi.header.biSize = uint32(unsafe.Sizeof(bitmapInfoHeader{}))
	bi.header.biWidth = int32(w)
	bi.header.biHeight = -int32(h)
	bi.header.biPlanes = 1
	bi.header.biBitCount = 32
	bi.header.biCompression = 0 // BI_RGB
	bmp, _, callErr := procCreateDIBSection.Call(
		dc,
		uintptr(unsafe.Pointer(&bi)),
		0, // DIB_RGB_COLORS
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if bmp == 0 || bits == nil {
		if bmp != 0 {
			procDeleteObject.Call(bmp)
		}
		procDeleteDC.Call(dc)
		return 0, 0, nil, 0, errors.New("CreateDIBSection failed: " + callErr.Error())
	}
	old, _, _ = procSelectObject.Call(dc, bmp)
	return dc, bmp, bits, old, nil
}

func destroyDIBSection(dc, bmp, old uintptr) {
	if dc != 0 {
		if old != 0 {
			procSelectObject.Call(dc, old)
		}
		procDeleteDC.Call(dc)
	}
	if bmp != 0 {
		procDeleteObject.Call(bmp)
	}
}

const (
	scratchTextW       = 704
	scratchTextH       = 96
	textCacheMax       = 700
	textMaskBudget     = 1 << 20
	maxCachedTextBytes = 1024
)

type textKey struct {
	text   string
	px     int
	weight int
	maxW   int
}

type textValue struct {
	m *bitmapMask
	w int
}

type measureKey struct {
	text   string
	px     int
	weight int
}

// textEngine rasterizes GDI text into coverage masks and caches them.
type textEngine struct {
	dc        uintptr
	bmp       uintptr
	old       uintptr
	bits      unsafe.Pointer
	fonts     map[int]uintptr
	masks     map[textKey]textValue
	maskBytes int
	widths    map[measureKey]int
}

func newTextEngine() (*textEngine, error) {
	dc, bmp, bits, old, err := createDIBSection(scratchTextW, scratchTextH)
	if err != nil {
		return nil, err
	}
	te := &textEngine{
		dc:     dc,
		bmp:    bmp,
		old:    old,
		bits:   bits,
		fonts:  make(map[int]uintptr),
		masks:  make(map[textKey]textValue),
		widths: make(map[measureKey]int),
	}
	procSetBkMode.Call(dc, 1)           // TRANSPARENT
	procSetTextColor.Call(dc, 0xFFFFFF) // white
	return te, nil
}

func (te *textEngine) close() {
	for _, f := range te.fonts {
		if f != 0 {
			procDeleteObject.Call(f)
		}
	}
	te.fonts = make(map[int]uintptr)
	destroyDIBSection(te.dc, te.bmp, te.old)
	te.dc, te.bmp, te.old, te.bits = 0, 0, 0, nil
}

// normalizeWeight selects the font face used by the HUD. All HUD text uses
// Microsoft YaHei UI's real Regular face (400): Bold looked too heavy in the
// capsule and panels, and intermediate weights such as 600 make GDI synthesize
// a smeared faux-bold. Hierarchy comes from size, color and spacing instead.
func normalizeWeight(weight int) int {
	return 400
}

func (te *textEngine) font(px, weight int) uintptr {
	if px < 8 {
		px = 8
	}
	weight = normalizeWeight(weight)
	key := px*1000 + weight
	if f, ok := te.fonts[key]; ok {
		return f
	}
	face, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	f, _, _ := procCreateFontW.Call(
		uintptr(int32(-px)), // character height
		0,                   // average width
		0,                   // escapement
		0,                   // orientation
		uintptr(weight),
		0, // italic
		0, // underline
		0, // strikeout
		1, // DEFAULT_CHARSET
		0, // OUT_DEFAULT_PRECIS
		0, // CLIP_DEFAULT_PRECIS
		5, // CLEARTYPE_QUALITY; masks take max(R,G,B), so only coverage survives
		0, // DEFAULT_PITCH | FF_DONTCARE
		uintptr(unsafe.Pointer(face)),
	)
	if f == 0 {
		return 0
	}
	te.fonts[key] = f
	return f
}

// measure returns the natural pixel width of text.
func (te *textEngine) measure(text string, px, weight int) int {
	if text == "" {
		return 0
	}
	if px < 8 {
		px = 8
	}
	weight = normalizeWeight(weight)
	key := measureKey{text: text, px: px, weight: weight}
	if w, ok := te.widths[key]; ok {
		return w
	}
	if len(te.widths) >= textCacheMax {
		te.widths = make(map[measureKey]int)
	}
	f := te.font(px, weight)
	if f == 0 {
		return len([]rune(text)) * px
	}
	old, _, _ := procSelectObject.Call(te.dc, f)
	u := utf16.Encode([]rune(text))
	var size struct{ cx, cy int32 }
	procGetTextExtentPoint32W.Call(
		te.dc,
		uintptr(unsafe.Pointer(&u[0])),
		uintptr(len(u)),
		uintptr(unsafe.Pointer(&size)),
	)
	procSelectObject.Call(te.dc, old)
	w := int(size.cx)
	if len(text) <= maxCachedTextBytes {
		key.text = strings.Clone(text)
		te.widths[key] = w
	}
	return w
}

// mask rasterizes text into a grayscale coverage mask, truncating with an
// ellipsis when maxW is exceeded.
func (te *textEngine) mask(text string, px, weight, maxW int) (*bitmapMask, int) {
	if text == "" {
		return nil, 0
	}
	if px < 8 {
		px = 8
	}
	weight = normalizeWeight(weight)
	if maxW <= 0 || maxW > scratchTextW-4 {
		maxW = scratchTextW - 4
	}
	key := textKey{text: text, px: px, weight: weight, maxW: maxW}
	if v, ok := te.masks[key]; ok {
		return v.m, v.w
	}
	natural := te.measure(text, px, weight)
	w := natural + 2
	if w > maxW {
		w = maxW
	}
	if w > scratchTextW {
		w = scratchTextW
	}
	if w < 1 {
		w = 1
	}
	h := int(float64(px)*1.45) + 2
	if h < px+4 {
		h = px + 4
	}
	if h > scratchTextH {
		h = scratchTextH
	}

	pix := unsafe.Slice((*uint32)(te.bits), scratchTextW*scratchTextH)
	for y := 0; y < h; y++ {
		row := pix[y*scratchTextW : y*scratchTextW+w]
		for i := range row {
			row[i] = 0
		}
	}
	f := te.font(px, weight)
	if f == 0 {
		return nil, 0
	}
	old, _, _ := procSelectObject.Call(te.dc, f)
	u := utf16.Encode([]rune(text))
	rc := struct{ left, top, right, bottom int32 }{0, 0, int32(w), int32(h)}
	const flags = 0x00000020 | 0x00000004 | 0x00000800 | 0x00008000 // SINGLELINE|VCENTER|NOPREFIX|END_ELLIPSIS
	procDrawTextW.Call(
		te.dc,
		uintptr(unsafe.Pointer(&u[0])),
		uintptr(len(u)),
		uintptr(unsafe.Pointer(&rc)),
		uintptr(flags),
	)
	procGdiFlush.Call()
	procSelectObject.Call(te.dc, old)

	m := &bitmapMask{w: w, h: h, a: make([]uint8, w*h)}
	for y := 0; y < h; y++ {
		row := pix[y*scratchTextW : y*scratchTextW+w]
		for x := 0; x < w; x++ {
			v := row[x]
			cov := uint8(v & 0xff)
			if g := uint8((v >> 8) & 0xff); g > cov {
				cov = g
			}
			if r := uint8((v >> 16) & 0xff); r > cov {
				cov = r
			}
			m.a[y*w+x] = cov
		}
	}
	if len(text) <= maxCachedTextBytes {
		// Long sessions can produce many distinct titles and countdowns.
		// Limit coverage bytes as well as entries. Clone keys so a short
		// substring cannot pin an entire source message in the cache.
		if len(te.masks) >= textCacheMax || te.maskBytes+len(m.a) > textMaskBudget {
			clear(te.masks)
			te.maskBytes = 0
		}
		key.text = strings.Clone(text)
		te.masks[key] = textValue{m: m, w: w}
		te.maskBytes += len(m.a)
	}
	return m, w
}

// drawLine draws text vertically centered on centerY, starting at x. maxW <= 0
// disables truncation. It returns the width reserved for the text.
func (te *textEngine) drawLine(c *canvas, text string, x, centerY, px, weight int, col color, alpha float64, maxW int) int {
	if text == "" || alpha <= 0 {
		return 0
	}
	m, w := te.mask(text, px, weight, maxW)
	if m == nil || m.w == 0 {
		return 0
	}
	c.drawMask(x, centerY-m.h/2, m, col, alpha)
	return w
}

func (te *textEngine) drawCentered(c *canvas, text string, cx float64, centerY, px, weight int, col color, alpha float64) int {
	w := te.measure(text, px, weight)
	if w <= 0 {
		return 0
	}
	te.drawLine(c, text, int(math.Round(cx-float64(w)/2)), centerY, px, weight, col, alpha, w+4)
	return w
}

func (te *textEngine) drawRight(c *canvas, text string, rightX float64, centerY, px, weight int, col color, alpha float64) int {
	w := te.measure(text, px, weight)
	if w <= 0 {
		return 0
	}
	te.drawLine(c, text, int(math.Round(rightX-float64(w))), centerY, px, weight, col, alpha, w+4)
	return w
}
