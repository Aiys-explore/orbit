package openapp

import "testing"

func TestProcessNames(t *testing.T) {
	cases := map[string][]string{
		"codex":        {"Codex.exe", "ChatGPT.exe"},
		"zcode":        {"ZCode.exe"},
		"minimax-code": {"MiniMax Code.exe"},
		"claude":       nil,
		"deepseek":     nil,
	}
	for agent, want := range cases {
		got := ProcessNames(agent)
		if len(got) != len(want) {
			t.Fatalf("ProcessNames(%q) = %v, want %v", agent, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("ProcessNames(%q) = %v, want %v", agent, got, want)
			}
		}
	}
}

func TestFocusAgentUnsupported(t *testing.T) {
	res := FocusAgent("claude")
	if res.OK || res.Reason == "" {
		t.Fatalf("FocusAgent(claude) = %+v, want unsupported failure", res)
	}
}
