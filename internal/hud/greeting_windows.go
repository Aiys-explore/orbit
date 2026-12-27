package hud

import (
	"math"
	"time"

	"orbit/internal/model"
)

const (
	greetDwell    = 150 * time.Millisecond
	greetDuration = 1350 * time.Millisecond
	greetCooldown = 8 * time.Second
	greetExit     = 220 * time.Millisecond
)

func pointerGaze(dx, dy float64) (x, y, idleBlend float64) {
	// Cross-fade existing gestures instead of cutting them off at 170 px.
	if math.Abs(dx) >= 170 || math.Abs(dy) >= 170 {
		return 0, 0, 1
	}
	gain := idleBeat(math.Max(120, math.Hypot(dx, dy)), 120, 50)
	return gain * clampRange(dx/42, -1, 1), gain * clampRange(dy/42, -1, 1), 1 - gain
}

// Rendering and proximity detection share the same centres. The final
// horizontal hit zone may include padding, so its midpoint is not the face.
func (l *hudLayout) markCenter(i int) (float64, float64) {
	c, s := l.capsule, l.scaleFactor()
	d := (capsuleLogo + 8 + (float64(i)+0.5)*botSlot) * s
	if l.horizontal {
		return c.x + capsulePad*s + d, c.y + c.h/2
	}
	return c.x + c.w/2, c.y + 11*s + d
}

type greetingAnimation struct {
	lead, peer      string
	slot, direction int
	start, leaving  time.Time
}

type greetingState struct {
	animation   greetingAnimation
	armed       bool
	candidate   string
	since, next time.Time
}

// A stationary pointer must leave before a new greeting, even after an
// interruption, a settings change or a full-screen window disappearing.
func (g *greetingState) cancel() {
	*g = greetingState{next: g.next}
}

func (g *greetingState) active(now time.Time) bool {
	a := g.animation
	return a.lead != "" && !now.Before(a.start) && now.Sub(a.start) < greetDuration &&
		(a.leaving.IsZero() || now.Sub(a.leaving) < greetExit)
}

func (h *hudWindow) canGreet(i int, now time.Time) bool {
	if i < 0 || i >= len(h.lay.marks) {
		return false
	}
	m := h.lay.marks[i]
	if m.Agent == "" || m.Status != model.StatusIdle || h.dock.IdleActions.choice(m.Agent) == actionCalm ||
		now.Before(h.talkUntil[m.Agent]) {
		return false
	}
	// Match the existing sleep rule. Only a direct hover may wake an old session.
	if s, ok := preferredSession(h.view.sessions, m.Agent); ok && now.UnixMilli()-sessionActivity(s) > 60000 {
		return h.overCapsule && i+1 < len(h.lay.capHits) && h.hoverKey == h.lay.capHits[i+1].key()
	}
	return true
}

// Called from the existing HUD tick. There is no timer, focus operation,
// synthetic input or session event behind a greeting.
func (h *hudWindow) updateGreeting(now time.Time, x, y float64, valid bool) {
	g := &h.greeting
	a := &g.animation
	if !valid || !h.haveLayout || h.transparent || h.invisible || h.dock.Hidden ||
		h.dock.Still || h.dock.QuietIdle || h.lay.dock.compact() || len(h.lay.marks) == 0 ||
		h.inMenu || h.dragging || h.lmbDown || h.suppress || h.quickOn || h.pinned ||
		h.pokeActive(now) || len(h.flights) > 0 || h.view.sum.Pending > 0 || len(h.view.approvals) > 0 {
		if a.lead != "" {
			h.renderDirty = true
		}
		g.cancel()
		return
	}
	// Distance is measured in unscaled HUD units. A wider exit radius
	// prevents tiny movements across the threshold from arming a second wave.
	scale := h.lay.scaleFactor()
	nearest, best := -1, math.Inf(1)
	for i := range h.lay.marks {
		cx, cy := h.lay.markCenter(i)
		if d := (x-cx)*(x-cx) + (y-cy)*(y-cy); d < best {
			nearest, best = i, d
		}
	}
	far := best > 96*96*scale*scale
	if a.lead != "" {
		if !g.active(now) || !h.canGreet(a.slot, now) || h.lay.marks[a.slot].Agent != a.lead {
			g.cancel()
			h.renderDirty = true
		} else {
			peer := a.slot + a.direction
			if a.peer != "" && (!h.canGreet(peer, now) || h.lay.marks[peer].Agent != a.peer) {
				a.peer = ""
			}
			if far && a.leaving.IsZero() {
				a.leaving = now
			}
			return
		}
	}
	if far {
		g.armed = true
	}
	if !g.armed {
		return
	}
	if best > 62*62*scale*scale || h.overPanel {
		g.candidate = ""
		return
	}
	if now.Before(g.next) || !h.canGreet(nearest, now) {
		g.cancel()
		return
	}
	if hit, ok := h.lay.capsuleHitAt(x, y); ok && hit.kind != capHitAgent {
		g.candidate = ""
		return
	}
	id := h.lay.marks[nearest].Agent
	if g.candidate != id || now.Before(g.since) {
		g.candidate, g.since = id, now
		return
	}
	if now.Sub(g.since) < greetDwell {
		return
	}
	*a = greetingAnimation{lead: id, slot: nearest, start: now}
	for _, dir := range [...]int{1, -1} {
		if j := nearest + dir; h.canGreet(j, now) {
			a.peer, a.direction = h.lay.marks[j].Agent, dir
			break
		}
	}
	g.armed, g.candidate, g.next = false, "", now.Add(greetCooldown)
	h.renderDirty = true
}

// The leader lifts and winks, then glances toward the neighbour. The
// neighbour looks back and nods a beat later. Never borrow message badges.
func (a greetingAnimation) sample(id string, now time.Time, horizontal bool) greetingPose {
	if id == "" || (id != a.lead && id != a.peer) {
		return greetingPose{}
	}
	t := now.Sub(a.start).Seconds()
	if t < 0 || t >= greetDuration.Seconds() {
		return greetingPose{}
	}
	gain := 1.0
	if !a.leaving.IsZero() {
		gain = idleBeat(now.Sub(a.leaving).Seconds(), 0, greetExit.Seconds())
	}
	var p greetingPose
	dir := float64(a.direction)
	if id == a.lead {
		p.lift = gain * idleBeat(t, 0.36, 0.36)
		p.wink = gain * idleBeat(t, 0.43, 0.23)
		if a.peer != "" {
			p.turn = gain * idleBeat(t, 0.76, 0.46)
		}
	} else {
		dir = -dir
		p.turn = gain * idleBeat(t, 0.81, 0.54)
		p.nod = gain * idleBeat(t, 0.90, 0.32)
	}
	if horizontal {
		p.x = dir * p.turn
	} else {
		p.y = dir * p.turn
	}
	return p
}
