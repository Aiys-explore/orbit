package hud

import (
	"math"
	"orbit/internal/model"
	"slices"
	"testing"
	"time"
)

func TestOrbitCapsulePriority(t *testing.T) {
	now := time.Unix(1700000000, 0)
	order := []model.Status{model.StatusIdle, model.StatusDone, model.StatusWorking, model.StatusWaitingApproval, model.StatusError}
	for i, a := range order {
		for j, b := range order {
			v := viewFromSnapshot(model.Snapshot{Sessions: []model.Session{{Agent: "codex", Status: a, UpdatedAt: now.UnixMilli()}, {Agent: "qwen", Status: b, UpdatedAt: now.UnixMilli()}}})
			v.marks = nil
			if got := v.orbitStatus(now); got != order[max(i, j)] {
				t.Fatalf("%s + %s = %s", a, b, got)
			}
			if i <= 1 && j <= 1 && v.orbitStatus(now.Add(3*time.Second)) != model.StatusIdle {
				t.Fatal("old completion blocked idle")
			}
		}
	}
	if (hudView{sum: Summary{Pending: 1}}).orbitStatus(now) != model.StatusWaitingApproval {
		t.Fatal("missing approval")
	}
}

func TestCapsuleMovementAllCharacters(t *testing.T) {
	sc := scene{lay: &hudLayout{}, pointerValid: true, now: time.Unix(1700000000, 0), tracks: map[string]eyeTrack{}}
	for _, id := range append([]string{"orbit"}, catalogOrder...) {
		t.Run(id, func(t *testing.T) {
			sc.pointerX = -1800
			left, _ := sc.gaze(id, 0, 0, 32)
			sc.pointerX = 1800
			sc.now = sc.now.Add(time.Second)
			right, _ := sc.gaze(id, 0, 0, 32)
			if left > -.99 || right < .99 {
				t.Fatal("distant gaze", left, right)
			}
			render := func(x, sec float64, still bool, st model.Status) []uint32 {
				c := newCanvas(112, 112)
				drawCapsuleBot(c, id, st, 56, 56, 72, sec, botAnim{tracking: true, lookX: x, still: still})
				return c.pix
			}
			for _, st := range []model.Status{model.StatusIdle, model.StatusWorking, model.StatusWaitingApproval, model.StatusError, model.StatusDone} {
				if slices.Equal(render(left, 1, false, st), render(right, 1, false, st)) {
					t.Fatalf("eyes fixed for %s", st)
				}
				if !slices.Equal(render(left, 1, true, st), render(right, 2, true, st)) {
					t.Fatal("still moved")
				}
			}
			lo, hi := 0., 0.
			for i := 0; i < 60; i++ {
				v := idleSway(id, float64(i)/10)
				lo = math.Min(lo, v)
				hi = math.Max(hi, v)
			}
			if hi-lo < 1.9 {
				t.Fatal("no sway")
			}
		})
	}
}

func TestAvatarPacingAndSurfaceReuse(t *testing.T) {
	h := greetingFixture(t, "codex", "minimax-code")
	now := h.start.Add(2 * time.Minute)
	h.cursorMoved = now
	h.mouseX = int32(h.lay.originX + h.lay.capsule.x)
	h.mouseY = int32(h.lay.originY + h.lay.capsule.y + 60)
	if h.animStep(now) != pokeAnimStep {
		t.Fatal("near gaze lost smooth response")
	}
	h.mouseY += 1000
	if h.animStep(now) != activeAnimStep || h.animStep(now.Add(time.Second)) != idleAnimStep || h.animStep(now.Add(70*time.Second)) != 350*time.Millisecond {
		t.Fatal("distant motion or sleep pacing")
	}
	c := newCanvas(112, 112)
	drawCapsuleBot(c, "codex", model.StatusIdle, 56, 56, 45, 1, botAnim{})
	scratch := c.avatar
	for _, id := range []string{"orbit", "codex", "minimax-code"} {
		drawCapsuleBot(c, id, model.StatusIdle, 56, 56, map[string]float64{"orbit": 42, "codex": 45, "minimax-code": 45}[id], 2, botAnim{})
		if scratch == nil || c.avatar != scratch {
			t.Fatal("reallocated scratch for smaller icon")
		}
	}
}
