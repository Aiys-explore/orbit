package store

import (
	"orbit/internal/model"
	"path/filepath"
	"testing"
)

func TestPendingCountBeyondRecentFeed(t *testing.T) {
	s := New(filepath.Join(t.TempDir(), "state.json"))
	a := s.EnsureAgentSession("gemini", "one")
	b := s.EnsureAgentSession("cursor", "two")
	for _, target := range []model.Session{a, a, b} {
		s.AddMessage(model.Message{SessionKey: target.Key, Agent: target.Agent, Delivery: "mcp-inbox"})
	}
	for i := 0; i < 101; i++ {
		s.AddMessage(model.Message{SessionKey: b.Key, Status: "delivered"})
	}
	check := func(want int) {
		t.Helper()
		snap := s.HUDSnapshot(nil)
		if len(snap.Messages) != 100 || len(snap.Sessions) != 2 {
			t.Fatal("snapshot bounds")
		}
		for _, sess := range snap.Sessions {
			expected := 1
			if sess.Key == a.Key {
				expected = want
			}
			if sess.InboxPending != expected {
				t.Fatalf("%s pending %d want %d", sess.Key, sess.InboxPending, expected)
			}
		}
	}
	check(2)
	s.ReadInbox(a.Key, 1)
	check(1)
	s.ReadInbox(a.Key, 5)
	check(0)
}
