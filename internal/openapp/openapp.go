// Package openapp opens session links and brings supported desktop apps to
// the foreground for the Orbit web panel.
package openapp

import "strings"

// FocusResult reports whether the target application window was brought to
// the foreground.
type FocusResult struct {
	OK     bool
	Reason string
}

// ProcessNames maps an Orbit agent id to the Windows executable names that
// host its desktop UI. An empty result means the agent has no focus target.
func ProcessNames(agent string) []string {
	switch strings.TrimSpace(agent) {
	case "codex":
		return []string{"Codex.exe", "ChatGPT.exe"}
	case "zcode":
		return []string{"ZCode.exe"}
	case "minimax-code":
		return []string{"MiniMax Code.exe"}
	default:
		return nil
	}
}

func appDisplayName(agent string) string {
	switch agent {
	case "codex":
		return "Codex"
	case "zcode":
		return "ZCode"
	case "minimax-code":
		return "MiniMax Code"
	default:
		return agent
	}
}

// OpenURL asks the operating system to open an absolute custom-protocol URL.
func OpenURL(rawURL string) error {
	return openURL(rawURL)
}

// FocusAgent tries to bring the desktop window of agent to the foreground.
func FocusAgent(agent string) FocusResult {
	if len(ProcessNames(agent)) == 0 {
		return FocusResult{Reason: "该 Agent 暂不支持窗口前置"}
	}
	return focusAgent(agent)
}
