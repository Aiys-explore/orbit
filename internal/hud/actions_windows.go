//go:build windows

package hud

import "time"

func (h *hudWindow) onLButtonDown() {
	if h.dragging {
		return
	}
	now := time.Now()
	px, py, pt := h.canvasPoint()
	if h.lay.capsule.contains(px, py) {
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

func (h *hudWindow) onLButtonUp() {
	if !h.lmbDown {
		return
	}
	now := time.Now()
	h.lmbDown = false
	dragging := h.dragging
	onCapsule := h.lmbDownOnCapsule
	capZone := h.pressCapZone
	hasCapZone := h.hasPressCapZone
	hit := h.pressHit
	hadHit := h.hasPressHit
	h.dragging = false
	h.lmbDownOnCapsule = false
	h.hasPressCapZone = false
	h.pressCapZone = hitArea{}
	h.hasPressHit = false
	h.pressHit = hitArea{}
	h.pressKey = ""
	procReleaseCapture.Call()

	switch {
	case dragging:
		_ = SaveDock(h.opts.ConfigPath, h.dock)
		h.setFlash("已停靠在"+edgeName(h.dock.Edge)+"边缘", false, now)
	case onCapsule:
		px, py, _ := h.canvasPoint()
		// A zone only fires when the press and release land in the same
		// capsule hot zone, so dragging across the Logo/icons never jumps.
		if cur, ok := h.lay.capsuleHitAt(px, py); hasCapZone && ok && cur.key() == capZone.key() {
			h.activateCapsuleHit(cur, px, py, now)
		}
	case hadHit:
		px, py, _ := h.canvasPoint()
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
	case "q-theme":
		h.setThemeChoice(nextThemeChoice(h.dock.Theme), now)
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
