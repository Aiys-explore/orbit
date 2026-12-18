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

func drawQuick(c *canvas, te *textEngine, sc *scene, th *hudPalette) {
	lay := sc.lay
	p := lay.quick
	c.fillRoundRect(p.x+4, p.y+4, p.w, p.h, 22, th.shadow, th.shadowAlpha)
	body, _ := sampleStops(th.panelBody, 0.5)
	c.fillRoundRect(p.x, p.y, p.w, p.h, 22, body, 1)
	c.strokeRoundRect(p.x, p.y, p.w, p.h, 22, 2.4, th.outline, th.outlineAlpha)

	rowX := p.x + quickPad
	rowW := p.w - 2*quickPad
	headerCY := p.y + quickPad + quickHeaderH/2
	drawLogo(c, rowX, headerCY-10, 20, th)
	drawHeadingPill(c, te, "快捷操作", rowX+20+7, headerCY, 12, th)
	te.drawRight(c, headerSummary(sc.view.sum), p.x+p.w-quickPad, int(math.Round(headerCY)), 11, 400, th.muted, 1)

	y := p.y + quickPad + quickHeaderH
	if n := len(sc.view.approvals); n > 0 {
		idx := sc.quickIdx
		if idx < 0 || idx >= n {
			idx = 0
		}
		headCY := y + quickCardHeadH/2
		te.drawLine(c, fmt.Sprintf("待审批 %d / %d", idx+1, n), int(math.Round(rowX+2)),
			int(math.Round(headCY)), 11, 400, th.amberText, 1, 0)
		if n > 1 {
			drawQuickPager(c, te, sc, rowX+rowW, y, headCY, th)
		}
		cardY := y + quickCardHeadH
		drawApprovalCard(c, te, sc, sc.view.approvals[idx], rowX, cardY, rowW, th,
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
		drawQuickRow(c, te, sc, r.key, r.label, r.hint, rowX, y, rowW, th)
		y += quickRowH
	}

	fy := y + quickGap + quickFooterH/2
	if sc.flash != "" && sc.now.Before(sc.flashUntil) {
		fl := th.greenText
		if sc.flashBad {
			fl = th.redText
		}
		te.drawLine(c, sc.flash, int(math.Round(rowX+2)), int(math.Round(fy)), 12, 400, fl, 1, int(rowW-4))
	} else {
		te.drawLine(c, "点状态区收起 · 悬停胶囊看详情", int(math.Round(rowX+2)), int(math.Round(fy)),
			11, 400, th.dim, 1, int(rowW-4))
	}
}

func drawQuickPager(c *canvas, te *textEngine, sc *scene, rightX, y, centerY float64, th *hudPalette) {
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
		fill, col := th.accentSoft, th.text
		if sc.hoverKey == b.key {
			fill, col = th.accent, th.onAccent
		}
		if sc.pressKey == b.key {
			fill, col = th.accentDeep, th.onAccent
		}
		c.fillRoundRect(b.x, y+1, 24, quickCardHeadH-2, 9, fill, 1)
		c.strokeRoundRect(b.x, y+1, 24, quickCardHeadH-2, 9, 1.2, th.outline, th.outlineAlpha)
		te.drawCentered(c, b.glyph, b.x+12, int(math.Round(centerY)), 13, 400, col, 1)
	}
}

func drawQuickRow(c *canvas, te *textEngine, sc *scene, key, label, hint string, x, y, w float64, th *hudPalette) {
	hovered := sc.hoverKey == key
	pressed := sc.pressKey == key
	if hovered || pressed {
		a := th.rowHoverAlpha
		if pressed {
			a *= 1.5
		}
		c.fillRoundRect(x, y+2, w, quickRowH-4, 13, th.rowHover, a)
	}
	cy := y + quickRowH/2
	te.drawLine(c, label, int(math.Round(x+10)), int(math.Round(cy)), 13, 400, th.text, 1, 0)
	if hint != "" {
		te.drawRight(c, hint, x+w-10, int(math.Round(cy)), 11, 400, th.muted, 1)
	}
}
