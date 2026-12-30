package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"orbit/internal/acp"
	"orbit/internal/config"
)

func runMiniJudge(ctx context.Context, folders []string, model string, lines []judgeLine) (string, error) {
	reply, _, err := miniJudgeReply(ctx, folders, model, lines)
	return reply, err
}

func miniJudgeReply(ctx context.Context, folders []string, model string, lines []judgeLine) (string, string, error) {
	input, _ := json.Marshal(lines)
	return runMiniReview(ctx, folders, model, judgeInstruction+"\n"+string(input))
}

// miniJudgeDir returns the fallback working directory shared by read-only
// reviews that have no usable project folder. MiniMax Code registers a sidebar
// project for each distinct session working directory, so a fresh
// os.MkdirTemp per run leaves a new orbit-judge-mini-* project behind every
// time a judge call runs. Reviews tied to an Orbit project use that project's
// folder instead; only context-free reviews share this one temp directory.
func miniJudgeDir() (string, error) {
	dir := filepath.Join(os.TempDir(), "orbit-judge-mini")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// miniReviewDir prefers the first existing project folder so MiniMax Code
// groups the conversation under the matching project. Invalid or missing
// folders fall back to the shared temp directory.
func miniReviewDir(folders []string) (string, error) {
	for _, folder := range folders {
		folder = strings.TrimSpace(folder)
		if folder == "" || !filepath.IsAbs(folder) {
			continue
		}
		if info, err := os.Stat(folder); err == nil && info.IsDir() {
			return filepath.Clean(folder), nil
		}
	}
	return miniJudgeDir()
}

func runMiniReview(ctx context.Context, folders []string, model, prompt string) (string, string, error) {
	dir, err := miniReviewDir(folders)
	if err != nil {
		return "", "", err
	}
	return acp.ReadOnlyPrompt(ctx, dir, config.LoadSettings().ACPCommand, model, prompt, isolateMiniJudge)
}
