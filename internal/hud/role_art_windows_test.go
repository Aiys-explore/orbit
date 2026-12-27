package hud

import (
	"fmt"
	"image"
	imgcolor "image/color"
	"image/png"
	"orbit/internal/model"
	"os"
	"path/filepath"
	"testing"
)

func TestStatusRoleArtwork(t *testing.T) {
	c := newCanvas(96, 96)
	for _, id := range catalogOrder[len(AgentOrder):] {
		r := agentHeadRaster(id)
		if r == nil || r.small == nil || r.small.small == nil || r.small.w != 64 || r.small.small.w != 32 || r.small.small.small != nil {
			t.Fatalf("%s missing sprite level", id)
		}
		for _, size := range []float64{22, 32, 44, 96} {
			for _, state := range []model.Status{model.StatusIdle, model.StatusWorking, model.StatusWaitingApproval, model.StatusDone, model.StatusError} {
				c.clear()
				drawBot(c, id, state, 48, 48, size, 0, botAnim{still: true})
				if c.pix[48*96+48]>>24 != 255 {
					t.Fatal(id, size, state, "missing centre")
				}
			}
		}
		if n := testing.AllocsPerRun(100, func() { drawBot(c, id, model.StatusIdle, 48, 48, 32, 1.8, botAnim{}) }); n != 0 {
			t.Fatal(id, "idle allocations", n)
		}
	}
	if dir := os.Getenv("ORBIT_ART_PREVIEW"); dir != "" {
		renderRoleSheet(t, dir)
	}
}

// Export exact native expressions at 1x and 3x. The demo clock is synthetic.
func renderRoleSheet(t *testing.T, dir string) {
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	const w, h = 1160, 612
	c := newCanvas(w, h)
	frame := image.NewRGBA(image.Rect(0, 0, w, h))
	ink, muted, blue := rgb(18, 46, 82), rgb(63, 93, 130), rgb(15, 100, 186)
	primary := []string{"Claude Code", "Codex", "ZCode", "MiniMax Code", "DeepSeek"}
	extra := []string{"Gemini CLI", "Cursor", "OpenCode", "GitHub Copilot CLI", "Qwen Code"}
	for n := 0; n < 120; n++ {
		sec := float64(n) / 20
		c.fillRoundRect(0, 0, w, h, 0, rgb(235, 245, 255), 1)
		drawLogo(c, 36, 16, 48, &lightPalette)
		te.drawLine(c, "Orbit   /   桌面角色", 98, 41, 27, 700, ink, 1, 0)
		te.drawRight(c, "原生绘制    ·    角色特写与桌面尺寸", w-38, 42, 17, 400, muted, 1)
		for row, names := range [][]string{primary, extra} {
			y := 85 + row*177
			c.fillRoundRect(28, float64(y), w-56, 167, 21, rgb(255, 255, 255), 1)
			for i, label := range names {
				id := catalogOrder[row*5+i]
				x := 140 + 220*float64(i)
				a := botAnim{still: n == 0}
				if n >= 69 && n < 110 {
					a.lookX = .76 * (idleBeat(sec, 4.03, .58) - idleBeat(sec, 5.02, .48))
					a.lookY = -.52 * idleBeat(sec, 4.03, .58)
				}
				drawBot(c, id, model.StatusIdle, x, float64(y+68), 96, sec, a)
				te.drawCentered(c, label, x, y+137, 18, 600, ink, 1)
			}
		}
		c.fillRoundRect(28, 441, w-56, 139, 21, rgb(24, 44, 73), 1)
		for j, st := range []model.Status{model.StatusIdle, model.StatusWorking, model.StatusWaitingApproval, model.StatusDone, model.StatusError} {
			x := 140 + 220*float64(j)
			te.drawCentered(c, []string{"待机", "工作", "等你审批", "完成", "出错"}[j], x, 479, 17, 500, rgb(212, 230, 255), 1)
			for i, id := range catalogOrder[5:] {
				drawBot(c, id, st, x+float64(i-2)*37, 531, 32, sec, botAnim{still: n == 0})
			}
		}
		te.drawCentered(c, "上方放大 3 倍    ·    下方为 32 px 实际绘制尺寸", w/2, 596, 14, 500, blue, 1)
		for j, p := range c.pix {
			frame.SetRGBA(j%w, j/w, imgcolor.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), uint8(p >> 24)})
		}
		f, err := os.OpenFile(filepath.Join(dir, fmt.Sprintf("%03d.png", n)), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, frame)
		if closeErr := f.Close(); err != nil || closeErr != nil {
			t.Fatal(err, closeErr)
		}
	}
}
