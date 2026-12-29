package store

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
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

func TestAddApprovalReturnsPendingSnapshot(t *testing.T) {
	s := newTestStore(t)
	for i := 0; i < 32; i++ {
		id := NewID("race")
		done := make(chan model.Approval, 1)
		go func() { done <- s.AddApproval(model.Approval{ID: id, Resolvable: true}) }()
		deadline := time.Now().Add(2 * time.Second)
		for {
			if _, ok := s.GetApproval(id); ok {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("approval not queued")
			}
			runtime.Gosched()
		}
		if _, err := s.ResolveApproval(id, "allow", ""); err != nil {
			t.Fatal(err)
		}
		if got := <-done; got.Status != "pending" || got.Decision != "" || got.ResolvedAt != 0 {
			t.Fatal("returned a mutated approval")
		}
		if _, ok := s.WaitApproval(context.Background(), id, time.Second); !ok {
			t.Fatal("resolution lost")
		}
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

func TestFailPendingMessages(t *testing.T) {
	st := newTestStore(t)
	st.EnsureSession("minimax-code", "a1", "", true)
	queued := st.AddMessage(model.Message{Agent: "minimax-code", SessionKey: "minimax-code:a1", SessionID: "a1", Text: "排队中"})
	delivering := st.AddMessage(model.Message{Agent: "minimax-code", SessionKey: "minimax-code:a1", SessionID: "a1", Text: "发送中"})
	if !st.BeginDelivery(delivering.ID, "acp:prompt") {
		t.Fatal("BeginDelivery failed")
	}
	delivered := st.AddMessage(model.Message{Agent: "minimax-code", SessionKey: "minimax-code:a1", SessionID: "a1", Text: "已完成"})
	st.MarkMessage(delivered.ID, "delivered", "acp:prompt", "")
	other := st.AddMessage(model.Message{Agent: "codex", SessionKey: "codex:c1", SessionID: "c1", Text: "其他会话"})

	queuedErr := "ACP 进程已结束，消息未发送"
	deliveringErr := "ACP 进程已结束，投递结果未确认"
	st.FailPendingMessages("minimax-code:a1", "acp:prompt", queuedErr, deliveringErr)

	messageByID := func(id string) model.Message {
		t.Helper()
		snap := st.Snapshot(nil, model.ACPStatus{})
		for _, m := range snap.Messages {
			if m.ID == id {
				return m
			}
		}
		t.Fatalf("message %s missing", id)
		return model.Message{}
	}
	if got := messageByID(queued.ID); got.Status != "failed" || got.Error != queuedErr || got.Delivery != "acp:prompt" {
		t.Fatalf("queued message after fail = %+v", got)
	}
	if got := messageByID(delivering.ID); got.Status != "failed" || got.Error != deliveringErr || got.Delivery != "acp:prompt" {
		t.Fatalf("delivering message after fail = %+v", got)
	}
	if got := messageByID(delivered.ID); got.Status != "delivered" || got.Error != "" {
		t.Fatalf("delivered message changed = %+v", got)
	}
	if got := messageByID(other.ID); got.Status != "queued" {
		t.Fatalf("other session message changed = %+v", got)
	}
}

func TestFailQueuedMessageLeavesTerminalStateAlone(t *testing.T) {
	st := newTestStore(t)
	queued := st.AddMessage(model.Message{Agent: "minimax-code", SessionKey: "minimax-code:a1", SessionID: "a1", Text: "排队中"})
	if !st.FailQueuedMessage(queued.ID, "acp:prompt", "队列已满") {
		t.Fatal("FailQueuedMessage queued = false, want true")
	}
	if got := st.DeliveryStatus(queued.ID); got != "failed" {
		t.Fatalf("queued status = %q, want failed", got)
	}
	cancelled := st.AddMessage(model.Message{Agent: "minimax-code", SessionKey: "minimax-code:a1", SessionID: "a1", Text: "已取消"})
	st.MarkMessage(cancelled.ID, "cancelled", "get_replies", "已在 get_replies 中读取")
	if st.FailQueuedMessage(cancelled.ID, "acp:prompt", "队列已满") {
		t.Fatal("FailQueuedMessage overwrote cancelled message")
	}
	if got := st.DeliveryStatus(cancelled.ID); got != "cancelled" {
		t.Fatalf("cancelled status = %q, want cancelled", got)
	}
}

func TestLoadNormalizesDeliveringMessages(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := New(path)
	root := st.AddAgentMessage(model.AgentMessage{
		ID: "am-root", FromKey: "codex:c1", FromAgent: "codex", FromSessionID: "c1",
		ToKey: "zcode:z1", ToAgent: "zcode", ToSessionID: "z1",
		Text: "question", Asked: true, DeliveryMessageID: "dm-acp",
	})
	st.AddMessage(model.Message{
		ID: "dm-acp", Agent: "zcode", SessionKey: "zcode:z1", SessionID: "z1", Text: "question delivered",
	})
	if !st.BeginDelivery("dm-acp", "acp:prompt") {
		t.Fatal("BeginDelivery dm-acp failed")
	}
	replyMsg := model.AgentMessage{
		ID: "am-reply", FromKey: "zcode:z1", FromAgent: "zcode", FromSessionID: "z1",
		ToKey: "codex:c1", ToAgent: "codex", ToSessionID: "c1",
		Text: "answer", ReplyTo: root.ID, DeliveryMessageID: "dm-codex",
	}
	reply := model.AgentReply{
		ID: "am-reply", MessageID: root.ID, FromKey: "zcode:z1", FromAgent: "zcode",
		FromSessionID: "z1", Text: "answer", DeliveryMessageID: "dm-codex",
	}
	dm := model.Message{ID: "dm-codex", Agent: "codex", SessionKey: "codex:c1", SessionID: "c1", Text: "answer delivered"}
	if _, ok := st.RecordAgentReply(root.ID, reply, replyMsg, &dm); !ok {
		t.Fatal("RecordAgentReply failed")
	}
	if !st.BeginDelivery("dm-codex", "codex-queue") {
		t.Fatal("BeginDelivery dm-codex failed")
	}
	st.AddMessage(model.Message{ID: "dm-queued", Agent: "codex", SessionKey: "codex:c1", SessionID: "c1", Text: "queued"})
	st.AddMessage(model.Message{ID: "dm-delivered", Agent: "codex", SessionKey: "codex:c1", SessionID: "c1", Text: "done"})
	st.MarkMessage("dm-delivered", "delivered", "hook:stop", "")

	reloaded := New(path)
	messageByID := func(id string) model.Message {
		t.Helper()
		snap := reloaded.Snapshot(nil, model.ACPStatus{})
		for _, m := range snap.Messages {
			if m.ID == id {
				return m
			}
		}
		t.Fatalf("message %s missing after reload", id)
		return model.Message{}
	}
	for _, id := range []string{"dm-acp", "dm-codex"} {
		got := messageByID(id)
		if got.Status != "failed" || !strings.Contains(got.Error, "重启") || !strings.Contains(got.Error, "未确认") {
			t.Fatalf("%s after reload = %+v, want failed with restart/unconfirmed reason", id, got)
		}
	}
	if got := messageByID("dm-queued"); got.Status != "queued" {
		t.Fatalf("queued message after reload = %+v, want queued", got)
	}
	if got := messageByID("dm-delivered"); got.Status != "delivered" {
		t.Fatalf("delivered message after reload = %+v", got)
	}
	if snap := reloaded.Snapshot(nil, model.ACPStatus{}); len(snap.Messages) != 4 {
		t.Fatalf("messages after reload = %d, want 4 (no auto retry)", len(snap.Messages))
	}

	rootGot, ok := reloaded.GetAgentMessage("am-root")
	if !ok || rootGot.State != "failed" || !strings.Contains(rootGot.Reason, "重启") {
		t.Fatalf("root agent message after reload = %+v ok=%v", rootGot, ok)
	}
	if len(rootGot.Replies) != 1 {
		t.Fatalf("root replies after reload = %+v", rootGot.Replies)
	}
	if r := rootGot.Replies[0]; r.AutoPending || r.Read || r.AutoDelivered {
		t.Fatalf("reply after reload = %+v, want readable without pending auto-delivery", r)
	}
	replyGot, ok := reloaded.GetAgentMessage("am-reply")
	if !ok || replyGot.State != "failed" || !strings.Contains(replyGot.Reason, "重启") {
		t.Fatalf("reply agent message after reload = %+v ok=%v", replyGot, ok)
	}
	// Normalization must be persisted immediately, not only kept in memory.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read state file: %v", err)
	}
	var persisted persisted
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatalf("parse state file: %v", err)
	}
	persistedStatus := map[string]string{}
	for _, m := range persisted.Messages {
		if m != nil {
			persistedStatus[m.ID] = m.Status
		}
	}
	for _, id := range []string{"dm-acp", "dm-codex"} {
		if persistedStatus[id] != "failed" {
			t.Fatalf("persisted %s status = %q, want failed", id, persistedStatus[id])
		}
	}
	if persistedStatus["dm-queued"] != "queued" || persistedStatus["dm-delivered"] != "delivered" {
		t.Fatalf("persisted statuses = %+v", persistedStatus)
	}
}

func TestLoadClearsAutoDeliveredWhenDeliveryIsUnconfirmed(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := New(path)
	parent := st.AddAgentMessage(model.AgentMessage{
		ID: "am-parent", FromKey: "codex:c1", FromAgent: "codex", FromSessionID: "c1",
		ToKey: "zcode:z1", ToAgent: "zcode", ToSessionID: "z1", Text: "question", Asked: true,
	})
	reply := model.AgentReply{
		ID: "r1", MessageID: parent.ID, FromKey: "zcode:z1", FromAgent: "zcode", FromSessionID: "z1",
		Text: "answer", AutoDelivered: true, DeliveryMessageID: "dm-1",
	}
	replyMsg := model.AgentMessage{
		ID: "r1", FromKey: "zcode:z1", FromAgent: "zcode", FromSessionID: "z1",
		ToKey: "codex:c1", ToAgent: "codex", ToSessionID: "c1", Text: "answer", ReplyTo: parent.ID,
		DeliveryMessageID: "dm-1",
	}
	dm := model.Message{ID: "dm-1", Agent: "codex", SessionKey: "codex:c1", SessionID: "c1", Text: "answer delivered"}
	if _, ok := st.RecordAgentReply(parent.ID, reply, replyMsg, &dm); !ok {
		t.Fatal("RecordAgentReply failed")
	}
	if !st.BeginDelivery("dm-1", "codex-queue") {
		t.Fatal("BeginDelivery dm-1 failed")
	}
	got, _ := st.GetAgentMessage(parent.ID)
	if len(got.Replies) != 1 || !got.Replies[0].AutoDelivered || got.Replies[0].AutoPending {
		t.Fatalf("pre-reload reply = %+v", got.Replies)
	}

	reloaded := New(path)
	if status := reloaded.DeliveryStatus("dm-1"); status != "failed" {
		t.Fatalf("delivery status = %q, want failed", status)
	}
	got, _ = reloaded.GetAgentMessage(parent.ID)
	if len(got.Replies) != 1 {
		t.Fatalf("reloaded replies = %+v", got.Replies)
	}
	if r := got.Replies[0]; r.AutoDelivered || r.AutoPending || r.Read {
		t.Fatalf("reloaded reply = %+v, want readable without auto flags", r)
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

func TestDispatchMessageRequiresFreeUnchangedSession(t *testing.T) {
	st := newTestStore(t)
	ev := model.HookEvent{Agent: "codex", SessionID: "demo", Name: "SessionStart"}
	key, _ := st.ApplyHookEvent(ev)
	sess, _ := st.GetSession(key)
	m := model.Message{SessionKey: key, SessionID: ev.SessionID, Agent: ev.Agent, Text: "review"}
	if _, ok := st.DispatchMessage(m, sess.UpdatedAt-1); ok {
		t.Fatal("stale preview accepted")
	}
	ev.Name = "UserPromptSubmit"
	st.ApplyHookEvent(ev)
	sess, _ = st.GetSession(key)
	if _, ok := st.DispatchMessage(m, sess.UpdatedAt); ok {
		t.Fatal("busy session accepted")
	}
	ev.Name = "Stop"
	st.ApplyHookEvent(ev)
	sess, _ = st.GetSession(key)
	if _, ok := st.DispatchMessage(m, sess.UpdatedAt); !ok {
		t.Fatal("available session rejected")
	}
	if _, ok := st.DispatchMessage(m, sess.UpdatedAt); ok {
		t.Fatal("pending delivery accepted")
	}
}
