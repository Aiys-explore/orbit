package acp

import (
	"encoding/json"
	"strings"

	"orbit/internal/model"
)

func (m *Manager) handleRequest(p *process, method string, params json.RawMessage) (any, *RPCError) {
	switch method {
	case "session/request_permission":
		return m.handlePermission(p, params)
	default:
		return nil, &RPCError{Code: -32601, Message: "Method not found: " + method}
	}
}

func (m *Manager) handlePermission(p *process, params json.RawMessage) (any, *RPCError) {
	var req struct {
		SessionID string `json:"sessionId"`
		ToolCall  struct {
			ToolCallID string          `json:"toolCallId"`
			Title      string          `json:"title"`
			Name       string          `json:"name"`
			Kind       string          `json:"kind"`
			RawInput   json.RawMessage `json:"rawInput"`
		} `json:"toolCall"`
		Options []struct {
			OptionID string `json:"optionId"`
			Name     string `json:"name"`
			Kind     string `json:"kind"`
		} `json:"options"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, &RPCError{Code: -32602, Message: "invalid permission params: " + err.Error()}
	}
	key := m.store.EnsureSession("minimax-code", req.SessionID, "", true)
	options := make([]model.ApprovalOption, 0, len(req.Options))
	for _, o := range req.Options {
		options = append(options, model.ApprovalOption{ID: o.OptionID, Name: o.Name, Kind: o.Kind})
	}
	toolName := req.ToolCall.Name
	if toolName == "" {
		toolName = req.ToolCall.Title
	}
	if toolName == "" {
		toolName = "PermissionRequest"
	}
	a := m.store.AddApproval(model.Approval{
		Agent:       "minimax-code",
		SessionKey:  key,
		SessionID:   req.SessionID,
		RequestID:   req.ToolCall.ToolCallID,
		ToolName:    toolName,
		ToolInput:   req.ToolCall.RawInput,
		Description: req.ToolCall.Title,
		Options:     options,
		Resolvable:  true,
	})
	decision, ok := m.store.WaitApproval(p.ctx, a.ID, 0)
	if !ok {
		return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
	}
	chosen := chooseOption(a.Options, decision)
	if chosen == "" {
		return map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}, nil
	}
	return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": chosen}}, nil
}

func chooseOption(options []model.ApprovalOption, decision string) string {
	for _, o := range options {
		if o.ID == decision {
			return o.ID
		}
	}
	preferAllow := strings.HasPrefix(strings.ToLower(decision), "allow")
	for _, o := range options {
		if preferAllow && strings.HasPrefix(o.Kind, "allow") {
			return o.ID
		}
		if !preferAllow && strings.HasPrefix(o.Kind, "reject") {
			return o.ID
		}
	}
	if len(options) > 0 {
		return options[0].ID
	}
	return ""
}

func extractText(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case map[string]any:
		if s, ok := t["text"].(string); ok {
			return s
		}
	}
	return ""
}
