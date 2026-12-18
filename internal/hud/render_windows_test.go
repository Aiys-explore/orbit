//go:build windows

package hud

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"orbit/internal/model"
)

func sampleView() hudView {
	approvals := []model.Approval{
		{
			ID: "a1", Agent: "claude", SessionKey: "claude:1", ToolName: "Bash",
			ToolInput: json.RawMessage(`{"command":"go test ./..."}`), Description: "运行测试",
			Resolvable: true, Status: "pending",
			Options: []model.ApprovalOption{
				{ID: "allow_once", Kind: "allow_once"},
				{ID: "deny", Kind: "reject_once"},
			},
		},
		{
			ID: "a2", Agent: "codex", SessionKey: "codex:2", ToolName: "apply_patch",
			ToolInput: json.RawMessage(`{"file_path":"internal/app/main.go"}`), Resolvable: true, Status: "pending",
			Options: []model.ApprovalOption{
				{ID: "allow", Kind: "allow_once"},
				{ID: "reject", Kind: "reject_once"},
			},
		},
		{
			ID: "a3", Agent: "minimax-code", SessionKey: "minimax-code:4", ToolName: "shell",
			Description: "等待 MiniMax Code 内审批", Resolvable: false, Status: "pending",
		},
	}
	sessions := []model.Session{
		{Key: "claude:1", Agent: "claude", SessionID: "1", Title: "结算重试排查", Status: model.StatusWaitingApproval, LastEvent: "PermissionRequest", LastEventAt: 1000},
		{Key: "codex:2", Agent: "codex", SessionID: "2", LastMessage: "修复登录重定向", Status: model.StatusWorking, LastEvent: "UserPromptSubmit", LastEventAt: 1000},
		{Key: "zcode:3", Agent: "zcode", SessionID: "3", Title: "优化 CI", Status: model.StatusDone, LastEvent: "Stop", LastEventAt: 1000},
		{Key: "minimax-code:4", Agent: "minimax-code", SessionID: "4", Title: "重构面板", Status: model.StatusIdle, LastEvent: "SessionStart", LastEventAt: 1000},
		{Key: "deepseek:5", Agent: "deepseek", SessionID: "5", Title: "桥接插件测试", Status: model.StatusError, LastEvent: "Stop", LastEventAt: 1000},
		{Key: "claude:6", Agent: "claude", SessionID: "6", Title: "第六个会话", Status: model.StatusWorking, LastEvent: "PostToolUse", LastEventAt: 1000},
	}
	return hudView{
		marks:     AggregateAgents(sessions),
		sum:       Summary{Total: 6, Working: 2, Waiting: 1, Done: 1, Pending: 3},
		approvals: approvals,
		sessions:  sessions,
	}
}

func TestTextEngineMeasureAndMask(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()

	w1 := te.measure("会话", 12, 600)
	w2 := te.measure("会话 会话 会话", 12, 600)
	if w1 <= 0 || w2 <= w1 {
		t.Fatalf("measure widths = %d, %d", w1, w2)
	}
	m, w := te.mask("Orbit 面板", 13, 600, 200)
	if m == nil || w <= 0 || m.w != w {
		t.Fatalf("mask = %+v w=%d", m, w)
	}
	ink := 0
	for _, a := range m.a {
		if a > 0 {
			ink++
		}
	}
	if ink == 0 {
		t.Fatal("text mask has no ink")
	}
	_, tw := te.mask("这是一段很长很长很长很长的文本", 12, 600, 60)
	if tw != 60 {
		t.Fatalf("truncated mask width = %d, want 60", tw)
	}

	c := newCanvas(220, 80)
	te.drawLine(c, "Hello HUD", 8, 16, 13, 600, colWhite, 1, 0)
	te.drawCentered(c, "居中", 110, 40, 12, 600, colText, 1)
	te.drawRight(c, "右对齐", 212, 64, 11, 500, colMuted, 1)
	nonZero := 0
	for _, p := range c.pix {
		if p != 0 {
			nonZero++
		}
	}
	if nonZero < 20 {
		t.Fatalf("drawn text pixels = %d, want visible glyphs", nonZero)
	}
}

func TestLayoutFourEdges(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	view := sampleView()
	work := Rect{X: 0, Y: 0, W: 1920, H: 1040}

	for _, edge := range []string{"top", "bottom", "left", "right"} {
		for _, off := range []float64{0.5, 0.05, 0.95} {
			lay := computeLayout(te, view, Dock{Edge: edge, Offset: off}, work)
			cap := lay.capsule
			pan := lay.panel
			if cap.x < 0 || cap.y < 0 || cap.x+cap.w > CanvasW || cap.y+cap.h > CanvasH {
				t.Fatalf("%s@%.2f: capsule outside canvas: %+v", edge, off, cap)
			}
			if pan.x < 0 || pan.y < 0 || pan.x+pan.w > CanvasW || pan.y+pan.h > CanvasH {
				t.Fatalf("%s@%.2f: panel outside canvas: %+v", edge, off, pan)
			}
			if pan.w != panelWidth || pan.h < 200 || pan.h > 460 {
				t.Fatalf("%s@%.2f: panel size = %vx%v", edge, off, pan.w, pan.h)
			}
			// Capsule and panel must stay visible inside the work area.
			if lay.originX+cap.x < work.X-1 || lay.originX+cap.x+cap.w > work.X+work.W+1 {
				t.Fatalf("%s@%.2f: capsule off-screen horizontally", edge, off)
			}
			if lay.originY+cap.y < work.Y-1 || lay.originY+cap.y+cap.h > work.Y+work.H+1 {
				t.Fatalf("%s@%.2f: capsule off-screen vertically", edge, off)
			}
			if lay.originX+pan.x < work.X-1 || lay.originX+pan.x+pan.w > work.X+work.W+1 {
				t.Fatalf("%s@%.2f: panel off-screen horizontally: screen x=%v", edge, off, lay.originX+pan.x)
			}
			if lay.originY+pan.y < work.Y-1 || lay.originY+pan.y+pan.h > work.Y+work.H+1 {
				t.Fatalf("%s@%.2f: panel off-screen vertically: screen y=%v", edge, off, lay.originY+pan.y)
			}
			switch edge {
			case "top":
				if pan.y < cap.y+cap.h {
					t.Fatalf("top: panel should be below capsule")
				}
			case "bottom":
				if pan.y+pan.h > cap.y {
					t.Fatalf("bottom: panel should be above capsule")
				}
			case "left":
				if pan.x < cap.x+cap.w {
					t.Fatalf("left: panel should be right of capsule")
				}
			case "right":
				if pan.x+pan.w > cap.x {
					t.Fatalf("right: panel should be left of capsule")
				}
			}
			if off != 0.5 {
				continue
			}
			// 2 resolvable approvals * 2 buttons + 4 visible session rows.
			if len(lay.hits) != 8 {
				t.Fatalf("%s: hits = %d, want 8", edge, len(lay.hits))
			}
			allow1, ok := lay.hitByKey("allow:a1")
			if !ok || allow1.decision != "allow_once" {
				t.Fatalf("%s: allow hit missing: %+v", edge, allow1)
			}
			if hit, ok := lay.hitAt(allow1.x+allow1.w/2, allow1.y+allow1.h/2, true); !ok || hit.key() != "allow:a1" {
				t.Fatalf("%s: hitAt allow = %+v %v", edge, hit, ok)
			}
			if _, ok := lay.hitAt(allow1.x+allow1.w/2, allow1.y+allow1.h/2, false); ok {
				t.Fatalf("%s: panel hits must be inactive while closed", edge)
			}
			deny2, ok := lay.hitByKey("deny:a2")
			if !ok || deny2.decision != "reject" {
				t.Fatalf("%s: deny hit missing: %+v", edge, deny2)
			}
			if _, ok := lay.hitByKey("allow:a3"); ok {
				t.Fatalf("%s: non-resolvable approval must not expose buttons", edge)
			}
			if hit, ok := lay.hitAt(allow1.x+allow1.w/2-40, allow1.y+allow1.h/2, true); ok && hit.kind == "allow" {
				t.Fatalf("%s: unexpected allow hit outside button", edge)
			}
			sess, ok := lay.hitByKey("session:codex:2")
			if !ok || sess.id != "codex:2" {
				t.Fatalf("%s: session hit missing: %+v", edge, sess)
			}
		}
	}
}

func TestLayoutScaleOnlyAffectsCapsule(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	view := sampleView()
	work := Rect{X: 0, Y: 0, W: 1920, H: 1040}
	base := computeLayout(te, view, Dock{Edge: "top", Offset: 0.5, Scale: 1}, work)
	small := computeLayout(te, view, Dock{Edge: "top", Offset: 0.5, Scale: MinScale}, work)
	large := computeLayout(te, view, Dock{Edge: "top", Offset: 0.5, Scale: MaxScale}, work)
	if small.capsule.w >= base.capsule.w || base.capsule.w >= large.capsule.w {
		t.Fatalf("capsule widths small/base/large = %v/%v/%v", small.capsule.w, base.capsule.w, large.capsule.w)
	}
	if small.capsule.h >= base.capsule.h || base.capsule.h >= large.capsule.h {
		t.Fatalf("capsule heights small/base/large = %v/%v/%v", small.capsule.h, base.capsule.h, large.capsule.h)
	}
	if small.panelW != base.panelW || large.panelW != base.panelW ||
		small.panelH != base.panelH || large.panelH != base.panelH {
		t.Fatalf("panel size changed with scale: small=%vx%v base=%vx%v large=%vx%v",
			small.panelW, small.panelH, base.panelW, base.panelH, large.panelW, large.panelH)
	}
	for _, edge := range []string{"top", "bottom", "left", "right"} {
		for _, scale := range []float64{MinScale, 1, MaxScale} {
			lay := computeLayout(te, view, Dock{Edge: edge, Offset: 0.5, Scale: scale}, work)
			cap := lay.capsule
			pan := lay.panel
			if cap.x < 0 || cap.y < 0 || cap.x+cap.w > CanvasW || cap.y+cap.h > CanvasH {
				t.Fatalf("%s@%.2f: capsule outside canvas: %+v", edge, scale, cap)
			}
			if pan.x < 0 || pan.y < 0 || pan.x+pan.w > CanvasW || pan.y+pan.h > CanvasH {
				t.Fatalf("%s@%.2f: panel outside canvas: %+v", edge, scale, pan)
			}
			if lay.originX+cap.x < work.X-1 || lay.originX+cap.x+cap.w > work.X+work.W+1 {
				t.Fatalf("%s@%.2f: capsule off-screen horizontally", edge, scale)
			}
			if lay.originY+cap.y < work.Y-1 || lay.originY+cap.y+cap.h > work.Y+work.H+1 {
				t.Fatalf("%s@%.2f: capsule off-screen vertically", edge, scale)
			}
			if lay.originX+pan.x < work.X-1 || lay.originX+pan.x+pan.w > work.X+work.W+1 {
				t.Fatalf("%s@%.2f: panel off-screen horizontally", edge, scale)
			}
			if lay.originY+pan.y < work.Y-1 || lay.originY+pan.y+pan.h > work.Y+work.H+1 {
				t.Fatalf("%s@%.2f: panel off-screen vertically", edge, scale)
			}
		}
	}
}

func TestPanelSpecAndHelpers(t *testing.T) {
	empty := computePanelSpec(0, 0)
	if empty.hasBody || len(empty.approvalRel) != 0 || len(empty.sessionRel) != 0 {
		t.Fatalf("empty spec = %+v", empty)
	}
	full := computePanelSpec(4, 6)
	if len(full.approvalRel) != 2 || !full.hasExtraApprovals || len(full.sessionRel) != 4 || !full.hasExtraSessions {
		t.Fatalf("overflow spec = %+v", full)
	}
	if full.height > 440 {
		t.Fatalf("full panel height = %v, too tall for canvas", full.height)
	}
	a := model.Approval{ToolName: "Bash", Description: "运行测试", ToolInput: json.RawMessage(`{"command":"go test\n./..."}`)}
	if got := approvalTitle(a); got != "Bash · 运行测试" {
		t.Fatalf("approvalTitle = %q", got)
	}
	if got := approvalDetail(a); got != "go test ./..." {
		t.Fatalf("approvalDetail = %q", got)
	}
	if got := approvalTitle(model.Approval{}); got != "需要授权" {
		t.Fatalf("empty approvalTitle = %q", got)
	}
	if got := sessionTitle(model.Session{Key: "x", SessionID: "sid"}); got != "sid" {
		t.Fatalf("sessionTitle = %q", got)
	}
	if got := capsuleStatus(Summary{Pending: 2, Working: 3}); got != "2 需要审批" {
		t.Fatalf("capsuleStatus pending = %q", got)
	}
	if got := capsuleStatus(Summary{Working: 3}); got != "3 工作中" {
		t.Fatalf("capsuleStatus working = %q", got)
	}
	for _, sum := range []Summary{
		{},
		{Total: 4, Done: 3, Error: 1},
		{Total: 2, Done: 2},
	} {
		if got := capsuleStatus(sum); got != "" {
			t.Fatalf("capsuleStatus(%+v) = %q, want empty", sum, got)
		}
	}
	if got := capsuleTrailingText(Summary{Total: 2, Done: 2}); got != "⋯" {
		t.Fatalf("capsuleTrailingText(empty status) = %q", got)
	}
}

func countOpaque(c *canvas) int {
	n := 0
	for _, p := range c.pix {
		if p != 0 {
			n++
		}
	}
	return n
}

func TestRenderSceneAndBots(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	view := sampleView()
	work := Rect{X: 0, Y: 0, W: 1920, H: 1040}
	lay := computeLayout(te, view, Dock{Edge: "top", Offset: 0.5}, work)
	start := time.Unix(100, 0)
	now := start.Add(1500 * time.Millisecond)

	c := newCanvas(CanvasW, CanvasH)
	sc := scene{
		view: view, lay: &lay, open: 1, pinned: true,
		now: now, start: start,
		talking:  map[string]bool{"claude": true},
		hoverKey: "allow:a1", pressKey: "deny:a2",
	}
	drawScene(c, te, &sc)
	openPixels := countOpaque(c)
	if openPixels < 5000 {
		t.Fatalf("open scene pixels = %d, expected a rich scene", openPixels)
	}
	pan := lay.panel
	midX := int(pan.x + pan.w/2)
	midY := int(pan.y + pan.h/2)
	if c.pix[midY*CanvasW+midX] == 0 {
		t.Fatal("panel interior should be painted when open")
	}

	closed := newCanvas(CanvasW, CanvasH)
	sc.open = 0
	sc.talking = nil
	sc.hoverKey = ""
	sc.pressKey = ""
	drawScene(closed, te, &sc)
	closedPixels := countOpaque(closed)
	if closedPixels >= openPixels {
		t.Fatalf("closed scene pixels = %d, should be fewer than open %d", closedPixels, openPixels)
	}
	if closed.pix[midY*CanvasW+midX] != 0 {
		t.Fatal("panel interior must be transparent while closed")
	}

	cb := newCanvas(140, 140)
	for _, agent := range AgentOrder {
		for _, st := range []model.Status{
			model.StatusIdle, model.StatusWorking, model.StatusWaitingApproval,
			model.StatusDone, model.StatusError,
		} {
			drawBot(cb, agent, st, 70, 70, 48, 2.3, botAnim{talking: st == model.StatusWorking, pokeOn: true, pokeElapsed: 0.2, index: 1})
		}
	}
	if countOpaque(cb) == 0 {
		t.Fatal("drawBot produced no pixels")
	}
}

func TestActivateHit(t *testing.T) {
	var gotID, gotDecision string
	var resolveErr error
	opened := false
	var jumped string
	h := &hudWindow{opts: Options{
		Resolve: func(id, decision string) error {
			gotID, gotDecision = id, decision
			return resolveErr
		},
		OpenPanel:   func() { opened = true },
		OpenSession: func(key string) error { jumped = key; return nil },
	}}
	now := time.Now()
	h.activateHit(hitArea{kind: "allow", id: "apr1", decision: "allow_once"}, now)
	if gotID != "apr1" || gotDecision != "allow_once" || h.flash != "已允许" || h.flashBad {
		t.Fatalf("allow result: id=%q decision=%q flash=%q bad=%v", gotID, gotDecision, h.flash, h.flashBad)
	}
	h.activateHit(hitArea{kind: "deny", id: "apr1", decision: "deny"}, now)
	if gotDecision != "deny" || h.flash != "已拒绝" || h.flashBad {
		t.Fatalf("deny result: decision=%q flash=%q bad=%v", gotDecision, h.flash, h.flashBad)
	}
	resolveErr = errors.New("boom")
	h.activateHit(hitArea{kind: "allow", id: "apr2", decision: "allow"}, now)
	if !h.flashBad || !strings.Contains(h.flash, "操作失败") {
		t.Fatalf("error flash = %q bad=%v", h.flash, h.flashBad)
	}
	h.flash, h.flashBad = "", false
	h.activateHit(hitArea{kind: "session", id: "codex:2", sessionKey: "codex:2"}, now)
	if opened {
		t.Fatal("session hit must jump to the session, not open the web panel")
	}
	if jumped != "codex:2" {
		t.Fatalf("session hit jumped to %q, want codex:2", jumped)
	}
	if h.flashBad {
		t.Fatalf("successful session jump should not flash an error: %q", h.flash)
	}
	h2 := &hudWindow{}
	h2.activateHit(hitArea{kind: "allow", id: "apr3", decision: "allow_once"}, now)
	if !h2.flashBad {
		t.Fatal("missing Resolve callback should report an error flash")
	}
	h3 := &hudWindow{}
	h3.activateHit(hitArea{kind: "session", id: "codex:2", sessionKey: "codex:2"}, now)
	if !h3.flashBad || !strings.Contains(h3.flash, "未连接") {
		t.Fatalf("missing OpenSession callback flash = %q bad=%v", h3.flash, h3.flashBad)
	}
}

func TestHudRunAndQuit(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "hud.json")
	done := make(chan error, 1)
	go func() {
		done <- Run(Options{
			Snapshot: func() model.Snapshot {
				return model.Snapshot{
					Sessions: []model.Session{{
						Key: "claude:1", Agent: "claude", SessionID: "1", Title: "测试会话",
						Status: model.StatusWorking, LastEvent: "UserPromptSubmit", LastEventAt: 1,
					}},
					Approvals: []model.Approval{},
					Messages:  []model.Message{},
				}
			},
			ConfigPath: cfg,
		})
	}()
	deadline := time.Now().Add(4 * time.Second)
	for atomic.LoadUintptr(&activeHWND) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("HUD window was not created")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(120 * time.Millisecond)
	Quit()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
	case <-time.After(4 * time.Second):
		Quit()
		t.Fatal("HUD message loop did not exit")
	}
	if atomic.LoadUintptr(&activeHWND) != 0 {
		t.Fatal("active HWND was not cleared after Run exited")
	}
}

func TestStatusFontPxFloor(t *testing.T) {
	cases := []struct {
		scale float64
		want  int
	}{
		{MinScale, 13}, {0.75, 13}, {0.8, 13}, {0.85, 13}, {0.9, 13}, {DefaultScale, 14}, {MaxScale, 20},
	}
	for _, tc := range cases {
		if got := statusFontPx(tc.scale); got != tc.want {
			t.Fatalf("statusFontPx(%.2f) = %d, want %d", tc.scale, got, tc.want)
		}
	}
}

func TestPanelHintTextFitsWithoutTruncation(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	hint := "点会话跳转 · 点图标直达 · 点 Logo 打开面板 · 拖动/滚轮/右键"
	if w, maxW := te.measure(hint, 11, 400), int(panelWidth-2*panelPad-8); w > maxW {
		t.Fatalf("panel hint width %d > %d", w, maxW)
	}
	quickHint := "点状态区收起 · 悬停胶囊看详情"
	if w, maxW := te.measure(quickHint, 11, 400), int(quickWidth-2*quickPad-4); w > maxW {
		t.Fatalf("quick hint width %d > %d", w, maxW)
	}
}

func TestNormalizeWeightUsesRegularFace(t *testing.T) {
	for _, in := range []int{0, 100, 300, 400, 500, 600, 700, 800} {
		if got := normalizeWeight(in); got != 400 {
			t.Fatalf("normalizeWeight(%d) = %d, want 400", in, got)
		}
	}
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	// Every weight must use the real Regular face: no bold and no
	// GDI-synthesized faux-bold with wider, smeared glyphs.
	w400 := te.measure("2 工作中", 13, 400)
	for _, w := range []int{500, 600, 700} {
		if got := te.measure("2 工作中", 13, w); got != w400 {
			t.Fatalf("weight %d width %d should equal Regular 400 width %d", w, got, w400)
		}
	}
}

func TestSessionTitlePrefersAppTitleAndHidesContent(t *testing.T) {
	cases := []struct {
		name string
		s    model.Session
		want string
	}{
		{"app title wins", model.Session{Title: "提示词首行", AppTitle: "应用内标题", LastMessage: "最近回复", SessionID: "sid"}, "应用内标题"},
		{"prompt title hidden", model.Session{Title: "提示词首行", LastMessage: "最近回复", SessionID: "sid-2"}, "sid-2"},
		{"no content fallback", model.Session{Title: "提示词首行", LastMessage: "最近回复"}, "未命名会话"},
	}
	for _, tc := range cases {
		if got := sessionTitle(tc.s); got != tc.want {
			t.Fatalf("%s: sessionTitle = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestCapsuleStatusWidthUsesMinFontAtMinScale(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	view := demoViewForPhase(2, time.Unix(1700000000, 0))
	dock := Dock{Edge: "top", Offset: 0.5, Scale: MinScale, Theme: "light"}
	lay := computeLayout(te, view, dock, Rect{X: 0, Y: 0, W: 1920, H: 1080})
	s := MinScale
	slots := len(view.marks)
	statusW := float64(te.measure(capsuleTrailingText(view.sum), minStatusFontPx, 400))
	if pokeW := float64(te.measure(pokeMessages[0], minStatusFontPx, 400)); pokeW > statusW {
		statusW = pokeW
	}
	botsW := float64(slots)*botSlot*s - 2*s
	pad := capsulePad * s
	want := pad + capsuleLogo*s + 8*s + botsW + 10*s + 7*s + 5*s + statusW + pad
	if diff := lay.capsuleSize.w - want; diff > 0.01 || diff < -0.01 {
		t.Fatalf("capsule width at %.0f%% = %.2f, want %.2f (status text measured at %dpx)", s*100, lay.capsuleSize.w, want, minStatusFontPx)
	}
	smallW := float64(te.measure(capsuleTrailingText(view.sum), 9, 400))
	if statusW <= smallW {
		t.Fatalf("status width at %dpx (%.0f) should exceed 9px width (%.0f)", minStatusFontPx, statusW, smallW)
	}
	// With no approval/working summary the capsule still reserves room for
	// the placeholder and the longest click phrase, so nothing overflows.
	emptyView := view
	emptyView.sum = Summary{Total: 3, Done: 3}
	emptyLay := computeLayout(te, emptyView, dock, Rect{X: 0, Y: 0, W: 1920, H: 1080})
	emptyStatus := float64(te.measure("⋯", minStatusFontPx, 400))
	emptyPoke := float64(te.measure(pokeMessages[0], minStatusFontPx, 400))
	wantEmpty := pad + capsuleLogo*s + 8*s + botsW + 10*s + 7*s + 5*s + emptyPoke + pad
	if diff := emptyLay.capsuleSize.w - wantEmpty; diff > 0.01 || diff < -0.01 {
		t.Fatalf("empty capsule width = %.2f, want %.2f (placeholder %.0f, poke reserve %.0f)", emptyLay.capsuleSize.w, wantEmpty, emptyStatus, emptyPoke)
	}
}

func TestPokeReactionStartsOnFirstFrameAndStaggers(t *testing.T) {
	// Every slot is already reacting on the first tick (elapsed 0).
	for i := 0; i < len(AgentOrder); i++ {
		if got := (botAnim{pokeOn: true, pokeElapsed: 0, index: i}).reaction(); got != 0 {
			t.Fatalf("slot %d at elapsed 0 = %v, want 0", i, got)
		}
	}
	// Halfway through the wave earlier slots are further along than later
	// ones, and the whole wave ends before the poke outline expires.
	mid := 0.3
	first := (botAnim{pokeOn: true, pokeElapsed: mid, index: 0}).reaction()
	last := (botAnim{pokeOn: true, pokeElapsed: mid, index: len(AgentOrder) - 1}).reaction()
	if first <= last {
		t.Fatalf("reaction should ripple: slot0=%v last=%v", first, last)
	}
	end := pokeWaveDur(len(AgentOrder)) + 0.01
	if end > pokeDurSecs {
		t.Fatalf("poke wave duration %.2f exceeds poke outline %.2f", end, pokeDurSecs)
	}
	for i := 0; i < len(AgentOrder); i++ {
		if got := (botAnim{pokeOn: true, pokeElapsed: end, index: i}).reaction(); got >= 0 {
			t.Fatalf("slot %d after wave = %v, want inactive", i, got)
		}
	}
}

func TestApplySnapshotOnlyMarksDirtyOnChange(t *testing.T) {
	snap := model.Snapshot{Sessions: []model.Session{
		{Key: "codex:1", Agent: "codex", Status: model.StatusWorking, UpdatedAt: 10},
	}}
	h := &hudWindow{opts: Options{Snapshot: func() model.Snapshot { return snap }}, dock: DefaultDock()}
	now := time.Unix(500, 0)
	h.pollSnapshot(now)
	if h.viewGen != 1 || !h.renderDirty {
		t.Fatalf("first snapshot: viewGen=%d dirty=%v", h.viewGen, h.renderDirty)
	}
	h.renderDirty = false
	h.haveLayout = true // as after the first real render, so pollSnapshot skips rebuildLayout
	h.pollSnapshot(now.Add(100 * time.Millisecond))
	if h.viewGen != 1 || h.renderDirty {
		t.Fatalf("unchanged snapshot should not mark dirty: viewGen=%d dirty=%v", h.viewGen, h.renderDirty)
	}
	// Snapshot.Now changing alone must not count as a visual change.
	changed := snap
	changed.Now = now.Add(time.Hour).Unix()
	h.opts.Snapshot = func() model.Snapshot { return changed }
	h.pollSnapshot(now.Add(200 * time.Millisecond))
	if h.viewGen != 1 || h.renderDirty {
		t.Fatalf("Now-only snapshot should not mark dirty: viewGen=%d dirty=%v", h.viewGen, h.renderDirty)
	}
	changed.Sessions = []model.Session{{Key: "codex:1", Agent: "codex", Status: model.StatusDone, UpdatedAt: 20}}
	h.opts.Snapshot = func() model.Snapshot { return changed }
	h.pollSnapshot(now.Add(300 * time.Millisecond))
	if h.viewGen != 2 || !h.renderDirty {
		t.Fatalf("changed snapshot: viewGen=%d dirty=%v", h.viewGen, h.renderDirty)
	}
}

func TestSceneKeyTracksVisualState(t *testing.T) {
	now := time.Unix(600, 0)
	h := &hudWindow{dock: DefaultDock(), themeKey: ThemeDark, viewGen: 1}
	base := h.sceneKey(now)
	if got := h.sceneKey(now.Add(50 * time.Millisecond)); got != base {
		t.Fatalf("sceneKey changed while idle: %q -> %q", base, got)
	}
	h.setFlash("已复制最近回复", false, now)
	flashed := h.sceneKey(now)
	if flashed == base {
		t.Fatal("flash should change sceneKey")
	}
	if got := h.sceneKey(now.Add(2 * time.Second)); got != base {
		t.Fatalf("expired flash key = %q, want %q", got, base)
	}

	pokeNow := now.Add(5 * time.Second) // after the flash has expired
	h.triggerPoke(pokeNow, 10, 10)
	duringPoke := h.sceneKey(pokeNow.Add(500 * time.Millisecond))
	if duringPoke == base {
		t.Fatal("active poke should change sceneKey")
	}
	if got := h.sceneKey(pokeNow.Add(700 * time.Millisecond)); got != duringPoke {
		t.Fatalf("poke key should stay stable while active: %q -> %q", duringPoke, got)
	}
	if got := h.sceneKey(pokeNow.Add(time.Duration(pokeDurSecs*float64(time.Second)) + 100*time.Millisecond)); got != base {
		t.Fatalf("expired poke key = %q, want %q", got, base)
	}
	h.pokeAt = time.Time{}

	h.talkUntil = map[string]time.Time{"codex": pokeNow.Add(1700 * time.Millisecond)}
	talking := h.sceneKey(pokeNow)
	if talking == base {
		t.Fatal("talking agent should change sceneKey")
	}
	if got := h.sceneKey(pokeNow.Add(2 * time.Second)); got != base {
		t.Fatalf("expired bubble key = %q, want %q", got, base)
	}

	h.hoverKey = "session:codex:1"
	if got := h.sceneKey(pokeNow); got == base {
		t.Fatal("hover target should change sceneKey")
	}
	h.hoverKey = ""
	h.open = 1
	if got := h.sceneKey(pokeNow); got == base {
		t.Fatal("open panel should change sceneKey")
	}
}

func TestHeadingPillHasNoDecorativeRedDot(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	const label = "快捷操作"
	for _, theme := range []string{ThemeDark, ThemeLight, ThemeWarm} {
		th := paletteFor(theme)
		c := newCanvas(200, 40)
		tw := te.measure(label, 12, 400)
		end := drawHeadingPill(c, te, label, 10, 20, 12, th)
		if want := 10 + float64(tw) + 24; end != want {
			t.Fatalf("%s pill width = %.1f, want %.1f", theme, end-10, want-10)
		}
		// The old decorative dot sat at (x+10, cy). With symmetric padding
		// that pixel is now plain pill accent, never the pop red colour.
		got := c.pix[20*c.w+20]
		want := packPixel(1, th.accent.r, th.accent.g, th.accent.b)
		if got != want {
			t.Fatalf("%s pill left padding = %#x, want accent %#x", theme, got, want)
		}
	}
}
