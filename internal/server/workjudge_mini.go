package server

import (
	"context"
	"encoding/json"
	"os"
	"time"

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
func runMiniReview(ctx context.Context, model, prompt string) (string, string, error) {
	dir, err := os.MkdirTemp("", "orbit-judge-mini-")
	if err != nil {
		return "", "", err
	}
	defer func() {
		// Windows may briefly retain the working directory while the job exits.
		for i := 0; i < 10; i++ {
			if os.RemoveAll(dir) == nil {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	return acp.ReadOnlyPrompt(ctx, dir, config.LoadSettings().ACPCommand, model, prompt, isolateMiniJudge)
}
