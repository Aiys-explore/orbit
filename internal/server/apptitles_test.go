package server

import (
	"testing"

	"orbit/internal/model"
)

func TestApplyAgentTitlesOnlyMatchingAgent(t *testing.T) {
	sessions := []model.Session{
		{Key: "zcode:sess-one", Agent: "zcode", SessionID: "sess-one", Title: "hook 首行"},
		{Key: "zcode:sess-keep", Agent: "zcode", SessionID: "sess-keep", Title: "保留标题"},
		{Key: "minimax-code:mvs-one", Agent: "minimax-code", SessionID: "mvs-one", Title: "旧标题"},
		{Key: "codex:01a", Agent: "codex", SessionID: "01a", Title: "Codex"},
	}
	names := map[string]string{
		"sess-one": "ZCode 应用标题",
		"mvs-one":  "不应跨 Agent",
		"01a":      "不应改 Codex",
	}
	applyAgentTitles(sessions, "zcode", names)
	if got := sessions[0].Title; got != "ZCode 应用标题" {
		t.Fatalf("zcode title = %q", got)
	}
	if got := sessions[1].Title; got != "保留标题" {
		t.Fatalf("missing session title changed: %q", got)
	}
	if got := sessions[2].Title; got != "旧标题" {
		t.Fatalf("minimax title changed by zcode map: %q", got)
	}
	if got := sessions[3].Title; got != "Codex" {
		t.Fatalf("codex title changed by zcode map: %q", got)
	}

	applyAgentTitles(sessions, "minimax-code", map[string]string{"mvs-one": "MiniMax 应用标题"})
	if got := sessions[2].Title; got != "MiniMax 应用标题" {
		t.Fatalf("minimax title = %q", got)
	}

	before := sessions[0].Title
	applyAgentTitles(sessions, "zcode", nil)
	if sessions[0].Title != before {
		t.Fatalf("nil map changed title: %q", sessions[0].Title)
	}
}
