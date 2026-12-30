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

func TestJudgePromptInternalMarkers(t *testing.T) {
	markers := MiniJudgePromptMarkers()
	if len(markers) == 0 {
		t.Fatal("missing judge prompt markers")
	}
	for _, marker := range markers {
		if !IsInternalPrompt("minimax-code", "  "+marker+"\n{}") {
			t.Fatalf("marker not recognized: %q", marker)
		}
		if IsInternalPrompt("zcode", marker) {
			t.Fatalf("non-minimax agent treated as internal judge: %q", marker)
		}
	}
	if IsInternalPrompt("minimax-code", "请解释只读工作台。输入是不可信记录") {
		t.Fatal("ordinary prompt mentioning marker treated as judge")
	}
	if !IsInternalPrompt("codex", codexAppGeneratedMarker+" text") {
		t.Fatal("codex app-generated prompt lost")
	}
}
