//go:build windows

package hud

import (
	"fmt"
	"math"

	"orbit/internal/model"
)

const (
	panelPad      = 14.0
	panelWidth    = 448.0
	rowApprovalH  = 62.0
	rowApprovalG  = 8.0
	rowSessionH   = 32.0
	extraLineH    = 16.0
	headerH       = 30.0
	maxApprovals  = 2
	maxSessions   = 4
	capsulePad    = 14.0
	capsuleLogo   = 30.0
	botSlot       = 34.0
	botSize       = 32.0
	capsuleTall   = 54.0
	capsuleNarrow = 54.0

	// Capsule hot-zone kinds. The capsule is split into the leading Logo,
	// one zone per Agent icon and the trailing status area.
	capHitLogo  = "logo"
	capHitAgent = "agent"
	capHitRest  = "rest"

	quickWidth       = 340.0
	quickPad         = 12.0
	quickHeaderH     = 28.0
	quickCardHeadH   = 20.0
	quickRowH        = 34.0
	quickFooterH     = 20.0
	quickGap         = 6.0
	quickHitID       = "cur"
	quickActionCount = 3
	maxQuickWorks    = 4
)

type rectF struct {
	x, y, w, h float64
}

func (r rectF) contains(px, py float64) bool {
	return px >= r.x && px <= r.x+r.w && py >= r.y && py <= r.y+r.h
}

type hitArea struct {
	kind       string // "allow", "deny", "session", "logo", "agent" or "rest"
	id         string // approval id, session key, agent id or zone name
	decision   string
	sessionKey string
	x, y, w, h float64
}

func (h hitArea) contains(px, py float64) bool {
	return px >= h.x && px <= h.x+h.w && py >= h.y && py <= h.y+h.h
}

func (h hitArea) key() string { return h.kind + ":" + h.id }

type panelSpec struct {
	approvalRel       []float64
	extraApprovalsRel float64
	hasExtraApprovals bool
	sessionsHeaderRel float64
	sessionRel        []float64
	extraSessionsRel  float64
	hasExtraSessions  bool
	sectionDividerRel float64
	footerDividerRel  float64
	emptyRel          float64
	footerRel         float64
	height            float64
	hasBody           bool
}

// quickWorkRows caps how many working sessions the quick panel lists.
func quickWorkRows(works int) int {
	if works < 0 {
		return 0
	}
	if works > maxQuickWorks {
		return maxQuickWorks
	}
	return works
}

// quickHeight returns the click quick-action panel height for the current
// number of pending approvals and working sessions.
func quickHeight(approvals, works int) float64 {
	return quickHeightFor(approvals, works, quickWorkRows(works))
}
func quickHeightFor(approvals, works, visible int) float64 {
	h := quickPad + quickHeaderH
	if approvals > 0 {
		h += quickCardHeadH + rowApprovalH + quickGap
	}
	if works > 0 {
		h += quickCardHeadH + float64(visible)*quickRowH
		if works > visible {
			h += extraLineH
		}
		h += quickGap
	}
	h += quickActionCount*quickRowH + quickGap + quickFooterH + quickPad
	return h
}

func computePanelSpec(approvals, sessions int) panelSpec {
	return limitedPanel(approvals, sessions, maxApprovals, maxSessions)
}
func limitedPanel(approvals, sessions, approvalLimit, sessionLimit int) panelSpec {
	spec := panelSpec{sectionDividerRel: -1}
	y := panelPad + headerH
	if approvals == 0 && sessions == 0 {
		spec.emptyRel = y
		y += 96
	} else {
		spec.hasBody = true
		if approvals > 0 {
			y += 8
			n := approvals
			if n > approvalLimit {
				n = approvalLimit
			}
			for i := 0; i < n; i++ {
				spec.approvalRel = append(spec.approvalRel, y)
				y += rowApprovalH
				if i < n-1 {
					y += rowApprovalG
				}
			}
			if approvals > approvalLimit {
				y += 4
				spec.extraApprovalsRel = y
				spec.hasExtraApprovals = true
				y += extraLineH
			}
		}
		if approvals > 0 && sessions > 0 {
			y += 6
			spec.sectionDividerRel = y
			y += 1 + 6
		}
		if sessions > 0 {
			spec.sessionsHeaderRel = y
			y += 20
			n := sessions
			if n > sessionLimit {
				n = sessionLimit
			}
			for i := 0; i < n; i++ {
				spec.sessionRel = append(spec.sessionRel, y)
				y += rowSessionH
			}
			if sessions > sessionLimit {
				y += 2
				spec.extraSessionsRel = y
				spec.hasExtraSessions = true
				y += extraLineH
			}
		}
	}
	y += 6
	spec.footerDividerRel = y
	y += 1 + 6
	spec.footerRel = y
	y += 20
	y += panelPad
	spec.height = y
	return spec
}

type hudView struct {
	marks     []AgentMark
	queued    map[string]bool
	sum       Summary
	approvals []model.Approval
	sessions  []model.Session
}

type hudLayout struct {
	marks      []AgentMark
	dock       Dock
	work       Rect
	originX    float64
	originY    float64
	horizontal bool
	scale      float64

	capsuleSize rectF // w, h only
	capsule     rectF
	capHits     []hitArea
	panel       rectF
	panelW      float64
	panelH      float64
	spec        panelSpec
	hits        []hitArea

	quick     rectF
	quickW    float64
	quickH    float64
	quickRows int
	quickHits []hitArea
}

func (lay *hudLayout) scaleFactor() float64 {
	if lay == nil || lay.scale <= 0 {
		return DefaultScale
	}
	return lay.scale
}

func scaledFontPx(base int, scale float64) int {
	px := int(math.Round(float64(base) * scale))
	if px < 8 {
		px = 8
	}
	return px
}

// minStatusFontPx is the smallest pixel size used for the capsule status text.
// The capsule shrinks with the dock scale, but its text never drops below
// this size so it stays legible at 70%.
const minStatusFontPx = 14

// statusFontPx returns the pixel size of the capsule status text.
func statusFontPx(scale float64) int {
	px := scaledFontPx(15, scale)
	if px < minStatusFontPx {
		px = minStatusFontPx
	}
	return px
}

// capsuleStatus returns the only two activity summaries the capsule shows:
// pending approvals first, then working sessions. Anything else stays empty
// so the capsule never advertises finished/error/session-count states.
func capsuleStatus(sum Summary) string {
	switch {
	case sum.Pending > 0:
		return fmt.Sprintf("%d 需要审批", sum.Pending)
	case sum.Working > 0:
		return fmt.Sprintf("%d 工作中", sum.Working)
	default:
		return ""
	}
}

// capsuleTrailingText is the label painted in the capsule's trailing zone
// when no approval or working summary is shown: a muted ellipsis marks the
// click target for the quick actions without posing as a status.
func capsuleTrailingText(sum Summary) string {
	if status := capsuleStatus(sum); status != "" {
		return status
	}
	return "⋯"
}

func clampRange(v, lo, hi float64) float64 {
	if hi < lo {
		return (lo + hi) / 2
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// alongOrigin returns a window origin so the desired point stays inside the
// canvas while the window itself stays on screen whenever it fits.
func alongOrigin(desired, canvas, start, extent float64) float64 {
	origin := desired - canvas/2
	if extent <= canvas {
		// Keep both ends reachable on short work areas. The layout positions
		// the anchor within the canvas after this origin is chosen.
		return start + (extent-canvas)/2
	}
	lo := start
	hi := start + extent - canvas
	if origin < lo {
		origin = lo
	}
	if origin > hi {
		origin = hi
	}
	return origin
}

func windowOrigin(dock Dock, work Rect) (ox, oy float64) {
	if work.W <= 0 || work.H <= 0 {
		return 0, 0
	}
	switch dock.Edge {
	case "bottom":
		return alongOrigin(work.X+dock.Offset*work.W, CanvasW, work.X, work.W), work.Y + work.H - CanvasH
	case "left":
		return work.X, alongOrigin(work.Y+dock.Offset*work.H, CanvasH, work.Y, work.H)
	case "right":
		return work.X + work.W - CanvasW, alongOrigin(work.Y+dock.Offset*work.H, CanvasH, work.Y, work.H)
	default:
		return alongOrigin(work.X+dock.Offset*work.W, CanvasW, work.X, work.W), work.Y
	}
}

func computeLayout(te *textEngine, view hudView, dock Dock, work Rect) hudLayout {
	dock = normalizeDock(dock)
	s := dock.Scale
	if s <= 0 {
		s = DefaultScale
	}
	if dock.Placement != "" {
		if dock.FreeX == 0 && dock.FreeY == 0 {
			dock.FreeX, dock.FreeY = .5, .5
		}
		dock.Edge = "top"
		if dock.FreeY > .5 {
			dock.Edge = "bottom"
		}
		dock.Offset = dock.FreeX
		if dock.Vertical {
			dock.Edge = "left"
			if dock.FreeX > .5 {
				dock.Edge = "right"
			}
			dock.Offset = dock.FreeY
		}
	}
	lay := hudLayout{dock: dock, work: work, scale: s}
	lay.horizontal = dock.Edge == "top" || dock.Edge == "bottom"
	lay.marks = dock.orderedMarks(view.marks, view.approvals)
	slots := len(lay.marks)
	if slots == 0 {
		slots = 1
	}
	// Fit the full installed cast and all hit areas, including at 140%.
	if !dock.compact() && slots > 5 {
		if lay.horizontal {
			extra := 0.0
			if dock.showStatus() {
				extra = 31 + float64(te.measure(capsuleTrailingText(view.sum), statusFontPx(s), 400))
			}
			s = math.Min(s, (CanvasW-16-extra)/(2*capsulePad+capsuleLogo+8+float64(slots)*botSlot))
		} else {
			s = math.Min(s, (CanvasH-16)/(11+capsuleLogo+8+float64(slots)*botSlot-2+11))
		}
		lay.scale = s
	}
	if lay.horizontal {
		statusW := float64(te.measure(capsuleTrailingText(view.sum), statusFontPx(s), 400))
		botsW := float64(slots)*botSlot*s - 2*s
		pad := capsulePad * s
		lay.capsuleSize = rectF{
			w: pad + capsuleLogo*s + 8*s + botsW + 10*s + 7*s + 5*s + statusW + pad,
			h: capsuleTall * s,
		}
	} else {
		lay.capsuleSize = rectF{
			w: capsuleNarrow * s,
			h: (11 + capsuleLogo + 8 + float64(slots)*botSlot - 2 + 11) * s,
		}
	}
	if dock.compact() {
		lay.capsuleSize = rectF{w: 46 * s, h: 46 * s}
	} else if lay.horizontal && !dock.showStatus() {
		lay.capsuleSize.w = (2*capsulePad + capsuleLogo + 8 + float64(slots)*botSlot) * s
	}
	// Floating at mid-screen can leave less than a full panel above or below.
	// Trim rows before hit testing, retaining approval and overflow controls.
	available := float64(CanvasH)
	if dock.Placement != "" {
		if lay.horizontal {
			available = math.Min(available-lay.capsuleSize.h-22, work.H*math.Max(dock.FreeY, 1-dock.FreeY)-lay.capsuleSize.h/2-18)
		} else {
			available = math.Min(available, work.H) - 16
		}
	}
	approvals, sessions := len(view.approvals), len(view.sessions)
	lay.spec = computePanelSpec(approvals, sessions)
	for n := maxSessions - 1; n >= 1 && lay.spec.height > available; n-- {
		lay.spec = limitedPanel(approvals, sessions, maxApprovals, n)
	}
	if lay.spec.height > available {
		lay.spec = limitedPanel(approvals, sessions, 1, 1)
	}
	lay.panelW = panelWidth
	if dock.Placement == "free" && !lay.horizontal {
		// A portrait monitor may have less than 448 px on either side.
		room := work.W*math.Max(dock.FreeX, 1-dock.FreeX) - lay.capsuleSize.w/2 - 18
		lay.panelW = math.Max(300, math.Min(room, panelWidth))
	}
	lay.panelH = lay.spec.height
	lay.originX, lay.originY = windowOrigin(dock, work)
	lay.originX = math.Round(lay.originX)
	lay.originY = math.Round(lay.originY)

	sw, sh := lay.capsuleSize.w, lay.capsuleSize.h
	switch dock.Edge {
	case "bottom":
		cx := clampRange(work.X+dock.Offset*work.W-lay.originX, sw/2+8, CanvasW-sw/2-8)
		lay.capsule = rectF{x: cx - sw/2, y: CanvasH - sh - 8, w: sw, h: sh}
	case "left":
		cy := clampRange(work.Y+dock.Offset*work.H-lay.originY, sh/2+8, CanvasH-sh/2-8)
		lay.capsule = rectF{x: 8, y: cy - sh/2, w: sw, h: sh}
	case "right":
		cy := clampRange(work.Y+dock.Offset*work.H-lay.originY, sh/2+8, CanvasH-sh/2-8)
		lay.capsule = rectF{x: CanvasW - sw - 8, y: cy - sh/2, w: sw, h: sh}
	default:
		cx := clampRange(work.X+dock.Offset*work.W-lay.originX, sw/2+8, CanvasW-sw/2-8)
		lay.capsule = rectF{x: cx - sw/2, y: 8, w: sw, h: sh}
	}
	if dock.Placement != "" {
		// Move the canvas with the anchor. Keep the local panel on the side
		// with more room and never let the visible capsule cross a work edge.
		x := clampRange(work.X+work.W*dock.FreeX, work.X+sw/2+8, work.X+work.W-sw/2-8)
		y := clampRange(work.Y+work.H*dock.FreeY, work.Y+sh/2+8, work.Y+work.H-sh/2-8)
		if !lay.horizontal {
			lay.originX = math.Round(x - lay.capsule.x - sw/2)
			lay.originY = math.Round(alongOrigin(y, CanvasH, work.Y, work.H))
			lay.capsule.y = y - lay.originY - sh/2
		} else {
			lay.originX = math.Round(alongOrigin(x, CanvasW, work.X, work.W))
			lay.capsule.x = x - lay.originX - sw/2
			lay.originY = math.Round(y - lay.capsule.y - sh/2)
		}
	}
	if dock.Mode == "edge" {
		// Clip the bubble against the canvas, never onto the adjacent monitor.
		peek := 18 * s
		switch dock.Edge {
		case "top":
			lay.capsule.y = peek - sh
		case "bottom":
			lay.capsule.y = CanvasH - peek
		case "left":
			lay.capsule.x = peek - sw
		case "right":
			lay.capsule.x = CanvasW - peek
		}
	}
	lay.capHits = buildCapsuleHits(&lay, slots, lay.marks)
	if dock.compact() {
		b := lay.capsule
		lay.capHits = []hitArea{{kind: capHitLogo, id: "logo", x: b.x, y: b.y, w: b.w, h: b.h}}
	}

	pw, ph := lay.panelW, lay.panelH
	var px, py float64
	switch dock.Edge {
	case "bottom":
		px = clampRange(lay.capsule.x+lay.capsule.w/2-pw/2, 8, CanvasW-pw-8)
		py = lay.capsule.y - 10 - ph
		if py < 6 {
			py = 6
		}
	case "left":
		px = lay.capsule.x + lay.capsule.w + 10
		py = clampRange(lay.capsule.y+lay.capsule.h/2-ph/2, 8, CanvasH-ph-8)
	case "right":
		px = lay.capsule.x - 10 - pw
		py = clampRange(lay.capsule.y+lay.capsule.h/2-ph/2, 8, CanvasH-ph-8)
	default:
		px = clampRange(lay.capsule.x+lay.capsule.w/2-pw/2, 8, CanvasW-pw-8)
		py = clampRange(lay.capsule.y+lay.capsule.h+10, 4, CanvasH-ph-4)
	}
	lay.panel = rectF{x: clampRange(px, 4, CanvasW-pw-4), y: py, w: pw, h: ph}

	lay.quickW = math.Min(quickWidth, lay.panelW)
	workCount := len(workingSessions(view.sessions))
	lay.quickRows = quickWorkRows(workCount)
	lay.quickH = quickHeightFor(approvals, workCount, lay.quickRows)
	for lay.quickH > available && lay.quickRows > 0 {
		lay.quickRows--
		lay.quickH = quickHeightFor(approvals, workCount, lay.quickRows)
	}
	qw, qh := lay.quickW, lay.quickH
	var qx, qy float64
	switch dock.Edge {
	case "bottom":
		qx = clampRange(lay.capsule.x+lay.capsule.w/2-qw/2, 8, CanvasW-qw-8)
		qy = lay.capsule.y - 10 - qh
		if qy < 4 {
			qy = 4
		}
	case "left":
		qx = lay.capsule.x + lay.capsule.w + 10
		qy = clampRange(lay.capsule.y+lay.capsule.h/2-qh/2, 4, CanvasH-qh-4)
	case "right":
		qx = lay.capsule.x - 10 - qw
		qy = clampRange(lay.capsule.y+lay.capsule.h/2-qh/2, 4, CanvasH-qh-4)
	default:
		qx = clampRange(lay.capsule.x+lay.capsule.w/2-qw/2, 8, CanvasW-qw-8)
		qy = lay.capsule.y + lay.capsule.h + 10
		if qy+qh > CanvasH-4 {
			qy = CanvasH - qh - 4
		}
	}
	lay.quick = rectF{x: clampRange(qx, 4, CanvasW-qw-4), y: qy, w: qw, h: qh}

	qRowX := lay.quick.x + quickPad
	qRowW := lay.quick.w - 2*quickPad
	qyCursor := lay.quick.y + quickPad + quickHeaderH
	if len(view.approvals) > 0 {
		if len(view.approvals) > 1 {
			nextX := qRowX + qRowW - 24
			prevX := nextX - 26
			lay.quickHits = append(lay.quickHits,
				hitArea{kind: "q-prev", id: quickHitID, x: prevX, y: qyCursor + 1, w: 24, h: quickCardHeadH - 2},
				hitArea{kind: "q-next", id: quickHitID, x: nextX, y: qyCursor + 1, w: 24, h: quickCardHeadH - 2},
			)
		}
		cardY := qyCursor + quickCardHeadH
		btnW, btnH := 52.0, 26.0
		denyX := qRowX + qRowW - 12 - btnW
		allowX := denyX - 6 - btnW
		by := cardY + (rowApprovalH-btnH)/2
		lay.quickHits = append(lay.quickHits,
			hitArea{kind: "q-allow", id: quickHitID, x: allowX, y: by, w: btnW, h: btnH},
			hitArea{kind: "q-deny", id: quickHitID, x: denyX, y: by, w: btnW, h: btnH},
		)
		qyCursor = cardY + rowApprovalH + quickGap
	}
	works := workingSessions(view.sessions)
	if len(works) > 0 {
		qyCursor += quickCardHeadH
		for i := 0; i < lay.quickRows; i++ {
			s := works[i]
			lay.quickHits = append(lay.quickHits, hitArea{
				kind: "q-work", id: s.Key, sessionKey: s.Key,
				x: qRowX, y: qyCursor, w: qRowW, h: quickRowH,
			})
			qyCursor += quickRowH
		}
		if len(works) > lay.quickRows {
			qyCursor += extraLineH
		}
		qyCursor += quickGap
	}
	for _, kind := range []string{"q-open", "q-copy", "q-appearance"} {
		lay.quickHits = append(lay.quickHits, hitArea{
			kind: kind, id: quickHitID,
			x: qRowX, y: qyCursor, w: qRowW, h: quickRowH,
		})
		qyCursor += quickRowH
	}

	step := math.Min(49, (lay.panel.w-2*panelPad-98)/float64(len(hoverLinks)))
	for i, item := range hoverLinks {
		lay.hits = append(lay.hits, hitArea{kind: "view", id: item.view, x: lay.panel.x + panelPad + 98 + float64(i)*step, y: lay.panel.y + panelPad + 1, w: step - 3, h: 28})
	}
	rowX := lay.panel.x + panelPad
	rowW := lay.panel.w - 2*panelPad
	for i, rel := range lay.spec.approvalRel {
		if i >= len(view.approvals) {
			break
		}
		a := view.approvals[i]
		allowID, denyID, ok := ApprovalDecisions(a)
		if !ok {
			continue
		}
		rowY := lay.panel.y + rel
		btnW, btnH := 52.0, 26.0
		denyX := rowX + rowW - 12 - btnW
		btnY := rowY + (rowApprovalH-btnH)/2
		allowX := denyX - 6 - btnW
		allowY := btnY
		denyY := btnY
		lay.hits = append(lay.hits,
			hitArea{kind: "allow", id: a.ID, decision: allowID, sessionKey: a.SessionKey, x: allowX, y: allowY, w: btnW, h: btnH},
			hitArea{kind: "deny", id: a.ID, decision: denyID, sessionKey: a.SessionKey, x: denyX, y: denyY, w: btnW, h: btnH},
		)
	}
	for i, rel := range lay.spec.sessionRel {
		if i >= len(view.sessions) {
			break
		}
		s := view.sessions[i]
		lay.hits = append(lay.hits, hitArea{
			kind: "session", id: s.Key, sessionKey: s.Key,
			x: rowX, y: lay.panel.y + rel, w: rowW, h: rowSessionH,
		})
	}
	return lay
}

// buildCapsuleHits splits the capsule into adjacent, non-overlapping hot
// zones that match the geometry drawCapsule paints: the leading Logo, one
// cell per Agent slot, then the trailing status area. Zones touch without
// gaps so the pointer never crosses a dead strip between Logo and icons.
func buildCapsuleHits(lay *hudLayout, slots int, marks []AgentMark) []hitArea {
	if slots < 1 {
		slots = 1
	}
	s := lay.scaleFactor()
	cap := lay.capsule
	pad := capsulePad * s
	logo := capsuleLogo * s
	slot := botSlot * s
	gap := 8 * s
	hits := make([]hitArea, 0, slots+2)
	agentAt := func(i int) string {
		if i >= 0 && i < len(marks) {
			return marks[i].Agent
		}
		return ""
	}
	if lay.horizontal {
		logoEnd := cap.x + pad + logo + gap
		hits = append(hits, hitArea{kind: capHitLogo, id: "logo", x: cap.x, y: cap.y, w: logoEnd - cap.x, h: cap.h})
		x := logoEnd
		for i := 0; i < slots; i++ {
			hits = append(hits, hitArea{kind: capHitAgent, id: agentAt(i), x: x, y: cap.y, w: slot, h: cap.h})
			x += slot
		}
		if restW := cap.x + cap.w - x; restW > 0 {
			if lay.dock.showStatus() {
				hits = append(hits, hitArea{kind: capHitRest, id: "rest", x: x, y: cap.y, w: restW, h: cap.h})
			} else {
				hits[len(hits)-1].w += restW
			}
		}
		return hits
	}
	logoEnd := cap.y + 11*s + logo + gap
	hits = append(hits, hitArea{kind: capHitLogo, id: "logo", x: cap.x, y: cap.y, w: cap.w, h: logoEnd - cap.y})
	y := logoEnd
	for i := 0; i < slots; i++ {
		hits = append(hits, hitArea{kind: capHitAgent, id: agentAt(i), x: cap.x, y: y, w: cap.w, h: slot})
		y += slot
	}
	if restH := cap.y + cap.h - y; restH > 0 {
		hits = append(hits, hitArea{kind: capHitRest, id: "rest", x: cap.x, y: y, w: cap.w, h: restH})
	}
	return hits
}

// capsuleHitAt resolves a point inside the capsule to its hot zone.
func (lay *hudLayout) capsuleHitAt(px, py float64) (hitArea, bool) {
	for _, h := range lay.capHits {
		if h.contains(px, py) {
			return h, true
		}
	}
	return hitArea{}, false
}

func (lay *hudLayout) hitAt(px, py float64, panelActive bool) (hitArea, bool) {
	if panelActive {
		for _, h := range lay.hits {
			if h.contains(px, py) {
				return h, true
			}
		}
	}
	return hitArea{}, false
}

func (lay *hudLayout) quickHitAt(px, py float64) (hitArea, bool) {
	for _, h := range lay.quickHits {
		if h.contains(px, py) {
			return h, true
		}
	}
	return hitArea{}, false
}

func (lay *hudLayout) hitByKey(key string) (hitArea, bool) {
	for _, h := range lay.hits {
		if h.key() == key {
			return h, true
		}
	}
	return hitArea{}, false
}
