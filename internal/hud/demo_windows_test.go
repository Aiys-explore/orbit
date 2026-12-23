//go:build windows

package hud

import (
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestDemoPhaseAt(t *testing.T) {
	if got := demoPhaseAt(-time.Second); got != 0 {
		t.Fatalf("negative elapsed = %d, want 0", got)
	}
	cases := []struct {
		d    time.Duration
		want int
	}{
		{0, 0},
		{demoPhaseEvery - time.Millisecond, 0},
		{demoPhaseEvery, 1},
		{2 * demoPhaseEvery, 2},
		{3 * demoPhaseEvery, 3},
		{4 * demoPhaseEvery, 4},
		{5 * demoPhaseEvery, 0},
		{6*demoPhaseEvery + time.Second, 1},
	}
	for _, tc := range cases {
		if got := demoPhaseAt(tc.d); got != tc.want {
			t.Fatalf("demoPhaseAt(%v) = %d, want %d", tc.d, got, tc.want)
		}
	}
}

func TestDemoViewsCycleAllStates(t *testing.T) {
	now := time.Unix(100, 0)
	v0 := demoViewForPhase(0, now)
	if len(v0.marks) != len(AgentOrder) || v0.sum.Total != 0 || capsuleStatus(v0.sum) != "" || capsuleTrailingText(v0.sum) != "⋯" {
		t.Fatalf("idle demo view = %+v", v0)
	}
	for _, m := range v0.marks {
		if m.Status != model.StatusIdle {
			t.Fatalf("idle demo mark = %+v", m)
		}
	}

	v1 := demoViewForPhase(1, now)
	if len(v1.marks) != len(AgentOrder) || v1.sum.Working != len(AgentOrder) || !strings.Contains(capsuleStatus(v1.sum), "工作中") {
		t.Fatalf("working demo view summary = %+v status=%q", v1.sum, capsuleStatus(v1.sum))
	}
	for _, m := range v1.marks {
		if m.Status != model.StatusWorking {
			t.Fatalf("working demo mark = %+v", m)
		}
	}

	v2 := demoViewForPhase(2, now)
	if len(v2.approvals) != 2 || v2.sum.Pending != 2 || !strings.Contains(capsuleStatus(v2.sum), "需要审批") {
		t.Fatalf("approval demo view = approvals:%d sum:%+v", len(v2.approvals), v2.sum)
	}
	for _, a := range v2.approvals {
		if !a.Resolvable || a.Status != "pending" {
			t.Fatalf("demo approval = %+v", a)
		}
		if _, _, ok := ApprovalDecisions(a); !ok {
			t.Fatalf("demo approval should expose allow/deny: %+v", a)
		}
	}
	hasWaiting := false
	for _, s := range v2.sessions {
		if s.Status == model.StatusWaitingApproval {
			hasWaiting = true
		}
	}
	if !hasWaiting {
		t.Fatal("approval demo view should include a waiting session")
	}

	v3 := demoViewForPhase(3, now)
	if v3.sum.Done != len(AgentOrder) || capsuleStatus(v3.sum) != "" {
		t.Fatalf("done demo view sum = %+v status=%q, want empty capsule summary", v3.sum, capsuleStatus(v3.sum))
	}

	v4 := demoViewForPhase(4, now)
	if v4.sum.Error != len(AgentOrder) || capsuleStatus(v4.sum) != "" {
		t.Fatalf("error demo view sum = %+v status=%q, want empty capsule summary", v4.sum, capsuleStatus(v4.sum))
	}
	for _, m := range v4.marks {
		if m.Status != model.StatusError {
			t.Fatalf("error demo mark = %+v", m)
		}
	}
	if got := demoViewForPhase(99, now); got.sum.Total != 0 || len(got.marks) != len(AgentOrder) {
		t.Fatalf("out-of-range phase should wrap to idle: %+v", got)
	}
	for phase := 0; phase < demoPhaseCount; phase++ {
		v := demoViewForPhase(phase, now)
		if got := len(workingSessions(v.sessions)); got != v.sum.Working {
			t.Fatalf("phase %d: working list = %d, summary Working = %d", phase, got, v.sum.Working)
		}
	}
}

func TestSetDemoModeAndCycle(t *testing.T) {
	now := time.Unix(100, 0)
	realSnap := model.Snapshot{Sessions: []model.Session{{
		Key: "codex:1", Agent: "codex", SessionID: "1", Title: "真实会话",
		Status: model.StatusIdle, LastEventAt: 1, UpdatedAt: 1,
	}}}
	h := &hudWindow{
		opts:      Options{Snapshot: func() model.Snapshot { return realSnap }},
		dock:      DefaultDock(),
		talkUntil: make(map[string]time.Time),
	}
	h.pollSnapshot(now)
	if len(h.view.sessions) != 1 || h.view.sessions[0].Key != "codex:1" {
		t.Fatalf("real view before demo = %+v", h.view)
	}
	h.setDemoMode(true, now)
	if !h.demoMode || h.demoPhase != 0 || len(h.view.marks) != len(AgentOrder) || h.view.sum.Total != 0 {
		t.Fatalf("demo start: mode=%v phase=%d view=%+v", h.demoMode, h.demoPhase, h.view)
	}
	if !strings.Contains(h.flash, "演示") || h.flashBad {
		t.Fatalf("demo flash = %q bad=%v", h.flash, h.flashBad)
	}
	h.updateDemo(now.Add(demoPhaseEvery))
	if h.demoPhase != 1 || h.view.sum.Working != len(AgentOrder) {
		t.Fatalf("phase 1: %d %+v", h.demoPhase, h.view.sum)
	}
	if len(h.flights) != 1 || h.flights[0].from != "codex" || h.flights[0].to != "minimax-code" {
		t.Fatalf("demo working phase should play one cross-agent hand-off: %+v", h.flights)
	}
	if got := len(workingSessions(h.view.sessions)); got != h.view.sum.Working {
		t.Fatalf("demo working list = %d, summary = %d", got, h.view.sum.Working)
	}
	h.updateDemo(now.Add(2 * demoPhaseEvery))
	if h.demoPhase != 2 || len(h.view.approvals) != 2 {
		t.Fatalf("phase 2: %d approvals=%d", h.demoPhase, len(h.view.approvals))
	}
	// Real snapshots polled while demoing must not overwrite the demo view.
	h.pollSnapshot(now.Add(2*demoPhaseEvery + time.Second))
	if len(h.view.approvals) != 2 || h.view.sum.Pending != 2 || h.demoPhase != 2 {
		t.Fatalf("snapshot overwrote demo view: phase=%d view=%+v", h.demoPhase, h.view.sum)
	}
	h.updateDemo(now.Add(3 * demoPhaseEvery))
	if h.demoPhase != 3 || h.view.sum.Done != len(AgentOrder) {
		t.Fatalf("phase 3: %d %+v", h.demoPhase, h.view.sum)
	}
	h.updateDemo(now.Add(4 * demoPhaseEvery))
	if h.demoPhase != 4 || h.view.sum.Error != len(AgentOrder) {
		t.Fatalf("phase 4: %d %+v", h.demoPhase, h.view.sum)
	}
	h.updateDemo(now.Add(5 * demoPhaseEvery))
	if h.demoPhase != 0 || h.view.sum.Total != 0 {
		t.Fatalf("phase loop: %d %+v", h.demoPhase, h.view.sum)
	}
	h.setDemoMode(false, now.Add(5*demoPhaseEvery))
	if h.demoMode || len(h.view.sessions) != 1 || h.view.sessions[0].Title != "真实会话" {
		t.Fatalf("demo exit did not restore real view: %+v", h.view)
	}
	if !strings.Contains(h.flash, "退出") || h.flashBad {
		t.Fatalf("exit flash = %q bad=%v", h.flash, h.flashBad)
	}
}

func TestDemoModeHitsDoNotTouchRealState(t *testing.T) {
	now := time.Unix(100, 0)
	resolved := false
	opened := false
	h := &hudWindow{opts: Options{
		Resolve:   func(id, decision string) error { resolved = true; return nil },
		OpenPanel: func() { opened = true },
	}}
	h.setDemoMode(true, now)
	h.activateHit(hitArea{kind: "allow", id: "demo-approval-bash", decision: "allow_once"}, now)
	if resolved || h.flashBad || !strings.Contains(h.flash, "已允许") {
		t.Fatalf("demo allow: resolved=%v flash=%q bad=%v", resolved, h.flash, h.flashBad)
	}
	h.activateHit(hitArea{kind: "deny", id: "demo-approval-bash", decision: "deny"}, now)
	if resolved || h.flashBad || !strings.Contains(h.flash, "已拒绝") {
		t.Fatalf("demo deny: resolved=%v flash=%q bad=%v", resolved, h.flash, h.flashBad)
	}
	h.activateHit(hitArea{kind: "session", id: "codex:demo-codex"}, now)
	if opened || h.flashBad || !strings.Contains(h.flash, "演示模式") {
		t.Fatalf("demo session: opened=%v flash=%q bad=%v", opened, h.flash, h.flashBad)
	}
}

func TestClickReactionLifecycle(t *testing.T) {
	now := time.Unix(100, 0)
	h := &hudWindow{view: sampleView(), talkUntil: make(map[string]time.Time)}
	h.startReaction(now)
	if !h.pokeAt.Equal(now) || !h.pokeActive(now) {
		t.Fatalf("reaction state = pokeAt %v active=%v", h.pokeAt, h.pokeActive(now))
	}
	if len(h.talkUntil) != 0 {
		t.Fatalf("click reaction must not make icons talk: %v", h.talkUntil)
	}
	if h.pokeActive(now.Add(time.Duration(pokeDurSecs*float64(time.Second)) + time.Millisecond)) {
		t.Fatal("poke should be inactive after pokeDurSecs")
	}

	lay := &hudLayout{capsule: rectF{x: 10, y: 20, w: 120, h: 40}, scale: 1}
	sc := scene{lay: lay, pokeStart: now, now: now.Add(275 * time.Millisecond)}
	if el := sc.pokeElapsed(); el < 0.27 || el > 0.28 {
		t.Fatalf("pokeElapsed = %v", el)
	}
	sc.now = now.Add(2 * time.Second)
	if sc.pokeElapsed() >= 0 {
		t.Fatal("poke should be inactive after 1.3s")
	}
}

func TestSummarizeErrorsAndStatusLabels(t *testing.T) {
	sum := Summarize(model.Snapshot{Sessions: []model.Session{
		{Status: model.StatusError}, {Status: model.StatusDone},
	}})
	if sum.Total != 2 || sum.Error != 1 || sum.Done != 1 {
		t.Fatalf("summary = %+v", sum)
	}
	if got := capsuleStatus(sum); got != "" {
		t.Fatalf("capsuleStatus error+done = %q, want empty", got)
	}
	if got := capsuleStatus(Summary{Total: 1, Done: 1}); got != "" {
		t.Fatalf("capsuleStatus done = %q, want empty", got)
	}
	if got := headerSummary(sum); got != "" {
		t.Fatalf("headerSummary error+done = %q, want empty", got)
	}
	mixed := Summary{Total: 5, Pending: 2, Working: 3, Done: 4, Error: 1}
	if got := capsuleStatus(mixed); got != "2 需要审批" {
		t.Fatalf("capsuleStatus mixed = %q", got)
	}
	if got := headerSummary(mixed); got != "2 需要审批 · 3 工作中" {
		t.Fatalf("headerSummary mixed = %q", got)
	}
	if got := headerSummary(Summary{Working: 2, Done: 3}); got != "2 工作中" {
		t.Fatalf("headerSummary working = %q", got)
	}
}

func TestRenderPokeAndDemoPhases(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatalf("newTextEngine: %v", err)
	}
	defer te.close()
	view := sampleView()
	work := Rect{X: 0, Y: 0, W: 1920, H: 1040}
	lay := computeLayout(te, view, Dock{Edge: "top", Offset: 0.5, Theme: ThemeDark}, work)
	start := time.Unix(100, 0)
	now := start.Add(1500 * time.Millisecond)

	base := newCanvas(CanvasW, CanvasH)
	sc := scene{view: view, lay: &lay, theme: ThemeDark, now: now, start: start}
	drawScene(base, te, &sc)
	poked := newCanvas(CanvasW, CanvasH)
	sc2 := sc
	sc2.pokeStart = now.Add(-275 * time.Millisecond)
	sc2.talking = map[string]bool{"codex": true}
	drawScene(poked, te, &sc2)
	diff := 0
	for i := range base.pix {
		if base.pix[i] != poked.pix[i] {
			diff++
		}
	}
	if diff < 500 {
		t.Fatalf("poke should visibly change the scene, diff pixels = %d", diff)
	}
	// The first tick after a click (elapsed 0) must already differ from the
	// resting scene: every capsule slot shows the reaction pose, not a
	// delayed stagger that leaves later slots idle on frame one.
	plainNow := newCanvas(CanvasW, CanvasH)
	scPlain := sc
	drawScene(plainNow, te, &scPlain)
	poked0 := newCanvas(CanvasW, CanvasH)
	sc2b := sc2
	sc2b.pokeStart = now
	drawScene(poked0, te, &sc2b)
	firstDiff := 0
	for i := range plainNow.pix {
		if plainNow.pix[i] != poked0.pix[i] {
			firstDiff++
		}
	}
	if firstDiff < 300 {
		t.Fatalf("first click frame should already react, diff pixels = %d", firstDiff)
	}
	// The reaction is animated: a later wave frame differs from frame one.
	pokedLater := newCanvas(CanvasW, CanvasH)
	sc2c := sc2
	sc2c.pokeStart = now.Add(-400 * time.Millisecond)
	drawScene(pokedLater, te, &sc2c)
	if pixelsEqual(poked0, pokedLater) {
		t.Fatal("click reaction should animate across frames")
	}
	// Once expired, the poke scene must match a plain scene rendered at the
	// same instant (control for time-driven animations).
	future := now.Add(2 * time.Second)
	after := newCanvas(CanvasW, CanvasH)
	sc3 := sc
	sc3.pokeStart = sc2.pokeStart
	sc3.now = future
	drawScene(after, te, &sc3)
	plain := newCanvas(CanvasW, CanvasH)
	sc4 := sc
	sc4.now = future
	drawScene(plain, te, &sc4)
	for i := range plain.pix {
		if plain.pix[i] != after.pix[i] {
			t.Fatalf("expired poke should not alter the scene, diff at %d", i)
		}
	}

	for phase := 0; phase < demoPhaseCount; phase++ {
		dv := demoViewForPhase(phase, now)
		dl := computeLayout(te, dv, Dock{Edge: "top", Offset: 0.5, Theme: ThemeLight}, work)
		c := newCanvas(CanvasW, CanvasH)
		dsc := scene{view: dv, lay: &dl, theme: ThemeLight, open: 1, pinned: true, now: now, start: start}
		drawScene(c, te, &dsc)
		if got := countOpaque(c); got < 1000 {
			t.Fatalf("demo phase %d rendered only %d pixels", phase, got)
		}
	}
}
