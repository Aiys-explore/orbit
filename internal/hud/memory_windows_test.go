package hud

import (
	"fmt"
	"strings"
	"testing"
)

func TestTextCacheBounded(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	for j := 0; j < 2500; j++ {
		text := fmt.Sprintf("session-%d %s", j, strings.Repeat("x", 70))
		m, _ := te.mask(text, 18, 400, 520)
		if m == nil || te.maskBytes > textMaskBudget || len(te.masks) > textCacheMax || len(te.widths) > textCacheMax {
			t.Fatal(j)
		}
	}
	size := 0
	for _, entry := range te.masks {
		size += len(entry.m.a)
	}
	if size != te.maskBytes {
		t.Fatal("mask bytes mismatch")
	}
	te.mask(strings.Repeat("x", maxCachedTextBytes+1), 18, 400, 520)
	if size != te.maskBytes {
		t.Fatal("oversized cache key retained")
	}
}

func TestIconBackdropReuse(t *testing.T) {
	c := newCanvas(CanvasW, CanvasH)
	for i := 0; i < 100; i++ {
		c.clear()
		rect := rectF{x: 120, y: 12, w: 400, h: 60}
		if i%2 == 1 {
			rect.w = 100
		}
		finish := iconLayer(c, rect, 60)
		c.pix[30*CanvasW+150] = 0xffffffff
		finish()
		if c.pix[30*CanvasW+150] != 0x99999999 {
			t.Fatal("incorrect opacity")
		}
		if cap(c.iconBackdrop) > CanvasW*CanvasH {
			t.Fatal("unbounded scratch")
		}
	}
}

func BenchmarkTranslucentIcons(b *testing.B) {
	c := newCanvas(CanvasW, CanvasH)
	rect := rectF{x: 120, y: 12, w: 400, h: 60}
	iconLayer(c, rect, 60)()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		finish := iconLayer(c, rect, 60)
		c.pix[30*CanvasW+150] = 0xffffffff
		finish()
	}
}
