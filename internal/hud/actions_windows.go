//go:build windows

package hud

import "time"

// Mouse messages carry signed client coordinates, including points outside
// the window while captured. Use the event position even between timer ticks.
func (h *hudWindow) buttonPoint(lp uintptr) point {
	return point{int32(h.lay.originX) + int32(int16(lp)), int32(h.lay.originY) + int32(int16(lp>>16))}
}

func (h *hudWindow) onLButtonDown(pt point) {
	if h.lmbDown || h.transparent || h.invisible {
		return
	}
	now := time.Now()
	px, py := h.pointer(pt)
	if h.lay.capsule.contains(px, py) {
		h.beforeDrag = h.dock
		c := h.lay.capsule
		h.gripX, h.gripY = px-c.x-c.w/2, py-c.y-c.h/2
		h.lmbDown = true
		h.lmbDownOnCapsule = true
		h.downX, h.downY = pt.X, pt.Y
		h.hasPressHit = false
		h.pressHit = hitArea{}
		h.hasPressCapZone = false
		h.pressCapZone = hitArea{}
		if z, ok := h.lay.capsuleHitAt(px, py); ok {
			h.pressCapZone = z
			h.hasPressCapZone = true
		}
		procSetCapture.Call(h.hwnd)
		h.tick(now)
		return
	}
	if h.quickOn && h.quickVis >= panelActiveAt {
		if hit, ok := h.lay.quickHitAt(px, py); ok {
			h.lmbDown = true
			h.lmbDownOnCapsule = false
			h.hasPressHit = true
			h.pressHit = hit
			procSetCapture.Call(h.hwnd)
			h.tick(now)
			return
		}
	}
	if h.open >= panelActiveAt {
		if hit, ok := h.lay.hitAt(px, py, true); ok {
			h.lmbDown = true
			h.lmbDownOnCapsule = false
			h.hasPressHit = true
			h.pressHit = hit
			procSetCapture.Call(h.hwnd)
			h.tick(now)
		}
	}
}

func (h *hudWindow) updateDrag(pt point) {
	if !h.lmbDown || !h.lmbDownOnCapsule {
		return
	}
	if !h.dragging {
		dx, dy := float64(pt.X-h.downX), float64(pt.Y-h.downY)
		if dx*dx+dy*dy <= 16 {
			return
		}
		h.dragging = true
		h.hoverKey = ""
	}
	prev := h.dock
	h.dragMonitor(pt)
	if h.dock.Placement != "" && h.work.W > 0 && h.work.H > 0 {
		h.dock.Placement = "free"
		h.dock.FreeX = clampRange((float64(pt.X)-h.gripX-h.work.X)/h.work.W, .001, .999)
		h.dock.FreeY = clampRange((float64(pt.Y)-h.gripY-h.work.Y)/h.work.H, .001, .999)
	} else {
		h.dock = h.dock.repositioned(DockFromPoint(float64(pt.X), float64(pt.Y), h.work))
	}
	if prev != h.dock {
		h.rebuildLayout()
	}
}

func (h *hudWindow) cancelPress() {
	if h.dragging {
		h.dock = h.beforeDrag
		h.refreshWork()
		h.rebuildLayout()
	}
	h.lmbDown, h.lmbDownOnCapsule, h.dragging = false, false, false
	h.hasPressCapZone, h.hasPressHit = false, false
	h.pressCapZone, h.pressHit = hitArea{}, hitArea{}
	h.pressKey = ""
	h.renderDirty = true
}

func (h *hudWindow) onLButtonUp(pt point) {
	if !h.lmbDown {
		return
	}
	now := time.Now()
	h.updateDrag(pt)
	px, py := h.pointer(pt)
	dragging := h.dragging
	onCapsule := h.lmbDownOnCapsule
	capZone := h.pressCapZone
	hasCapZone := h.hasPressCapZone
	hit := h.pressHit
	hadHit := h.hasPressHit
	h.dragging = false // commit the current position before WM_CAPTURECHANGED
	h.cancelPress()
	procReleaseCapture.Call()

	switch {
	case dragging:
		if err := SaveDock(h.opts.ConfigPath, h.dock); err != nil {
			h.setFlash("本次位置未能保存", true, now)
		} else {
			if h.dock.Placement == "free" {
				h.setFlash("已固定悬浮位置", false, now)
				return
			}
			h.setFlash("已停靠在"+edgeName(h.dock.Edge)+"边缘", false, now)
		}
	case onCapsule:
		// A zone only fires when the press and release land in the same
		// capsule hot zone, so dragging across the Logo/icons never jumps.
		if cur, ok := h.lay.capsuleHitAt(px, py); hasCapZone && ok && cur.key() == capZone.key() {
			h.activateCapsuleHit(cur, px, py, now)
		}
	case hadHit:
		cur, ok := hitArea{}, false
		if h.quickOn {
			cur, ok = h.lay.quickHitAt(px, py)
		}
		if !ok {
			cur, ok = h.lay.hitAt(px, py, h.open >= panelActiveAt)
		}
		if ok && cur.key() == hit.key() {
			h.activateHit(cur, now)
		}
	}
	h.tick(now)
}

// toggleQuick opens or closes the click quick-actions panel.
// activateCapsuleHit runs the action attached to a capsule hot zone. The
// zones never overlap: Logo opens the program panel, each Agent icon jumps
// to that Agent, and the trailing status area toggles the quick overview,
// which lists the working sessions behind "N 工作中" and the pending
// approvals.
func (h *hudWindow) activateCapsuleHit(hit hitArea, px, py float64, now time.Time) {
	switch hit.kind {
	case capHitLogo:
		h.openProgramPanel(now)
	case capHitAgent:
		if hit.id == "" {
			h.toggleQuickFromCapsule(now)
			return
		}
		h.jumpToAgent(hit.id, now)
	case capHitRest:
		h.toggleQuickFromCapsule(now)
	}
}

func (h *hudWindow) toggleQuickFromCapsule(now time.Time) {
	h.startReaction(now)
	h.toggleQuick(now)
}

// dismissForJump closes the hover panel and quick actions and suppresses the
// hover panel until the pointer leaves the capsule, so a click that switches
// apps does not immediately pop the panel back open on the next tick.
func (h *hudWindow) dismissForJump() {
	h.suppress = true
	h.hoverStart = time.Time{}
	h.quickOn = false
	h.open = 0
}

func (h *hudWindow) openProgramPanel(now time.Time) {
	h.startReaction(now)
	if h.demoMode {
		h.setFlash("演示模式：仅演示状态", false, now)
		return
	}
	h.dismissForJump()
	if h.opts.OpenPanel != nil {
		h.opts.OpenPanel()
	}
}

func (h *hudWindow) jumpToSession(key string, now time.Time) {
	if h.demoMode {
		h.setFlash("演示模式：仅演示状态", false, now)
		return
	}
	h.startReaction(now)
	for _, sess := range h.view.sessions {
		if sess.Key == key && isMonitor(sess.Agent) {
			h.setFlash(AgentName(sess.Agent)+" · 仅同步状态，请在原应用查看", false, now)
			return
		}
	}
	if h.opts.OpenSession == nil {
		h.setFlash("未连接跳转服务", true, now)
		return
	}
	if err := h.opts.OpenSession(key); err != nil {
		h.setFlash("无法跳转："+err.Error(), true, now)
		return
	}
	h.dismissForJump()
}

// jumpToAgent opens the Agent's most relevant conversation, or falls back to
// foregrounding the Agent window when it has no tracked session or the
// session jump itself fails.
func (h *hudWindow) jumpToAgent(agent string, now time.Time) {
	h.startReaction(now)
	if h.demoMode {
		h.setFlash("演示模式：仅演示状态", false, now)
		return
	}
	if h.talkUntil == nil {
		h.talkUntil = make(map[string]time.Time)
	}
	h.talkUntil[agent] = now.Add(950 * time.Millisecond)
	if isMonitor(agent) {
		state := "尚未收到会话事件"
		if sess, ok := preferredSession(h.view.sessions, agent); ok {
			state = StatusLabel(sess.Status) + " · 仅同步状态"
		}
		h.setFlash(AgentName(agent)+" · "+state, false, now)
		h.open = 1
		h.lastInside = h.flashUntil
		return
	}
	if key, ok := bestSessionKey(h.view.sessions, agent); ok && h.opts.OpenSession != nil {
		if err := h.opts.OpenSession(key); err != nil {
			h.setFlash("无法跳转："+err.Error(), true, now)
			return
		}
		h.dismissForJump()
		return
	}
	if h.opts.OpenAgent != nil {
		if err := h.opts.OpenAgent(agent); err != nil {
			h.setFlash("无法跳转："+err.Error(), true, now)
			return
		}
		h.dismissForJump()
		return
	}
	h.setFlash("未连接跳转服务", true, now)
}

func (h *hudWindow) toggleQuick(now time.Time) {
	h.quickOn = !h.quickOn
	if h.quickOn {
		h.clampQuickIndex()
		h.quickInside = now
		h.hoverStart = time.Time{}
	}
}

func (h *hudWindow) clampQuickIndex() {
	n := len(h.view.approvals)
	if n == 0 || h.quickIdx < 0 || h.quickIdx >= n {
		h.quickIdx = 0
	}
}

func (h *hudWindow) cycleQuickApproval(delta int) {
	n := len(h.view.approvals)
	if n <= 1 {
		return
	}
	h.clampQuickIndex()
	h.quickIdx = ((h.quickIdx+delta)%n + n) % n
}

func (h *hudWindow) resolveQuickApproval(allow bool, now time.Time) {
	if len(h.view.approvals) == 0 {
		return
	}
	h.clampQuickIndex()
	a := h.view.approvals[h.quickIdx]
	allowID, denyID, ok := ApprovalDecisions(a)
	if !ok {
		h.setFlash("需在 Agent 内审批", true, now)
		return
	}
	if h.demoMode {
		if allow {
			h.setFlash("演示模式：已允许", false, now)
		} else {
			h.setFlash("演示模式：已拒绝", false, now)
		}
		return
	}
	if h.opts.Resolve == nil {
		h.setFlash("未连接审批服务", true, now)
		return
	}
	decision := allowID
	if !allow {
		decision = denyID
	}
	if err := h.opts.Resolve(a.ID, decision); err != nil {
		h.setFlash("操作失败："+err.Error(), true, now)
		return
	}
	if allow {
		h.setFlash("已允许", false, now)
	} else {
		h.setFlash("已拒绝", false, now)
	}
}

func (h *hudWindow) setFlash(text string, bad bool, now time.Time) {
	h.flash = text
	h.flashBad = bad
	h.flashUntil = now.Add(1800 * time.Millisecond)
}

func edgeName(edge string) string {
	switch edge {
	case "bottom":
		return "底部"
	case "left":
		return "左侧"
	case "right":
		return "右侧"
	default:
		return "顶部"
	}
}

func (h *hudWindow) activateHit(hit hitArea, now time.Time) {
	switch hit.kind {
	case "view":
		h.openView(hit.id)
	case "glance":
		if h.glance.Detail != "" && (h.flash == "" || !now.Before(h.flashUntil)) {
			h.showQuota = !h.showQuota
			h.renderDirty = true
		}
	case "allow", "deny":
		if h.demoMode {
			if hit.kind == "allow" {
				h.setFlash("演示模式：已允许", false, now)
			} else {
				h.setFlash("演示模式：已拒绝", false, now)
			}
			return
		}
		if h.opts.Resolve == nil {
			h.setFlash("未连接审批服务", true, now)
			return
		}
		if err := h.opts.Resolve(hit.id, hit.decision); err != nil {
			h.setFlash("操作失败："+err.Error(), true, now)
			return
		}
		if hit.kind == "allow" {
			h.setFlash("已允许", false, now)
		} else {
			h.setFlash("已拒绝", false, now)
		}
	case "session":
		h.jumpToSession(hit.sessionKey, now)
	case "q-work":
		h.jumpToSession(hit.sessionKey, now)
	case "q-open":
		if h.demoMode {
			h.setFlash("演示模式：仅演示状态", false, now)
			return
		}
		h.quickOn = false
		h.hoverStart = time.Time{}
		if h.opts.OpenPanel != nil {
			h.opts.OpenPanel()
		}
	case "q-copy":
		text := latestReplyText(h.view.sessions)
		if text == "" {
			h.setFlash("没有可复制的回复", true, now)
			return
		}
		copyFn := h.opts.CopyText
		if copyFn == nil {
			copyFn = copyTextToClipboard
		}
		if err := copyFn(text); err != nil {
			h.setFlash("复制失败："+err.Error(), true, now)
			return
		}
		h.setFlash("已复制最近回复", false, now)
	case "q-appearance":
		h.openView("appearance")
	case "q-prev":
		h.cycleQuickApproval(-1)
	case "q-next":
		h.cycleQuickApproval(1)
	case "q-allow":
		h.resolveQuickApproval(true, now)
	case "q-deny":
		h.resolveQuickApproval(false, now)
	}
}
