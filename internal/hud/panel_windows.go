//go:build windows

package hud

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"orbit/internal/model"
)

func easeOpen(p float64) float64 {
	p = clamp01(p)
	return p * p * (3 - 2*p)
}

func b2f(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func headerSummary(sum Summary) string {
	parts := make([]string, 0, 4)
	if sum.Pending > 0 {
		parts = append(parts, fmt.Sprintf("%d 待审批", sum.Pending))
	}
	if sum.Working > 0 {
		parts = append(parts, fmt.Sprintf("%d 工作中", sum.Working))
	}
	if sum.Error > 0 {
		parts = append(parts, fmt.Sprintf("%d 出错", sum.Error))
	}
	if sum.Done > 0 {
		parts = append(parts, fmt.Sprintf("%d 已完成", sum.Done))
	}
	if len(parts) == 0 {
		if sum.Total > 0 {
			return fmt.Sprintf("%d 个会话", sum.Total)
		}
		return "待命"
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

func drawPanel(c *canvas, te *textEngine, sc *scene, t float64, pal []gradStop, th *hudPalette) {
	alpha := easeOpen(sc.open)
	if alpha <= 0.01 {
		return
	}
	lay := sc.lay
	p := lay.panel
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

	pad := panelPad
	x0 := px + pad
	innerW := p.w - 2*pad
	headerCY := py + pad + headerH/2
	drawLogo(c, x0, headerCY-12, 24, th)
	te.drawLine(c, "Orbit", int(math.Round(x0+24+9)), int(math.Round(headerCY)), 16, 400, th.text, alpha,
		te.measure("Orbit", 16, 400)+4)
	te.drawRight(c, headerSummary(sc.view.sum), px+p.w-pad, int(math.Round(headerCY)), 12, 400, th.muted, alpha)

	spec := lay.spec
	if !spec.hasBody {
		drawEmptyState(c, te, sc, px, py, alpha, t, th)
	} else {
		for i, rel := range spec.approvalRel {
			if i >= len(sc.view.approvals) {
				break
			}
			drawApprovalRow(c, te, sc, i, x0, py+rel, innerW, alpha, t, th)
		}
		if spec.hasExtraApprovals {
			extra := len(sc.view.approvals) - len(spec.approvalRel)
			te.drawLine(c, fmt.Sprintf("还有 %d 条待审批", extra), int(x0+4),
				int(py+spec.extraApprovalsRel+extraLineH/2), 12, 400, th.amberText, alpha, 0)
		}
		if spec.sectionDividerRel >= 0 {
			c.fillRoundRect(x0, py+spec.sectionDividerRel, innerW, 1, 0.5, th.divider, th.dividerAlpha*alpha)
		}
		if len(spec.sessionRel) > 0 {
			te.drawLine(c, fmt.Sprintf("会话 · %d", len(sc.view.sessions)), int(x0+4),
				int(py+spec.sessionsHeaderRel+10), 12, 400, th.muted, alpha, 0)
			for i, rel := range spec.sessionRel {
				if i >= len(sc.view.sessions) {
					break
				}
				drawSessionRow(c, te, sc, i, x0, py+rel, innerW, alpha, t, th)
			}
			if spec.hasExtraSessions {
				extra := len(sc.view.sessions) - len(spec.sessionRel)
				te.drawLine(c, fmt.Sprintf("还有 %d 个会话", extra), int(x0+4),
					int(py+spec.extraSessionsRel+extraLineH/2), 12, 400, th.muted, alpha, 0)
			}
		}
	}

	c.fillRoundRect(x0, py+spec.footerDividerRel, innerW, 1, 0.5, th.divider, th.dividerAlpha*alpha)
	fy := int(math.Round(py + spec.footerRel + 10))
	if sc.flash != "" && sc.now.Before(sc.flashUntil) {
		fl := th.greenText
		if sc.flashBad {
			fl = th.redText
		}
		te.drawLine(c, sc.flash, int(x0+4), fy, 12, 400, fl, alpha, int(innerW-8))
	} else {
		hint := "悬停展开 · 点击胶囊快捷操作 · 拖动停靠 · 滚轮缩放 · 右键更多"
		te.drawLine(c, hint, int(x0+4), fy, 11, 400, th.dim, alpha, int(innerW-8))
	}
}

func drawApprovalRow(c *canvas, te *textEngine, sc *scene, idx int, rowX, rowY, rowW, alpha, t float64, th *hudPalette) {
	a := sc.view.approvals[idx]
	drawApprovalCard(c, te, sc, a, rowX, rowY, rowW, alpha, t, th, "allow:"+a.ID, "deny:"+a.ID)
}

// drawApprovalCard paints one approval row for both the hover panel and the
// click quick-actions panel; allowKey/denyKey select the hover/press highlight.
func drawApprovalCard(c *canvas, te *textEngine, sc *scene, a model.Approval, rowX, rowY, rowW, alpha, t float64, th *hudPalette, allowKey, denyKey string) {
	c.fillRoundRectGrad(rowX+2, rowY+2, rowW-4, rowApprovalH-4, 13, th.cardBody, 1, alpha)
	amber := []gradStop{{0, rgb(255, 196, 84), 1}, {1, colAmber, 1}}
	borderA := (0.42 + 0.28*(0.5+0.5*math.Sin(t*4.2+float64(rowY)*0.05))) * alpha
	c.strokeRoundRectGrad(rowX+2, rowY+2, rowW-4, rowApprovalH-4, 13, 1.2, amber, 0, borderA)

	cy := rowY + rowApprovalH/2
	drawBot(c, a.Agent, model.StatusWaitingApproval, rowX+28, cy, 32, t, botAnim{})

	_, _, resolvable := ApprovalDecisions(a)
	textX := rowX + 50
	textMaxW := int(rowW - 50 - 122 - 4)
	if !resolvable {
		textMaxW = int(rowW - 50 - 104 - 6)
	}
	if textMaxW < 40 {
		textMaxW = 40
	}
	te.drawLine(c, approvalTitle(a), int(math.Round(textX)), int(math.Round(rowY+20)), 13, 400, th.text, alpha, textMaxW)
	te.drawLine(c, approvalDetail(a), int(math.Round(textX)), int(math.Round(rowY+42)), 12, 400, th.muted, alpha, textMaxW)

	if !resolvable {
		pillW, pillH := 92.0, 26.0
		pillX := rowX + rowW - 12 - pillW
		pillY := cy - pillH/2
		c.fillRoundRect(pillX, pillY, pillW, pillH, 13, th.pillBG, th.pillAlpha*alpha)
		c.strokeRoundRectGrad(pillX, pillY, pillW, pillH, 13, 1, amber, 0, 0.45*alpha)
		te.drawCentered(c, "Agent 内审批", pillX+pillW/2, int(math.Round(cy)), 11, 400, th.pillText, alpha)
		return
	}

	btnW, btnH := 52.0, 26.0
	denyX := rowX + rowW - 12 - btnW
	allowX := denyX - 6 - btnW
	by := cy - btnH/2

	allowHover := sc.hoverKey == allowKey
	allowPress := sc.pressKey == allowKey
	c.glowCircle(allowX+btnW/2, cy, 8, 20, colGreen, (0.16+0.16*b2f(allowHover))*alpha)
	green := allowButtonStops
	c.fillRoundRectGrad(allowX, by, btnW, btnH, 9, green, 0, 0.95*alpha)
	if allowHover {
		c.fillRoundRect(allowX, by, btnW, btnH, 9, colWhite, 0.14*alpha)
	}
	if allowPress {
		c.fillRoundRect(allowX, by, btnW, btnH, 9, color{}, 0.16*alpha)
	}
	c.strokeRoundRectGrad(allowX, by, btnW, btnH, 9, 1,
		[]gradStop{{0, rgb(187, 247, 208), 1}, {1, rgb(110, 231, 183), 1}}, 0, 0.7*alpha)
	te.drawCentered(c, "允许", allowX+btnW/2, int(math.Round(cy)), 12, 400, colWhite, alpha)

	denyHover := sc.hoverKey == denyKey
	denyPress := sc.pressKey == denyKey
	dbg := th.denyBG
	if denyHover {
		dbg = th.denyHoverBG
	}
	c.fillRoundRectGrad(denyX, by, btnW, btnH, 9, dbg, 1, alpha)
	if denyPress {
		c.fillRoundRect(denyX, by, btnW, btnH, 9, color{}, 0.16*alpha)
	}
	redStops := []gradStop{{0, rgb(248, 113, 113), 1}, {1, rgb(239, 68, 68), 1}}
	c.strokeRoundRectGrad(denyX, by, btnW, btnH, 9, 1, redStops, 0, (0.55+0.25*b2f(denyHover))*alpha)
	te.drawCentered(c, "拒绝", denyX+btnW/2, int(math.Round(cy)), 12, 400, th.denyText, alpha)
}

func drawSessionRow(c *canvas, te *textEngine, sc *scene, idx int, rowX, rowY, rowW, alpha, t float64, th *hudPalette) {
	s := sc.view.sessions[idx]
	key := "session:" + s.Key
	hovered := sc.hoverKey == key
	pressed := sc.pressKey == key
	if hovered || pressed {
		a := th.rowHoverAlpha
		if pressed {
			a = th.rowHoverAlpha * 1.45
		}
		c.fillRoundRect(rowX, rowY+1, rowW, rowSessionH-2, 9, th.rowHover, a*alpha)
	}
	cy := rowY + rowSessionH/2
	drawBot(c, s.Agent, s.Status, rowX+20, cy, 24, t, botAnim{talking: sc.talking[s.Agent]})

	statusText := StatusLabel(s.Status)
	statusW := float64(te.measure(statusText, 11, 400))
	statusCol := th.statusColor(s.Status)
	rightX := rowX + rowW - 10
	labelX := rightX - statusW
	te.drawLine(c, statusText, int(math.Round(labelX)), int(math.Round(cy)), 11, 400, statusCol, alpha, int(statusW)+4)
	dotX := labelX - 8
	if s.Status == model.StatusWaitingApproval {
		c.glowCircle(dotX, cy, 2.5, 5, statusCol, (0.3+0.3*math.Sin(t*4.6))*alpha)
	}
	c.fillCircle(dotX, cy, 2.8, statusCol, 0.95*alpha)

	title := AgentName(s.Agent) + " · " + sessionTitle(s)
	textX := rowX + 38
	textMaxW := int(labelX - 16 - textX)
	if textMaxW < 40 {
		textMaxW = 40
	}
	te.drawLine(c, title, int(math.Round(textX)), int(math.Round(cy)), 12, 400, th.text, alpha, textMaxW)
}

func drawEmptyState(c *canvas, te *textEngine, sc *scene, px, py, alpha, t float64, th *hudPalette) {
	lay := sc.lay
	top := py + lay.spec.emptyRel
	cx := px + lay.panelW/2
	drawBot(c, "", model.StatusIdle, cx, top+27, 44, t, botAnim{})
	te.drawCentered(c, "暂无进行中的会话", cx, int(math.Round(top+63)), 13, 400, th.text, alpha)
	te.drawCentered(c, "在 Agent 中发起任务后会显示在这里", cx, int(math.Round(top+82)), 11, 400, th.muted, alpha)
}
