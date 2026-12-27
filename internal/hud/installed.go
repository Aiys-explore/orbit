package hud

import (
	"slices"

	"orbit/internal/model"
)

// AgentOrder is the original cast used by demo scenes and legacy settings.
// The finite catalog also includes the status-only integrations.
var catalogOrder = append(slices.Clone(AgentOrder), "gemini", "cursor", "opencode", "copilot", "qwen")

func isMonitor(id string) bool { return slices.Contains(catalogOrder[len(AgentOrder):], id) }

// DesktopAgents includes installed clients without inventing a session. A
// snapshot with no discovery rows (e.g. offline rendering) uses its sessions.
func DesktopAgents(s model.Snapshot) []AgentMark {
	tracked := AggregateAgents(s.Sessions)
	if len(s.Clients) == 0 {
		return tracked
	}
	out := make([]AgentMark, 0, len(s.Clients))
	for _, id := range catalogOrder {
		if !slices.ContainsFunc(s.Clients, func(c model.ClientInfo) bool { return c.Agent == id && c.Installed }) {
			continue
		}
		m := AgentMark{Agent: id, Status: model.StatusIdle}
		for _, v := range tracked {
			if v.Agent == id {
				m = v
				break
			}
		}
		if slices.ContainsFunc(s.Approvals, func(a model.Approval) bool { return a.Agent == id }) {
			m.Status = model.StatusWaitingApproval
		}
		out = append(out, m)
	}
	return out
}
