//go:build windows

package hud

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"orbit/internal/model"
)

// headerSummary mirrors the capsule: only pending approvals and working
// sessions are announced, never finished/error/session-count states.
func headerSummary(sum Summary) string {
	parts := make([]string, 0, 2)
	if sum.Pending > 0 {
		parts = append(parts, fmt.Sprintf("%d 需要审批", sum.Pending))
	}
	if sum.Working > 0 {
		parts = append(parts, fmt.Sprintf("%d 工作中", sum.Working))
	}
	return strings.Join(parts, " · ")
}

func approvalTitle(a model.Approval) string {
	tool := strings.TrimSpace(a.ToolName)
	desc := strings.TrimSpace(a.Description)
	if desc == "工具调用需要授权" {
		desc = ""
	}
	switch {
	case tool != "" && desc != "" && !strings.EqualFold(tool, desc):
		return tool + " · " + desc
	case tool != "":
		return tool
	case desc != "":
		return desc
	default:
		return "需要授权"
	}
}

func approvalDetail(a model.Approval) string {
	if len(a.ToolInput) > 0 {
		var in map[string]any
		if json.Unmarshal(a.ToolInput, &in) == nil {
			keys := []string{"command", "cmd", "file_path", "path", "url", "query", "pattern", "prompt", "description", "text"}
			for _, k := range keys {
				v, ok := in[k]
				if !ok {
					continue
				}
				switch tv := v.(type) {
				case string:
					if s := strings.TrimSpace(tv); s != "" {
						return strings.Join(strings.Fields(s), " ")
					}
				case []any:
					parts := make([]string, 0, len(tv))
					for _, p := range tv {
						if ps, ok := p.(string); ok && strings.TrimSpace(ps) != "" {
							parts = append(parts, strings.TrimSpace(ps))
						}
					}
					if len(parts) > 0 {
						return strings.Join(parts, " ")
					}
				}
			}
		}
	}
	if !a.Resolvable && strings.TrimSpace(a.Description) != "" {
		return strings.TrimSpace(a.Description)
	}
	return AgentName(a.Agent) + " 请求授权"
}

// sessionTitle returns the title shown for a session row in the hover panel.
// It prefers the name shown in the agent's own app and never falls back to
// prompt text or the last reply, so hovering does not reveal conversation
// content.
func sessionTitle(s model.Session) string {
	if t := strings.TrimSpace(s.AppTitle); t != "" {
		return t
	}
	if t := strings.TrimSpace(s.SessionID); t != "" {
		return t
	}
	return "未命名会话"
}

func drawPanel(c *canvas, te *textEngine, sc *scene, th *hudPalette) {
	lay := sc.lay
	p := lay.panel
	drawSurface(c, p, lay.dock, th)

	pad := panelPad
	x0 := p.x + pad
	innerW := p.w - 2*pad
	headerCY := p.y + pad + headerH/2
	drawLogo(c, x0, headerCY-12, 24, th)
	drawHeadingPill(c, te, "Orbit", x0+24+7, headerCY, 14, th)
	for _, item := range hoverLinks {
		hit, ok := lay.hitByKey("view:" + item.view)
		if !ok {
			continue
		}
		bg, fg, a := th.accentSoft, th.text, .65
		if sc.hoverKey == hit.key() || sc.pressKey == hit.key() {
			bg, fg, a = th.accent, th.onAccent, 1
		}
		if glassMode(sc.lay.dock) {
			c.fillRoundRect(hit.x, hit.y, hit.w, hit.h, 13, bg, a)
			c.strokeRoundRect(hit.x, hit.y, hit.w, hit.h, 13, 1, rgb(255, 255, 255), .45)
		} else {
			c.fillRoundRect(hit.x, hit.y, hit.w, hit.h, 12, bg, a)
		}
		te.drawCentered(c, item.label, hit.x+hit.w/2, int(math.Round(headerCY)), 13, 500, fg, 1)
	}
	summary := headerSummary(sc.view.sum)
	if te.measure(summary, 12, 400) > 121 {
		summary = fmt.Sprintf("待审 %d · 工作 %d", sc.view.sum.Pending, sc.view.sum.Working)
	}
	if innerW >= 294+float64(te.measure(summary, 12, 400)) {
		te.drawRight(c, summary, p.x+p.w-pad, int(math.Round(headerCY)), 12, 400, th.muted, 1)
	}

	spec := lay.spec
	if !spec.hasBody {
		drawEmptyState(c, te, sc, th)
	} else {
		for i, rel := range spec.approvalRel {
			if i >= len(sc.view.approvals) {
				break
			}
			drawApprovalRow(c, te, sc, i, x0, p.y+rel, innerW, th)
		}
		if spec.hasExtraApprovals {
			extra := len(sc.view.approvals) - len(spec.approvalRel)
			te.drawLine(c, fmt.Sprintf("还有 %d 条待审批", extra), int(x0+4),
				int(p.y+spec.extraApprovalsRel+extraLineH/2), 13, 400, th.amberText, 1, 0)
		}
		if spec.sectionDividerRel >= 0 {
			c.fillRoundRect(x0, p.y+spec.sectionDividerRel, innerW, 1.5, 0.75, th.divider, th.dividerAlpha)
		}
		if len(spec.sessionRel) > 0 {
			te.drawLine(c, fmt.Sprintf("会话 · %d", len(sc.view.sessions)), int(x0+4),
				int(p.y+spec.sessionsHeaderRel+10), 13, 400, th.muted, 1, 0)
			for i, rel := range spec.sessionRel {
				if i >= len(sc.view.sessions) {
					break
				}
				drawSessionRow(c, te, sc, i, x0, p.y+rel, innerW, th)
			}
			if spec.hasExtraSessions {
				extra := len(sc.view.sessions) - len(spec.sessionRel)
				te.drawLine(c, fmt.Sprintf("还有 %d 个会话", extra), int(x0+4),
					int(p.y+spec.extraSessionsRel+extraLineH/2), 13, 400, th.muted, 1, 0)
			}
		}
	}

	c.fillRoundRect(x0, p.y+spec.footerDividerRel, innerW, 1.5, 0.75, th.divider, th.dividerAlpha)
	fy := int(math.Round(p.y + spec.footerRel + 10))
	if sc.flash != "" && sc.now.Before(sc.flashUntil) {
		fl := th.greenText
		if sc.flashBad {
			fl = th.redText
		}
		te.drawLine(c, sc.flash, int(x0+4), fy, 13, 400, fl, 1, int(innerW-8))
	} else if sc.glance.Primary != "" {
		drawGlance(c, te, sc, th, int(x0+4), fy, int(innerW-8))
	} else {
		hint := "点会话跳转 · 点图标直达 · 点 Logo 打开面板 · 拖动/滚轮/右键"
		te.drawLine(c, hint, int(x0+4), fy, 12, 400, th.dim, 1, int(innerW-8))
	}
}

func drawApprovalRow(c *canvas, te *textEngine, sc *scene, idx int, rowX, rowY, rowW float64, th *hudPalette) {
	a := sc.view.approvals[idx]
	drawApprovalCard(c, te, sc, a, rowX, rowY, rowW, th, "allow:"+a.ID, "deny:"+a.ID)
}

// drawApprovalCard paints one approval row for both the hover panel and the
// click quick-actions panel; allowKey/denyKey select the hover/press highlight.
func drawApprovalCard(c *canvas, te *textEngine, sc *scene, a model.Approval, rowX, rowY, rowW float64, th *hudPalette, allowKey, denyKey string) {
	x, y, w, h := rowX+2, rowY+2, rowW-4, rowApprovalH-4
	card, _ := sampleStops(th.cardBody, 0.5)
	if glassMode(sc.lay.dock) {
		c.fillRoundRect(x, y+1, w, h, 14, th.shadow, .07)
		c.fillRoundRect(x, y, w, h, 14, card, .68)
		c.strokeRoundRect(x, y, w, h, 14, 1.2, th.outline, .28)
		c.strokeRoundRect(x+1, y+1, w-2, h-2, 13, 1, rgb(255, 255, 255), .25)
	} else {
		c.fillRoundRect(x+2.5, y+2.5, w, h, 14, th.shadow, th.shadowAlpha)
		c.fillRoundRect(x, y, w, h, 14, card, 1)
		c.strokeRoundRect(x, y, w, h, 14, 1.8, th.outline, th.outlineAlpha)
	}

	cy := rowY + rowApprovalH/2
	drawBot(c, a.Agent, model.StatusWaitingApproval, rowX+28, cy, 32, sc.elapsed(), botAnim{})

	_, _, resolvable := ApprovalDecisions(a)
	textX := rowX + 50
	textMaxW := int(rowW - 50 - 122 - 4)
	if !resolvable {
		textMaxW = int(rowW - 50 - 104 - 6)
	}
	if textMaxW < 40 {
		textMaxW = 40
	}
	te.drawLine(c, approvalTitle(a), int(math.Round(textX)), int(math.Round(rowY+20)), 14, 400, th.text, 1, textMaxW)
	te.drawLine(c, approvalDetail(a), int(math.Round(textX)), int(math.Round(rowY+42)), 13, 400, th.muted, 1, textMaxW)

	if !resolvable {
		pillW, pillH := 92.0, 26.0
		pillX := rowX + rowW - 12 - pillW
		pillY := cy - pillH/2
		c.fillRoundRect(pillX, pillY, pillW, pillH, 13, th.pillBG, th.pillAlpha)
		c.strokeRoundRect(pillX, pillY, pillW, pillH, 13, 1.4, th.amberText, 0.8)
		te.drawCentered(c, "Agent 内审批", pillX+pillW/2, int(math.Round(cy)), 12, 400, th.pillText, 1)
		return
	}

	btnW, btnH := 52.0, 26.0
	denyX := rowX + rowW - 12 - btnW
	allowX := denyX - 6 - btnW
	by := cy - btnH/2

	allowHover := sc.hoverKey == allowKey
	allowPress := sc.pressKey == allowKey
	green, _ := sampleStops(allowButtonStops, 0.5)
	c.fillRoundRect(allowX+1.5, by+2, btnW, btnH, btnH/2, th.shadow, th.shadowAlpha*0.9)
	c.fillRoundRect(allowX, by, btnW, btnH, btnH/2, green, 1)
	if allowHover {
		c.fillRoundRect(allowX, by, btnW, btnH, btnH/2, th.ink, 0.10)
	}
	if allowPress {
		c.fillRoundRect(allowX, by, btnW, btnH, btnH/2, th.ink, 0.20)
	}
	c.strokeRoundRect(allowX, by, btnW, btnH, btnH/2, 1.6, th.outline, th.outlineAlpha)
	te.drawCentered(c, "允许", allowX+btnW/2, int(math.Round(cy)), 13, 400, colWhite, 1)

	denyHover := sc.hoverKey == denyKey
	denyPress := sc.pressKey == denyKey
	dbgStops := th.denyBG
	if denyHover {
		dbgStops = th.denyHoverBG
	}
	dbg, _ := sampleStops(dbgStops, 0.5)
	c.fillRoundRect(denyX+1.5, by+2, btnW, btnH, btnH/2, th.shadow, th.shadowAlpha*0.9)
	c.fillRoundRect(denyX, by, btnW, btnH, btnH/2, dbg, 1)
	if denyPress {
		c.fillRoundRect(denyX, by, btnW, btnH, btnH/2, th.ink, 0.18)
	}
	c.strokeRoundRect(denyX, by, btnW, btnH, btnH/2, 1.6, th.pop, 1)
	te.drawCentered(c, "拒绝", denyX+btnW/2, int(math.Round(cy)), 13, 400, th.denyText, 1)
}

func drawSessionRow(c *canvas, te *textEngine, sc *scene, idx int, rowX, rowY, rowW float64, th *hudPalette) {
	s := sc.view.sessions[idx]
	key := "session:" + s.Key
	hovered := sc.hoverKey == key
	pressed := sc.pressKey == key
	if hovered || pressed {
		a := th.rowHoverAlpha
		if pressed {
			a = th.rowHoverAlpha * 1.4
		}
		c.fillRoundRect(rowX, rowY+1, rowW, rowSessionH-2, 13, th.rowHover, a)
	}
	cy := rowY + rowSessionH/2
	drawBot(c, s.Agent, s.Status, rowX+20, cy, 24, sc.elapsed(), botAnim{talking: sc.talking[s.Agent]})

	statusText := StatusLabel(s.Status)
	statusW := float64(te.measure(statusText, 12, 400))
	statusCol := th.statusColor(s.Status)
	rightX := rowX + rowW - 10
	labelX := rightX - statusW
	te.drawLine(c, statusText, int(math.Round(labelX)), int(math.Round(cy)), 12, 400, statusCol, 1, int(statusW)+4)
	dotX := labelX - 8
	c.fillCircle(dotX, cy, 3.0, statusCol, 1)

	title := AgentName(s.Agent) + " · " + sessionTitle(s)
	textX := rowX + 38
	textMaxW := int(labelX - 16 - textX)
	if textMaxW < 40 {
		textMaxW = 40
	}
	te.drawLine(c, title, int(math.Round(textX)), int(math.Round(cy)), 13, 400, th.text, 1, textMaxW)
}

func drawEmptyState(c *canvas, te *textEngine, sc *scene, th *hudPalette) {
	lay := sc.lay
	p := lay.panel
	top := p.y + lay.spec.emptyRel
	cx := p.x + lay.panelW/2
	c.fillDots(cx+66, top+14, 28, 26, 2.0, 8, th.accent, 0.35)
	drawBot(c, "", model.StatusIdle, cx, top+27, 44, sc.elapsed(), botAnim{})
	bx, by, bw, bh := cx-104, top+50, 208.0, 40.0
	c.fillRoundRect(bx+2, by+2.5, bw, bh, 16, th.shadow, th.shadowAlpha*0.75)
	c.fillRoundRect(bx, by, bw, bh, 16, th.accentSoft, 1)
	c.strokeRoundRect(bx, by, bw, bh, 16, 1.6, th.outline, th.outlineAlpha)
	c.fillCircle(cx-6, by+bh+3, 4.5, th.accentSoft, 1)
	c.strokeArc(cx-6, by+bh+3, 4.5, 1.4, 0.15*math.Pi, 0.85*math.Pi, th.outline, th.outlineAlpha)
	te.drawCentered(c, "暂无进行中的会话", cx, int(math.Round(top+64)), 14, 400, th.text, 1)
	te.drawCentered(c, "在 Agent 中发起任务后会显示在这里", cx, int(math.Round(top+80)), 12, 400, th.muted, 1)
}
