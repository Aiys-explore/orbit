package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	return New(filepath.Join(t.TempDir(), "state.json"))
}

func TestHookEventLifecycle(t *testing.T) {
	st := newTestStore(t)
	key, approvalID := st.ApplyHookEvent(model.HookEvent{
		Agent:     "codex",
		Name:      "UserPromptSubmit",
		SessionID: "s1",
		CWD:       `C:\work`,
		Model:     "gpt-5",
		Prompt:    "修复登录问题\n第二行说明",
	})
	if key != "codex:s1" || approvalID != "" {
		t.Fatalf("unexpected key/approval: %q %q", key, approvalID)
	}
	sess, ok := st.GetSession(key)
	if !ok {
		t.Fatal("session not created")
	}
	if sess.Status != model.StatusWorking {
		t.Fatalf("status = %q, want working", sess.Status)
	}
	if sess.Title != "修复登录问题" {
		t.Fatalf("title = %q", sess.Title)
	}
	if !strings.Contains(sess.LastMessage, "第二行说明") || sess.CWD != `C:\work` || sess.Model != "gpt-5" {
		t.Fatalf("unexpected session: %+v", sess)
	}

	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "PreToolUse", SessionID: "s1", ToolName: "shell",
	})
	sess, _ = st.GetSession(key)
	if sess.Status != model.StatusWorking || sess.CurrentTool != "shell" {
		t.Fatalf("after PreToolUse: %+v", sess)
	}

	_, approvalID = st.ApplyHookEvent(model.HookEvent{
		Agent:     "codex",
		Name:      "PermissionRequest",
		SessionID: "s1",
		ToolName:  "shell",
		ToolUseID: "call-1",
		ToolInput: json.RawMessage(`{"command":"ls"}`),
	})
	if approvalID == "" {
		t.Fatal("approval id is empty")
	}
	approval, ok := st.GetApproval(approvalID)
	if !ok || !approval.Resolvable || approval.Status != "pending" {
		t.Fatalf("unexpected approval: %+v ok=%v", approval, ok)
	}
	if approval.RequestID != "call-1" || len(approval.Options) != 3 || approval.ToolName != "shell" {
		t.Fatalf("unexpected approval details: %+v", approval)
	}
	if !strings.Contains(string(approval.ToolInput), "ls") {
		t.Fatalf("tool input = %s", approval.ToolInput)
	}
	sess, _ = st.GetSession(key)
	if sess.Status != model.StatusWaitingApproval {
		t.Fatalf("status = %q, want waiting_approval", sess.Status)
	}

	resolved, err := st.ResolveApproval(approvalID, "allow_once", "")
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if resolved.Status != "allowed" || resolved.Decision != "allow_once" {
		t.Fatalf("resolved = %+v", resolved)
	}
	sess, _ = st.GetSession(key)
	if sess.Status != model.StatusWorking {
		t.Fatalf("status after resolve = %q", sess.Status)
	}
	if snap := st.Snapshot(nil, model.ACPStatus{}); len(snap.Approvals) != 0 {
		t.Fatalf("pending approvals = %d", len(snap.Approvals))
	}

	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "Stop", SessionID: "s1", LastMessage: "已完成修改",
	})
	sess, _ = st.GetSession(key)
	if sess.Status != model.StatusDone || sess.LastMessage != "已完成修改" || sess.CurrentTool != "" {
		t.Fatalf("after Stop: %+v", sess)
	}

	st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "SessionEnd", SessionID: "s1"})
	sess, _ = st.GetSession(key)
	if sess.Status != model.StatusIdle {
		t.Fatalf("after SessionEnd: %+v", sess)
	}
}

func TestWaitApprovalFastResolution(t *testing.T) {
	st := newTestStore(t)
	_, id := st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "PermissionRequest", SessionID: "s2", ToolName: "shell",
	})
	if _, err := st.ResolveApproval(id, "deny", "not now"); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	decision, ok := st.WaitApproval(context.Background(), id, time.Second)
	if !ok || decision != "deny" {
		t.Fatalf("wait = %q ok=%v, want deny", decision, ok)
	}
}

func TestWaitApprovalContextCancelCleansUp(t *testing.T) {
	st := newTestStore(t)
	key, id := st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "PermissionRequest", SessionID: "s3", ToolName: "shell",
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := st.WaitApproval(ctx, id, time.Second); ok {
		t.Fatal("wait should fail after cancel")
	}
	if _, ok := st.GetApproval(id); ok {
		t.Fatal("approval should be removed after cancel")
	}
	sess, _ := st.GetSession(key)
	if sess.Status != model.StatusWorking {
		t.Fatalf("status = %q, want working", sess.Status)
	}
}

func TestMiniMaxHookApprovalIsExternal(t *testing.T) {
	st := newTestStore(t)
	key, id := st.ApplyHookEvent(model.HookEvent{
		Agent: "minimax-code", Name: "PermissionRequest", SessionID: "m1", ToolName: "bash",
	})
	approval, ok := st.GetApproval(id)
	if !ok {
		t.Fatal("approval missing")
	}
	if approval.Resolvable {
		t.Fatal("MiniMax hook approvals must not be resolvable locally")
	}
	sess, _ := st.GetSession(key)
	if sess.Status != model.StatusWaitingApproval || !sess.ExternalWait {
		t.Fatalf("session = %+v", sess)
	}
	if _, err := st.ResolveApproval(id, "allow_once", ""); err == nil {
		t.Fatal("external approval should reject local resolve")
	}
	st.ApplyHookEvent(model.HookEvent{
		Agent: "minimax-code", Name: "PostToolUse", SessionID: "m1", ToolName: "bash",
	})
	sess, _ = st.GetSession(key)
	if sess.Status != model.StatusWorking || sess.ExternalWait {
		t.Fatalf("after PostToolUse: %+v", sess)
	}
	if snap := st.Snapshot(nil, model.ACPStatus{}); len(snap.Approvals) != 0 {
		t.Fatalf("pending approvals = %d", len(snap.Approvals))
	}
}

func TestCancelApprovalsForSession(t *testing.T) {
	st := newTestStore(t)
	key, id := st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "PermissionRequest", SessionID: "s4", ToolName: "shell",
	})
	ch := make(chan struct{})
	go func() {
		defer close(ch)
		decision, ok := st.WaitApproval(context.Background(), id, 2*time.Second)
		if !ok || decision != "deny" {
			t.Errorf("decision = %q ok=%v", decision, ok)
		}
	}()
	st.CancelApprovalsForSession(key, "cancelled")
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("waiter was not woken")
	}
	if _, ok := st.GetApproval(id); ok {
		t.Fatal("approval not removed")
	}
}

func TestStorePersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := New(path)
	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "UserPromptSubmit", SessionID: "p1", Prompt: "hello",
	})
	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "PermissionRequest", SessionID: "p1", ToolName: "shell",
	})
	st.AddMessage(model.Message{Agent: "codex", SessionKey: "codex:p1", SessionID: "p1", Text: "继续"})

	reloaded := New(path)
	sess, ok := reloaded.GetSession("codex:p1")
	if !ok {
		t.Fatal("session missing after reload")
	}
	if sess.Status != model.StatusIdle || sess.ExternalWait || sess.CurrentTool != "" {
		t.Fatalf("stale transient state after reload: %+v", sess)
	}
	if sess.Title != "hello" {
		t.Fatalf("title = %q", sess.Title)
	}
	snap := reloaded.Snapshot(nil, model.ACPStatus{})
	if len(snap.Messages) != 1 || snap.Messages[0].Text != "继续" {
		t.Fatalf("messages = %+v", snap.Messages)
	}
}

func TestMessageLifecycle(t *testing.T) {
	st := newTestStore(t)
	st.ApplyHookEvent(model.HookEvent{
		Agent: "codex", Name: "UserPromptSubmit", SessionID: "m1", Prompt: "start",
	})
	msg := st.AddMessage(model.Message{Agent: "codex", SessionKey: "codex:m1", SessionID: "m1", Text: "继续"})
	if msg.Status != "queued" || msg.From != "user" || msg.ID == "" {
		t.Fatalf("message = %+v", msg)
	}
	claimed, ok := st.ClaimMessage("codex", "codex:m1")
	if !ok || claimed.ID != msg.ID || claimed.Status != "delivering" {
		t.Fatalf("claimed = %+v ok=%v", claimed, ok)
	}
	if _, ok := st.ClaimMessage("codex", "codex:m1"); ok {
		t.Fatal("message claimed twice")
	}
	st.MarkMessage(msg.ID, "failed", "codex-queue", "boom")
	snap := st.Snapshot(nil, model.ACPStatus{})
	if len(snap.Messages) != 1 {
		t.Fatalf("messages = %d", len(snap.Messages))
	}
	got := snap.Messages[0]
	if got.Status != "failed" || got.Delivery != "codex-queue" || got.Error != "boom" {
		t.Fatalf("message after mark = %+v", got)
	}
}

func TestFailQueuedMessages(t *testing.T) {
	st := newTestStore(t)
	st.ApplyHookEvent(model.HookEvent{
		Agent: "minimax-code", Name: "UserPromptSubmit", SessionID: "a1", Prompt: "start",
	})
	st.EnsureSession("minimax-code", "a1", "", true)
	st.AddMessage(model.Message{Agent: "minimax-code", SessionKey: "minimax-code:a1", SessionID: "a1", Text: "排队中"})
	st.FailQueuedMessages("minimax-code:a1", "acp:prompt", "ACP 进程已结束")
	snap := st.Snapshot(nil, model.ACPStatus{})
	if len(snap.Messages) != 1 || snap.Messages[0].Status != "failed" || snap.Messages[0].Error == "" {
		t.Fatalf("messages = %+v", snap.Messages)
	}
}

func TestSubscribeNotifies(t *testing.T) {
	st := newTestStore(t)
	ch, cancel := st.Subscribe()
	defer cancel()
	st.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "z1", Prompt: "hi"})
	select {
	case <-ch:
	case <-time.After(time.Second):
		t.Fatal("no change notification")
	}
}

func TestEnsureSessionACPManaged(t *testing.T) {
	st := newTestStore(t)
	key := st.EnsureSession("minimax-code", "acp-1", "MiniMax ACP", true)
	if !st.IsACPManaged("minimax-code", "acp-1") {
		t.Fatal("session should be ACP managed")
	}
	st.UpdateSession(key, func(s *model.Session) { s.Status = model.StatusWorking })
	sess, _ := st.GetSession(key)
	if sess.Status != model.StatusWorking || sess.Source != "acp" || !sess.ACPManaged {
		t.Fatalf("session = %+v", sess)
	}
	snap := st.Snapshot(nil, model.ACPStatus{})
	if len(snap.Sessions) != 1 || snap.Sessions[0].Key != key {
		t.Fatalf("snap sessions = %+v", snap.Sessions)
	}
}
