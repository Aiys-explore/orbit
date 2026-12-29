package store

import "orbit/internal/model"

// A rollout is evidence of a terminal state, not a Stop hook. Never inject
// messages, resolve approvals or invent an assistant reply from this path.
func (s *Store) FinishCodexTurn(before model.Session, at int64, status model.Status) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.sessions[before.Key]
	if x == nil || x.Agent != "codex" || x.Source != "hook" || x.IsInternal() || x.ACPManaged || x.ExternalWait || x.Status != model.StatusWorking || x.LastEvent == "Stop" || x.LastEventAt != before.LastEventAt || x.UpdatedAt != before.UpdatedAt || x.CodexTurnID != before.CodexTurnID || x.LastEvent != before.LastEvent || at <= x.LastEventAt || at < x.UpdatedAt || at > s.now().UnixMilli() || s.hasPendingApprovalLocked(x.Key, "") {
		return false
	}
	var event, detail string
	switch status {
	case model.StatusDone:
		event, detail = "TaskComplete", "本轮已完成"
	case model.StatusError:
		event, detail = "TaskError", "本轮出错，详情请查看 Codex"
	case model.StatusIdle:
		event, detail = "TurnAborted", "本轮已中止"
	default:
		return false
	}
	x.Status = status
	x.LastEvent = event
	x.LastEventAt = at
	x.UpdatedAt = at
	x.CurrentTool = ""
	// UserPromptSubmit caches the prompt here. There is no reply to copy.
	x.LastMessage = ""
	s.appendTimelineLocked(x.Key, model.TimelineEvent{At: at, Kind: model.TimelineStop, Status: string(status), Detail: detail})
	s.changedLocked()
	return true
}
