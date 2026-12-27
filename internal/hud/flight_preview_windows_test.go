package hud

import (
	"os"
	"testing"
	"time"

	"orbit/internal/model"
)

// ORBIT_FLIGHT_FRAMES must be a fresh directory. Encode its %03d.png
// sequence at 20 fps. Gemini is a synthetic endpoint, not a transport test.
func TestFlightPreview(t *testing.T) {
	dir := os.Getenv("ORBIT_FLIGHT_FRAMES")
	if dir == "" {
		t.Skip("set ORBIT_FLIGHT_FRAMES to export")
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	h := greetingFixture(t)
	h.dock.Text = 0
	var snap model.Snapshot
	for _, id := range []string{"codex", "zcode", "minimax-code", "gemini"} {
		snap.Clients = append(snap.Clients, model.ClientInfo{Agent: id, Installed: true})
	}
	h.applySnapshot(h.start, snap)
	if len(h.lay.marks) != 4 {
		t.Fatal(h.lay.marks)
	}
	const w, height = 864, 468
	board, layer := newCanvas(w, height), newCanvas(w, height)
	ink, muted, blue := rgb(22, 43, 75), rgb(73, 98, 134), rgb(33, 99, 195)
	for n := 0; n < 94; n++ {
		now := h.start.Add(time.Duration(n) * pokeAnimStep)
		switch n {
		case 0:
			snap.AgentMessages = []model.AgentMessage{{ID: "sim", FromAgent: "codex", ToAgent: "gemini", State: "queued"}}
		case 16:
			snap.AgentMessages[0].State = "delivered"
		case 21:
			snap.AgentMessages[0].Replies = []model.AgentReply{{ID: "sim-reply", FromAgent: "gemini", AutoPending: true}}
		case 24:
			r := &snap.AgentMessages[0].Replies[0]
			r.AutoPending, r.AutoDelivered = false, true
		}
		h.applySnapshot(now, snap)
		h.pruneFlights(now)
		sc := scene{view: h.view, lay: &h.lay, theme: ThemeLight, start: h.start, now: now, flights: h.activeFlights(now), talking: h.talkingNow(now)}
		board.fillRoundRect(0, 0, w, height, 0, rgb(234, 243, 255), 1)
		drawLogo(board, 32, 18, 38, &lightPalette)
		h.te.drawLine(board, "Orbit   /   消息往返", 82, 37, 24, 700, ink, 1, 0)
		h.te.drawRight(board, "合成快照    ·    Gemini 通信仅为模拟", w-32, 37, 16, 500, muted, 1)
		board.fillRoundRect(20, 74, w-40, 263, 24, rgb(255, 255, 255), 1)
		h.te.drawLine(board, "动作放大   3.5×", 48, 104, 16, 600, muted, 1, 0)
		title := "Codex   →   Gemini      已入队，等待投递"
		if len(sc.flights) > 0 {
			f := sc.flights[0]
			title = "Codex   →   Gemini"
			if f.from == "gemini" {
				title = "Gemini   →   Codex"
			}
			switch {
			case f.p < flightPullEnd:
				title += "      已投递"
			case f.p < flightDeliverStart:
				title += "      双方追随"
			default:
				title += "      接收方点头"
			}
		} else if n >= 76 {
			title = "往返完成"
		}
		h.te.drawRight(board, title, w-48, 104, 19, 600, blue, 1)

		// Re-render at a larger scale for inspection, without resizing a
		// raster. The two comparison scenes retain production dimensions.
		paint := func(cx, cy, scale float64, quiet bool) {
			l := h.lay
			l.scale = scale
			l.capsule.w *= scale
			l.capsule.h *= scale
			l.capsule.x, l.capsule.y = cx-l.capsule.w/2, cy-l.capsule.h/2
			l.dock.QuietIdle = quiet
			sc.lay, sc.quiet = &l, quiet
			drawScene(layer, h.te, &sc)
			for j, p := range layer.pix {
				if p>>24 != 0 {
					board.blendPremul(j%w, j/w, float64(p>>24)/255, float64(p>>16&255), float64(p>>8&255), float64(p&255))
				}
			}
		}
		paint(w/2, 224, 3.5, false)
		board.fillRoundRect(20, 351, w-40, 100, 22, rgb(28, 47, 76), 1)
		sc.theme = ThemeDark
		h.te.drawLine(board, "原尺寸   1×", 54, 401, 17, 600, colWhite, 1, 0)
		paint(286, 401, 1, false)
		h.te.drawLine(board, "安静待机", 474, 401, 17, 600, colWhite, 1, 0)
		paint(690, 401, 1, true)
		writeHudFrame(t, dir, board, w, height, n)
	}
}
