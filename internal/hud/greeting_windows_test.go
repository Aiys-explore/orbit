package hud

import (
	"math"
	"slices"
	"testing"
	"time"

	"orbit/internal/model"
)

func greetingFixture(t *testing.T, ids ...string) *hudWindow {
	t.Helper()
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(te.close)
	h := &hudWindow{te: te, start: time.Unix(1700000000, 0), dock: DefaultDock(), work: Rect{-1920, 0, 1920, 1080}}
	for _, id := range ids {
		h.view.marks = append(h.view.marks, AgentMark{Agent: id, Status: model.StatusIdle})
	}
	h.rebuildLayout()
	return h
}

func greetingPointer(h *hudWindow, at time.Time, slot int, distance float64) {
	x, y := h.lay.markCenter(slot)
	if h.lay.horizontal {
		y += distance * h.lay.scaleFactor()
	} else {
		x += distance * h.lay.scaleFactor()
	}
	h.updateGreeting(at, x, y, true)
}

func triggerGreeting(h *hudWindow, at time.Time, slot int) {
	greetingPointer(h, at.Add(-greetDwell-50*time.Millisecond), slot, 135)
	greetingPointer(h, at.Add(-greetDwell), slot, 42)
	greetingPointer(h, at, slot, 42)
}

func TestGreetingApproach(t *testing.T) {
	h := greetingFixture(t, "claude", "codex", "zcode")
	now := h.start.Add(time.Second)
	greetingPointer(h, now, 1, 48)
	greetingPointer(h, now.Add(time.Second), 1, 48)
	if h.greeting.active(now.Add(time.Second)) {
		t.Fatal("startup under pointer")
	}
	now = now.Add(2 * time.Second)
	greetingPointer(h, now, 1, 130)
	greetingPointer(h, now.Add(50*time.Millisecond), 0, 48)
	greetingPointer(h, now.Add(100*time.Millisecond), 1, 48)
	greetingPointer(h, now.Add(200*time.Millisecond), 1, 48)
	if h.greeting.animation.lead != "" {
		t.Fatal("pass-through")
	}
	now = now.Add(250 * time.Millisecond)
	greetingPointer(h, now, 1, 48)
	a := h.greeting.animation
	if a.lead != "codex" || a.peer != "zcode" || h.animStep(now) != pokeAnimStep {
		t.Fatal(a)
	}
	if h.quickOn || h.open != 0 || h.pinned || len(h.talkUntil) > 0 || len(h.flights) > 0 || !h.pokeAt.IsZero() {
		t.Fatal("greeting triggered an action")
	}
	greetingPointer(h, now.Add(greetDuration), 1, 48)
	if h.greeting.active(now.Add(greetDuration)) || h.animStep(now.Add(greetDuration)) == pokeAnimStep {
		t.Fatal("did not settle")
	}
	triggerGreeting(h, now.Add(2*time.Second), 1)
	if h.greeting.animation.lead != "" {
		t.Fatal("cooldown")
	}
	greetingPointer(h, now.Add(greetCooldown), 1, 48)
	greetingPointer(h, now.Add(greetCooldown+time.Second), 1, 48)
	if h.greeting.animation.lead != "" {
		t.Fatal("stationary pointer retriggered")
	}
	triggerGreeting(h, now.Add(greetCooldown+2*time.Second), 2)
	if h.greeting.animation.peer != "codex" {
		t.Fatal("no greeting after deliberate return")
	}
}

func TestGreetingPriority(t *testing.T) {
	h := greetingFixture(t, "claude", "codex")
	now := h.start.Add(time.Second)
	for name, block := range map[string]func(*hudWindow){
		"still":       func(w *hudWindow) { w.dock.Still = true },
		"quiet":       func(w *hudWindow) { w.dock.QuietIdle = true },
		"basic":       func(w *hudWindow) { w.dock.IdleActions.Claude = actionCalm },
		"transparent": func(w *hudWindow) { w.transparent = true },
		"hidden":      func(w *hudWindow) { w.invisible = true },
		"capture":     func(w *hudWindow) { w.lmbDown = true },
		"drag":        func(w *hudWindow) { w.dragging = true },
		"quick":       func(w *hudWindow) { w.quickOn = true },
		"menu":        func(w *hudWindow) { w.inMenu = true },
		"message":     func(w *hudWindow) { w.talkUntil = map[string]time.Time{"claude": now.Add(time.Second)} },
		"flight":      func(w *hudWindow) { w.flights = []hudFlight{{at: now}} },
		"pending":     func(w *hudWindow) { w.view.approvals = []model.Approval{{Agent: "codex"}} },
		"click":       func(w *hudWindow) { w.startReaction(now) },
		"sleep": func(w *hudWindow) {
			w.view.sessions = []model.Session{{Agent: "claude", Status: model.StatusIdle, UpdatedAt: now.Add(-2 * time.Minute).UnixMilli()}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := *h
			triggerGreeting(&w, now, 0)
			if !w.greeting.active(now) {
				t.Fatal("no initial response")
			}
			block(&w)
			greetingPointer(&w, now.Add(50*time.Millisecond), 0, 42)
			if w.greeting.animation.lead != "" {
				t.Fatal("did not yield")
			}
			w.greeting = greetingState{}
			triggerGreeting(&w, now.Add(300*time.Millisecond), 0)
			if w.greeting.animation.lead != "" {
				t.Fatal("started when blocked")
			}
		})
	}
}

func TestGreetingDirections(t *testing.T) {
	h := greetingFixture(t, "claude", "codex", "zcode")
	now := h.start.Add(time.Second)
	for _, edge := range []string{"top", "left", "bottom", "right"} {
		for _, scale := range []float64{MinScale, 1, MaxScale} {
			h.dock.Edge, h.dock.Scale = edge, scale
			h.greeting = greetingState{}
			h.rebuildLayout()
			hits := slices.Clone(h.lay.capHits)
			triggerGreeting(h, now, 2)
			a := h.greeting.animation
			at := now.Add(800 * time.Millisecond)
			lead, peer := a.sample("zcode", at, h.lay.horizontal), a.sample("codex", at, h.lay.horizontal)
			if h.lay.horizontal && (lead.x > -.9 || peer.x < .9 || peer.y != 0) || !h.lay.horizontal && (lead.y > -.9 || peer.y < .9 || peer.x != 0) {
				t.Fatal(edge, scale, lead, peer)
			}
			if !slices.Equal(hits, h.lay.capHits) || a.sample("claude", at, true) != (greetingPose{}) {
				t.Fatal("unrelated change")
			}
			h.updateGreeting(at, 0, 0, false)
			if h.greeting.animation.lead != "" {
				t.Fatal("lost pointer")
			}
		}
	}
}

func TestGreetingInterruption(t *testing.T) {
	h := greetingFixture(t, "claude", "codex", "zcode")
	now := h.start.Add(time.Second)
	h.lay.marks[2].Status = model.StatusWorking
	triggerGreeting(h, now, 1)
	if h.greeting.animation.peer != "claude" {
		t.Fatal(h.greeting)
	}
	h.lay.marks[0].Status = model.StatusError
	greetingPointer(h, now.Add(50*time.Millisecond), 1, 42)
	if h.greeting.animation.peer != "" {
		t.Fatal("busy neighbour")
	}
	h.lay.marks[1], h.lay.marks[2] = h.lay.marks[2], h.lay.marks[1]
	greetingPointer(h, now.Add(100*time.Millisecond), 1, 42)
	if h.greeting.animation.lead != "" {
		t.Fatal("moved to another seat")
	}
	h.greeting = greetingState{}
	triggerGreeting(h, now, 2)
	at := now.Add(310 * time.Millisecond)
	greetingPointer(h, at, 2, 130)
	a := h.greeting.animation
	if a.sample("codex", at, true).lift < 0.9 || a.sample("codex", at.Add(greetExit), true) != (greetingPose{}) {
		t.Fatal("release")
	}
}

func TestGreetingPixels(t *testing.T) {
	pose := greetingPose{lift: 1, wink: 1}
	for _, id := range append(slices.Clone(catalogOrder), "future-agent") {
		for _, status := range []model.Status{model.StatusIdle, model.StatusWorking, model.StatusWaitingApproval, model.StatusError, model.StatusDone} {
			for _, input := range []botAnim{{}, {still: true}, {action: actionCalm}, {sleeping: true}, {dragging: true}, {talking: true}, {pokeOn: true, pokeElapsed: 0.2}, {recvOn: true, recvP: 0.9}} {
				left, right := newCanvas(64, 64), newCanvas(64, 64)
				drawBot(left, id, status, 32, 32, botSize, 1, input)
				expect := status == model.StatusIdle && input == (botAnim{})
				input.greeting = pose
				drawBot(right, id, status, 32, 32, botSize, 1, input)
				if pixelsEqual(left, right) == expect {
					t.Fatal(id, status, input)
				}
			}
		}
	}
}

func TestGreetingSmoothAndAllocationFree(t *testing.T) {
	h := greetingFixture(t, "claude", "codex")
	now := h.start.Add(time.Second)
	triggerGreeting(h, now, 0)
	a := h.greeting.animation
	for _, id := range []string{a.lead, a.peer} {
		prev := greetingPose{}
		for i := 0; i <= 1350; i += 10 {
			p := a.sample(id, now.Add(time.Duration(i)*time.Millisecond), true)
			if math.Abs(p.turn-prev.turn) > .08 || math.Abs(p.wink-prev.wink) > .08 || math.Abs(p.lift-prev.lift) > .08 || math.Abs(p.nod-prev.nod) > .08 {
				t.Fatal("discontinuous", id, i, p)
			}
			prev = p
		}
		if prev != (greetingPose{}) {
			t.Fatal("did not settle")
		}
	}
	if n := testing.AllocsPerRun(1000, func() { greetingPointer(h, now, 0, 42) }); n != 0 {
		t.Fatal("per tick allocations", n)
	}
}

func TestGreetingGazeBoundary(t *testing.T) {
	for _, sign := range []float64{-1, 1} {
		prev := sign
		for r := 120.0; r <= 175; r++ {
			x, y, blend := pointerGaze(r*sign, 0)
			if y != 0 || math.Abs(x-prev) > .031 || math.Abs(math.Abs(x)+blend-1) > 1e-9 {
				t.Fatalf("jump at %v: %v %v %v", r, x, y, blend)
			}
			prev = x
		}
	}
}

func TestGreetingCatalogAndReflow(t *testing.T) {
	now := time.Unix(1700000001, 0)
	seeds := map[float64]string{}
	for _, id := range catalogOrder {
		seed := agentSeed(id)
		if other, ok := seeds[seed]; ok {
			t.Fatal("synchronised idle poses", other, id)
		}
		seeds[seed] = id
		if idleActionGesture(id, actionDefault, 2+1.6*seed, seed) == (idleGesture{}) {
			t.Fatal("no idle pose", id)
		}
		h := greetingFixture(t, id)
		triggerGreeting(h, now, 0)
		if h.greeting.animation.lead != id || h.greeting.animation.peer != "" {
			t.Fatal(id, h.greeting)
		}
		h.dock.Offset = .20
		h.rebuildLayout()
		if h.greeting.animation.lead != "" || h.greeting.armed {
			t.Fatal("stale gesture after repositioning", id)
		}
	}
}

func TestGreetingSlotBounds(t *testing.T) {
	c := newCanvas(80, 80)
	for _, id := range catalogOrder {
		for _, scale := range []float64{MinScale, 1, MaxScale} {
			limit := botSlot*scale/2 + 0.5
			for i := 0; i <= 27; i++ {
				c.clear()
				at := time.Unix(0, int64(i)*50000000)
				p := (greetingAnimation{lead: id, peer: "other", direction: 1, start: time.Unix(0, 0)}).sample(id, at, true)
				drawBot(c, id, model.StatusIdle, 40, 40, botSize*scale, 1+float64(i)/20, botAnim{lookY: 0.85, greeting: p})
				for j, v := range c.pix {
					if v>>24 == 0 {
						continue
					}
					if math.Abs(float64(j%c.w)-39.5) > limit || math.Abs(float64(j/c.w)-39.5) > limit {
						t.Fatalf("outside slot %s scale=%v frame=%d at %v,%v", id, scale, i, j%c.w, j/c.w)
					}
				}
			}
		}
	}
}
