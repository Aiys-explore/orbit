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
	hit := h.pressHit
	hadHit := h.hasPressHit
	h.dragging = false
	h.lmbDownOnCapsule = false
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
		h.triggerPoke(now, px, py)
		h.toggleQuick(now)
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
		if h.demoMode {
			h.setFlash("演示模式：仅演示状态", false, now)
			return
		}
		if h.opts.OpenPanel != nil {
			h.opts.OpenPanel()
		}
	case "q-open":
		if h.demoMode {
			h.setFlash("演示模式：仅演示状态", false, now)
			return
		}
		h.quickOn = false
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
