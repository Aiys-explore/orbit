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

	"orbit/internal/model"
)

// ORBIT_GREETING_PREVIEW must name a new directory. This uses the native
// layout, tick state and rasterizer. No OS input or visible HWND is needed.
func TestGreetingPreview(t *testing.T) {
	dir := os.Getenv("ORBIT_GREETING_PREVIEW")
	if dir == "" {
		t.Skip("set ORBIT_GREETING_PREVIEW to export native comparison frames")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cast := []*hudWindow{
		greetingFixture(t, "claude", "codex", "zcode", "minimax-code", "deepseek"),
		greetingFixture(t, "gemini", "cursor", "opencode", "copilot", "qwen"),
	}
	for _, h := range cast {
		h.dock.Scale = 1.25
		h.rebuildLayout()
	}
	const w, height = 1040, 674
	board := newCanvas(w, height)
	frame := image.NewRGBA(image.Rect(0, 0, w, height))
	capCanvas := newCanvas(CanvasW, CanvasH)
	te := cast[0].te
	ink, muted, blue := rgb(20, 43, 78), rgb(66, 92, 130), rgb(14, 103, 190)
	for n := 0; n < 100; n++ {
		board.fillRoundRect(0, 0, w, height, 0, rgb(235, 245, 255), 1)
		drawLogo(board, 32, 15, 42, &lightPalette)
		te.drawLine(board, "Orbit   /   靠近时的问候", 86, 36, 24, 700, ink, 1, 0)
		te.drawRight(board, "原生离屏渲染   ·   同一条模拟指针轨迹", w-32, 36, 16, 400, muted, 1)
		te.drawCentered(board, "常规注视", 266, 91, 19, 600, muted, 1)
		te.drawCentered(board, "抬头眨眼   ·   邻座点头", 774, 91, 19, 600, blue, 1)
		for row, h := range cast {
			tick := time.Duration(n) * 50 * time.Millisecond
			now := h.start.Add(tick)
			local := tick.Seconds() - float64(row)*1.55
			x, y := h.lay.markCenter(row)
			near := idleBeat(math.Min(local-0.95, 0), 0, 0.88) * idleBeat(math.Max(local-2.21, 0), 0, 0.68)
			px := x + (1-near)*45
			py := y + (114-near*81)*h.lay.scaleFactor()
			h.updateGreeting(now, px, py, true)
			for col := 0; col < 2; col++ {
				cx, top := 266+508*col, 115+row*258
				board.fillRoundRect(float64(cx-242), float64(top), 484, 244, 20, rgb(255, 255, 255), 1)
				sc := scene{view: h.view, lay: &h.lay, theme: ThemeLight, start: h.start, now: now, pointerValid: true, pointerX: px, pointerY: py}
				if col == 1 {
					sc.greeting = h.greeting.animation
				}
				drawScene(capCanvas, te, &sc)
				for j, p := range capCanvas.pix[:CanvasW*90] {
					if p>>24 == 0 {
						continue
					}
					board.blendPremul(cx+j%CanvasW-CanvasW/2, top+8+j/CanvasW, float64(p>>24)/255, float64((p>>16)&255), float64((p>>8)&255), float64(p&255))
				}
				// Draw a small cursor reference over the sample, never over the faces below.
				u, v := px+float64(cx-CanvasW/2), py+float64(top+8)
				opacity := clamp01((120 - py) / 22)
				for j, colr := range []color{ink, rgb(255, 255, 255)} {
					width := 5.0 - 3*float64(j)
					board.strokeSegment(u, v, u+3, v+13, width, colr, opacity)
					board.strokeSegment(u, v, u+12, v+6, width, colr, opacity)
					board.strokeSegment(u, v, u+12, v+16, width, colr, opacity)
				}
				for k := 0; k < 2; k++ {
					i := row + k
					id := h.lay.marks[i].Agent
					mx, my := h.lay.markCenter(i)
					lx, ly := (px-mx)/h.lay.scaleFactor(), (py-my)/h.lay.scaleFactor()
					gx, gy, blend := pointerGaze(lx, ly)
					anim := botAnim{lookX: gx, lookY: gy, idleBlend: blend, greeting: sc.greeting.sample(id, now, true)}
					bx := float64(cx - 82 + 164*k)
					drawBot(board, id, model.StatusIdle, bx, float64(top+159), 112, tick.Seconds(), anim)
					te.drawCentered(board, AgentName(id), bx, top+221, 15, 500, ink, 1)
				}
			}
		}
		te.drawCentered(board, "胶囊按 125% 缩放绘制   ·   下方为角色特写   ·   实际触发后冷却 8 秒", w/2, 649, 15, 400, muted, 1)
		for j, p := range board.pix {
			frame.SetRGBA(j%w, j/w, imgcolor.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), uint8(p >> 24)})
		}
		f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("frame-%03d.png", n)), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, frame)
		if e := f.Close(); e != nil {
			t.Fatal(e)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}
