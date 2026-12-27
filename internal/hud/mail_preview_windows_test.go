package hud

import (
	"os"
	"testing"
	"time"

	"orbit/internal/model"
	"orbit/internal/store"
)

// Exercise the inbox and the HUD together with no server, config or state
// file. ORBIT_MAIL_FRAMES optionally exports a new 20 fps PNG sequence.
func TestQueuedMailRoundTrip(t *testing.T) {
	dir := os.Getenv("ORBIT_MAIL_FRAMES")
	if dir != "" {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	st := store.New("")
	a := st.EnsureAgentSession("gemini", "demo-a")
	b := st.EnsureAgentSession("opencode", "demo-b")
	clients := []model.ClientInfo{{Agent: a.Agent, Installed: true}, {Agent: "cursor", Installed: true}, {Agent: b.Agent, Installed: true}}
	h := greetingFixture(t)
	h.dock.Text = 0
	h.applySnapshot(h.start, st.HUDSnapshot(clients))
	root := st.AddAgentMessage(model.AgentMessage{ID: "letter", FromKey: a.Key, FromAgent: a.Agent,
		ToKey: b.Key, ToAgent: b.Agent, DeliveryMessageID: "out"})
	st.AddMessage(model.Message{ID: "out", From: "agent:" + a.Agent, SessionKey: b.Key, Agent: b.Agent, Delivery: "mcp-inbox"})
	collect := func(key, id string) {
		t.Helper()
		rows := st.ReadInbox(key, 1)
		if len(rows) != 1 || rows[0]["id"] != id || len(st.ReadInbox(key, 1)) != 0 {
			t.Fatal("expected one collection", key, rows)
		}
	}
	const w, height = 820, 436
	var board, layer *canvas
	if dir != "" {
		board, layer = newCanvas(w, height), newCanvas(w, height)
	}
	var lastKey string
	for n := 0; n < 168; n++ {
		now := h.start.Add(time.Duration(n) * pokeAnimStep)
		switch n {
		case 52:
			collect(b.Key, root.ID)
		case 90:
			_, ok := st.RecordAgentReply(root.ID,
				model.AgentReply{ID: "answer", FromAgent: b.Agent, FromKey: b.Key, DeliveryMessageID: "back"},
				model.AgentMessage{ID: "answer", ReplyTo: root.ID, FromKey: b.Key, FromAgent: b.Agent,
					ToKey: a.Key, ToAgent: a.Agent, DeliveryMessageID: "back"},
				&model.Message{ID: "back", From: "agent:" + b.Agent, SessionKey: a.Key, Agent: a.Agent, Delivery: "mcp-inbox"})
			if !ok {
				t.Fatal("missing parent")
			}
		case 120:
			collect(a.Key, "answer")
		}
		h.applySnapshot(now, st.HUDSnapshot(clients))
		h.pruneFlights(now)
		sc := scene{view: h.view, lay: &h.lay, theme: ThemeLight, start: h.start, now: now, flights: h.activeFlights(now)}
		from, to, waiting, flying := a.Agent, b.Agent, n < 52, n >= 52 && n < 82
		if n >= 90 {
			from, to, waiting, flying = b.Agent, a.Agent, n < 120, n >= 120 && n < 150
		}
		if len(h.talkUntil) != 0 || (waiting && (len(h.view.queued) != 1 || !h.view.queued[to])) ||
			(!waiting && len(h.view.queued) != 0) || (!flying && len(sc.flights) != 0) ||
			(flying && (len(sc.flights) != 1 || sc.flights[0].from != from || sc.flights[0].to != to)) {
			t.Fatalf("frame %d: mail %v, flights %v, talking %v", n, h.view.queued, sc.flights, h.talkUntil)
		}
		if dir == "" {
			continue
		}
		// Hold idle frames at the HUD's own cadence, even in a 20 fps GIF.
		key := h.sceneKey(now)
		if key == lastKey {
			writeHudFrame(t, dir, board, w, height, n)
			continue
		}
		lastKey = key
		title := "OpenCode 已取信"
		switch {
		case n < 52:
			title = "OpenCode 有信待取"
		case n >= 150:
			title = "往返完成"
		case n >= 120:
			title = "Gemini 已收取回复"
		case n >= 90:
			title = "Gemini 有回信待取"
		}
		ink, muted, blue := rgb(21, 43, 77), rgb(70, 92, 124), rgb(22, 93, 185)
		board.fillRoundRect(0, 0, w, height, 0, rgb(234, 243, 255), 1)
		drawLogo(board, 28, 15, 38, &lightPalette)
		h.te.drawLine(board, "Orbit   /   消息往返", 78, 34, 23, 700, ink, 1, 0)
		h.te.drawRight(board, "RC9    ·    模拟会话", w-30, 34, 16, 500, muted, 1)
		board.fillRoundRect(18, 68, w-36, 249, 22, colWhite, 1)
		h.te.drawLine(board, title, 48, 99, 21, 600, blue, 1, 0)
		h.te.drawRight(board, "动作放大   3.5×", w-48, 99, 16, 500, muted, 1)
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
		paint(w/2, 211, 3.5, false)
		board.fillRoundRect(18, 329, w-36, 91, 20, rgb(28, 47, 76), 1)
		sc.theme = ThemeDark
		h.te.drawLine(board, "原尺寸   1×", 52, 374, 17, 600, colWhite, 1, 0)
		paint(270, 374, 1, false)
		h.te.drawLine(board, "安静待机", 452, 374, 17, 600, colWhite, 1, 0)
		paint(661, 374, 1, true)
		writeHudFrame(t, dir, board, w, height, n)
	}
}
