//go:build windows

package hud

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestCapsuleHotZonesTileTheCapsule(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	view := sampleView()
	work := Rect{X: 0, Y: 0, W: 1920, H: 1040}
	for _, edge := range []string{"top", "bottom", "left", "right"} {
		for _, scale := range []float64{MinScale, 1, MaxScale} {
			lay := computeLayout(te, view, Dock{Edge: edge, Offset: 0.5, Scale: scale, Theme: ThemeLight}, work)
			if len(lay.capHits) != len(view.marks)+2 {
				t.Fatalf("%s@%.2f: capsule hits = %d, want %d", edge, scale, len(lay.capHits), len(view.marks)+2)
			}
			if z := lay.capHits[0]; z.kind != capHitLogo || z.id != "logo" {
				t.Fatalf("%s@%.2f: first zone = %+v, want logo", edge, scale, z)
			}
			for i, m := range view.marks {
				z := lay.capHits[i+1]
				if z.kind != capHitAgent || z.id != m.Agent {
					t.Fatalf("%s@%.2f: zone %d = %+v, want agent %s", edge, scale, i+1, z, m.Agent)
				}
			}
			rest := lay.capHits[len(lay.capHits)-1]
			if rest.kind != capHitRest || rest.id != "rest" || rest.w <= 0 || rest.h <= 0 {
				t.Fatalf("%s@%.2f: last zone = %+v, want rest", edge, scale, rest)
			}
			// Zones are adjacent and cover the whole capsule with no dead gaps.
			for i := 0; i+1 < len(lay.capHits); i++ {
				a, b := lay.capHits[i], lay.capHits[i+1]
				if lay.horizontal {
					if math.Abs(a.x+a.w-b.x) > 1e-6 || math.Abs(a.y-b.y) > 1e-6 || math.Abs(a.h-b.h) > 1e-6 {
						t.Fatalf("%s@%.2f: horizontal zones %d/%d do not touch: %+v %+v", edge, scale, i, i+1, a, b)
					}
				} else if math.Abs(a.y+a.h-b.y) > 1e-6 || math.Abs(a.x-b.x) > 1e-6 || math.Abs(a.w-b.w) > 1e-6 {
					t.Fatalf("%s@%.2f: vertical zones %d/%d do not touch: %+v %+v", edge, scale, i, i+1, a, b)
				}
			}
			first, last := lay.capHits[0], lay.capHits[len(lay.capHits)-1]
			if lay.horizontal {
				if math.Abs(first.x-lay.capsule.x) > 1e-6 || math.Abs(last.x+last.w-(lay.capsule.x+lay.capsule.w)) > 1e-6 {
					t.Fatalf("%s@%.2f: zones do not span the capsule: %+v %+v cap=%+v", edge, scale, first, last, lay.capsule)
				}
			} else if math.Abs(first.y-lay.capsule.y) > 1e-6 || math.Abs(last.y+last.h-(lay.capsule.y+lay.capsule.h)) > 1e-6 {
				t.Fatalf("%s@%.2f: vertical zones do not span the capsule: %+v %+v cap=%+v", edge, scale, first, last, lay.capsule)
			}
			// Painted Logo and icon centres resolve to their own zones, and
			// the Logo never overlaps the first Agent icon.
			s := scale
			pad, logo, slot := capsulePad*s, capsuleLogo*s, botSlot*s
			cap := lay.capsule
			var logoPt, icon0Pt, restPt [2]float64
			if lay.horizontal {
				logoPt = [2]float64{cap.x + pad + logo/2, cap.y + cap.h/2}
				icon0Pt = [2]float64{cap.x + pad + logo + 8*s + slot/2, cap.y + cap.h/2}
				restPt = [2]float64{lay.capHits[len(lay.capHits)-1].x + 2, cap.y + cap.h/2}
			} else {
				logoPt = [2]float64{cap.x + cap.w/2, cap.y + 11*s + logo/2}
				icon0Pt = [2]float64{cap.x + cap.w/2, cap.y + 11*s + logo + 8*s + slot/2}
				restPt = [2]float64{cap.x + cap.w/2, lay.capHits[len(lay.capHits)-1].y + 2}
			}
			for _, tc := range []struct {
				name string
				pt   [2]float64
				want string
			}{
				{"logo", logoPt, capHitLogo},
				{"first icon", icon0Pt, capHitAgent},
				{"rest", restPt, capHitRest},
			} {
				z, ok := lay.capsuleHitAt(tc.pt[0], tc.pt[1])
				if !ok || z.kind != tc.want {
					t.Fatalf("%s@%.2f: %s point maps to %+v ok=%v, want kind %s", edge, scale, tc.name, z, ok, tc.want)
				}
			}
			if z, ok := lay.capsuleHitAt(logoPt[0], logoPt[1]); ok && z.kind == capHitAgent {
				t.Fatalf("%s@%.2f: logo point hit an agent zone: %+v", edge, scale, z)
			}
			for _, z := range lay.capHits {
				cx, cy := z.x+z.w/2, z.y+z.h/2
				got, ok := lay.capsuleHitAt(cx, cy)
				if !ok || got.key() != z.key() {
					t.Fatalf("%s@%.2f: centre of %s -> %+v ok=%v", edge, scale, z.key(), got, ok)
				}
			}
		}
	}

	// With no Agent sessions the capsule shows the generic idle bot: logo,
	// one generic icon zone (empty id) and the trailing rest zone.
	empty := view
	empty.marks = nil
	lay := computeLayout(te, empty, Dock{Edge: "top", Offset: 0.5}, work)
	if len(lay.capHits) != 3 || lay.capHits[0].kind != capHitLogo ||
		lay.capHits[1].kind != capHitAgent || lay.capHits[1].id != "" ||
		lay.capHits[2].kind != capHitRest {
		t.Fatalf("empty capsule zones = %+v", lay.capHits)
	}
}

func TestCapsuleZoneActions(t *testing.T) {
	now := time.Unix(1000, 0)
	newHud := func() *hudWindow {
		return &hudWindow{
			view:      sampleView(),
			dock:      DefaultDock(),
			talkUntil: make(map[string]time.Time),
		}
	}

	// Logo opens the program panel, starts the reaction and suppresses hover.
	var opened int
	h := newHud()
	h.opts = Options{OpenPanel: func() { opened++ }}
	h.open = 1
	h.quickOn = true
	h.activateCapsuleHit(hitArea{kind: capHitLogo, id: "logo"}, 10, 10, now)
	if opened != 1 || !h.suppress || h.quickOn || h.open != 0 || !h.pokeAt.Equal(now) {
		t.Fatalf("logo action: opened=%d suppress=%v quickOn=%v open=%v poke=%v", opened, h.suppress, h.quickOn, h.open, h.pokeAt)
	}
	if h.flashBad {
		t.Fatalf("logo action should not show an error: flash=%q bad=%v", h.flash, h.flashBad)
	}

	// Agent icon opens that Agent's preferred conversation and lets it talk.
	var jumps []string
	h = newHud()
	h.opts = Options{OpenSession: func(key string) error { jumps = append(jumps, key); return nil }}
	h.activateCapsuleHit(hitArea{kind: capHitAgent, id: "codex"}, 10, 10, now)
	if len(jumps) != 1 || jumps[0] != "codex:2" {
		t.Fatalf("codex icon jumps = %v, want [codex:2]", jumps)
	}
	if !h.suppress || h.open != 0 || h.quickOn || !h.pokeAt.Equal(now) {
		t.Fatalf("codex icon action state: suppress=%v open=%v quick=%v poke=%v", h.suppress, h.open, h.quickOn, h.pokeAt)
	}
	if !h.talkUntil["codex"].After(now) {
		t.Fatal("clicked agent should talk briefly")
	}
	h.activateCapsuleHit(hitArea{kind: capHitAgent, id: "claude"}, 10, 10, now)
	if len(jumps) != 2 || jumps[1] != "claude:1" {
		t.Fatalf("claude icon jumps = %v, want preferred claude:1", jumps)
	}

	// A session jump error is reported and keeps the panel open.
	h = newHud()
	h.open = 1
	h.opts = Options{OpenSession: func(string) error { return errors.New("Windows 未允许自动切换前台窗口") }}
	h.activateCapsuleHit(hitArea{kind: capHitAgent, id: "zcode"}, 10, 10, now)
	if !h.flashBad || !strings.Contains(h.flash, "无法跳转") || !strings.Contains(h.flash, "Windows") {
		t.Fatalf("jump failure flash = %q bad=%v", h.flash, h.flashBad)
	}
	if h.suppress || h.open != 1 {
		t.Fatalf("failed jump should leave the panel open: suppress=%v open=%v", h.suppress, h.open)
	}

	// An Agent with no tracked session falls back to foregrounding its window.
	var focused []string
	h = newHud()
	h.opts = Options{
		OpenSession: func(string) error { t.Fatal("OpenSession should not be called for a missing session"); return nil },
		OpenAgent:   func(agent string) error { focused = append(focused, agent); return nil },
	}
	h.activateCapsuleHit(hitArea{kind: capHitAgent, id: "ghost"}, 10, 10, now)
	if len(focused) != 1 || focused[0] != "ghost" || !h.suppress {
		t.Fatalf("missing session fallback focused=%v suppress=%v", focused, h.suppress)
	}

	// The empty generic icon zone behaves like the trailing rest zone: it
	// starts the click reaction and toggles the quick overview without any
	// canned reply or talking bubbles.
	h = newHud()
	h.activateCapsuleHit(hitArea{kind: capHitAgent, id: ""}, 10, 10, now)
	if !h.quickOn || !h.pokeAt.Equal(now) {
		t.Fatalf("generic icon zone should toggle quick actions: quick=%v poke=%v", h.quickOn, h.pokeAt)
	}
	if len(h.talkUntil) != 0 {
		t.Fatalf("status click should not make icons talk: %v", h.talkUntil)
	}

	// Rest zone toggles the quick overview with only the click wave.
	h = newHud()
	h.activateCapsuleHit(hitArea{kind: capHitRest, id: "rest"}, 300, 20, now)
	if !h.quickOn || !h.pokeAt.Equal(now) {
		t.Fatalf("rest click = quick:%v poke:%v", h.quickOn, h.pokeAt)
	}
	h.activateCapsuleHit(hitArea{kind: capHitRest, id: "rest"}, 300, 20, now.Add(time.Second))
	if h.quickOn {
		t.Fatal("second rest click should close the quick overview")
	}
	if len(h.talkUntil) != 0 {
		t.Fatalf("rest click should keep icons quiet: %v", h.talkUntil)
	}

	// Demo mode never calls real jump/open callbacks.
	called := false
	h = newHud()
	h.demoMode = true
	h.opts = Options{
		OpenPanel:   func() { called = true },
		OpenSession: func(string) error { called = true; return nil },
		OpenAgent:   func(string) error { called = true; return nil },
	}
	for _, z := range []hitArea{
		{kind: capHitLogo, id: "logo"},
		{kind: capHitAgent, id: "codex"},
	} {
		h.activateCapsuleHit(z, 10, 10, now)
		if called || h.flashBad || !strings.Contains(h.flash, "演示模式") {
			t.Fatalf("demo %s: called=%v flash=%q bad=%v", z.kind, called, h.flash, h.flashBad)
		}
	}
	if h.open != 0 || h.suppress {
		t.Fatalf("demo click should not dismiss the demo panel: open=%v suppress=%v", h.open, h.suppress)
	}
}

func TestPreferredSessionOrdersByPriorityThenActivity(t *testing.T) {
	sessions := []model.Session{
		{Key: "idle", Agent: "codex", Status: model.StatusIdle, UpdatedAt: 100},
		{Key: "done", Agent: "codex", Status: model.StatusDone, UpdatedAt: 200},
		{Key: "err", Agent: "codex", Status: model.StatusError, UpdatedAt: 300},
		{Key: "work-old", Agent: "codex", Status: model.StatusWorking, UpdatedAt: 400},
		{Key: "work-new", Agent: "codex", Status: model.StatusWorking, LastEventAt: 500, UpdatedAt: 50},
		{Key: "wait-low", Agent: "codex", Status: model.StatusWaitingApproval, LastEventAt: 350, UpdatedAt: 50},
		{Key: "wait-high", Agent: "codex", Status: model.StatusWaitingApproval, LastEventAt: 450, UpdatedAt: 50},
		{Key: "other-agent", Agent: "zcode", Status: model.StatusWaitingApproval, UpdatedAt: 999},
	}
	if got, ok := bestSessionKey(sessions, "codex"); !ok || got != "wait-high" {
		t.Fatalf("preferred codex = %q ok=%v, want wait-high", got, ok)
	}
	// Dropping pending approvals and the newest working session shifts the
	// choice down the priority ladder.
	trimmed := []model.Session{
		{Key: "idle", Agent: "codex", Status: model.StatusIdle, UpdatedAt: 100},
		{Key: "done", Agent: "codex", Status: model.StatusDone, UpdatedAt: 200},
		{Key: "err", Agent: "codex", Status: model.StatusError, UpdatedAt: 300},
		{Key: "work-old", Agent: "codex", Status: model.StatusWorking, UpdatedAt: 400},
	}
	if got, ok := bestSessionKey(trimmed, "codex"); !ok || got != "work-old" {
		t.Fatalf("preferred without wait = %q ok=%v, want work-old", got, ok)
	}
	trimmed = trimmed[:3]
	if got, ok := bestSessionKey(trimmed, "codex"); !ok || got != "err" {
		t.Fatalf("preferred error = %q ok=%v, want err", got, ok)
	}
	trimmed = trimmed[:2]
	if got, ok := bestSessionKey(trimmed, "codex"); !ok || got != "done" {
		t.Fatalf("preferred done = %q ok=%v, want done", got, ok)
	}
	if got, ok := bestSessionKey(sessions, "missing"); ok || got != "" {
		t.Fatalf("missing agent preferred = %q ok=%v, want none", got, ok)
	}
	if _, ok := bestSessionKey([]model.Session{{Key: "  ", Agent: "x"}}, "x"); ok {
		t.Fatal("blank session key must not be treated as jumpable")
	}
}

func TestApplySnapshotDetectsAgentMessagesAndFlights(t *testing.T) {
	now := time.Unix(2000, 0)
	base := model.Snapshot{
		Sessions: []model.Session{{Key: "codex:1", Agent: "codex", Status: model.StatusIdle}},
		AgentMessages: []model.AgentMessage{
			{ID: "am0", FromAgent: "codex", ToAgent: "zcode"},
		},
	}
	snap := base
	h := &hudWindow{
		opts:      Options{Snapshot: func() model.Snapshot { return snap }},
		dock:      DefaultDock(),
		talkUntil: make(map[string]time.Time),
	}
	h.pollSnapshot(now)
	if len(h.flights) != 0 || len(h.talkUntil) != 0 {
		t.Fatalf("initial snapshot should be silent: flights=%v talk=%v", h.flights, h.talkUntil)
	}

	at := now.Add(100 * time.Millisecond)
	next := base
	next.AgentMessages = []model.AgentMessage{
		{ID: "am1", State: "delivered", FromAgent: "codex", ToAgent: "zcode"},
		{ID: "am0", FromAgent: "codex", ToAgent: "zcode"},
	}
	h.applySnapshot(at, next)
	if len(h.flights) != 1 || h.flights[0].from != "codex" || h.flights[0].to != "zcode" {
		t.Fatalf("flights after new root = %+v", h.flights)
	}
	if len(h.talkUntil) != 0 {
		t.Fatalf("cross-agent message should play the hand-off instead of talking bubbles: %v", h.talkUntil)
	}
	mid := h.activeFlights(at.Add(flightDur / 2))
	if len(mid) != 1 || math.Abs(mid[0].p-0.5) > 0.02 {
		t.Fatalf("mid-flight = %+v, want p~0.5", mid)
	}
	if f := h.activeFlights(at.Add(flightDur)); len(f) != 0 {
		t.Fatalf("expired flight still active: %+v", f)
	}
	h.pruneFlights(at.Add(flightDur))
	if len(h.flights) != 0 {
		t.Fatalf("expired flight was not pruned: %+v", h.flights)
	}

	// A reply on the existing root flies back from the replier to the sender.
	at2 := now.Add(2 * time.Second)
	next2 := base
	next2.AgentMessages = []model.AgentMessage{
		{ID: "am1", State: "delivered", FromAgent: "codex", ToAgent: "zcode", Replies: []model.AgentReply{
			{ID: "ar1", FromAgent: "zcode", AutoDelivered: true},
		}},
		{ID: "am0", FromAgent: "codex", ToAgent: "zcode"},
	}
	h.applySnapshot(at2, next2)
	if len(h.flights) != 1 || h.flights[0].from != "zcode" || h.flights[0].to != "codex" {
		t.Fatalf("reply flight = %+v, want zcode>codex", h.flights)
	}
}

func TestCapsuleFlightRendering(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	view := sampleView()
	work := Rect{X: 0, Y: 0, W: 1920, H: 1040}
	lay := computeLayout(te, view, Dock{Edge: "top", Offset: 0.5, Theme: ThemeDark}, work)
	start := time.Unix(100, 0)
	now := start.Add(1500 * time.Millisecond)
	sc := scene{view: view, lay: &lay, theme: ThemeDark, now: now, start: start}
	base := newCanvas(CanvasW, CanvasH)
	drawScene(base, te, &sc)

	scf := sc
	scf.flights = []sceneFlight{{from: "codex", to: "zcode", p: 0.5}}
	withFlight := newCanvas(CanvasW, CanvasH)
	drawScene(withFlight, te, &scf)
	diff := 0
	for i := range base.pix {
		if base.pix[i] != withFlight.pix[i] {
			diff++
		}
	}
	if diff < 20 {
		t.Fatalf("cross-agent flight should add visible pixels, diff = %d", diff)
	}

	// Pull-out, flight and delivery stages all paint and animate: every
	// sampled frame differs from the resting capsule and from the frame
	// before it.
	frames := []float64{0.05, 0.18, 0.4, 0.6, 0.78, 0.9}
	var prev *canvas
	for _, p := range frames {
		scf.flights = []sceneFlight{{from: "codex", to: "zcode", p: p}}
		frame := newCanvas(CanvasW, CanvasH)
		drawScene(frame, te, &scf)
		d := 0
		for i := range base.pix {
			if base.pix[i] != frame.pix[i] {
				d++
			}
		}
		if d < 20 {
			t.Fatalf("flight stage p=%.2f should paint visible pixels, diff = %d", p, d)
		}
		if prev != nil && pixelsEqual(prev, frame) {
			t.Fatalf("flight frame p=%.2f should differ from the previous frame", p)
		}
		prev = frame
	}

	// Every dock edge and scale renders the flight inside the canvas.
	for _, edge := range []string{"top", "bottom", "left", "right"} {
		for _, scale := range []float64{MinScale, 1, MaxScale} {
			l := computeLayout(te, view, Dock{Edge: edge, Offset: 0.5, Scale: scale, Theme: ThemeDark}, work)
			plain := scene{view: view, lay: &l, theme: ThemeDark, now: now, start: start}
			fly := plain
			fly.flights = []sceneFlight{{from: "codex", to: "zcode", p: 0.5}}
			c0 := newCanvas(CanvasW, CanvasH)
			c1 := newCanvas(CanvasW, CanvasH)
			drawScene(c0, te, &plain)
			drawScene(c1, te, &fly)
			d := 0
			for i := range c0.pix {
				if c0.pix[i] != c1.pix[i] {
					d++
				}
			}
			if d < 20 {
				t.Fatalf("%s@%.2f: flight should paint visible pixels, diff = %d", edge, scale, d)
			}
		}
	}

	// Self-flights and flights for agents missing from the capsule draw nothing.
	scSame := sc
	scSame.flights = []sceneFlight{{from: "codex", to: "codex", p: 0.5}, {from: "ghost", to: "zcode", p: 0.5}}
	same := newCanvas(CanvasW, CanvasH)
	drawScene(same, te, &scSame)
	if !pixelsEqual(base, same) {
		t.Fatal("self or missing-agent flights must not paint")
	}
}

func TestBotMessageHandoffReactionsAnimate(t *testing.T) {
	render := func(anim botAnim) *canvas {
		c := newCanvas(140, 140)
		drawBot(c, "codex", model.StatusIdle, 70, 70, 64, 1.0, anim)
		return c
	}
	idle := render(botAnim{})
	sendA := render(botAnim{sendOn: true, sendP: 0.06})
	sendB := render(botAnim{sendOn: true, sendP: 0.13})
	if pixelsEqual(idle, sendA) || pixelsEqual(sendA, sendB) {
		t.Fatal("sender tug should animate during the pull-out stage")
	}
	if off := render(botAnim{sendOn: true, sendP: 0.6}); !pixelsEqual(idle, off) {
		t.Fatal("sender reaction must stay inactive outside the pull-out stage")
	}

	recvA := render(botAnim{recvOn: true, recvP: 0.84})
	recvB := render(botAnim{recvOn: true, recvP: 0.97})
	if pixelsEqual(idle, recvA) || pixelsEqual(recvA, recvB) {
		t.Fatal("receiver landing hop and ring should animate during delivery")
	}
	if off := render(botAnim{recvOn: true, recvP: 0.4}); !pixelsEqual(idle, off) {
		t.Fatal("receiver reaction must stay inactive before delivery")
	}
}

func TestBotAnimationMovesAcrossFrames(t *testing.T) {
	for _, st := range []model.Status{
		model.StatusIdle, model.StatusWorking, model.StatusWaitingApproval,
		model.StatusDone, model.StatusError,
	} {
		a := newCanvas(140, 140)
		b := newCanvas(140, 140)
		drawBot(a, "codex", st, 70, 70, 64, 0.10, botAnim{})
		drawBot(b, "codex", st, 70, 70, 64, 0.55, botAnim{})
		if pixelsEqual(a, b) {
			t.Fatalf("%s: animation frames at t=0.10 and t=0.55 are identical", st)
		}
	}
	a := newCanvas(140, 140)
	b := newCanvas(140, 140)
	drawBot(a, "codex", model.StatusIdle, 70, 70, 64, 0.10, botAnim{talking: true})
	drawBot(b, "codex", model.StatusIdle, 70, 70, 64, 0.40, botAnim{talking: true})
	if pixelsEqual(a, b) {
		t.Fatal("talking bubble dots should animate")
	}
	p1 := newCanvas(140, 140)
	p2 := newCanvas(140, 140)
	drawBot(p1, "codex", model.StatusIdle, 70, 70, 64, 1.0, botAnim{pokeOn: true, pokeElapsed: 0.05})
	drawBot(p2, "codex", model.StatusIdle, 70, 70, 64, 1.0, botAnim{pokeOn: true, pokeElapsed: 0.30})
	if pixelsEqual(p1, p2) {
		t.Fatal("click reaction wave should animate at a fixed clock")
	}
}

func TestBlinkClosedCycles(t *testing.T) {
	if !blinkClosed(0.05, 0) || blinkClosed(1.0, 0) {
		t.Fatal("blinkClosed(seed=0) should close near t=0.05 and open at t=1.0")
	}
	for _, agent := range AgentOrder {
		seed := agentSeed(agent)
		closed, open := false, false
		for i := 0; i < 900 && (!closed || !open); i++ {
			if blinkClosed(float64(i)*0.01, seed) {
				closed = true
			} else {
				open = true
			}
		}
		if !closed || !open {
			t.Fatalf("%s: blink never toggles (closed=%v open=%v)", agent, closed, open)
		}
	}
}

func TestSceneKeyAdvancesAnimationFrames(t *testing.T) {
	start := time.Unix(3000, 0)
	h := &hudWindow{dock: DefaultDock(), themeKey: ThemeDark, viewGen: 1, start: start}
	k0 := h.sceneKey(start.Add(10 * time.Millisecond))
	if k1 := h.sceneKey(start.Add(160 * time.Millisecond)); k1 == k0 {
		t.Fatal("idle animation frame should advance after 150ms")
	}
	// A working icon raises the frame rate to 100ms steps.
	h.view.marks = []AgentMark{{Agent: "codex", Status: model.StatusWorking}}
	w0 := h.sceneKey(start.Add(500 * time.Millisecond))
	if w1 := h.sceneKey(start.Add(610 * time.Millisecond)); w1 == w0 {
		t.Fatal("active animation frame should advance after 100ms")
	}
	// The click wave runs at 50ms steps for its short life, then slows down.
	h.pokeAt = start.Add(2 * time.Second)
	p0 := h.sceneKey(start.Add(2*time.Second + 10*time.Millisecond))
	if p1 := h.sceneKey(start.Add(2*time.Second + 60*time.Millisecond)); p1 == p0 {
		t.Fatal("poke wave frame should advance after 50ms")
	}
	if got := h.animStep(start.Add(2*time.Second + 900*time.Millisecond)); got != activeAnimStep {
		t.Fatalf("post-wave step = %v, want %v", got, activeAnimStep)
	}
	// A reaction without a click phrase still changes the visual signature.
	h2 := &hudWindow{dock: DefaultDock(), themeKey: ThemeDark, viewGen: 1}
	base := h2.sceneKey(start)
	h2.startReaction(start)
	if got := h2.sceneKey(start); got == base {
		t.Fatal("startReaction should change the scene key without a phrase")
	}
	if got := (botAnim{pokeOn: true, pokeElapsed: 0}).reaction(); got != 0 {
		t.Fatalf("reaction first frame = %v, want 0", got)
	}
}
