package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestCodexTerminalTail(t *testing.T) {
	at := time.Now().Add(-time.Second).Truncate(time.Millisecond)
	x := model.Session{LastEventAt: at.UnixMilli() - 100, CodexTurnID: "a"}
	line := func(kind, turn, root, err string) string {
		return fmt.Sprintf(`{"type":"event_msg","timestamp":%q,"payload":{"type":%q,"turn_id":%q,"root_turn_id":%q,"error":%s}}`+"\n", at.Format(time.RFC3339Nano), kind, turn, root, err)
	}
	done := line("task_complete", "a", "a", "null")
	for _, tc := range []struct {
		data     string
		expected model.Status
	}{
		{done, model.StatusDone},
		{done + line("item_completed", "", "", "null"), model.StatusDone},
		{line("task_complete", "a", "a", `{"message":"private"}`), model.StatusError},
		{line("turn_aborted", "a", "a", "null"), model.StatusIdle},
		{line("task_complete", "b", "b", "null"), ""},
		{line("task_complete", "a", "parent", "null"), ""},
		{done + line("task_started", "b", "b", "null"), ""},
		{done + line("user_message", "", "", "null"), ""},
		{strings.TrimSpace(done), ""}, {done + "{", ""},
	} {
		if got := codexTerminalTail([]byte(tc.data), x); got.status != tc.expected {
			t.Fatal(tc.expected, got)
		}
	}
	x.LastEventAt = at.UnixMilli()
	if got := codexTerminalTail([]byte(done), x); got.at != 0 {
		t.Fatal("stale completion")
	}
}
func TestCodexRolloutBoundaries(t *testing.T) {
	home := t.TempDir()
	const id = "01890000-0001-7abc-8def-0123456789ab"
	if codexRollout(home, "../../"+id) != "" {
		t.Fatal("invalid id")
	}
	dir := filepath.Join(home, "sessions", time.UnixMilli(0x018900000001).Format("2006/01/02"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-sample-"+id+".jsonl")
	data := fmt.Sprintf(`{"type":"session_meta","payload":{"id":%q}}`+"\n", id) + strings.Repeat("a", codexTailLimit+1) + "\n" + `{"type":"event_msg","timestamp":"2025-01-01T00:00:01Z","payload":{"type":"task_complete","turn_id":"one"}}` + "\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if codexRollout(home, id) != path {
		t.Fatal("missing rollout")
	}
	if readCodexEnd(path, int64(len(data)), model.Session{SessionID: id}).status != model.StatusDone {
		t.Fatal("valid terminal record not found")
	}
	if readCodexEnd(path, int64(len(data)), model.Session{SessionID: "other"}).at != 0 {
		t.Fatal("wrong session")
	}
}
func TestCodexCompletionDoesNotStealApprovalOrNewTurn(t *testing.T) {
	e := newTestEnv(t)
	ev := model.HookEvent{SessionID: "test", Agent: "codex", Name: "UserPromptSubmit", TurnID: "one"}
	key, _ := e.st.ApplyHookEvent(ev)
	x, _ := e.st.GetSession(key)
	ev.TurnID = "two"
	e.st.ApplyHookEvent(ev)
	time.Sleep(3 * time.Millisecond)
	if e.st.FinishCodexTurn(x, x.LastEventAt+1, model.StatusError) {
		t.Fatal("replaced new turn")
	}
	x, _ = e.st.GetSession(key)
	ev.Name = "PermissionRequest"
	e.st.ApplyHookEvent(ev)
	if e.st.FinishCodexTurn(x, x.LastEventAt+1, model.StatusDone) {
		t.Fatal("replaced approval")
	}
	ev.Name = "UserPromptSubmit"
	ev.TurnID = "three"
	ev.Prompt = "test user prompt"
	e.st.ApplyHookEvent(ev)
	x, _ = e.st.GetSession(key)
	time.Sleep(3 * time.Millisecond)
	if !e.st.FinishCodexTurn(x, x.LastEventAt+1, model.StatusError) || e.st.FinishCodexTurn(x, x.LastEventAt+1, model.StatusDone) {
		t.Fatal("terminal event was not idempotent")
	}
	if x, _ := e.st.GetSession(key); x.LastMessage != "" {
		t.Fatal("user input exposed as the assistant reply")
	}
}
