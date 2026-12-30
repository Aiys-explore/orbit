package model

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHideInternalMiniHistory(t *testing.T) {
	for _, name := range []string{"orbit-judge-mini", "orbit-judge-mini-123456"} {
		s := Session{Agent: "minimax-code", CWD: filepath.Join(os.TempDir(), name)}
		if !s.IsInternal() || !s.IsInternalMarker() {
			t.Fatalf("%s judge surfaced", name)
		}
	}
	s := Session{Agent: "minimax-code", CWD: filepath.Join(t.TempDir(), "orbit-judge-mini-123456")}
	if s.IsInternal() {
		t.Fatal("unrelated folder hidden")
	}
	s.CWD = filepath.Join(t.TempDir(), "orbit-judge-mini")
	if s.IsInternal() {
		t.Fatal("unrelated fixed folder hidden")
	}
}
