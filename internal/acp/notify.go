package acp

import (
	"encoding/json"
	"strings"

	"orbit/internal/model"
)

func (m *Manager) handleNotification(p *process, method string, params json.RawMessage) {
	if method != "session/update" {
		return
	}
	var note struct {
		SessionID string         `json:"sessionId"`
		Update    map[string]any `json:"update"`
	}
	if json.Unmarshal(params, &note) != nil || note.SessionID == "" {
		return
	}
	m.mu.Lock()
	s := m.sessions[note.SessionID]
	m.mu.Unlock()
	if s == nil {
		return
	}
	kind, _ := note.Update["sessionUpdate"].(string)
	switch kind {
	case "agent_message_chunk":
		if text := extractText(note.Update["content"]); text != "" {
			s.mu.Lock()
			s.text += text
			if len(s.text) > 8000 {
				s.text = s.text[len(s.text)-8000:]
			}
			full := s.text
			s.mu.Unlock()
			m.store.UpdateSession(s.key, func(sess *model.Session) {
				if sess.Status != model.StatusWaitingApproval {
					sess.Status = model.StatusWorking
				}
				sess.LastMessage = model.Truncate(full, 1200)
			})
		}
	case "tool_call":
		title, _ := note.Update["title"].(string)
		m.store.UpdateSession(s.key, func(sess *model.Session) {
			if sess.Status != model.StatusWaitingApproval {
				sess.Status = model.StatusWorking
			}
			sess.CurrentTool = title
			sess.LastEvent = "acp:tool_call"
		})
		m.store.AppendTimeline(s.key, model.TimelineEvent{
			Kind:  model.TimelineTool,
			Label: acpToolLabel(title),
		})
	case "tool_call_update":
		status, _ := note.Update["status"].(string)
		title, _ := note.Update["title"].(string)
		m.store.UpdateSession(s.key, func(sess *model.Session) {
			if status == "completed" || status == "failed" {
				sess.CurrentTool = ""
			} else if title != "" {
				sess.CurrentTool = title
			}
		})
		if status == "completed" || status == "failed" {
			m.store.AppendTimeline(s.key, model.TimelineEvent{
				Kind:   model.TimelineToolDone,
				Label:  acpToolLabel(title),
				Status: status,
			})
		}
	case "plan":
		m.store.UpdateSession(s.key, func(sess *model.Session) {
			if sess.Status != model.StatusWaitingApproval {
				sess.Status = model.StatusWorking
			}
			sess.LastEvent = "acp:plan"
		})
	}
}

func acpToolLabel(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return "工具"
	}
	return model.Truncate(title, 40)
}
