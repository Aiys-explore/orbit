package hud

import (
	"slices"
	"strings"

	"orbit/internal/model"
)

// Appearance is embedded in hud.json. Opacities are percentages; zero is a
// valid choice. Only the plate and its outline disappear in float mode.
type Appearance struct {
	Mode       string `json:"mode"`
	Opacity    int    `json:"opacity"`
	Outline    int    `json:"outline"`
	Icons      int    `json:"icons"`
	Text       int    `json:"text"`
	Still      bool   `json:"still"`
	Backdrop   bool   `json:"backdrop,omitempty"`
	QuietIdle  bool   `json:"quietIdle"`
	FirstAgent string `json:"firstAgent"`
	// Comma-separated stable IDs keep Dock comparable across snapshots.
	AgentOrder     string      `json:"agentOrder"`
	HiddenAgents   string      `json:"hiddenAgents"`
	IdleActions    IdleActions `json:"idleActions,omitzero"`
	HideFullscreen bool        `json:"hideFullscreen"`
	Through        bool        `json:"through"`
	Hidden         bool        `json:"hidden"`
}

var modes = [...]string{"classic", "glass", "float", "mini", "edge"}

func defaultAppearance() Appearance {
	return Appearance{Mode: "classic", Opacity: 24, Outline: 42, Icons: 100, Text: 100, HideFullscreen: true}
}

func (a Appearance) normalized() Appearance {
	if a.Mode == "" {
		return defaultAppearance()
	}
	switch a.Mode {
	case "classic", "glass", "float", "mini", "edge":
	default:
		a.Mode = "classic"
	}
	a.Opacity = clampInt(a.Opacity, 0, 100)
	a.Outline = clampInt(a.Outline, 0, 100)
	// Keep the only way back into the HUD visible even on a clear desktop.
	a.Icons = clampInt(a.Icons, 35, 100)
	a.Text = clampInt(a.Text, 0, 100)
	if _, ok := agentNames[a.FirstAgent]; !ok {
		a.FirstAgent = ""
	}
	if a.AgentOrder != "" {
		a.AgentOrder = orderSetting(a.baseOrder())
	}
	if a.HiddenAgents != "" {
		a.HiddenAgents = hiddenSetting(strings.Split(a.HiddenAgents, ","))
	}
	if a.IdleActions != (IdleActions{}) {
		a.IdleActions.normalize()
	}
	return a
}

// Tolerate retired IDs and append new roles when reading older settings.
func (a Appearance) baseOrder() []string {
	order := make([]string, 0, len(catalogOrder))
	for _, id := range strings.Split(a.AgentOrder, ",") {
		if slices.Contains(catalogOrder, id) && !slices.Contains(order, id) {
			order = append(order, id)
		}
	}
	for _, id := range catalogOrder {
		if !slices.Contains(order, id) {
			order = append(order, id)
		}
	}
	return order
}

func orderSetting(order []string) string {
	// Retain the five-role wire format while the new roles have their default suffix.
	if len(order) == len(catalogOrder) && slices.Equal(order[len(AgentOrder):], catalogOrder[len(AgentOrder):]) {
		order = order[:len(AgentOrder)]
	}
	if slices.Equal(order, AgentOrder) {
		return ""
	}
	return strings.Join(order, ",")
}

func hiddenSetting(ids []string) string {
	var hidden []string
	for _, id := range catalogOrder {
		if slices.Contains(ids, id) {
			hidden = append(hidden, id)
		}
	}
	return strings.Join(hidden, ",")
}

// A legacy firstAgent is a pin over the base order. Manual moves commit
// the displayed order and release the pin, so any role can move past it.
func (a Appearance) roleOrder() []string {
	order := a.baseOrder()
	if i := slices.Index(order, a.FirstAgent); i > 0 {
		copy(order[1:i+1], order[:i])
		order[0] = a.FirstAgent
	}
	return order
}

func (a *Appearance) toggleRole(id string) {
	hidden := strings.Split(a.HiddenAgents, ",")
	if i := slices.Index(hidden, id); i >= 0 {
		hidden = slices.Delete(hidden, i, i+1)
	} else {
		hidden = append(hidden, id)
	}
	a.HiddenAgents = hiddenSetting(hidden)
}

// Filter only the capsule. Pending requests may arrive before session status.
func (a Appearance) orderedMarks(marks []AgentMark, approvals []model.Approval) []AgentMark {
	if a.HiddenAgents == "" && a.AgentOrder == "" && a.FirstAgent == "" {
		return marks
	}
	hidden := strings.Split(a.HiddenAgents, ",")
	out := make([]AgentMark, 0, len(marks))
	for _, id := range a.roleOrder() {
		for _, m := range marks {
			if m.Agent != id {
				continue
			}
			if slices.Contains(hidden, id) {
				for _, approval := range approvals {
					if approval.Agent == id {
						m.Status = model.StatusWaitingApproval
						break
					}
				}
				if m.Status != model.StatusWaitingApproval && m.Status != model.StatusError {
					continue
				}
			}
			out = append(out, m)
		}
	}
	return out
}

func (d Dock) compact() bool    { return d.Mode == "mini" || d.Mode == "edge" }
func (d Dock) showStatus() bool { return d.Mode == "classic" && d.Text > 0 }
