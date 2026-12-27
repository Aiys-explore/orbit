package hud

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"orbit/internal/model"
)

func TestDockNormalizeAndPersist(t *testing.T) {
	if got := normalizeDock(Dock{Edge: "weird", Offset: 0.5}); got.Edge != "top" {
		t.Fatalf("edge = %q, want top", got.Edge)
	}
	if got := normalizeDock(Dock{Edge: "left", Offset: -1}); got.Offset != 0.05 {
		t.Fatalf("offset = %v, want 0.05", got.Offset)
	}
	if got := normalizeDock(Dock{Edge: "right", Offset: 2}); got.Offset != 0.95 {
		t.Fatalf("offset = %v, want 0.95", got.Offset)
	}
	path := filepath.Join(t.TempDir(), "hud.json")
	if got := LoadDock(path); got != DefaultDock() {
		t.Fatalf("missing file load = %+v, want default", got)
	}
	if err := SaveDock(path, Dock{Edge: "left", Offset: 0.25}); err != nil {
		t.Fatalf("SaveDock: %v", err)
	}
	if got := LoadDock(path); got.Edge != "left" || got.Offset != 0.25 {
		t.Fatalf("loaded = %+v", got)
	}
	if err := SaveDock("", DefaultDock()); err != nil {
		t.Fatalf("empty path SaveDock: %v", err)
	}
}

func TestDockScaleAndWheel(t *testing.T) {
	if got := normalizeScale(0); got != DefaultScale {
		t.Fatalf("missing scale = %v, want default %v", got, DefaultScale)
	}
	if got := normalizeScale(-2); got != MinScale {
		t.Fatalf("negative scale = %v, want %v", got, MinScale)
	}
	if got := normalizeScale(9); got != MaxScale {
		t.Fatalf("large scale = %v, want %v", got, MaxScale)
	}
	if got := normalizeScale(1.25); got != 1.25 {
		t.Fatalf("scale = %v, want 1.25", got)
	}
	if got := scaleAfterWheel(1, 0); got != 1 {
		t.Fatalf("zero wheel = %v, want 1", got)
	}
	if got := scaleAfterWheel(1, 120); math.Abs(got-1.05) > 1e-9 {
		t.Fatalf("wheel up = %v, want 1.05", got)
	}
	if got := scaleAfterWheel(1, -120); math.Abs(got-0.95) > 1e-9 {
		t.Fatalf("wheel down = %v, want 0.95", got)
	}
	if got := scaleAfterWheel(MaxScale, 120); got != MaxScale {
		t.Fatalf("wheel past max = %v, want %v", got, MaxScale)
	}
	if got := scaleAfterWheel(MinScale, -120); got != MinScale {
		t.Fatalf("wheel past min = %v, want %v", got, MinScale)
	}
	if got := scaleAfterWheel(1, 30); got <= 1 || got >= 1.02 {
		t.Fatalf("partial wheel = %v, want a small increase", got)
	}

	// Older hud.json files have no scale field and must load at 100%.
	path := filepath.Join(t.TempDir(), "hud.json")
	if err := os.WriteFile(path, []byte(`{"edge":"right","offset":0.45}`), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded := LoadDock(path)
	if loaded.Edge != "right" || loaded.Scale != DefaultScale {
		t.Fatalf("legacy load = %+v", loaded)
	}
	if err := SaveDock(path, Dock{Edge: "right", Offset: 0.45, Scale: 1.25}); err != nil {
		t.Fatalf("SaveDock: %v", err)
	}
	loaded = LoadDock(path)
	if loaded.Edge != "right" || math.Abs(loaded.Offset-0.45) > 1e-9 || loaded.Scale != 1.25 {
		t.Fatalf("scaled load = %+v", loaded)
	}
	if err := SaveDock(path, Dock{Edge: "left", Offset: 0.2, Scale: 5}); err != nil {
		t.Fatalf("SaveDock clamp: %v", err)
	}
	if got := LoadDock(path).Scale; got != MaxScale {
		t.Fatalf("clamped scale = %v, want %v", got, MaxScale)
	}

	// Dragging or resetting the dock position keeps the capsule size.
	moved := Dock{Edge: "left", Offset: 0.2, Scale: 1.25}.repositioned(Dock{Edge: "bottom", Offset: 0.7})
	if moved.Edge != "bottom" || moved.Offset != 0.7 || moved.Scale != 1.25 {
		t.Fatalf("repositioned = %+v", moved)
	}
	if zero := (Dock{Edge: "left", Offset: 0.2}).repositioned(Dock{Edge: "top", Offset: 0.5}); zero.Scale != DefaultScale {
		t.Fatalf("repositioned without scale = %+v", zero)
	}
}

func TestDockFromPointEdges(t *testing.T) {
	work := Rect{X: 100, Y: 50, W: 1000, H: 800}
	cases := []struct {
		name   string
		px, py float64
		edge   string
		offset float64
	}{
		{"top", 600, 70, "top", 0.5},
		{"bottom", 350, 840, "bottom", 0.25},
		{"left", 120, 450, "left", 0.5},
		{"right", 1090, 250, "right", 0.25},
		{"clamped corner", 50, 40, "top", 0.05},
	}
	for _, tc := range cases {
		got := DockFromPoint(tc.px, tc.py, work)
		if got.Edge != tc.edge {
			t.Fatalf("%s: edge = %q, want %q", tc.name, got.Edge, tc.edge)
		}
		if diff := got.Offset - tc.offset; diff > 0.001 || diff < -0.001 {
			t.Fatalf("%s: offset = %v, want %v", tc.name, got.Offset, tc.offset)
		}
	}
	if got := DockFromPoint(0, 0, Rect{}); got != DefaultDock() {
		t.Fatalf("zero work rect = %+v, want default", got)
	}
}

func TestAggregateAgents(t *testing.T) {
	sessions := []model.Session{
		{Agent: "codex", Status: model.StatusDone},
		{Agent: "claude", Status: model.StatusDone},
		{Agent: "claude", Status: model.StatusError},
		{Agent: "codex", Status: model.StatusWorking},
		{Agent: "zcode", Status: model.StatusWaitingApproval},
		{Agent: "deepseek", Status: model.StatusIdle},
		{Agent: "unknown", Status: model.StatusWorking},
		{Agent: "minimax-code", Status: model.StatusDone},
		{Agent: "minimax-code", Status: model.StatusWorking},
	}
	marks := AggregateAgents(sessions)
	if len(marks) != 5 {
		t.Fatalf("marks = %+v, want 5", marks)
	}
	wantAgents := []string{"claude", "codex", "zcode", "minimax-code", "deepseek"}
	wantStatus := []model.Status{
		model.StatusError,
		model.StatusWorking,
		model.StatusWaitingApproval,
		model.StatusWorking,
		model.StatusIdle,
	}
	wantCounts := []int{2, 2, 1, 2, 1}
	for i, m := range marks {
		if m.Agent != wantAgents[i] || m.Status != wantStatus[i] || m.Count != wantCounts[i] {
			t.Fatalf("mark[%d] = %+v, want %s/%s/%d", i, m, wantAgents[i], wantStatus[i], wantCounts[i])
		}
	}
	if got := AggregateAgents(nil); len(got) != 0 {
		t.Fatalf("empty marks = %+v", got)
	}
}

func TestSummarizeAndLabels(t *testing.T) {
	snap := model.Snapshot{
		Sessions: []model.Session{
			{Status: model.StatusWorking},
			{Status: model.StatusWaitingApproval},
			{Status: model.StatusDone},
			{Status: model.StatusIdle},
		},
		Approvals: []model.Approval{{ID: "a"}, {ID: "b"}},
	}
	sum := Summarize(snap)
	if sum.Total != 4 || sum.Working != 1 || sum.Waiting != 1 || sum.Done != 1 || sum.Pending != 2 {
		t.Fatalf("summary = %+v", sum)
	}
	if StatusLabel(model.StatusWaitingApproval) != "等待审批" || StatusLabel("") != "空闲" {
		t.Fatalf("status labels not as expected")
	}
	if AgentName("claude") != "Claude Code" || AgentName("") != "待命" || AgentName("x") != "x" {
		t.Fatalf("agent names not as expected")
	}
}

func TestWorkingSessionsMatchSummary(t *testing.T) {
	sessions := []model.Session{
		{Key: "a", Agent: "codex", Status: model.StatusWorking, UpdatedAt: 100},
		{Key: "b", Agent: "claude", Status: model.StatusDone, UpdatedAt: 900},
		{Key: "c", Agent: "zcode", Status: model.StatusWorking, LastEventAt: 300},
		{Key: "d", Agent: "codex", Status: model.StatusWaitingApproval, UpdatedAt: 500},
		{Key: "e", Agent: "deepseek", Status: model.StatusWorking, UpdatedAt: 300, LastEventAt: 300},
	}
	got := workingSessions(sessions)
	if len(got) != 3 || len(got) != Summarize(model.Snapshot{Sessions: sessions}).Working {
		t.Fatalf("working sessions = %+v, summary Working = %d", got, Summarize(model.Snapshot{Sessions: sessions}).Working)
	}
	// Most recent activity first; exact ties keep the input order.
	want := []string{"c", "e", "a"}
	for i, k := range want {
		if got[i].Key != k {
			t.Fatalf("working order[%d] = %s, want %s", i, got[i].Key, k)
		}
	}
	if len(workingSessions(nil)) != 0 {
		t.Fatal("no sessions should yield no working rows")
	}
}

func TestApprovalDecisions(t *testing.T) {
	if _, _, ok := ApprovalDecisions(model.Approval{Resolvable: false}); ok {
		t.Fatal("non-resolvable approval must not report ok")
	}
	allow, deny, ok := ApprovalDecisions(model.Approval{Resolvable: true})
	if !ok || allow != "allow_once" || deny != "deny" {
		t.Fatalf("empty options = %q/%q/%v", allow, deny, ok)
	}
	storeOptions := []model.ApprovalOption{
		{ID: "allow_once", Name: "允许一次", Kind: "allow_once"},
		{ID: "allow_always", Name: "始终允许", Kind: "allow_always"},
		{ID: "deny", Name: "拒绝", Kind: "reject_once"},
	}
	allow, deny, ok = ApprovalDecisions(model.Approval{Resolvable: true, Options: storeOptions})
	if !ok || allow != "allow_once" || deny != "deny" {
		t.Fatalf("store options = %q/%q/%v", allow, deny, ok)
	}
	acpOptions := []model.ApprovalOption{
		{ID: "allow-once", Name: "Allow once", Kind: "allow_once"},
		{ID: "allow-always", Name: "Always", Kind: "allow_always"},
		{ID: "deny", Name: "Deny", Kind: "reject_once"},
	}
	allow, deny, ok = ApprovalDecisions(model.Approval{Resolvable: true, Options: acpOptions})
	if !ok || allow != "allow-once" || deny != "deny" {
		t.Fatalf("acp options = %q/%q/%v", allow, deny, ok)
	}
	askFirst := []model.ApprovalOption{
		{ID: "ask", Name: "Ask", Kind: "ask_user"},
		{ID: "allow", Name: "Allow", Kind: "ALLOW_ONCE"},
		{ID: "reject", Name: "Reject", Kind: "REJECT_ALWAYS"},
	}
	allow, deny, ok = ApprovalDecisions(model.Approval{Resolvable: true, Options: askFirst})
	if !ok || allow != "allow" || deny != "reject" {
		t.Fatalf("ask-first options = %q/%q/%v", allow, deny, ok)
	}
	noDeny := []model.ApprovalOption{{ID: "allow", Kind: "allow_once"}, {ID: "ask", Kind: "ask_user"}}
	if _, _, ok := ApprovalDecisions(model.Approval{Resolvable: true, Options: noDeny}); ok {
		t.Fatal("options without an explicit reject choice must not report ok")
	}
}

func TestTalkTracker(t *testing.T) {
	var tt talkTracker
	base := model.Snapshot{
		Sessions: []model.Session{
			{Key: "claude:1", Agent: "claude", LastEvent: "UserPromptSubmit", LastEventAt: 100},
		},
		Messages: []model.Message{{ID: "m1", Agent: "codex"}},
		AgentMessages: []model.AgentMessage{
			{ID: "am1", FromAgent: "codex", ToAgent: "zcode"},
		},
	}
	cue := tt.ingest(base)
	if len(cue.agents) != 0 || len(cue.flights) != 0 {
		t.Fatalf("first ingest should be silent, got %+v", cue)
	}
	if cue = tt.ingest(base); len(cue.agents) != 0 || len(cue.flights) != 0 {
		t.Fatalf("unchanged snapshot should be silent, got %+v", cue)
	}

	next := base
	next.Messages = append([]model.Message{{ID: "m2", Agent: "codex"}}, base.Messages...)
	if cue = tt.ingest(next); len(cue.agents) != 1 || cue.agents[0] != "codex" || len(cue.flights) != 0 {
		t.Fatalf("new message = %+v, want agents [codex]", cue)
	}

	next2 := next
	next2.Sessions = []model.Session{
		{Key: "claude:1", Agent: "claude", LastEvent: "Stop", LastEventAt: 200},
	}
	if cue = tt.ingest(next2); len(cue.agents) != 1 || cue.agents[0] != "claude" {
		t.Fatalf("session event = %+v, want agents [claude]", cue)
	}

	next3 := next2
	next3.Sessions = append(append([]model.Session{}, next2.Sessions...),
		model.Session{Key: "zcode:9", Agent: "zcode", LastEvent: "UserPromptSubmit", LastEventAt: 300})
	next3.Messages = append([]model.Message{{ID: "m3", Agent: "zcode"}}, next2.Messages...)
	if cue = tt.ingest(next3); len(cue.agents) != 1 || cue.agents[0] != "zcode" {
		t.Fatalf("duplicate agent events = %+v, want agents [zcode]", cue)
	}

	// A new cross-agent root makes both Agents talk and records one hop
	// from sender to receiver. A stored but unconfirmed reply stays silent.
	next4 := next3
	next4.AgentMessages = []model.AgentMessage{
		{ID: "am2", State: "delivered", FromAgent: "codex", ToAgent: "minimax-code", Replies: []model.AgentReply{
			{ID: "ar1", FromAgent: "minimax-code"},
		}},
		{ID: "am1", FromAgent: "codex", ToAgent: "zcode"},
	}
	cue = tt.ingest(next4)
	if len(cue.agents) != 2 || cue.agents[0] != "codex" || cue.agents[1] != "minimax-code" {
		t.Fatalf("new agent message agents = %v, want [codex minimax-code]", cue.agents)
	}
	if len(cue.flights) != 1 || cue.flights[0] != (talkFlight{from: "codex", to: "minimax-code"}) {
		t.Fatalf("new agent message flights = %+v", cue.flights)
	}

	// A new reply on an existing root hops back to the root's sender.
	next5 := next4
	next5.AgentMessages = []model.AgentMessage{
		{ID: "am2", State: "delivered", FromAgent: "codex", ToAgent: "minimax-code", Replies: []model.AgentReply{
			{ID: "ar1", FromAgent: "minimax-code"},
			{ID: "ar2", FromAgent: "minimax-code", AutoDelivered: true},
		}},
		{ID: "am1", FromAgent: "codex", ToAgent: "zcode"},
	}
	cue = tt.ingest(next5)
	if len(cue.agents) != 2 || cue.agents[0] != "minimax-code" || cue.agents[1] != "codex" {
		t.Fatalf("reply agents = %v, want [minimax-code codex]", cue.agents)
	}
	if len(cue.flights) != 1 || cue.flights[0] != (talkFlight{from: "minimax-code", to: "codex"}) {
		t.Fatalf("reply flights = %+v", cue.flights)
	}
	if cue = tt.ingest(next5); len(cue.agents) != 0 || len(cue.flights) != 0 {
		t.Fatalf("unchanged agent messages should be silent, got %+v", cue)
	}
}
