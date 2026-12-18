// Package agentlogo embeds the official provider marks shown for the agents
// Orbit tracks.
//
// The PNGs are copied unchanged from jazzenchen/agent-hud-open at
// 69b255649e0ecba19426f862c5215fd7ebe4a3c3 (see NOTICE.md).
// Codex shares the ChatGPT mark, which the
// upstream renderer tints #10a37f; ZCode's mark is a monochrome template that
// the upstream renderer tints to the foreground (white on dark surfaces).
// Provider marks retain their owners' branding; see NOTICE.md,
// LobeIcons-LICENSE.txt and THIRD_PARTY_NOTICES.txt.
package agentlogo

import "embed"

//go:embed png/*.png
var files embed.FS

// Spec describes the PNG artwork and tint for one agent mark.
type Spec struct {
	Agent string
	File  string
	// Tint, when set, recolors the glyph with this hex color while keeping the
	// source alpha as the mask (for the monochrome upstream marks).
	Tint string
}

var specs = map[string]Spec{
	"claude":       {Agent: "claude", File: "claude.png"},
	"codex":        {Agent: "codex", File: "chatgpt.png", Tint: "#10a37f"},
	"zcode":        {Agent: "zcode", File: "zcode.png", Tint: "#ffffff"},
	"minimax-code": {Agent: "minimax-code", File: "minimax.png"},
	"deepseek":     {Agent: "deepseek", File: "deepseek.png"},
}

// Agents lists the agents that have a dedicated mark, in display order.
var Agents = []string{"claude", "codex", "zcode", "minimax-code", "deepseek"}

// SpecFor returns the artwork spec for an agent.
func SpecFor(agent string) (Spec, bool) {
	spec, ok := specs[agent]
	return spec, ok
}

// PNG returns the embedded PNG bytes for an agent.
func PNG(agent string) ([]byte, bool) {
	spec, ok := specs[agent]
	if !ok {
		return nil, false
	}
	data, err := files.ReadFile("png/" + spec.File)
	if err != nil {
		return nil, false
	}
	return data, true
}
