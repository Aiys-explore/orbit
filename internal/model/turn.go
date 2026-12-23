package model

// Turn roles for one message in a user <-> agent conversation.
const (
	TurnRoleUser      = "user"
	TurnRoleAssistant = "assistant"
)

// Turn is one user or assistant message recorded for a session. Orbit keeps a
// bounded, redacted-at-the-tail history (no tool payloads) so the workbench can
// show the actual conversation instead of only the latest session summary.
type Turn struct {
	ID         string `json:"id"`
	SessionKey string `json:"sessionKey"`
	Role       string `json:"role"`
	Text       string `json:"text"`
	At         int64  `json:"at"`
	// Truncated is set on compact snapshot previews when Text was shortened.
	// Full text is available from GET /api/sessions/turns.
	Truncated bool `json:"truncated,omitempty"`
}
