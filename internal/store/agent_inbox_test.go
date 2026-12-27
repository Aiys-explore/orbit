package store

import (
	"path/filepath"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestAgentInboxExpiryAndRouting(t *testing.T) {
	for _, route := range []string{"inbox", "snapshot", "restart"} {
		t.Run(route, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "state.json")
			s := New(path)
			key := s.EnsureAgentSession("cursor", "demo").Key
			old := time.Now().Add(-2 * time.Hour).UnixMilli()
			root := s.QueueAgentMessage(model.AgentMessage{ID: "letter", FromKey: "codex:a", ToKey: key,
				FromAgent: "codex", ToAgent: "cursor", SentAtMs: old, Asked: true, IdempotencyKey: "retry"},
				model.Message{ID: "agent", Agent: "cursor", From: "agent:codex", SessionKey: key, CreatedAt: old, Delivery: "mcp-inbox"})
			s.AddMessage(model.Message{ID: "user", Agent: "cursor", From: "user", SessionKey: key, CreatedAt: old, Delivery: "mcp-inbox"})
			if root.DeliveryMessageID != "agent" || root.State != "queued" {
				t.Fatal(root)
			}
			if route == "restart" {
				s = New(path)
			}
			if route == "snapshot" {
				snap := s.HUDSnapshot(nil)
				if len(snap.Sessions) != 1 || snap.Sessions[0].InboxPending != 1 || snap.AgentMessages[0].State != "failed" {
					t.Fatal("stale mail still counted", snap)
				}
			}
			if route != "inbox" {
				if _, ok := s.ClaimMessage("cursor", key); ok || s.BeginDelivery("user", "hook") {
					t.Fatal("non-inbox route stole mailbox row")
				}
			}
			rows := s.ReadInbox(key, 1)
			if len(rows) != 1 || rows[0]["id"] != "user" || len(s.ReadInbox(key, 10)) != 0 {
				t.Fatal("expected only the panel message", rows)
			}
			got, ok := s.AgentMessageByIdempotency(root.FromKey, "retry", time.Now().UnixMilli(), 0)
			if !ok || got.State != "failed" || got.Reason != expiredQueuedAgentReason || s.DeliveryStatus("agent") != "failed" {
				t.Fatal("stale thread or carrier", got)
			}
		})
	}
}

func TestAgentReplyBatchAllOrNothing(t *testing.T) {
	s := New("")
	for _, id := range []string{"a", "b"} {
		s.AddAgentMessage(model.AgentMessage{ID: id, FromKey: "cursor:me", Asked: true})
		dm := model.Message{ID: "dm-" + id, From: "agent:codex", Delivery: "mcp-inbox", SessionKey: "cursor:me"}
		if _, ok := s.RecordAgentReply(id, model.AgentReply{ID: "r-" + id, DeliveryMessageID: dm.ID},
			model.AgentMessage{ID: "r-" + id, ReplyTo: id, ToKey: dm.SessionKey, DeliveryMessageID: dm.ID}, &dm); !ok {
			t.Fatal("missing parent", id)
		}
	}
	both := map[string][]string{"a": {"r-a"}, "b": {"r-b"}}
	if marked, blocked := s.ClaimAgentReplies(map[string][]string{"b": {"r-b"}}, false); !marked || blocked {
		t.Fatal("unexpected first claim")
	}
	if marked, blocked := s.ClaimAgentReplies(both, false); marked || !blocked || s.DeliveryStatus("dm-a") != "queued" {
		t.Fatal("lost uncontested reply on partial conflict")
	}
	rows := s.ReadInbox("cursor:me", 10)
	if len(rows) != 1 || rows[0]["id"] != "r-a" {
		t.Fatal(rows)
	}
	if marked, blocked := s.ClaimAgentReplies(both, true); marked || !blocked {
		t.Fatal("explicit replay included an inbox-delivered reply")
	}
}
