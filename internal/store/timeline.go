package store

import (
	"encoding/json"
	"strconv"
	"strings"

	"orbit/internal/model"
)

const (
	maxTimelinePerSession = 60
	maxTimelineSnapshot   = 600
)

// appendTimelineLocked records one event on a session's lane. The caller holds
// s.mu. Internal background threads are skipped so they never surface in the
// roadmap view.
func (s *Store) appendTimelineLocked(key string, ev model.TimelineEvent) {
	if key == "" {
		return
	}
	if sess := s.sessions[key]; sess != nil && sess.IsInternal() {
		return
	}
	if ev.At == 0 {
		ev.At = s.now().UnixMilli()
	}
	ev.SessionKey = key
	ev.ID = s.nextTimelineIDLocked()
	list := append(s.timeline[key], &ev)
	if len(list) > maxTimelinePerSession {
		list = list[len(list)-maxTimelinePerSession:]
	}
	s.timeline[key] = list
}

func (s *Store) nextTimelineIDLocked() string {
	s.timelineSeq++
	return "ev-" + strconv.FormatUint(s.timelineSeq, 10)
}

// AppendTimeline records an event from an adapter that does not go through
// Store.ApplyHookEvent (for example the ACP bridge).
func (s *Store) AppendTimeline(sessionKey string, ev model.TimelineEvent) {
	s.mu.Lock()
	s.appendTimelineLocked(sessionKey, ev)
	s.changedLocked()
	s.mu.Unlock()
}

func (s *Store) appendHookTimelineLocked(sess *model.Session, ev model.HookEvent, approvalID string, now int64) {
	if sess == nil || sess.IsInternal() {
		return
	}
	key := sess.Key
	switch ev.Name {
	case "SessionStart":
		s.appendTimelineLocked(key, model.TimelineEvent{Kind: model.TimelineSessionStart, At: now})
	case "UserPromptSubmit":
		if model.IsRuntimeNoticePrompt(ev.Prompt) {
			return
		}
		s.appendTimelineLocked(key, model.TimelineEvent{
			Kind:   model.TimelinePrompt,
			At:     now,
			Detail: model.Truncate(firstLine(ev.Prompt), 80),
		})
	case "PreToolUse":
		s.appendTimelineLocked(key, model.TimelineEvent{
			Kind:   model.TimelineTool,
			At:     now,
			Label:  toolLabel(ev.ToolName),
			Detail: toolPreview(ev.ToolInput),
		})
	case "PostToolUse":
		s.appendTimelineLocked(key, model.TimelineEvent{
			Kind:  model.TimelineToolDone,
			At:    now,
			Label: toolLabel(ev.ToolName),
		})
	case "PermissionRequest":
		s.appendTimelineLocked(key, model.TimelineEvent{
			Kind:   model.TimelineApproval,
			At:     now,
			Label:  toolLabel(ev.ToolName),
			Detail: toolPreview(ev.ToolInput),
			Ref:    approvalID,
		})
	case "Stop":
		s.appendTimelineLocked(key, model.TimelineEvent{
			Kind:   model.TimelineStop,
			At:     now,
			Detail: model.Truncate(firstLine(ev.LastMessage), 80),
		})
	case "SubagentStart", "SubagentStop":
		kind := model.TimelineSubagentStart
		if ev.Name == "SubagentStop" {
			kind = model.TimelineSubagentStop
		}
		s.appendTimelineLocked(key, model.TimelineEvent{
			Kind:  kind,
			At:    now,
			Label: subagentLabel(ev),
		})
	case "SessionEnd":
		s.appendTimelineLocked(key, model.TimelineEvent{Kind: model.TimelineSessionEnd, At: now})
	case "PreCompact", "PostCompact":
		s.appendTimelineLocked(key, model.TimelineEvent{Kind: model.TimelineCompact, At: now, Label: ev.Name})
	}
}

func toolLabel(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "工具"
	}
	return name
}

// toolPreview pulls one short, human-meaningful field out of a tool input so
// the timeline can show "Bash · go test" without keeping the full payload.
func toolPreview(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	for _, k := range []string{"command", "cmd", "file_path", "path", "pattern", "query", "url", "description", "prompt"} {
		if v, ok := m[k].(string); ok {
			v = strings.Join(strings.Fields(v), " ")
			if v != "" {
				return model.Truncate(v, 80)
			}
		}
	}
	return ""
}

func subagentLabel(ev model.HookEvent) string {
	for _, k := range []string{"agent_type", "subagent_type", "agent_name", "agent_id"} {
		if v, ok := ev.Raw[k].(string); ok && strings.TrimSpace(v) != "" {
			return model.Truncate(strings.TrimSpace(v), 40)
		}
	}
	return "子任务"
}

func timelineKindForHook(name string) string {
	switch name {
	case "SessionStart":
		return model.TimelineSessionStart
	case "UserPromptSubmit":
		return model.TimelinePrompt
	case "PreToolUse":
		return model.TimelineTool
	case "PostToolUse":
		return model.TimelineToolDone
	case "PermissionRequest":
		return model.TimelineApproval
	case "Stop":
		return model.TimelineStop
	case "SubagentStart":
		return model.TimelineSubagentStart
	case "SubagentStop":
		return model.TimelineSubagentStop
	case "SessionEnd":
		return model.TimelineSessionEnd
	case "PreCompact", "PostCompact":
		return model.TimelineCompact
	default:
		return ""
	}
}

// loadTimeline restores persisted history and seeds one point for sessions
// saved before the timeline existed, using their real last event. Legacy
// prompt events persisted for runtime notices are dropped; the return value
// reports whether anything was removed so the caller can persist the cleanup.
func (s *Store) loadTimeline(saved map[string][]*model.TimelineEvent) bool {
	changed := false
	s.timeline = map[string][]*model.TimelineEvent{}
	for key, list := range saved {
		sess := s.sessions[key]
		if sess == nil || sess.IsInternal() {
			continue
		}
		out := make([]*model.TimelineEvent, 0, len(list))
		for _, ev := range list {
			if ev == nil || ev.At <= 0 {
				continue
			}
			if ev.Kind == model.TimelinePrompt && model.IsRuntimeNoticeFragment(ev.Detail) {
				changed = true
				continue
			}
			ev.SessionKey = key
			if n, err := strconv.ParseUint(strings.TrimPrefix(ev.ID, "ev-"), 10, 64); err == nil &&
				strings.HasPrefix(ev.ID, "ev-") && n > s.timelineSeq {
				s.timelineSeq = n
			}
			out = append(out, ev)
		}
		if len(out) > maxTimelinePerSession {
			out = out[len(out)-maxTimelinePerSession:]
		}
		if len(out) > 0 {
			s.timeline[key] = out
		}
	}
	for key, sess := range s.sessions {
		if sess == nil || sess.IsInternal() || len(s.timeline[key]) > 0 {
			continue
		}
		kind := timelineKindForHook(sess.LastEvent)
		if kind == "" || sess.LastEventAt <= 0 {
			continue
		}
		s.timelineSeq++
		s.timeline[key] = []*model.TimelineEvent{{
			ID:         "ev-" + strconv.FormatUint(s.timelineSeq, 10),
			SessionKey: key,
			Kind:       kind,
			At:         sess.LastEventAt,
		}}
	}
	return changed
}
