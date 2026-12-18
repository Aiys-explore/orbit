//go:build windows

package hud

import (
	"fmt"
	"math"
	"strings"

	"orbit/internal/model"
)

// latestReplyText picks the most recent non-empty session reply for the
// quick-actions "copy last reply" action.
func latestReplyText(sessions []model.Session) string {
	best := ""
	bestAt := int64(-1)
	for _, s := range sessions {
		msg := strings.TrimSpace(strings.Join(strings.Fields(s.LastMessage), " "))
		if msg == "" {
			continue
		}
		at := s.LastEventAt
		if s.UpdatedAt > at {
			at = s.UpdatedAt
		}
		if at >= bestAt {
			best = msg
			bestAt = at
		}
	}
	return best
}

func drawQuick(c *canvas, te *textEngine, sc *scene, t float64, pal []gradStop, th *hudPalette) {
	alpha := easeOpen(sc.quick)
	if alpha <= 0.01 {
		return
	}
	lay := sc.lay
	p := lay.quick
	axis := 0
	if !lay.horizontal {
		axis = 1
	}
	off := (1 - alpha) * 10
	dx, dy := 0.0, 0.0
	switch lay.dock.Edge {
	case "bottom":
		dy = off
	case "left":
		dx = -off
	case "right":
		dx = off
	default:
		dy = -off
	}
	px, py := p.x+dx, p.y+dy

	shadow := []gradStop{{0, color{}, 1}, {1, color{}, 1}}
	c.glowRoundRect(px, py, p.w, p.h, 18, 22, shadow, axis, th.panelShadow*alpha)
	if sc.view.sum.Pending > 0 {
		amber := []gradStop{{0, rgb(255, 196, 84), 1}, {1, colAmber, 1}}
		c.glowRoundRect(px, py, p.w, p.h, 18, 16, amber, axis, (0.12+0.10*math.Sin(t*4.4))*alpha)
	} else {
		c.glowRoundRect(px, py, p.w, p.h, 18, 16, pal, axis, 0.20*th.panelGlowScale*alpha)
	}
	c.fillRoundRectGrad(px, py, p.w, p.h, 18, th.panelBody, axis, alpha)
	c.fillRoundRectGrad(px+2, py+1.5, p.w-4, p.h*0.28, 16,
		[]gradStop{{0, colWhite, th.panelSheenAlpha}, {1, colWhite, 0}}, 1, alpha)
	c.strokeRoundRectGrad(px, py, p.w, p.h, 18, 1.3, pal, axis, 0.52*alpha)

	rowX := px + quickPad
	rowW := p.w - 2*quickPad
	headerCY := py + quickPad + quickHeaderH/2
	drawLogo(c, rowX, headerCY-10, 20, th)
	te.drawLine(c, "快捷操作", int(math.Round(rowX+20+8)), int(math.Round(headerCY)), 14, 400, th.text, alpha, 0)
	te.drawRight(c, headerSummary(sc.view.sum), px+p.w-quickPad, int(math.Round(headerCY)), 11, 400, th.muted, alpha)

	y := py + quickPad + quickHeaderH
	if n := len(sc.view.approvals); n > 0 {
		idx := sc.quickIdx
		if idx < 0 || idx >= n {
			idx = 0
		}
		headCY := y + quickCardHeadH/2
		te.drawLine(c, fmt.Sprintf("待审批 %d / %d", idx+1, n), int(math.Round(rowX+2)),
			int(math.Round(headCY)), 11, 400, th.amberText, alpha, 0)
		if n > 1 {
			drawQuickPager(c, te, sc, rowX+rowW, y, headCY, alpha, th)
		}
		cardY := y + quickCardHeadH
		drawApprovalCard(c, te, sc, sc.view.approvals[idx], rowX, cardY, rowW, alpha, t, th,
			"q-allow:"+quickHitID, "q-deny:"+quickHitID)
		y = cardY + rowApprovalH + quickGap
	}

	latest := latestReplyText(sc.view.sessions)
	copyHint := "无最近回复"
	if latest != "" {
		copyHint = model.Truncate(latest, 10)
	}
	rows := []struct{ key, label, hint string }{
		{"q-open:" + quickHitID, "打开面板", "↗"},
		{"q-copy:" + quickHitID, "复制最近回复", copyHint},
		{"q-theme:" + quickHitID, "切换外观", themeLabel(sc.themeChoice) + " ›"},
	}
	for _, r := range rows {
		drawQuickRow(c, te, sc, r.key, r.label, r.hint, rowX, y, rowW, alpha, th)
		y += quickRowH
	}

	fy := y + quickGap + quickFooterH/2
	if sc.flash != "" && sc.now.Before(sc.flashUntil) {
		fl := th.greenText
		if sc.flashBad {
			fl = th.redText
		}
		te.drawLine(c, sc.flash, int(math.Round(rowX+2)), int(math.Round(fy)), 12, 400, fl, alpha, int(rowW-4))
	} else {
		te.drawLine(c, "点胶囊收起 · 悬停胶囊看详情", int(math.Round(rowX+2)), int(math.Round(fy)),
			11, 400, th.dim, alpha, int(rowW-4))
	}
}

func drawQuickPager(c *canvas, te *textEngine, sc *scene, rightX, y, centerY, alpha float64, th *hudPalette) {
	nextX := rightX - 24
	prevX := nextX - 26
	buttons := []struct {
		key   string
		glyph string
		x     float64
	}{
		{"q-prev:" + quickHitID, "‹", prevX},
		{"q-next:" + quickHitID, "›", nextX},
	}
	for _, b := range buttons {
		a := 0.10
		col := th.muted
		if sc.hoverKey == b.key {
			a, col = 0.20, th.text
		}
		if sc.pressKey == b.key {
			a = 0.27
		}
		c.fillRoundRect(b.x, y+1, 24, quickCardHeadH-2, 6, th.rowHover, a*alpha)
		te.drawCentered(c, b.glyph, b.x+12, int(math.Round(centerY)), 12, 400, col, alpha)
	}
}

func drawQuickRow(c *canvas, te *textEngine, sc *scene, key, label, hint string, x, y, w, alpha float64, th *hudPalette) {
	hovered := sc.hoverKey == key
	pressed := sc.pressKey == key
	if hovered || pressed {
		a := th.rowHoverAlpha
		if pressed {
			a *= 1.4
		}
		c.fillRoundRect(x, y+2, w, quickRowH-4, 9, th.rowHover, a*alpha)
	}
	cy := y + quickRowH/2
	te.drawLine(c, label, int(math.Round(x+8)), int(math.Round(cy)), 13, 400, th.text, alpha, 0)
	if hint != "" {
		te.drawRight(c, hint, x+w-8, int(math.Round(cy)), 11, 400, th.muted, alpha)
	}
}
