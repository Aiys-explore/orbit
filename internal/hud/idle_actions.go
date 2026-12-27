package hud

// IdleActions stays comparable with Dock. Keys are identities, never positions.
// The zero value selects each character's signature, including for old hud.json.
type IdleActions struct {
	Claude   string `json:"claude,omitempty"`
	Codex    string `json:"codex,omitempty"`
	ZCode    string `json:"zcode,omitempty"`
	MiniMax  string `json:"minimax-code,omitempty"`
	DeepSeek string `json:"deepseek,omitempty"`
	Gemini   string `json:"gemini,omitempty"`
	Cursor   string `json:"cursor,omitempty"`
	OpenCode string `json:"opencode,omitempty"`
	Copilot  string `json:"copilot,omitempty"`
	Qwen     string `json:"qwen,omitempty"`
}

const (
	actionDefault = ""
	actionAlt     = "alternate"
	actionCalm    = "calm"
)

func (a *IdleActions) field(id string) *string {
	switch id {
	case "claude":
		return &a.Claude
	case "codex":
		return &a.Codex
	case "zcode":
		return &a.ZCode
	case "minimax-code":
		return &a.MiniMax
	case "deepseek":
		return &a.DeepSeek
	case "gemini":
		return &a.Gemini
	case "cursor":
		return &a.Cursor
	case "opencode":
		return &a.OpenCode
	case "copilot":
		return &a.Copilot
	case "qwen":
		return &a.Qwen
	}
	return nil
}

func (a *IdleActions) choice(id string) string {
	if f := a.field(id); f != nil && (*f == actionAlt || *f == actionCalm) {
		return *f
	}
	return actionDefault
}

func (a *IdleActions) normalize() {
	for _, id := range catalogOrder {
		if f := a.field(id); f != nil {
			*f = a.choice(id)
		}
	}
}

func alternateGesture(agent string, phase float64) idleGesture {
	switch agent {
	case "claude":
		tilt := idleBeat(phase, 1, 1)
		return idleGesture{dx: -1.8 * tilt, lookX: -0.6 * tilt,
			pose: idlePose{tilt: -0.19 * tilt, wink: idleBeat(phase, 1, 0.42)}}
	case "codex":
		sway := idleBeat(phase, 0.6, 0.6) - 0.85*idleBeat(phase, 1.55, 0.7)
		return idleGesture{dx: 2.6 * sway, lookX: 0.7 * sway,
			pose: idlePose{tilt: 0.36 * sway}}
	case "zcode":
		fold := idleBeat(phase, 0.78, 0.78) - 0.45*idleBeat(phase, 1.67, 0.62)
		return idleGesture{dy: 2.2 * fold, eyeOpen: -0.35 * fold,
			pose: idlePose{flex: fold}}
	case "minimax-code":
		var p idlePose
		for i := range p.bars {
			center := 0.55 + float64(i)*0.30
			p.bars[i] = -5.5*idleBeat(phase, center, 0.48) + 2.6*idleBeat(phase, center+0.36, 0.29)
		}
		return idleGesture{lookX: 0.85 * (idleBeat(phase, 1.7, 0.65) - idleBeat(phase, 0.6, 0.6)), pose: p}
	case "deepseek":
		dive := idleBeat(phase, 1.17, 1.17)
		return idleGesture{dy: 2.6 * dive, lookY: 0.9 * dive,
			pose: idlePose{tilt: -0.22 * dive, flex: idleBeat(phase, 0.65, 0.6) - idleBeat(phase, 1.6, 0.75)}}
	}
	return monitorGesture(agent, phase, true)
}

// Move only a few pixels within the slot. The eyes lead on the first
// beat, and the secondary shape settles slightly later.
func monitorGesture(agent string, phase float64, alt bool) idleGesture {
	a := idleBeat(phase, .72, .72)
	b := idleBeat(phase, 1.55, .78)
	wave := idleBeat(phase, 1.12, 1.12)
	switch agent {
	case "gemini":
		if alt {
			return idleGesture{dy: -3*a - 1.8*b, eyeOpen: .3 * a, pose: idlePose{tilt: .13 * (b - a), wink: b}}
		}
		return idleGesture{lookX: .86 * a, lookY: -wave, dy: -1.2 * wave, pose: idlePose{flex: wave}}
	case "cursor":
		if alt {
			return idleGesture{dx: 2.5 * wave, lookX: a, lookY: .4 * b, pose: idlePose{tilt: .23 * wave, wink: b}}
		}
		return idleGesture{lookX: .6 * (a - b), eyeOpen: .2 * wave, pose: idlePose{flex: a - b}}
	case "opencode":
		if alt {
			return idleGesture{dy: 2.4*a - 1.8*b, lookY: .85 * a, eyeOpen: -.48 * a, pose: idlePose{flex: -a + .6*b}}
		}
		return idleGesture{lookX: .95 * (b - a), dx: 1.2 * (b - a), pose: idlePose{flex: wave}}
	case "copilot":
		if alt {
			return idleGesture{lookX: -.8 * wave, dx: -2 * wave, pose: idlePose{tilt: -.22 * wave, flex: a - b}}
		}
		return idleGesture{dy: 1.8 * (a + .55*b), eyeOpen: -.38 * a, pose: idlePose{flex: a + .55*b}}
	case "qwen":
		if alt {
			return idleGesture{dx: 2.3 * (a - b), lookX: a - b, pose: idlePose{tilt: .28 * (a - b)}}
		}
		return idleGesture{dy: -1.6 * wave, eyeOpen: -.45 * b, pose: idlePose{flex: wave, tilt: .14 * (a - b)}}
	}
	return idleGesture{}
}
