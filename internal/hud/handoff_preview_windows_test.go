package hud

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"orbit/internal/model"
)

// Drive both directions through the production snapshot tracker. Never send
// real messages. ORBIT_HANDOFF_PREVIEW optionally exports the native frames.
func TestMessageRoundTrip(t *testing.T) {
	h := greetingFixture(t)
	h.dock.Scale = 1.25
	var snap model.Snapshot
	for _, id := range []string{"codex", "zcode", "minimax-code"} {
		snap.Clients = append(snap.Clients, model.ClientInfo{Agent: id, Installed: true})
	}
	h.applySnapshot(h.start, snap)
	if len(h.lay.marks) != 3 || len(h.flights) != 0 {
		t.Fatal("initial state")
	}
	dir := os.Getenv("ORBIT_HANDOFF_PREVIEW")
	if dir != "" {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	capCanvas := newCanvas(CanvasW, CanvasH)
	board := newCanvas(724, 412)
	for n := 0; n < 96; n++ {
		now := h.start.Add(time.Duration(n) * 50 * time.Millisecond)
		if n == 10 {
			snap.AgentMessages = []model.AgentMessage{{ID: "local-demo", State: "delivered", FromAgent: "codex", ToAgent: "minimax-code"}}
		}
		if n == 52 {
			snap.AgentMessages[0].Replies = []model.AgentReply{{ID: "local-reply", FromAgent: "minimax-code", AutoDelivered: true}}
		}
		h.applySnapshot(now, snap)
		h.pruneFlights(now)
		flights := h.activeFlights(now)
		send, reply := n >= 10 && n < 40, n >= 52 && n < 82
		if send || reply {
			from, to := "codex", "minimax-code"
			if reply {
				from, to = to, from
			}
			if len(flights) != 1 || flights[0].from != from || flights[0].to != to || len(h.talkUntil) != 0 {
				t.Fatalf("incorrect flight at frame %d: %+v", n, flights)
			}
		} else if len(flights) != 0 {
			t.Fatalf("replayed an old message at frame %d", n)
		}
		sc := scene{view: h.view, lay: &h.lay, theme: ThemeLight, start: h.start, now: now, flights: flights}
		if dir == "" && n != 25 && n != 67 {
			continue
		}
		drawScene(capCanvas, h.te, &sc)
		if n == 25 || n == 67 {
			plain := newCanvas(CanvasW, CanvasH)
			sc.flights = nil
			drawScene(plain, h.te, &sc)
			changes := 0
			for i, p := range plain.pix {
				if p != capCanvas.pix[i] {
					changes++
				}
			}
			if changes < 50 {
				t.Fatalf("flight not visible at %d: %d pixels", n, changes)
			}
		}
		if dir == "" {
			continue
		}
		ink, muted := rgb(20, 43, 78), rgb(66, 92, 130)
		board.fillRoundRect(0, 0, 724, 412, 0, rgb(235, 245, 255), 1)
		drawLogo(board, 25, 15, 42, &lightPalette)
		h.te.drawLine(board, "Orbit   /   消息往返", 80, 37, 23, 700, ink, 1, 0)
		h.te.drawRight(board, "模拟会话   ·   原生动画", 698, 37, 15, 400, muted, 1)
		board.fillRoundRect(18, 72, 688, 191, 20, rgb(255, 255, 255), 1)
		title := "Codex   →   MiniMax Code"
		if n >= 48 {
			title = "MiniMax Code   →   Codex"
		}
		h.te.drawCentered(board, title, 362, 98, 18, 600, ink, 1)
		for j, p := range capCanvas.pix[:CanvasW*96] {
			if p>>24 != 0 {
				board.blendPremul(362+j%CanvasW-CanvasW/2, 114+j/CanvasW, float64(p>>24)/255, float64((p>>16)&255), float64((p>>8)&255), float64(p&255))
			}
		}
		phase := "等待消息"
		if send || reply {
			phase = "拉出气泡"
			if flights[0].p >= flightPullEnd {
				phase = "飞向对方"
			}
			if flights[0].p >= flightDeliverStart {
				phase = "收到消息"
			}
		} else if n >= 82 {
			phase = "已回复"
		} else if n >= 40 {
			phase = "等待回复"
		}
		h.te.drawCentered(board, phase, 362, 230, 17, 600, rgb(16, 102, 192), 1)
		board.fillRoundRect(18, 268, 688, 136, 20, rgb(24, 44, 73), 1)
		h.te.drawLine(board, "OpenCode   /   工作中", 45, 321, 18, 600, rgb(247, 251, 255), 1, 0)
		h.te.drawLine(board, "22 px     32 px     44 px     96 px", 45, 355, 14, 400, rgb(190, 218, 250), 1, 0)
		for i, size := range []float64{22, 32, 44, 96} {
			drawBot(board, "opencode", model.StatusWorking, []float64{341, 410, 490, 607}[i], 339, size, sc.elapsed(), botAnim{})
		}
		writeHudFrame(t, dir, board, 724, 412, n)
	}
}

// Read the final composite, not an intermediate dot layer. At the smallest
// pulse the middle dot overlaps the dark square and used to disappear.
func TestOpenCodeWorkDotsStayVisible(t *testing.T) {
	c := newCanvas(144, 144)
	for _, size := range []float64{22, 24, 32, 44, 96} {
		for n := -1; n < 80; n++ {
			c.clear()
			still := n < 0
			sec := float64(n) / 120
			y := 72.0
			if !still {
				y += botBob(model.StatusWorking, sec, agentSeed("opencode"), -1, false, size/72)
			}
			drawBot(c, "opencode", model.StatusWorking, 72, 72, size, sec, botAnim{still: still})
			var seen [3]bool
			for j, p := range c.pix {
				red, green, blue := int(p>>16&255), int(p>>8&255), int(p&255)
				if blue < 166 || green-red < 38 || blue-green < 19 {
					continue
				}
				dx, dy := float64(j%144)+.5-72, float64(j/144)+.5-y
				if math.Hypot(dx, dy) < .45*size {
					continue
				}
				for i, angle := range []float64{-2.55, -2.25, -1.95} {
					if math.Abs(math.Atan2(dy, dx)-angle) < .115 {
						seen[i] = true
					}
				}
			}
			if seen != [3]bool{true, true, true} {
				t.Fatalf("size %.0f frame %d dots %v", size, n, seen)
			}
		}
	}
}

func writeHudFrame(t *testing.T, dir string, c *canvas, w, height, n int) {
	frame := image.NewRGBA(image.Rect(0, 0, w, height))
	for j, p := range c.pix {
		frame.Pix[4*j], frame.Pix[4*j+1], frame.Pix[4*j+2], frame.Pix[4*j+3] = uint8(p>>16), uint8(p>>8), uint8(p), uint8(p>>24)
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
