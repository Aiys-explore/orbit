package hooks

import (
	"encoding/json"
	"errors"
	"strings"

	"orbit/internal/model"
)

// ParseInput converts raw hook stdin JSON into a normalized HookEvent.
func ParseInput(agent string, data []byte) (model.HookEvent, error) {
	if IsExtended(agent) {
		return parseStatusInput(agent, data)
	}
	ev := model.HookEvent{Agent: agent}
	data = []byte(strings.TrimSpace(string(data)))
	if len(data) == 0 {
		return ev, errors.New("empty hook input")
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return ev, err
	}
	ev.Raw = raw
	ev.Name = firstString(raw, "hook_event_name", "hookEventName", "event")
	ev.SessionID = firstString(raw, "session_id", "sessionId", "thread_id", "threadId")
	ev.TurnID = firstString(raw, "turn_id", "turnId")
	ev.CWD = firstString(raw, "cwd", "workspace", "workspaceDir")
	ev.Model = firstString(raw, "model")
	ev.Prompt = firstString(raw, "prompt", "user_prompt", "userPrompt")
	ev.ToolName = firstString(raw, "tool_name", "toolName")
	ev.ToolUseID = firstString(raw, "tool_use_id", "toolUseId", "call_id", "callId")
	ev.LastMessage = firstString(raw, "last_assistant_message", "lastAssistantMessage", "assistant_message")
	ev.Source = firstString(raw, "source")
	if v, ok := raw["tool_input"]; ok {
		if b, err := json.Marshal(v); err == nil {
			ev.ToolInput = b
		}
	} else if v, ok := raw["toolInput"]; ok {
		if b, err := json.Marshal(v); err == nil {
			ev.ToolInput = b
		}
	}
	if ev.Name == "" {
		ev.Name = "Unknown"
	}
	return ev, nil
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}
