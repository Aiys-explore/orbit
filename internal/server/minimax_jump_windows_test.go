package server

import (
	"orbit/internal/openapp"
	"os"
	"path/filepath"
	"testing"
)

func TestMiniMaxLiveJump(t *testing.T) {
	id := os.Getenv("ORBIT_TEST_MINIMAX_TARGET")
	if id == "" {
		t.Skip("manual, switches desktop conversation")
	}
	title := uniqueMiniTitle(id, minimaxSessionTitles())
	if title == "" {
		t.Fatal("missing or ambiguous title")
	}
	t.Setenv("ORBIT_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	s := &Server{MiniJump: jumpMiniMax, FocusApp: openapp.FocusAgent}
	res := s.OpenSessionByID("minimax-code", id)
	if !res.OK || res.Action != "sidebar" {
		t.Fatalf("not verified, action=%s %s", res.Action, res.Reason)
	}
}
