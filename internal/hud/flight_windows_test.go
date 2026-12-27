package hud

import (
	"math"
	"slices"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestFlightDelivery(t *testing.T) {
	var tracker talkTracker
	snap := model.Snapshot{AgentMessages: []model.AgentMessage{
		{ID: "old", FromAgent: "codex", ToAgent: "gemini", State: "delivered",
			Replies: []model.AgentReply{{ID: "seen", Read: true}}},
	}}
	expect := func(want ...talkFlight) {
		t.Helper()
		c := tracker.ingest(snap)
		if !slices.Equal(c.flights, want) || (len(want) == 0 && len(c.agents) > 0) {
			t.Fatalf("got %+v, want %v", c, want)
		}
	}
	expect()
	snap.Messages = []model.Message{{ID: "orphan", From: "agent:codex", Agent: "gemini", Status: "queued"}}
	expect()
	snap.AgentMessages = append(snap.AgentMessages, model.AgentMessage{ID: "m", FromAgent: "codex", ToAgent: "gemini", DeliveryMessageID: "carrier"})
	snap.Messages = []model.Message{{ID: "carrier", Agent: "gemini", Status: "queued"}}
	m := &snap.AgentMessages[1]
	for _, state := range []string{"", "queued", "delivering", "failed", "cancelled", "queued"} {
		m.State = state
		expect()
	}
	m.State = "delivered"
	expect(talkFlight{"codex", "gemini"})
	m.State = "delivering"
	expect()
	m.State = "delivered"
	m.Replies = []model.AgentReply{{ID: "r", DeliveryMessageID: "reply-carrier", AutoPending: true}}
	snap.Messages = []model.Message{{ID: "reply-carrier", Agent: "codex", Status: "delivering"}}
	expect()
	m.Replies[0].AutoPending = false
	expect()
	m.Replies[0].Read = true // get_replies consumes the kept reply and cancels its carrier.
	snap.Messages[0].Status = "cancelled"
	expect(talkFlight{"gemini", "codex"})
	expect()
	m.Replies = append(m.Replies, model.AgentReply{ID: "r2", FromAgent: "gemini", AutoDelivered: true})
	expect(talkFlight{"gemini", "codex"})
	expect()
}

func TestFlightBurst(t *testing.T) {
	h := greetingFixture(t)
	snap := model.Snapshot{Clients: []model.ClientInfo{{Agent: "codex", Installed: true}, {Agent: "gemini", Installed: true}}}
	h.applySnapshot(h.start, snap)
	snap.AgentMessages = []model.AgentMessage{{ID: "a", FromAgent: "codex", ToAgent: "gemini", State: "delivered",
		Replies: []model.AgentReply{{ID: "b", FromAgent: "gemini", AutoDelivered: true}}}}
	h.applySnapshot(h.start, snap)
	if len(h.flights) != 2 || h.animStep(h.start) != pokeAnimStep {
		t.Fatal("same-poll reply missing", h.flights)
	}
	start := h.start.Add(150 * time.Millisecond)
	for i := 0; i < 100; i++ {
		h.scheduleFlight(start, talkFlight{"codex", "gemini"})
		h.scheduleFlight(start, talkFlight{"gemini", "codex"})
	}
	if len(h.flights) != 3 {
		t.Fatal("unbounded or lost burst", h.flights)
	}
	for i, from := range []string{"codex", "gemini", "codex"} {
		for ms := 0; ms < 1500; ms += 50 {
			now := h.start.Add(time.Duration(i)*flightDur + time.Duration(ms)*time.Millisecond)
			h.pruneFlights(now)
			fs := h.activeFlights(now)
			if len(fs) != 1 || fs[0].from != from || math.Abs(fs[0].p-float64(ms)/1500) > 1e-6 {
				t.Fatal(i, ms, fs)
			}
		}
	}
	end := h.start.Add(3 * flightDur)
	h.pruneFlights(end)
	h.applySnapshot(end, snap)
	if len(h.flights) != 0 || h.animStep(end) == pokeAnimStep {
		t.Fatal("did not settle")
	}
}

// Read eye ink from the final scene, with the clock held still to isolate
// movement due to the flight from the normal idle float.
func TestFlightEyes(t *testing.T) {
	h := greetingFixture(t, "codex", "zcode", "gemini")
	h.dock.Scale = MaxScale
	h.rebuildLayout()
	c := newCanvas(CanvasW, CanvasH)
	eyes := func(slot int, flights ...sceneFlight) (float64, float64) {
		t.Helper()
		sc := scene{lay: &h.lay, view: h.view, start: h.start, now: h.start.Add(time.Second), theme: ThemeLight, flights: flights}
		drawScene(c, h.te, &sc)
		cx, cy := h.lay.markCenter(slot)
		var sx, sy, count float64
		for y := int(cy) - 11; y <= int(cy)+11; y++ {
			for x := int(cx) - 11; x <= int(cx)+11; x++ {
				v := c.pix[y*c.w+x]
				if v>>24 > 240 && v>>16&255 < 64 && v>>8&255 < 80 && v&255 < 85 {
					sx += float64(x)
					sy += float64(y)
					count++
				}
			}
		}
		if count == 0 {
			t.Fatal("missing eyes", slot, flights)
		}
		return sx / count, sy / count
	}
	for _, pair := range [][2]int{{0, 2}, {2, 0}} {
		src, dst := pair[0], pair[1]
		f := sceneFlight{from: h.lay.marks[src].Agent, to: h.lay.marks[dst].Agent, p: 0.53}
		for _, slot := range pair {
			x0, _ := eyes(slot)
			x, _ := eyes(slot, f)
			if (x-x0)*float64(1-slot) < 1 {
				t.Fatal("not following", slot, x0, x, f)
			}
		}
		f.p = 0.85
		_, up := eyes(dst, f)
		f.p = 0.93
		_, down := eyes(dst, f)
		if down-up < 3 {
			t.Fatal("no nod", f, up, down)
		}
	}
}

func TestFlightClearance(t *testing.T) {
	h := greetingFixture(t, catalogOrder...)
	c := newCanvas(CanvasW, CanvasH)
	for _, edge := range []string{"top", "bottom", "left", "right"} {
		for _, scale := range []float64{MinScale, 1, MaxScale} {
			h.dock.Edge, h.dock.Scale = edge, scale
			h.rebuildLayout()
			l := &h.lay
			s := l.scaleFactor()
			for _, pair := range [][2]int{{0, 1}, {9, 0}, {0, 9}, {1, 0}} {
				ax, ay := l.markCenter(pair[0])
				bx, by := l.markCenter(pair[1])
				a, b := [2]float64{ax, ay}, [2]float64{bx, by}
				c.clear()
				// Accumulate the whole path, including the tether, tail and shadows.
				for i := 0; i <= 100; i++ {
					p := float64(i) / 100
					pose := sampleFlight(a, b, p, l.horizontal, s)
					drawCapsuleFlight(c, a, pose, p, l.horizontal, flightPalette("codex"), &lightPalette, s)
					if p == 0.53 {
						g1, g2 := pose.gaze(ax, ay, p), pose.gaze(bx, by, p)
						if l.horizontal && (g1.x*g2.x >= 0 || g1.y >= 0 || g2.y >= 0) ||
							!l.horizontal && (g1.y*g2.y >= 0 || g1.x <= 0 || g2.x <= 0) {
							t.Fatal(edge, g1, g2)
						}
					}
				}
				for j, v := range c.pix {
					if v>>24 == 0 {
						continue
					}
					x, y := j%c.w, j/c.w
					if x == 0 || y == 0 || x == c.w-1 || y == c.h-1 {
						t.Fatal("clipped", edge, scale, pair, x, y)
					}
					for i := range l.marks {
						cx, cy := l.markCenter(i)
						if math.Hypot(float64(x)+.5-cx, float64(y)+.5-cy) < 7*s {
							t.Fatal("crossed face", edge, scale, pair, x, y, i)
						}
					}
				}
			}
		}
	}
}

func TestFlightReducedMotion(t *testing.T) {
	h := greetingFixture(t, "codex", "gemini")
	h.scheduleFlight(h.start, talkFlight{"codex", "gemini"})
	for _, quiet := range []bool{false, true} {
		h.dock.Still, h.dock.QuietIdle = !quiet, quiet
		h.rebuildLayout()
		if h.animStep(h.start) < idleAnimStep {
			t.Fatal("flight woke reduced motion")
		}
		frame := func(d time.Duration) *canvas {
			now := h.start.Add(d)
			sc := scene{view: h.view, lay: &h.lay, start: h.start, now: now, quiet: quiet, flights: h.activeFlights(now)}
			c := newCanvas(CanvasW, CanvasH)
			drawScene(c, h.te, &sc)
			return c
		}
		if !pixelsEqual(frame(0), frame(1400*time.Millisecond)) || pixelsEqual(frame(0), frame(flightDur)) {
			t.Fatal("expected a temporary static cue", quiet)
		}
	}
}
