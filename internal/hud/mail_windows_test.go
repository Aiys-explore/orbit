package hud

import (
	"maps"
	"math"
	"slices"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestQueuedMailLifecycle(t *testing.T) {
	var tracker talkTracker
	snap := model.Snapshot{
		AgentMessages: []model.AgentMessage{
			{ID: "a", State: "queued", ToAgent: "gemini", FromAgent: "codex", DeliveryMessageID: "dm"},
			{ID: "b", State: "queued", ToAgent: "gemini", FromAgent: "cursor"},
		},
		Messages: []model.Message{
			{ID: "dm", Agent: "gemini", Status: "queued"},
			{ID: "panel", Agent: "gemini", Status: "queued", From: "user"},
			{ID: "orphan", Agent: "cursor", Status: "queued", From: "agent:codex"},
			{ID: "empty", Status: "queued"},
		},
	}
	check := func(want ...string) {
		t.Helper()
		targets := make(map[string]bool)
		for _, id := range want {
			targets[id] = true
		}
		got := tracker.ingest(snap)
		if !maps.Equal(got.queued, targets) || len(got.agents)+len(got.flights) != 0 {
			t.Fatalf("want only envelopes for %v, got %+v", want, got)
		}
	}
	check("gemini", "cursor")
	slices.Reverse(snap.Messages)
	check("gemini", "cursor")
	snap.Messages[1].Status = "failed"
	snap.Messages[2].Status = "cancelled"
	snap.AgentMessages[1].State = "cancelled"
	check("gemini")
	snap.Messages[3].Status = "failed" // stale thread
	check()
	snap.Messages = nil
	for _, state := range []string{"failed", "cancelled", "delivering", ""} {
		snap.AgentMessages[0].State = state
		check()
	}
	snap.AgentMessages[0].State = "queued"
	check("gemini")
	snap.AgentMessages = nil
	check()

	snap.Messages = []model.Message{{ID: "direct", Agent: "codex", From: "user", Status: "queued"}}
	check("codex")
	snap.Messages[0].Status = "delivering"
	check()
	snap.Messages[0].Status = "delivered"
	got := tracker.ingest(snap)
	if len(got.queued)+len(got.flights) != 0 || !slices.Equal(got.agents, []string{"codex"}) {
		t.Fatal(got)
	}
	check()
	snap.Messages[0].Status = "queued"
	check()
}

func TestQueuedMailConfirmationOrder(t *testing.T) {
	h := greetingFixture(t)
	snap := model.Snapshot{AgentMessages: []model.AgentMessage{
		{ID: "root", FromAgent: "codex", ToAgent: "gemini", State: "queued"},
	}}
	h.applySnapshot(h.start, snap)
	root := &snap.AgentMessages[0]
	root.State = "delivered"
	root.Replies = []model.AgentReply{{ID: "reply", DeliveryMessageID: "carrier", Read: true}}
	snap.Messages = []model.Message{{ID: "carrier", Agent: "codex", Status: "queued"}}
	h.applySnapshot(h.start, snap)
	// A stale poll must not restore either envelope or replay either flight.
	root.State, root.Replies[0].Read = "queued", false
	h.applySnapshot(h.start, snap)
	if len(h.view.queued)+len(h.talkUntil) != 0 || len(h.flights) != 2 ||
		h.flights[0] != (hudFlight{"codex", "gemini", h.start}) ||
		h.flights[1] != (hudFlight{"gemini", "codex", h.start.Add(flightDur)}) {
		t.Fatal(h.view.queued, h.talkUntil, h.flights)
	}
}

func TestQueuedMailRepaint(t *testing.T) {
	for _, mode := range []string{"idle", "quiet", "still"} {
		h := greetingFixture(t)
		h.dock.QuietIdle, h.dock.Still = mode == "quiet", mode == "still"
		snap := model.Snapshot{Clients: []model.ClientInfo{{Agent: "gemini", Installed: true}}}
		h.applySnapshot(h.start, snap)
		bare := h.sceneKey(h.start)
		h.renderDirty = false
		snap.Messages = []model.Message{{ID: "a", Agent: "gemini", Status: "queued"}}
		h.applySnapshot(h.start, snap)
		queued := h.sceneKey(h.start)
		if !h.renderDirty || bare == queued || h.animStep(h.start) < idleAnimStep || len(h.talkUntil) != 0 {
			t.Fatal(mode, "missing repaint or raised frame rate")
		}
		h.renderDirty = false
		snap.Messages = append(snap.Messages, model.Message{ID: "b", Agent: "gemini", Status: "queued"})
		h.applySnapshot(h.start, snap)
		if h.renderDirty || h.sceneKey(h.start) != queued {
			t.Fatal(mode, "duplicate target caused redraw")
		}
		frame := func(after time.Duration) *canvas {
			sc := scene{view: h.view, lay: &h.lay, start: h.start, now: h.start.Add(after)}
			c := newCanvas(CanvasW, CanvasH)
			drawScene(c, h.te, &sc)
			return c
		}
		first := frame(0)
		peak := frame(1500 * time.Millisecond)
		snap.Messages = nil
		h.applySnapshot(h.start, snap)
		if !h.renderDirty || h.sceneKey(h.start) == queued {
			t.Fatal(mode, "cleared queue did not repaint")
		}
		// Compare only where the underlying pixels are stable. The head can
		// still bob behind a static keyline when a neighbour keeps time.
		plain, later := frame(0), frame(1500*time.Millisecond)
		visible, changed := 0, 0
		for j, p := range first.pix {
			if plain.pix[j] == later.pix[j] && (p != plain.pix[j] || peak.pix[j] != later.pix[j]) {
				visible++
				if p != peak.pix[j] {
					changed++
				}
			}
		}
		if visible < 65 || mode == "idle" && changed < 30 || mode != "idle" && changed != 0 {
			t.Fatal(mode, visible, changed)
		}
	}
}

func TestQueuedMailClearance(t *testing.T) {
	h := greetingFixture(t, catalogOrder...)
	for i, status := range []model.Status{model.StatusWorking, model.StatusError, model.StatusWaitingApproval, model.StatusDone} {
		h.view.marks[i+5].Status = status
	}
	h.dock.FirstAgent = "opencode"
	plain, mail := newCanvas(CanvasW, CanvasH), newCanvas(CanvasW, CanvasH)
	for _, edge := range []string{"left", "right", "top", "bottom"} {
		for _, scale := range []float64{MinScale, 1, MaxScale} {
			h.dock.Edge, h.dock.Scale = edge, scale
			h.rebuildLayout()
			l := &h.lay
			s := l.scaleFactor()
			sc := scene{view: h.view, lay: l, start: h.start, now: h.start.Add(1500 * time.Millisecond)}
			drawScene(plain, h.te, &sc)
			sc.view.queued = map[string]bool{"opencode": true, "gemini": true, "cursor": true, "copilot": true}
			drawScene(mail, h.te, &sc)
			seen := make(map[string]int)
			for j, p := range mail.pix {
				if p == plain.pix[j] {
					continue
				}
				x, y := float64(j%CanvasW)+0.5, float64(j/CanvasW)+0.5
				z, ok := l.capsuleHitAt(x, y)
				if !ok || !sc.view.queued[z.id] {
					t.Fatal(edge, scale, "outside target", x, y, z)
				}
				seen[z.id]++
				for i := range l.marks {
					cx, cy := l.markCenter(i)
					dx, dy := (x-cx)/s, (y-cy)/s
					if math.Hypot(dx, dy) < 9 || dy < 0 && math.Abs(dx) < 18 && dy > -20 {
						t.Fatal(edge, scale, "covered face or status", i, dx, dy)
					}
				}
			}
			for id := range sc.view.queued {
				if seen[id] < 40 {
					t.Fatal(edge, scale, id, seen[id])
				}
			}
		}
	}
}

func TestQueuedMailSleepingAndHidden(t *testing.T) {
	h := greetingFixture(t)
	snap := model.Snapshot{
		Sessions: []model.Session{
			{Key: "codex:1", Agent: "codex", Status: model.StatusIdle, UpdatedAt: h.start.UnixMilli()},
			{Key: "gemini:1", Agent: "gemini", Status: model.StatusIdle, UpdatedAt: h.start.UnixMilli()},
		},
		AgentMessages: []model.AgentMessage{{ID: "a", FromAgent: "codex", ToAgent: "gemini", State: "queued"}},
	}
	now := h.start.Add(2 * time.Minute)
	h.applySnapshot(now, snap)
	if h.animStep(now) != 350*time.Millisecond {
		t.Fatal("mail woke sleeping dock")
	}
	mail, plain := newCanvas(CanvasW, CanvasH), newCanvas(CanvasW, CanvasH)
	for _, mode := range []string{"classic", "glass", "float", "edge", "mini", "hidden"} {
		h.dock.Mode = mode
		if mode == "hidden" {
			h.dock.Mode, h.dock.HiddenAgents = "classic", "gemini"
		}
		h.rebuildLayout()
		sc := scene{view: h.view, lay: &h.lay, start: h.start, now: now}
		drawScene(mail, h.te, &sc)
		sc.view.queued = nil
		drawScene(plain, h.te, &sc)
		if pixelsEqual(mail, plain) != (h.dock.compact() || mode == "hidden") {
			t.Fatal(mode, "unexpected envelope visibility")
		}
		_, cy := h.lay.markCenter(1)
		end := int(cy+10) * CanvasW
		if !slices.Equal(mail.pix[:end], plain.pix[:end]) {
			t.Fatal(mode, "mail changed sleeping face or Z")
		}
	}
	if n := testing.AllocsPerRun(100, func() { drawQueuedMail(mail, 40, 40, 1, 1.5, true, true) }); n != 0 {
		t.Fatal("allocations per envelope", n)
	}
}
