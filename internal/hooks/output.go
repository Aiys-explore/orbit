package hooks

import (
	"encoding/json"
	"strings"
)

// PermissionResponse builds the hook response for a PermissionRequest decision.
// An empty decision means abstain: the agent's own approval UI handles it.
func PermissionResponse(agent, decision, message string) []byte {
	if decision == "" || IsExtended(agent) {
		return []byte("{}")
	}
	behavior := "deny"
	if strings.HasPrefix(strings.ToLower(decision), "allow") {
		behavior = "allow"
	}
	body := map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName": "PermissionRequest",
			"decision": map[string]any{
				"behavior": behavior,
			},
		},
	}
	if behavior == "deny" {
		if message == "" {
			message = "Denied in Orbit"
		}
		body["hookSpecificOutput"].(map[string]any)["decision"].(map[string]any)["message"] = message
	}
	out, _ := json.Marshal(body)
	return out
}

// StopContinuationResponse asks the agent to continue the turn with a message.
func StopContinuationResponse(text string) []byte {
	body := map[string]any{
		"decision": "block",
		"reason":   text,
	}
	out, _ := json.Marshal(body)
	return out
}

// EmptyResponse is the neutral hook output.
func EmptyResponse() []byte {
	return []byte("{}")
}
