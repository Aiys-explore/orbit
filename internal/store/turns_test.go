package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"orbit/internal/model"
)

const runtimeNoticePrompt = "<background-task-finished>\n" +
	"Local background tasks have finished in this conversation.\n" +
	"  <task task_id=\"bg_2a230a43-6c83-427f-bce2-e77a4ec79bc6\" status=\"succeeded\" description=\"运行隔离端到端验收\" ended_at_ms=\"1797924403094\"/>\n" +
	"Use task_output with each task_id to read the results, then report the relevant results to the user as a normal assistant reply in this conversation.\n" +
	"Do not mention this internal notice unless it is necessary to explain the results.\n" +
	"</background-task-finished>"

func TestTurnsSnapshotPreviewFullAndRoles(t *testing.T) {
	st := New("")
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "t1", Prompt: "第一问"})
	long := strings.Repeat("长", 300)
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "Stop", SessionID: "t1", LastMessage: long})

	snap := st.Snapshot(nil, model.ACPStatus{})
	if snap.Turns == nil || len(snap.Turns) != 2 {
		t.Fatalf("snapshot turns = %+v", snap.Turns)
	}
	if snap.TurnsRev == 0 || snap.TurnsRev < 2 {
		t.Fatalf("turnsRev = %d", snap.TurnsRev)
	}
	if snap.Turns[0].Role != model.TurnRoleUser || snap.Turns[0].Text != "第一问" || snap.Turns[0].Truncated {
		t.Fatalf("turn[0] = %+v", snap.Turns[0])
	}
	if snap.Turns[1].Role != model.TurnRoleAssistant || snap.Turns[1].SessionKey != "codex:t1" || snap.Turns[1].At <= 0 {
		t.Fatalf("turn[1] = %+v", snap.Turns[1])
	}
	if !snap.Turns[1].Truncated || utf8.RuneCountInString(snap.Turns[1].Text) > TurnPreviewRunes {
		t.Fatalf("preview not truncated to %d runes: %d %q", TurnPreviewRunes, utf8.RuneCountInString(snap.Turns[1].Text), snap.Turns[1].Text)
	}

	full := st.TurnsForSession("codex:t1")
	if len(full) != 2 || full[1].Text != long || full[1].Truncated {
		t.Fatalf("full turns = %+v", full)
	}
	full[1].Text = "mutated"
	if again := st.TurnsForSession("codex:t1"); again[1].Text != long {
		t.Fatal("store turn mutated through TurnsForSession")
	}

	// Assistant text is capped at TurnAssistantMaxRunes; user text at TurnUserMaxRunes.
	huge := strings.Repeat("答", TurnAssistantMaxRunes+50)
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "Stop", SessionID: "t1", LastMessage: huge})
	last := st.TurnsForSession("codex:t1")
	if got := last[len(last)-1].Text; utf8.RuneCountInString(got) != TurnAssistantMaxRunes {
		t.Fatalf("assistant clamp = %d runes, want %d", utf8.RuneCountInString(got), TurnAssistantMaxRunes)
	}
	hugePrompt := strings.Repeat("问", TurnUserMaxRunes+50)
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "t2", Prompt: hugePrompt})
	if got := st.TurnsForSession("zcode:t2")[0].Text; utf8.RuneCountInString(got) != TurnUserMaxRunes {
		t.Fatalf("user clamp = %d runes, want %d", utf8.RuneCountInString(got), TurnUserMaxRunes)
	}
}

func TestTurnsDedupePanelMessageAgainstHookPrompt(t *testing.T) {
	st := New("")
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "z1", Prompt: "开始"})
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "Stop", SessionID: "z1", LastMessage: "完成一"})

	st.AddMessage(model.Message{
		Agent: "zcode", SessionKey: "zcode:z1", SessionID: "z1", From: "user", Text: "继续做",
	})
	if _, ok := st.AddTurn("zcode:z1", model.TurnRoleUser, "继续做", "panel"); !ok {
		t.Fatal("panel turn was not added")
	}
	// The same prompt arriving through UserPromptSubmit must reuse the panel turn.
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "z1", Prompt: "继续做"})
	turns := st.TurnsForSession("zcode:z1")
	if len(turns) != 3 {
		t.Fatalf("turns = %+v, want 3 after panel+prompt dedupe", turns)
	}
	if turns[2].Role != model.TurnRoleUser || turns[2].Text != "继续做" {
		t.Fatalf("turn[2] = %+v", turns[2])
	}

	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "Stop", SessionID: "z1", LastMessage: "完成二"})
	// Repeating the same Stop text immediately is deduped.
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "Stop", SessionID: "z1", LastMessage: "完成二"})
	turns = st.TurnsForSession("zcode:z1")
	if len(turns) != 4 || turns[3].Text != "完成二" {
		t.Fatalf("turns after duplicate stop = %+v", turns)
	}
}

func TestTurnsSkipAgentWrapperInternalAndSubagentStop(t *testing.T) {
	st := New("")
	st.ApplyHookEvent(model.HookEvent{
		Agent: "zcode", Name: "UserPromptSubmit", SessionID: "wrap",
		Prompt: model.AgentMessagePrefix + "Codex · am-1 · 会话 c1]\n\n请核对",
	})
	if got := st.TurnsForSession("zcode:wrap"); len(got) != 0 {
		t.Fatalf("agent wrapper recorded as turn: %+v", got)
	}
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "internal", Prompt: "this is an app-generated request"})
	if got := st.TurnsForSession("codex:internal"); len(got) != 0 {
		t.Fatalf("codex internal prompt recorded as turn: %+v", got)
	}
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "SubagentStop", SessionID: "sa", LastMessage: "子任务结果"})
	if got := st.TurnsForSession("zcode:sa"); len(got) != 0 {
		t.Fatalf("SubagentStop recorded as turn: %+v", got)
	}
}

func TestTurnsCapsRetentionAndPersistence(t *testing.T) {
	base := time.Now().Add(-time.Hour)
	path := filepath.Join(t.TempDir(), "state.json")
	st := New(path)
	st.now = func() time.Time { return base }
	st.EnsureAgentSession("zcode", "cap")
	for i := 0; i < MaxTurnsPerSession+5; i++ {
		if _, ok := st.AddTurn("zcode:cap", model.TurnRoleUser, fmt.Sprintf("m%d", i), "panel"); !ok {
			t.Fatalf("add turn %d failed", i)
		}
	}
	turns := st.TurnsForSession("zcode:cap")
	if len(turns) != MaxTurnsPerSession {
		t.Fatalf("per-session cap = %d, want %d", len(turns), MaxTurnsPerSession)
	}
	if turns[0].Text != "m5" || turns[len(turns)-1].Text != fmt.Sprintf("m%d", MaxTurnsPerSession+4) {
		t.Fatalf("per-session order = %q … %q", turns[0].Text, turns[len(turns)-1].Text)
	}

	reloaded := New(path)
	if got := reloaded.TurnsForSession("zcode:cap"); len(got) != MaxTurnsPerSession || got[0].Text != "m5" {
		t.Fatalf("reloaded turns = %d %+v", len(got), got[0])
	}
	if reloaded.TurnsRev() == 0 {
		t.Fatal("turnsRev did not persist")
	}

	reloaded.now = func() time.Time { return base.Add(time.Duration(TurnRetentionMs+1000) * time.Millisecond) }
	if !reloaded.PruneTurns(reloaded.now().UnixMilli()) {
		t.Fatal("expected expired turns to prune")
	}
	if got := reloaded.TurnsForSession("zcode:cap"); len(got) != 0 {
		t.Fatalf("expired turns kept: %+v", got)
	}

	// Global cap across many sessions.
	st2 := New("")
	for i := 0; i < 55; i++ {
		key := fmt.Sprintf("zcode:g%d", i)
		st2.EnsureAgentSession("zcode", fmt.Sprintf("g%d", i))
		for j := 0; j < MaxTurnsPerSession; j++ {
			st2.AddTurn(key, model.TurnRoleUser, fmt.Sprintf("s%d-m%d", i, j), "panel")
		}
	}
	total := 0
	for i := 0; i < 55; i++ {
		total += len(st2.TurnsForSession(fmt.Sprintf("zcode:g%d", i)))
	}
	if total > MaxTurnsTotal {
		t.Fatalf("global cap = %d, want <= %d", total, MaxTurnsTotal)
	}
	if got := st2.Snapshot(nil, model.ACPStatus{}).Turns; len(got) != MaxTurnSnapshot {
		t.Fatalf("snapshot turn cap = %d, want %d", len(got), MaxTurnSnapshot)
	}
}

func TestSnapshotAgentRepliesSurvivesReplyPrune(t *testing.T) {
	st := New("")
	parent := st.AddAgentMessage(model.AgentMessage{
		FromKey: "codex:c1", FromAgent: "codex", ToKey: "zcode:z1", ToAgent: "zcode", Text: "hello", Asked: true,
	})
	replyMsg := model.AgentMessage{
		ID: "am-r1", FromKey: "zcode:z1", FromAgent: "zcode", ToKey: "codex:c1", ToAgent: "codex",
		Text: "hi back", ReplyTo: parent.ID,
	}
	reply := model.AgentReply{ID: "am-r1", MessageID: parent.ID, FromKey: "zcode:z1", FromAgent: "zcode", Text: "hi back"}
	if _, ok := st.RecordAgentReply(parent.ID, reply, replyMsg, nil); !ok {
		t.Fatal("RecordAgentReply failed")
	}
	st.PruneAgentReplies(st.now().UnixMilli() + AgentReplyKeepMs + 1)

	snap := st.Snapshot(nil, model.ACPStatus{})
	if len(snap.AgentMessages) != 1 || len(snap.AgentMessages[0].Replies) != 0 {
		t.Fatalf("pruned agent messages = %+v", snap.AgentMessages)
	}
	if snap.AgentReplies == nil || len(snap.AgentReplies) != 1 {
		t.Fatalf("agentReplies = %+v", snap.AgentReplies)
	}
	got := snap.AgentReplies[0]
	if got.ID != "am-r1" || got.ReplyTo != parent.ID || got.Text != "hi back" {
		t.Fatalf("agent reply = %+v", got)
	}
	if snap.Turns == nil || len(snap.Turns) != 0 {
		t.Fatalf("empty turns = %#v, want empty slice", snap.Turns)
	}
	snap.AgentReplies[0].Text = "mutated"
	again := st.Snapshot(nil, model.ACPStatus{})
	if again.AgentReplies[0].Text != "hi back" {
		t.Fatalf("store reply mutated through snapshot: %+v", again.AgentReplies[0])
	}
}

func TestRuntimeNoticePromptNotRecordedAsTurn(t *testing.T) {
	st := New("")
	st.ApplyHookEvent(model.HookEvent{Agent: "minimax-code", Name: "SessionStart", SessionID: "notice"})
	st.ApplyHookEvent(model.HookEvent{Agent: "minimax-code", Name: "UserPromptSubmit", SessionID: "notice", Prompt: runtimeNoticePrompt})
	sess, ok := st.GetSession("minimax-code:notice")
	if !ok || sess.Status != model.StatusWorking {
		t.Fatalf("session after notice = %+v ok=%v", sess, ok)
	}
	if sess.Title != "" || sess.LastMessage != "" {
		t.Fatalf("notice polluted title/lastMessage: %+v", sess)
	}
	if got := st.TurnsForSession("minimax-code:notice"); len(got) != 0 {
		t.Fatalf("runtime notice recorded as turn: %+v", got)
	}
	for _, ev := range st.Snapshot(nil, model.ACPStatus{}).Timeline {
		if ev.SessionKey == "minimax-code:notice" && ev.Kind == model.TimelinePrompt {
			t.Fatalf("runtime notice recorded in timeline: %+v", ev)
		}
	}

	// A real prompt is recorded and sets title/lastMessage as before.
	st.ApplyHookEvent(model.HookEvent{Agent: "minimax-code", Name: "UserPromptSubmit", SessionID: "notice", Prompt: "检查一下发布清单"})
	// A following notice keeps the session working but leaves text and turns alone.
	st.ApplyHookEvent(model.HookEvent{Agent: "minimax-code", Name: "UserPromptSubmit", SessionID: "notice", Prompt: runtimeNoticePrompt})
	sess, _ = st.GetSession("minimax-code:notice")
	if sess.Status != model.StatusWorking || sess.Title != "检查一下发布清单" || sess.LastMessage != "检查一下发布清单" {
		t.Fatalf("notice overwrote session text: %+v", sess)
	}
	st.ApplyHookEvent(model.HookEvent{Agent: "minimax-code", Name: "Stop", SessionID: "notice", LastMessage: "清单共 4 项"})
	got := st.TurnsForSession("minimax-code:notice")
	if len(got) != 2 || got[0].Role != model.TurnRoleUser || got[0].Text != "检查一下发布清单" ||
		got[1].Role != model.TurnRoleAssistant || got[1].Text != "清单共 4 项" {
		t.Fatalf("turns with real prompt + notice = %+v", got)
	}

	// A message that only mentions the tag among other text is a normal user turn.
	quoted := "这个 <background-task-finished> 标签是什么？"
	st.ApplyHookEvent(model.HookEvent{Agent: "minimax-code", Name: "UserPromptSubmit", SessionID: "notice", Prompt: quoted})
	if got := st.TurnsForSession("minimax-code:notice"); len(got) != 3 || got[2].Text != quoted {
		t.Fatalf("quoted notice prompt not kept: %+v", got)
	}
	// AddTurn (panel/API) applies the same strict filter.
	if _, ok := st.AddTurn("minimax-code:notice", model.TurnRoleUser, runtimeNoticePrompt, "panel"); ok {
		t.Fatal("AddTurn accepted runtime notice prompt")
	}
}

func TestLegacyRuntimeNoticeTurnsDroppedOnLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	now := time.Now().UnixMilli()
	legacy := map[string]any{
		"sessions": map[string]any{
			"minimax-code:m1": map[string]any{
				"key": "minimax-code:m1", "agent": "minimax-code", "sessionId": "m1",
				"title": "检查发布清单", "status": "done", "source": "hook", "updatedAt": now,
			},
		},
		"messages": []any{},
		"turns": map[string]any{
			"minimax-code:m1": []any{
				map[string]any{"id": "t1", "sessionKey": "minimax-code:m1", "role": "user", "text": "检查一下发布清单", "at": now - 3000},
				map[string]any{"id": "t2", "sessionKey": "minimax-code:m1", "role": "user", "text": runtimeNoticePrompt, "at": now - 2000},
				map[string]any{"id": "t3", "sessionKey": "minimax-code:m1", "role": "assistant", "text": "清单共 4 项", "at": now - 1000},
			},
		},
		"turnsRev": 3,
	}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	st := New(path)
	got := st.TurnsForSession("minimax-code:m1")
	if len(got) != 2 || got[0].ID != "t1" || got[1].ID != "t3" {
		t.Fatalf("loaded turns = %+v, want t1 + t3", got)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "background-task-finished") {
		t.Fatal("persisted state still contains runtime notice turn")
	}
	if !strings.Contains(string(raw), "清单共 4 项") {
		t.Fatal("load cleanup dropped unrelated turns")
	}
}

func TestLegacyRuntimeNoticeMetadataCleanedOnLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	now := time.Now().UnixMilli()
	truncated := string([]rune(runtimeNoticePrompt)[:118]) + "…"
	legacy := map[string]any{
		"sessions": map[string]any{
			"minimax-code:m1": map[string]any{
				"key": "minimax-code:m1", "agent": "minimax-code", "sessionId": "m1",
				"title": "检查发布清单", "lastMessage": runtimeNoticePrompt, "status": "done", "source": "hook", "updatedAt": now,
			},
			"minimax-code:m2": map[string]any{
				"key": "minimax-code:m2", "agent": "minimax-code", "sessionId": "m2",
				"title": "<background-task-finished>", "lastMessage": truncated, "status": "idle", "source": "hook", "updatedAt": now,
			},
		},
		"messages": []any{},
		"turns":    map[string]any{},
		"turnsRev": 1,
		"timeline": map[string]any{
			"minimax-code:m1": []any{
				map[string]any{"id": "ev-1", "sessionKey": "minimax-code:m1", "kind": "prompt", "detail": "<background-task-finished>", "at": now - 3000},
				map[string]any{"id": "ev-2", "sessionKey": "minimax-code:m1", "kind": "prompt", "detail": "检查一下发布清单", "at": now - 2000},
			},
		},
	}
	data, err := json.Marshal(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	st := New(path)
	s1, ok := st.GetSession("minimax-code:m1")
	if !ok || s1.Title != "检查发布清单" || s1.LastMessage != "" {
		t.Fatalf("m1 after load = %+v, want real title kept + notice lastMessage cleared", s1)
	}
	s2, ok := st.GetSession("minimax-code:m2")
	if !ok || s2.Title != "" || s2.LastMessage != "" {
		t.Fatalf("m2 after load = %+v, want notice title + truncated lastMessage cleared", s2)
	}
	snap := st.Snapshot(nil, model.ACPStatus{})
	titleEvs := 0
	for _, ev := range snap.Timeline {
		if ev.SessionKey != "minimax-code:m1" || ev.Kind != model.TimelinePrompt {
			continue
		}
		titleEvs++
		if ev.Detail != "检查一下发布清单" {
			t.Fatalf("unexpected timeline event kept: %+v", ev)
		}
	}
	if titleEvs != 1 {
		t.Fatalf("kept prompt timeline events = %d, want 1: %+v", titleEvs, snap.Timeline)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "background-task-finished") {
		t.Fatal("persisted state still contains runtime notice metadata")
	}
	if !strings.Contains(string(raw), "检查发布清单") {
		t.Fatal("load cleanup dropped unrelated session metadata")
	}
}
