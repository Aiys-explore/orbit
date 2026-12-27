package hud

import (
	"image"
	imgcolor "image/color"
	"image/draw"
	"image/png"
	"os"
	"testing"
	"time"

	"orbit/internal/model"
)

// TestBotPreview renders isolated samples and three full-size native scenes.
// Set ORBIT_BOT_PREVIEW to a new PNG path. Never overwrite a previous export.
func TestBotPreview(t *testing.T) {
	path := os.Getenv("ORBIT_BOT_PREVIEW")
	if path == "" {
		t.Skip("set ORBIT_BOT_PREVIEW to export")
	}
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	rgba := func(c *canvas) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, c.w, c.h))
		for i, p := range c.pix {
			img.SetRGBA(i%c.w, i/c.w, imgcolor.RGBA{uint8(p >> 16), uint8(p >> 8), uint8(p), uint8(p >> 24)})
		}
		return img
	}
	c := newCanvas(912, 820)
	ink := lightPalette.text
	c.fillRoundRect(0, 0, 912, 820, 0, lightPalette.panelBody[0].col, 1)
	te.drawLine(c, "Orbit", 30, 36, 25, 700, ink, 1, 0)
	for i, name := range []string{"Claude", "Codex", "ZCode", "MiniMax", "DeepSeek"} {
		te.drawCentered(c, name, 235+145*float64(i), 36, 17, 600, ink, 1)
	}
	for i, label := range []string{"待机片段 A", "待机片段 B", "悬停 · 右上", "收到消息", "睡眠", "静态 · 消息"} {
		y := 114 + i*108
		th := paletteFor([]string{ThemeLight, ThemeLight, ThemeWarm, ThemeWarm, ThemeDark, ThemeDark}[i])
		c.fillRoundRect(16, float64(y-53), 880, 106, 14, th.capsuleBody[0].col, 1)
		te.drawLine(c, label, 32, y, 16, 500, th.text, 1, 0)
		for j, agent := range AgentOrder {
			sec := 1 + 1.6*agentSeed(agent)
			status, a := model.StatusIdle, botAnim{}
			switch i {
			case 0:
				sec += 0.48
			case 1:
				sec += 1.35
			case 2:
				a = botAnim{hovered: true, lookX: 0.55, lookY: -0.5}
			case 3:
				a = botAnim{recvOn: true, recvP: 0.9}
			case 4:
				a.sleeping = true
			case 5:
				a.still, a.talking = true, true
				status = []model.Status{model.StatusWaitingApproval, model.StatusWorking, model.StatusIdle, model.StatusDone, model.StatusError}[j]
			}
			drawBot(c, agent, status, 235+145*float64(j), float64(y), 72, sec, a)
		}
	}
	out := rgba(c)
	start := time.Unix(1700000000, 0)
	cv := newCanvas(CanvasW, CanvasH)
	for i, theme := range []string{ThemeDark, ThemeLight, ThemeWarm} {
		d := DefaultDock()
		d.Scale = 1
		d.Mode = []string{"classic", "glass", "float"}[i]
		v := demoViewForPhase([]int{2, 0, 1}[i], start)
		l := computeLayout(te, v, d, Rect{0, 0, 1920, 1080})
		sc := scene{view: v, lay: &l, theme: theme, start: start, now: start.Add(5 * time.Second)}
		drawScene(cv, te, &sc)
		edges := [...]int{0, 380, 646, 912}
		dst := image.Rect(edges[i], 722, edges[i+1], 818)
		if l.capsule.w+8 > float64(dst.Dx()) {
			t.Fatalf("%s capsule would be cropped", d.Mode)
		}
		draw.Draw(out, dst, rgba(cv), image.Pt(CanvasW/2-dst.Dx()/2, 0), draw.Over)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(f, out)
	if closeErr := f.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err != nil {
		t.Fatal(err)
	}
}
