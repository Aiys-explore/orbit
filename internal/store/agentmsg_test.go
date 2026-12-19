package store

import (
	"fmt"
	"path/filepath"
	"sync"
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
	if marked, blocked := st.MarkAgentRepliesRead(parent.ID, []string{"am-reply"}); !marked || blocked {
		t.Fatalf("MarkAgentRepliesRead = marked=%v blocked=%v", marked, blocked)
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

func TestMarkAgentRepliesReadSkipsInFlightDelivery(t *testing.T) {
	st := New("")
	st.AddAgentMessage(model.AgentMessage{
		ID: "p", FromKey: "codex:c1", FromAgent: "codex", FromSessionID: "c1",
		ToKey: "zcode:z1", ToAgent: "zcode", ToSessionID: "z1", Text: "question", Asked: true,
	})
	addReply := func(id, dmID string) {
		t.Helper()
		replyMsg := model.AgentMessage{
			ID: id, FromKey: "zcode:z1", FromAgent: "zcode", FromSessionID: "z1",
			ToKey: "codex:c1", ToAgent: "codex", ToSessionID: "c1",
			Text: id, ReplyTo: "p", DeliveryMessageID: dmID,
		}
		reply := model.AgentReply{
			ID: id, MessageID: "p", FromKey: "zcode:z1", FromAgent: "zcode",
			FromSessionID: "z1", Text: id, DeliveryMessageID: dmID,
		}
		dm := model.Message{ID: dmID, Agent: "codex", SessionKey: "codex:c1", SessionID: "c1", Text: id}
		if _, ok := st.RecordAgentReply("p", reply, replyMsg, &dm); !ok {
			t.Fatalf("record reply %s failed", id)
		}
	}
	replyByID := func(id string) model.AgentReply {
		t.Helper()
		got, ok := st.GetAgentMessage("p")
		if !ok {
			t.Fatal("parent message missing")
		}
		for _, r := range got.Replies {
			if r.ID == id {
				return r
			}
		}
		t.Fatalf("reply %s missing", id)
		return model.AgentReply{}
	}

	// Delivery started first: marking read must be refused, not cancel it.
	addReply("r1", "dm-1")
	if !st.BeginDelivery("dm-1", "codex-queue") {
		t.Fatal("BeginDelivery dm-1 failed")
	}
	marked, blocked := st.MarkAgentRepliesRead("p", []string{"r1"})
	if marked || !blocked {
		t.Fatalf("MarkAgentRepliesRead r1 = marked=%v blocked=%v, want false/true", marked, blocked)
	}
	if r := replyByID("r1"); r.Read || !r.AutoPending {
		t.Fatalf("in-flight reply = %+v", r)
	}
	if st.DeliveryStatus("dm-1") != "delivering" {
		t.Fatalf("dm-1 status = %q, want delivering", st.DeliveryStatus("dm-1"))
	}
	st.MarkMessage("dm-1", "delivered", "codex-queue", "")
	marked, blocked = st.MarkAgentRepliesRead("p", []string{"r1"})
	if marked || !blocked {
		t.Fatalf("MarkAgentRepliesRead delivered = marked=%v blocked=%v, want false/true", marked, blocked)
	}
	if r := replyByID("r1"); r.Read || !r.AutoDelivered {
		t.Fatalf("delivered reply = %+v", r)
	}

	// Read first: the still-queued delivery is cancelled and cannot begin.
	addReply("r2", "dm-2")
	marked, blocked = st.MarkAgentRepliesRead("p", []string{"r2"})
	if !marked || blocked {
		t.Fatalf("MarkAgentRepliesRead r2 = marked=%v blocked=%v, want true/false", marked, blocked)
	}
	if r := replyByID("r2"); !r.Read {
		t.Fatalf("read reply = %+v", r)
	}
	if st.BeginDelivery("dm-2", "codex-queue") {
		t.Fatal("BeginDelivery after read should fail")
	}
	if st.DeliveryStatus("dm-2") != "cancelled" {
		t.Fatalf("dm-2 status = %q, want cancelled", st.DeliveryStatus("dm-2"))
	}

	// A failed delivery clears AutoPending and the reply is readable again.
	addReply("r3", "dm-3")
	if !st.BeginDelivery("dm-3", "codex-queue") {
		t.Fatal("BeginDelivery dm-3 failed")
	}
	st.MarkMessage("dm-3", "failed", "codex-queue", "boom")
	marked, blocked = st.MarkAgentRepliesRead("p", []string{"r3"})
	if !marked || blocked {
		t.Fatalf("MarkAgentRepliesRead r3 = marked=%v blocked=%v, want true/false", marked, blocked)
	}
	if r := replyByID("r3"); !r.Read || r.AutoPending || r.AutoDelivered {
		t.Fatalf("failed reply after read = %+v", r)
	}
	if st.DeliveryStatus("dm-3") != "failed" {
		t.Fatalf("dm-3 status = %q, want failed", st.DeliveryStatus("dm-3"))
	}
}

func TestBeginDeliveryAndMarkRepliesReadAreExclusive(t *testing.T) {
	st := New("")
	st.AddAgentMessage(model.AgentMessage{
		ID: "race-parent", FromKey: "codex:c1", FromAgent: "codex", FromSessionID: "c1",
		ToKey: "zcode:z1", ToAgent: "zcode", ToSessionID: "z1", Text: "question", Asked: true,
	})
	for i := 0; i < 50; i++ {
		replyID := fmt.Sprintf("race-r-%d", i)
		dmID := fmt.Sprintf("race-dm-%d", i)
		replyMsg := model.AgentMessage{
			ID: replyID, FromKey: "zcode:z1", FromAgent: "zcode", FromSessionID: "z1",
			ToKey: "codex:c1", ToAgent: "codex", ToSessionID: "c1",
			Text: "answer", ReplyTo: "race-parent", DeliveryMessageID: dmID,
		}
		reply := model.AgentReply{
			ID: replyID, MessageID: "race-parent", FromKey: "zcode:z1", FromAgent: "zcode",
			FromSessionID: "z1", Text: "answer", DeliveryMessageID: dmID,
		}
		dm := model.Message{ID: dmID, Agent: "codex", SessionKey: "codex:c1", SessionID: "c1", Text: "answer"}
		if _, ok := st.RecordAgentReply("race-parent", reply, replyMsg, &dm); !ok {
			t.Fatalf("record reply %s failed", replyID)
		}
		start := make(chan struct{})
		var begin, marked, blocked bool
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			begin = st.BeginDelivery(dmID, "codex-queue")
		}()
		go func() {
			defer wg.Done()
			<-start
			marked, blocked = st.MarkAgentRepliesRead("race-parent", []string{replyID})
		}()
		close(start)
		wg.Wait()
		got, ok := st.GetAgentMessage("race-parent")
		if !ok || len(got.Replies) != i+1 {
			t.Fatalf("iteration %d parent = %+v ok=%v", i, got, ok)
		}
		r := got.Replies[i]
		status := st.DeliveryStatus(dmID)
		if begin {
			if r.Read || !blocked || marked || status != "delivering" {
				t.Fatalf("iteration %d BeginDelivery won: begin=%v marked=%v blocked=%v reply=%+v status=%q",
					i, begin, marked, blocked, r, status)
			}
		} else {
			if !r.Read || !marked || blocked || status != "cancelled" {
				t.Fatalf("iteration %d Mark won: begin=%v marked=%v blocked=%v reply=%+v status=%q",
					i, begin, marked, blocked, r, status)
			}
		}
	}
}
