package store

import (
	"fmt"
	"orbit/internal/model"
	"testing"
)

func TestClaimedBound(t *testing.T) {
	s := New("")
	hook := func(x string) {
		s.ApplyHookEvent(model.HookEvent{Agent: "zcode", Name: "UserPromptSubmit", SessionID: "z1", Prompt: x})
	}
	hook("first")
	for i := 0; i < 1500; i++ {
		x := fmt.Sprintf("test %d", i)
		m := s.AddMessage(model.Message{Agent: "zcode", SessionKey: "zcode:z1", SessionID: "z1", Text: x, From: "user"})
		if _, ok := s.AddTurn("zcode:z1", model.TurnRoleUser, x, "panel"); !ok {
			t.Fatal(i)
		}
		rev := s.turnsRev
		hook(x)
		if s.turnsRev != rev || !s.claimedUserMsg[m.ID] {
			t.Fatalf("dedupe at %d", i)
		}
	}
	for _, m := range s.messages {
		if !s.claimedUserMsg[m.ID] {
			t.Fatal("missing current ID")
		}
	}
	if len(s.messages) != 500 || len(s.claimedUserMsg) != 500 {
		t.Fatalf("messages=%d claims=%d", len(s.messages), len(s.claimedUserMsg))
	}
}
