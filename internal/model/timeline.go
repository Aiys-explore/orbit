package model

// Timeline event kinds recorded on a session's roadmap lane.
const (
	TimelinePrompt        = "prompt"
	TimelineTool          = "tool"
	TimelineToolDone      = "tool_done"
	TimelineApproval      = "approval"
	TimelineApprovalDone  = "approval_resolved"
	TimelineStop          = "stop"
	TimelineSubagentStart = "subagent_start"
	TimelineSubagentStop  = "subagent_stop"
	TimelineSessionStart  = "session_start"
	TimelineSessionEnd    = "session_end"
	TimelineCompact       = "compact"
)

// TimelineEvent is one recorded step on a session's roadmap lane. Orbit keeps
// a bounded history per session from hook events and approval decisions; the
// panel turns it into a per-session timeline.
type TimelineEvent struct {
	ID         string `json:"id"`
	SessionKey string `json:"sessionKey"`
	Kind       string `json:"kind"`
	At         int64  `json:"at"`
	Label      string `json:"label,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Status     string `json:"status,omitempty"`
	Ref        string `json:"ref,omitempty"`
}
