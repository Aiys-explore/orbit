package hud

import "slices"

// The native menus use the same filtered order as the capsule but retain
// manually hidden roles so users can bring them back.
func (h *hudWindow) installedOrder() []string {
	order := h.dock.roleOrder()
	if !h.haveSnap && len(h.view.marks) == 0 {
		return slices.Clone(order[:len(AgentOrder)])
	}
	return slices.DeleteFunc(order, func(id string) bool {
		return !slices.ContainsFunc(h.view.marks, func(m AgentMark) bool { return m.Agent == id })
	})
}

// Render the same original art as the workbench, with a separate face so
// each expression follows the eyes instead of stretching with the body.
func drawExtendedHead(c *canvas, id string, X, Y func(float64) float64, u float64, pose idlePose) (fy, fs float64) {
	angle, sx, sy, size := pose.tilt, 1.0, 1.0, 72.0
	fy, fs = 36, 1
	switch id {
	case "gemini":
		sx -= .075 * pose.flex
		sy += .075 * pose.flex
		angle += .13 * pose.flex
	case "cursor":
		fy = 37
		angle += .135 * pose.flex
		sy += .04 * pose.flex
	case "opencode":
		fy, fs = 40, .98
		sy += .095 * pose.flex
		sx -= .04 * pose.flex
	case "copilot":
		fy, fs = 43, .98
		sy -= .085 * pose.flex
		sx += .045 * pose.flex
	case "qwen":
		angle = 1.25*pose.tilt + .18*pose.flex
		sx += .045 * pose.flex
		sy = sx
	}
	c.drawLogoSpriteXform(agentHeadRaster(id), X(36), Y(36), size*u, angle, sx, sy, 1)
	return 36 + (fy-36)*sy, fs
}
