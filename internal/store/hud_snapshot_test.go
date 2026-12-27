package store

import (
	"fmt"
	"orbit/internal/model"
	"reflect"
	"testing"
)

func busyDesktop() *Store {
	s := New("")
	for i := 0; i < 40; i++ {
		k := fmt.Sprintf("agent:%02d", i)
		s.sessions[k] = &model.Session{Key: k, Agent: "codex", UpdatedAt: 1}
		for j := 0; j < 100; j++ {
			s.timeline[k] = append(s.timeline[k], &model.TimelineEvent{SessionKey: k, At: int64(40*j + i)})
		}
	}
	for _, id := range []string{"b", "a"} {
		s.approvals[id] = &model.Approval{ID: id, Status: "pending"}
	}
	s.messages = []*model.Message{{ID: "notice"}}
	s.agentMsgs = []*model.AgentMessage{{ID: "thread"}}
	return s
}
func TestHUDSnapshotFeeds(t *testing.T) {
	s := busyDesktop()
	a := s.Snapshot(nil, model.ACPStatus{})
	if len(a.Timeline) == 0 || a.Sessions[0].Key != "agent:00" || a.Approvals[0].ID != "a" {
		t.Fatal("history or ordering")
	}
	for i := 0; i < 10; i++ {
		b := s.HUDSnapshot(nil)
		if b.Timeline != nil || b.Turns != nil || b.AgentReplies != nil || !reflect.DeepEqual(a.Sessions, b.Sessions) || !reflect.DeepEqual(a.Approvals, b.Approvals) || !reflect.DeepEqual(a.Messages, b.Messages) || !reflect.DeepEqual(a.AgentMessages, b.AgentMessages) {
			t.Fatal("HUD feed mismatch")
		}
	}
}
func BenchmarkDesktopSnapshot(b *testing.B) {
	s := busyDesktop()
	b.Run("full", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			s.Snapshot(nil, model.ACPStatus{})
		}
	})
	b.Run("HUD", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			s.HUDSnapshot(nil)
		}
	})
}
