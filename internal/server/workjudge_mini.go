package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"orbit/internal/acp"
	"orbit/internal/config"
)

func runMiniJudge(ctx context.Context, model string, lines []judgeLine) (string, error) {
	reply, _, err := miniJudgeReply(ctx, model, lines)
	return reply, err
}

func miniJudgeReply(ctx context.Context, model string, lines []judgeLine) (string, string, error) {
	input, _ := json.Marshal(lines)
	return runMiniReview(ctx, model, judgeInstruction+"\n"+string(input))
}

// miniJudgeDir returns the single working directory shared by every read-only
// review. MiniMax Code registers a sidebar project for each distinct session
// working directory, so a fresh os.MkdirTemp per run leaves a new
// orbit-judge-mini-* project behind every time a judge call runs. Reusing one
// directory keeps at most one such workspace around.
func miniJudgeDir() (string, error) {
	dir := filepath.Join(os.TempDir(), "orbit-judge-mini")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

func runMiniReview(ctx context.Context, model, prompt string) (string, string, error) {
	dir, err := miniJudgeDir()
	if err != nil {
		return "", "", err
	}
	return acp.ReadOnlyPrompt(ctx, dir, config.LoadSettings().ACPCommand, model, prompt, isolateMiniJudge)
}
