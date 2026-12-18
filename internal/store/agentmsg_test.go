package store

import (
	"fmt"
	"path/filepath"
	"testing"

	"orbit/internal/model"
)

func TestAgentMessageReplyLifecycle(t *testing.T) {
	st := New(filepath.Join(t.TempDir(), "state.json"))
	sess := st.EnsureAgentSession("codex", "c1")
	if sess.Key != "codex:c1" || sess.Source != "mcp" || sess.Status != model.StatusIdle {
		t.Fatalf("ensure session = %+v", sess)
	}

	parent := st.AddAgentMessage(model.AgentMessage{
		FromKey: "codex:c1", FromAgent: "codex", FromSessionID: "c1",
		ToKey: "zcode:z1", ToAgent: "zcode", ToSessionID: "z1",
		Text: "check this", Asked: true, DeliveryMessageID: "dm-1",
	})
	if parent.ID == "" || parent.State != "queued" {
		t.Fatalf("parent = %+v", parent)
	}
	st.AddMessage(model.Message{ID: "dm-1", Agent: "zcode", SessionKey: "zcode:z1", SessionID: "z1", Text: "delivered"})

	// A reply whose auto-delivery is queued for Codex.
	replyMsg := model.AgentMessage{
		ID: "am-reply", FromKey: "zcode:z1", FromAgent: "zcode", FromSessionID: "z1",
		ToKey: "codex:c1", ToAgent: "codex", ToSessionID: "c1",
		Text: "looks good", ReplyTo: parent.ID, DeliveryMessageID: "dm-2", State: "queued",
	}
	reply := model.AgentReply{
		ID: "am-reply", MessageID: parent.ID, FromKey: "zcode:z1", FromAgent: "zcode",
		FromSessionID: "z1", Text: "looks good", DeliveryMessageID: "dm-2",
	}
	dm := model.Message{ID: "dm-2", Agent: "codex", SessionKey: "codex:c1", SessionID: "c1", Text: "reply delivered"}
	got, ok := st.RecordAgentReply(parent.ID, reply, replyMsg, &dm)
	if !ok || len(got.Replies) != 1 || !got.Replied || got.Replies[0].ID != "am-reply" {
		t.Fatalf("record reply = %+v ok=%v", got, ok)
	}
	if st.DeliveryStatus("dm-2") != "queued" {
		t.Fatalf("dm-2 status = %q", st.DeliveryStatus("dm-2"))
	}

	// get_replies hands the reply out first and cancels the queued copy.
	if !st.MarkAgentRepliesRead(parent.ID, []string{"am-reply"}) {
		t.Fatal("MarkAgentRepliesRead returned false")
	}
	got, _ = st.GetAgentMessage(parent.ID)
	if !got.Replies[0].Read {
		t.Fatalf("reply not marked read: %+v", got.Replies[0])
	}
	if st.DeliveryStatus("dm-2") != "cancelled" {
		t.Fatalf("dm-2 status after read = %q, want cancelled", st.DeliveryStatus("dm-2"))
	}

	// A reply that is auto-delivered is marked delivered when its message is.
	reply2Msg := model.AgentMessage{ID: "am-reply-2", FromKey: "zcode:z1", ToKey: "codex:c1", ReplyTo: parent.ID, DeliveryMessageID: "dm-3"}
	reply2 := model.AgentReply{ID: "am-reply-2", MessageID: parent.ID, FromKey: "zcode:z1", FromAgent: "zcode", FromSessionID: "z1", Text: "second", DeliveryMessageID: "dm-3"}
	dm3 := model.Message{ID: "dm-3", Agent: "codex", SessionKey: "codex:c1", SessionID: "c1", Text: "reply2 delivered"}
	if _, ok := st.RecordAgentReply(parent.ID, reply2, reply2Msg, &dm3); !ok {
		t.Fatal("record second reply failed")
	}
	st.MarkAgentReplyPending("dm-3")
	st.MarkMessage("dm-3", "delivered", "hook:stop", "")
	got, _ = st.GetAgentMessage(parent.ID)
	r2 := got.Replies[1]
	if r2.Read || !r2.AutoDelivered || r2.AutoPending {
		t.Fatalf("second reply state = %+v", r2)
	}

	// A failed hand-off clears AutoPending so get_replies can still hand it out.
	reply3 := model.AgentReply{ID: "am-reply-3", MessageID: parent.ID, FromKey: "zcode:z1", Text: "third", DeliveryMessageID: "dm-4"}
	reply3Msg := model.AgentMessage{ID: "am-reply-3", FromKey: "zcode:z1", ToKey: "codex:c1", ReplyTo: parent.ID, DeliveryMessageID: "dm-4"}
	dm4 := model.Message{ID: "dm-4", Agent: "codex", SessionKey: "codex:c1", SessionID: "c1", Text: "reply3 delivered"}
	if _, ok := st.RecordAgentReply(parent.ID, reply3, reply3Msg, &dm4); !ok {
		t.Fatal("record third reply failed")
	}
	st.MarkAgentReplyPending("dm-4")
	st.MarkMessage("dm-4", "failed", "codex-queue", "boom")
	got, _ = st.GetAgentMessage(parent.ID)
	r3 := got.Replies[2]
	if r3.AutoPending || r3.AutoDelivered {
		t.Fatalf("failed reply state = %+v", r3)
	}
	if st.DeliveryStatus("dm-4") != "failed" {
		t.Fatalf("dm-4 status = %q", st.DeliveryStatus("dm-4"))
	}
}

func TestAgentRepliesPruneAndPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st := New(path)
	st.AddAgentMessage(model.AgentMessage{
		ID: "p1", FromKey: "codex:c1", ToKey: "zcode:z1", Text: "hi", Asked: true,
		Replies: []model.AgentReply{
			{ID: "r-old", MessageID: "p1", Text: "old", SentAtMs: 1000},
			{ID: "r-new", MessageID: "p1", Text: "new", SentAtMs: 1000 + AgentReplyKeepMs},
		},
		Replied: true,
	})
	// Persist and reload: hook pids and in-flight pending flags are not kept.
	st.ApplyHookEvent(model.HookEvent{Agent: "codex", SessionID: "c1", Name: "UserPromptSubmit", Prompt: "x", ProcessChain: []int{11, 22}})
	if _, ok := st.GetAgentMessage("p1"); !ok {
		t.Fatal("message missing after save")
	}
	reloaded := New(path)
	sess, ok := reloaded.GetSession("codex:c1")
	if !ok || len(sess.HookPIDs) != 0 {
		t.Fatalf("hook pids should not persist: %+v ok=%v", sess.HookPIDs, ok)
	}
	msg, ok := reloaded.GetAgentMessage("p1")
	if !ok || len(msg.Replies) != 2 {
		t.Fatalf("reloaded message = %+v ok=%v", msg, ok)
	}
	reloaded.PruneAgentReplies(1000 + AgentReplyKeepMs + 1)
	msg, _ = reloaded.GetAgentMessage("p1")
	if len(msg.Replies) != 1 || msg.Replies[0].ID != "r-new" || !msg.Replied {
		t.Fatalf("after prune = %+v", msg)
	}

	// MarkAgentReplyPending is cleared when reloading after a crash.
	st2 := New(filepath.Join(t.TempDir(), "s2.json"))
	st2.AddAgentMessage(model.AgentMessage{
		ID: "p2", FromKey: "codex:c1", ToKey: "zcode:z1", Asked: true,
		Replies: []model.AgentReply{{ID: "r2", MessageID: "p2", DeliveryMessageID: "dm-x", AutoPending: true}},
		Replied: true,
	})
	st3 := New(filepath.Dir(st2.path) + "/s2.json")
	msg2, _ := st3.GetAgentMessage("p2")
	if msg2.Replies[0].AutoPending {
		t.Fatalf("AutoPending should reset on load: %+v", msg2.Replies[0])
	}
}

func TestSnapshotAgentMessages(t *testing.T) {
	st := New(filepath.Join(t.TempDir(), "state.json"))
	empty := st.Snapshot(nil, model.ACPStatus{})
	if empty.AgentMessages == nil || len(empty.AgentMessages) != 0 {
		t.Fatalf("empty agent messages = %#v, want empty slice", empty.AgentMessages)
	}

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

	snap := st.Snapshot(nil, model.ACPStatus{})
	if len(snap.AgentMessages) != 1 {
		t.Fatalf("threads = %d, want 1 (replies must not appear as roots)", len(snap.AgentMessages))
	}
	if len(snap.AgentMessages[0].Replies) != 1 || snap.AgentMessages[0].Replies[0].Text != "hi back" {
		t.Fatalf("thread replies = %+v", snap.AgentMessages[0].Replies)
	}
	// The snapshot must own its reply slice.
	snap.AgentMessages[0].Replies[0].Text = "mutated"
	got, _ := st.GetAgentMessage(parent.ID)
	if got.Replies[0].Text != "hi back" {
		t.Fatalf("store reply mutated through snapshot: %+v", got.Replies[0])
	}

	for i := 0; i < 70; i++ {
		st.AddAgentMessage(model.AgentMessage{Text: fmt.Sprintf("m%d", i)})
	}
	snap = st.Snapshot(nil, model.ACPStatus{})
	if len(snap.AgentMessages) != 60 {
		t.Fatalf("capped threads = %d, want 60", len(snap.AgentMessages))
	}
	if snap.AgentMessages[0].Text != "m69" || snap.AgentMessages[59].Text != "m10" {
		t.Fatalf("order = %q … %q, want newest first", snap.AgentMessages[0].Text, snap.AgentMessages[59].Text)
	}
}
