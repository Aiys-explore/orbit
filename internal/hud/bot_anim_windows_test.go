//go:build windows

package hud

import (
	"math"
	"testing"

	"orbit/internal/model"
)

func botFrame(status model.Status, sec float64, anim botAnim) *canvas {
	c := newCanvas(96, 96)
	drawBot(c, "codex", status, 48, 48, 72, sec, anim)
	return c
}

func TestBotGazeAndHover(t *testing.T) {
	// Measure the ink centroid independently of the different face colors.
	eyes := func(agent string, a botAnim) (float64, float64) {
		c := newCanvas(96, 96)
		drawBot(c, agent, model.StatusIdle, 48, 48, 72, 1, a)
		var x, y, n float64
		for py := 32; py < 64; py++ {
			for px := 32; px < 64; px++ {
				p := c.pix[py*c.w+px]
				if p>>24 > 240 && (p>>16)&255 < 64 && (p>>8)&255 < 80 && p&255 < 85 {
					x += float64(px)
					y += float64(py)
					n++
				}
			}
		}
		if n == 0 {
			t.Fatalf("%s: no eye pixels", agent)
		}
		return x / n, y / n
	}
	for _, agent := range AgentOrder {
		x, y := eyes(agent, botAnim{})
		for _, dx := range []float64{-1, 0, 1} {
			for _, dy := range []float64{-1, 0, 1} {
				gx, gy := eyes(agent, botAnim{lookX: dx, lookY: dy})
				if (dx != 0 && (gx-x)*dx <= 0) || (dy != 0 && (gy-y)*dy <= 0) {
					t.Errorf("%s: eyes did not track (%g,%g)", agent, dx, dy)
				}
			}
		}
		if _, hy := eyes(agent, botAnim{hovered: true}); hy >= y-1 {
			t.Errorf("%s: hover did not lift the face", agent)
		}
	}
}

func TestBotSleepAndDrag(t *testing.T) {
	sleep := botAnim{sleeping: true}
	c := botFrame(model.StatusIdle, 1, sleep)
	sleep.lookX = 1
	if !pixelsEqual(c, botFrame(model.StatusIdle, 1, sleep)) {
		t.Fatal("sleeping eyes followed the pointer")
	}
	if !pixelsEqual(botFrame(model.StatusWorking, 1, sleep), botFrame(model.StatusWorking, 1, botAnim{lookX: 1})) {
		t.Fatal("sleep masked active work")
	}
	if c.pix[18*c.w+20] == 0 && c.pix[19*c.w+20] == 0 {
		t.Fatal("missing sleep z")
	}
	// Opposite extremes of the same swing must move the head horizontally.
	leftEdge := func(phase float64) int {
		sec := (phase - agentSeed("codex")) * 0.75 / (2 * math.Pi)
		c := botFrame(model.StatusIdle, sec, botAnim{dragging: true})
		for x := 0; x < c.w; x++ {
			if c.pix[48*c.w+x] != 0 {
				return x
			}
		}
		t.Fatal("missing dragged head")
		return 0
	}
	if leftEdge(1.5*math.Pi) >= leftEdge(2.5*math.Pi) {
		t.Fatal("dragging did not sway")
	}
}

func TestBotStillKeepsStatusAndMessage(t *testing.T) {
	for _, status := range []model.Status{model.StatusIdle, model.StatusWorking, model.StatusWaitingApproval, model.StatusDone, model.StatusError} {
		base := botFrame(status, 0, botAnim{still: true, talking: true})
		later := botFrame(status, 7.8, botAnim{
			still: true, hovered: true, dragging: true, lookX: 1, lookY: -1,
			pokeOn: true, pokeElapsed: 0.3, sendOn: true, sendP: 0.06, recvOn: true, recvP: 0.9,
		})
		if !pixelsEqual(base, later) {
			t.Errorf("%s: still frame moved with clock or transient inputs", status)
		}
		if pixelsEqual(base, botFrame(status, 0, botAnim{still: true})) {
			t.Errorf("%s: missing static message", status)
		}
	}
	for status, col := range map[model.Status]color{model.StatusWaitingApproval: colAmber, model.StatusError: colRed, model.StatusDone: colGreen} {
		c := botFrame(status, 0, botAnim{still: true, talking: true})
		if c.pix[22*c.w+65] != packPixel(1, col.r, col.g, col.b) {
			t.Errorf("%s: message obscured the badge", status)
		}
	}
}

func TestBotIdleGestures(t *testing.T) {
	// Sample the same relative instants so different start offsets alone
	// cannot make two otherwise identical routines pass.
	seen := map[[3]idleGesture]string{}
	for _, agent := range AgentOrder {
		seed := agentSeed(agent)
		start := 1 + 1.6*seed
		var samples [3]idleGesture
		for i, phase := range []float64{0.48, 1, 1.68} {
			samples[i] = botGesture(agent, start+phase, seed)
		}
		if other, ok := seen[samples]; ok || samples == [3]idleGesture{} {
			t.Errorf("%s: missing gesture or identical to %s", agent, other)
		}
		seen[samples] = agent
		active := 0
		for i := 0; i < 1200; i++ {
			g := botGesture(agent, float64(i)*0.05, seed)
			if g != (idleGesture{}) {
				active++
			}
			if math.Hypot(g.dx, g.dy) > 4 || math.Abs(g.lookX) > 1 || math.Abs(g.lookY) > 1 || math.Abs(g.eyeOpen) > 0.5 {
				t.Fatalf("%s: excessive motion %+v", agent, g)
			}
		}
		if active == 0 || active > 300 {
			t.Errorf("%s: gesture active for %d of 1200 samples", agent, active)
		}
	}
	if g := botGesture("other", 3.2, agentSeed("other")); g != (idleGesture{}) {
		t.Errorf("unexpected fallback gesture %+v", g)
	}
}

func TestBotGestureInterruptions(t *testing.T) {
	for _, agent := range AgentOrder {
		sec := 1 + 1.6*agentSeed(agent) + 0.6
		render := func(at float64, a botAnim) *canvas {
			c := newCanvas(96, 96)
			drawBot(c, agent, model.StatusIdle, 48, 48, botSize, at, a)
			return c
		}
		base := render(sec, botAnim{})
		for _, a := range []botAnim{
			{sendOn: true}, {sendOn: true, sendP: flightPullEnd},
			{recvOn: true, recvP: 1}, {recvOn: true, recvP: 0.5},
		} {
			if !pixelsEqual(base, render(sec, a)) {
				t.Errorf("%s: gesture jumped at handoff boundary %+v", agent, a)
			}
		}
		for _, a := range []botAnim{
			{hovered: true, lookX: 0.3, lookY: -0.2}, {recvOn: true, recvP: 0.9},
			{sendOn: true, sendP: 0.13}, {sleeping: true}, {pokeOn: true, pokeElapsed: 0.24},
		} {
			if pixelsEqual(base, render(sec, a)) {
				t.Errorf("%s: missing response at native size %+v", agent, a)
			}
		}
		for _, a := range []botAnim{{still: true}, {still: true, sleeping: true}, {still: true, talking: true}} {
			still := render(0, a)
			a.hovered, a.lookX, a.lookY, a.pokeOn = true, 0.8, -1, true
			if !pixelsEqual(still, render(sec, a)) {
				t.Errorf("%s: gesture escaped reduced motion %+v", agent, a)
			}
		}
		if !pixelsEqual(base, render(sec, botAnim{})) {
			t.Errorf("%s: earlier frames affected resumed gesture", agent)
		}
	}
}

func TestBotBlinkEasing(t *testing.T) {
	for _, sec := range []float64{-0.045, 0.25} {
		if got := blinkClosure(sec, 0); math.Abs(got-0.5) > 1e-6 {
			t.Errorf("blink at %v seconds: got %v, want half closed", sec, got)
		}
	}
}
