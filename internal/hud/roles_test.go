package hud

import "testing"

func TestRolePatch(t *testing.T) {
	d := DefaultDock()
	for _, s := range []string{"codex,codex", " ", "unknown", "codex,", "claude,claude,zcode,minimax-code,deepseek"} {
		for _, p := range []Patch{{AgentOrder: &s}, {HiddenAgents: &s}} {
			if _, err := p.apply(d); err == nil {
				t.Fatal(s)
			}
		}
	}
	order := "deepseek,claude,codex,minimax-code,zcode"
	hidden := "zcode,claude"
	got, err := (Patch{AgentOrder: &order, HiddenAgents: &hidden}).apply(d)
	if err != nil || got.HiddenAgents != "claude,zcode" || got.AgentOrder != order || got != normalizeDock(got) {
		t.Fatal(got, err)
	}
	got.AgentOrder = "deepseek,retired,deepseek"
	if normalizeDock(got).AgentOrder != "deepseek,claude,codex,zcode,minimax-code" {
		t.Fatal("file migration")
	}
}
