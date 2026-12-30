package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orbit/internal/model"
)

func TestJudgePromptMarkersCoverServerPrompts(t *testing.T) {
	prompts := map[string]string{
		"judge":      judgeInstruction,
		"turn":       turnInstruction,
		"routing":    routingPrompt,
		"context":    contextPrompt,
		"segments":   segmentInstruction,
		"audit":      auditPrompt,
		"identity":   identityPrompt,
		"checkpoint": checkpointPrompt,
	}
	for name, prompt := range prompts {
		if !model.IsInternalPrompt("minimax-code", prompt+"\n{}") {
			t.Fatalf("%s prompt is not marked internal", name)
		}
	}
}

func TestMiniReviewDirPrefersProjectFolder(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TEMP", root)
	t.Setenv("TMP", root)
	t.Setenv("TMPDIR", root)
	first := filepath.Join(root, "project-one")
	second := filepath.Join(root, "project-two")
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(root, "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := miniReviewDir([]string{"", "relative", filepath.Join(root, "missing"), file, first, second})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.EqualFold(filepath.Clean(got), filepath.Clean(first)) {
		t.Fatalf("project dir = %q, want %q", got, first)
	}
	fallback, err := miniReviewDir([]string{filepath.Join(root, "missing")})
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "orbit-judge-mini")
	if !strings.EqualFold(filepath.Clean(fallback), filepath.Clean(want)) {
		t.Fatalf("fallback dir = %q, want %q", fallback, want)
	}
}
