package hud

import (
	"math"
	"time"

	"orbit/internal/model"
)

// Use the full snapshot, including marks hidden by the capsule layout.
// A completed conversation may remain in the history indefinitely.
func (v hudView) orbitStatus(now time.Time) model.Status {
	switch {
	case v.sum.Error > 0:
		return model.StatusError
	case v.sum.Pending > 0 || v.sum.Waiting > 0:
		return model.StatusWaitingApproval
	case v.sum.Working > 0:
		return model.StatusWorking
	case v.sum.Done > 0:
		return v.completionStatus("", now)
	}
	return model.StatusIdle
}

// Only the capsule animation expires. Keep the stored result and panel intact.
func (v hudView) completionStatus(agent string, now time.Time) model.Status {
	for _, s := range v.sessions {
		if age := now.UnixMilli() - sessionActivity(s); (agent == "" || agent == s.Agent) && s.Status == model.StatusDone && age >= 0 && age < 2200 {
			return model.StatusDone
		}
	}
	return model.StatusIdle
}

type eyeTrack struct {
	x, y float64
	at   time.Time
}

func (sc *scene) gaze(id string, x, y, size float64) (float64, float64) {
	if !sc.pointerValid || sc.dragging || sc.quiet || sc.lay.dock.Still {
		return 0, 0
	}
	dx, dy := sc.pointerX-x, sc.pointerY-y
	norm := math.Hypot(math.Hypot(dx, dy), .61*size)
	gx, gy := dx/norm, dy/norm
	if sc.tracks != nil {
		old := sc.tracks[id]
		f := 1 - math.Exp(-sc.now.Sub(old.at).Seconds()/.095)
		gx, gy = old.x+(gx-old.x)*f, old.y+(gy-old.y)*f
		sc.tracks[id] = eyeTrack{gx, gy, sc.now}
	}
	return gx, gy
}

func idleSway(id string, t float64) float64 {
	seed := agentSeed(id)
	period, phase := 3.15+.13*seed, seed
	switch id {
	case "orbit":
		period, phase = 3.1, 0
	case "codex":
		period, phase = 3.56, 2.1
	case "minimax-code":
		period, phase = 3.88, 4.2
	}
	return math.Sin(t*2*math.Pi/period + phase)
}

// Rotate the whole idle character, including its eyes, around the slot centre.
// Reuse one transparent surface for every avatar, without moving hit targets.
func drawCapsuleBot(c *canvas, id string, status model.Status, x, y, size, t float64, a botAnim) {
	if status != model.StatusIdle || a.still || a.sleeping || a.dragging || a.talking || a.action == actionCalm || a.greeting != (greetingPose{}) || a.sendOn || a.recvOn || a.reaction() >= 0 {
		drawBot(c, id, status, x, y, size, t, a)
		return
	}
	wave := idleSway(id, t)
	n := int(math.Ceil(size * 1.5))
	if c.avatar == nil || c.avatar.w < n {
		c.avatar = newCanvas(n, n)
	}
	tmp := c.avatar
	n = tmp.w
	tmp.clear()
	side := float64(n)
	drawBot(tmp, id, status, side/2, side/2, size, t, a)
	c.drawLogoSpriteXform(&logoRaster{w: n, h: n, pix: tmp.pix}, x+.063*size*wave, y, side, .065*wave, 1, 1, 1)
}
