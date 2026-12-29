package model

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHideInternalMiniHistory(t *testing.T) {
	s := Session{Agent: "minimax-code", CWD: filepath.Join(os.TempDir(), "orbit-judge-mini-123456")}
	if !s.IsInternal() || !s.IsInternalMarker() {
		t.Fatal("judge surfaced")
	}
	s.CWD = filepath.Join(t.TempDir(), "orbit-judge-mini-123456")
	if s.IsInternal() {
		t.Fatal("unrelated folder hidden")
	}
}
