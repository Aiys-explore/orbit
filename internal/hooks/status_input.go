package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"orbit/internal/model"
)

var errStatusInput = errors.New("无效的状态事件或会话 ID")

// The shim and daemon both accept the six canonical names. Host aliases
// are scoped to their source, so unrelated hooks cannot become approvals.
func statusName(agent, name string) string {
	if slices.Contains(statusEvents, name) {
		return name
	}
	switch agent {
	case "gemini":
		switch name {
		case "BeforeAgent":
			return "UserPromptSubmit"
		case "BeforeTool":
			return "PreToolUse"
		case "AfterTool":
			return "PostToolUse"
		case "AfterAgent":
			return "Stop"
		}
	case "cursor":
		switch name {
		case "sessionStart":
			return "SessionStart"
		case "beforeSubmitPrompt":
			return "UserPromptSubmit"
		case "preToolUse":
			return "PreToolUse"
		case "postToolUse":
			return "PostToolUse"
		case "stop":
			return "Stop"
		case "sessionEnd":
			return "SessionEnd"
		}
	}
	return ""
}

func validStatusID(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	switch strings.ToLower(s) {
	case "unknown", "null", "undefined":
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
			i > 0 && (c == '-' || c == '_') {
			continue
		}
		return false
	}
	return true
}

// Discard unrelated values without constructing a map of prompts, tool
// inputs or credentials. Never echo a malformed JSON fragment in errors.
func parseStatusInput(agent string, data []byte) (model.HookEvent, error) {
	var empty model.HookEvent
	if len(data) > 8<<20 || !json.Valid(data) {
		return empty, errStatusInput
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if first, _ := dec.Token(); first != json.Delim('{') {
		return empty, errStatusInput
	}
	var name, id, conversation string
	var discard json.RawMessage
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return empty, errStatusInput
		}
		switch key {
		case "hook_event_name":
			if name != "" || dec.Decode(&name) != nil || name == "" {
				return empty, errStatusInput
			}
		case "session_id":
			if id != "" || dec.Decode(&id) != nil || !validStatusID(id) {
				return empty, errStatusInput
			}
		case "conversation_id":
			if agent == "cursor" {
				if conversation != "" || dec.Decode(&conversation) != nil || !validStatusID(conversation) {
					return empty, errStatusInput
				}
				continue
			}
			fallthrough
		default:
			if dec.Decode(&discard) != nil {
				return empty, errStatusInput
			}
		}
	}
	if id == "" {
		id = conversation
	}
	name = statusName(agent, name)
	if name == "" || id == "" || conversation != "" && conversation != id {
		return empty, errStatusInput
	}
	return model.HookEvent{Agent: agent, Name: name, SessionID: id}, nil
}
