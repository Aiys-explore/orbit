package hud

import (
	"fmt"
	"image"
	imgcolor "image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"orbit/internal/model"
)

// Render the real native primitives. Align the start of the gestures only
// for comparison. Production keeps its staggered scene clock.
func TestIdleActionPreview(t *testing.T) {
	dir := os.Getenv("ORBIT_IDLE_ACTION_PREVIEW")
	if dir == "" {
		t.Skip("set ORBIT_IDLE_ACTION_PREVIEW to a new output directory")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	cast := AgentOrder
	if os.Getenv("ORBIT_EXTRA_CAST") == "1" {
		cast = catalogOrder[len(AgentOrder):]
	}
	const width, height = 1080, 586
	c := newCanvas(width, height)
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	ink := rgb(24, 47, 80)
	muted := rgb(71, 99, 132)
	blue := rgb(15, 99, 180)
	for n := -1; n < 36; n++ {
		c.fillRoundRect(0, 0, width, height, 0, rgb(237, 246, 255), 1)
		drawLogo(c, 32, 16, 42, &lightPalette)
		te.drawLine(c, "Orbit   /   角色待机动作", 86, 37, 24, 700, ink, 1, 0)
		note := "动作起点已对齐   ·   桌面上错峰播放"
		if n < 0 {
			note = "各动作代表帧   ·   桌面上错峰播放"
		}
		te.drawRight(c, note, width-38, 38, 16, 400, muted, 1)
		for i, id := range cast {
			name := AgentName(id)
			te.drawCentered(c, name, float64(240+i*180), 98, 19, 600, ink, 1)
		}
		for row, action := range idleOptions {
			y := 202 + row*153
			bg := rgb(255, 255, 255)
			if row == 1 {
				bg = rgb(255, 248, 232)
			}
			if row == 2 {
				bg = rgb(28, 48, 77)
			}
			fg, label := ink, blue
			if row == 2 {
				fg, label = rgb(232, 243, 255), rgb(135, 207, 255)
			}
			c.fillRoundRect(24, float64(y-76), width-48, 145, 20, bg, 1)
			te.drawCentered(c, []string{"默认动作", "备选动作", "三档对照"}[row], 92, y-12, 18, 600, label, 1)
			te.drawCentered(c, []string{"放大 3 倍", "放大 3 倍", "原尺寸 32 px"}[row], 92, y+16, 14, 400, fg, 1)
			for i, id := range cast {
				x := float64(240 + i*180)
				at := func(which int) float64 {
					phase := float64(n)*0.1 - 0.45
					if n < 0 && isMonitor(id) {
						phase = .8
					} else if n < 0 {
						phase = [3][5]float64{{0.68, 1.69, 1, 0.48, 0.9}, {1, 0.6, 0.78, 1.15, 0.93}, {0, 0, 0, 0, 0}}[which][i]
					}
					return 1 + 1.6*agentSeed(id) + phase
				}
				if row < 2 {
					drawBot(c, id, model.StatusIdle, x, float64(y-17), 3*botSize, at(row), botAnim{action: action})
					te.drawCentered(c, actionNames[id][row], x, y+44, 16, 400, fg, 1)
				} else {
					for j, option := range idleOptions {
						cx := x + float64(j-1)*50
						drawBot(c, id, model.StatusIdle, cx, float64(y-10), botSize, at(j), botAnim{action: option})
						te.drawCentered(c, []string{"默认", "备选", "基础"}[j], cx, y+28, 13, 400, fg, 1)
					}
				}
			}
		}
		for j, p := range c.pix {
			img.SetRGBA(j%width, j/width, imgcolor.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), uint8(p >> 24)})
		}
		name := fmt.Sprintf("frame-%02d.png", n)
		if n < 0 {
			name = "Orbit-idle-actions.png"
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, img)
		if closeErr := f.Close(); closeErr != nil {
			t.Fatal(closeErr)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}
