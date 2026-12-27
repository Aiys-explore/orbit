package store

import (
	"sort"

	"orbit/internal/model"
)

// UpdateSession lets adapters adjust session fields.
func (s *Store) UpdateSession(key string, fn func(*model.Session)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[key]
	if sess == nil {
		return
	}
	fn(sess)
	sess.UpdatedAt = s.now().UnixMilli()
	s.changedLocked()
}

// ClearHookPIDs drops the in-memory process chain used for MCP caller
// attribution without changing the session's activity timestamp.
func (s *Store) ClearHookPIDs(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[key]
	if sess == nil || len(sess.HookPIDs) == 0 {
		return
	}
	sess.HookPIDs = nil
	s.changedLocked()
}

// GetSession returns a copy of one session.
func (s *Store) GetSession(key string) (model.Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[key]
	if !ok || sess == nil {
		return model.Session{}, false
	}
	return *sess, true
}

// HasPendingApproval reports whether a session has an active approval.
func (s *Store) HasPendingApproval(sessionKey string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.approvals {
		if a.SessionKey == sessionKey && a.Status == "pending" {
			return true
		}
	}
	return false
}

// IsACPManaged reports whether the session is owned by the ACP bridge.
func (s *Store) IsACPManaged(agent, sid string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[agent+":"+sid]
	return sess != nil && sess.ACPManaged
}

// EnsureSession creates an ACP-managed session entry.
func (s *Store) EnsureSession(agent, sid, title string, acpManaged bool) string {
	key := agent + ":" + sid
	now := s.now().UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[key]
	if sess == nil {
		sess = &model.Session{Key: key, Agent: agent, SessionID: sid}
		s.sessions[key] = sess
		s.appendTimelineLocked(key, model.TimelineEvent{Kind: model.TimelineSessionStart, At: now})
	}
	if title != "" {
		sess.Title = title
		sess.AppTitle = title
	}
	sess.ACPManaged = acpManaged
	sess.Source = "acp"
	if sess.Status == "" {
		sess.Status = model.StatusIdle
	}
	sess.UpdatedAt = now
	sess.LastEventAt = now
	s.changedLocked()
	return key
}

// hiddenAgentSet returns the agents that are listed in clients as not
// installed on this machine. A nil or empty clients slice disables filtering
// so callers that only need raw store state keep seeing every session.
func hiddenAgentSet(clients []model.ClientInfo) map[string]bool {
	if len(clients) == 0 {
		return nil
	}
	hidden := make(map[string]bool, len(clients))
	for _, c := range clients {
		if !c.Installed {
			hidden[c.Agent] = true
		}
	}
	return hidden
}

// Snapshot returns a UI-ready copy of the state. Sessions, pending approvals,
// turns and timeline events of agents whose client row reports Installed=false
// are left out so an uninstalled Agent disappears from the HUD and panel while
// its stored history stays intact in state.json.
func (s *Store) Snapshot(clients []model.ClientInfo, acp model.ACPStatus) model.Snapshot {
	return s.snapshot(clients, acp, true)
}

// HUDSnapshot keeps the notification feeds but skips history used only by the workbench.
func (s *Store) HUDSnapshot(clients []model.ClientInfo) model.Snapshot {
	return s.snapshot(clients, model.ACPStatus{}, false)
}

func (s *Store) snapshot(clients []model.ClientInfo, acp model.ACPStatus, includeHistory bool) model.Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	hidden := hiddenAgentSet(clients)
	snap := model.Snapshot{
		Now:      s.now().UnixMilli(),
		Clients:  clients,
		ACP:      acp,
		Sessions: make([]model.Session, 0, len(s.sessions)),
	}
	s.expireQueuedAgentMessagesLocked(snap.Now)
	for _, sess := range s.sessions {
		if sess == nil || sess.IsInternal() || hidden[sess.Agent] {
			continue
		}
		snap.Sessions = append(snap.Sessions, *sess)
	}
	sort.Slice(snap.Sessions, func(i, j int) bool {
		if snap.Sessions[i].UpdatedAt == snap.Sessions[j].UpdatedAt {
			return snap.Sessions[i].Key < snap.Sessions[j].Key
		}
		return snap.Sessions[i].UpdatedAt > snap.Sessions[j].UpdatedAt
	})
	for _, a := range s.approvals {
		if a.Status == "pending" && !hidden[a.Agent] {
			snap.Approvals = append(snap.Approvals, *a)
		}
	}
	sort.Slice(snap.Approvals, func(i, j int) bool {
		if snap.Approvals[i].CreatedAt == snap.Approvals[j].CreatedAt {
			return snap.Approvals[i].ID < snap.Approvals[j].ID
		}
		return snap.Approvals[i].CreatedAt < snap.Approvals[j].CreatedAt
	})
	// Keep outstanding mail visible even after a burst fills the recent feed.
	var pending map[string]int
	for i := len(s.messages) - 1; i >= 0; i-- {
		m := s.messages[i]
		if len(snap.Messages) < 100 {
			snap.Messages = append(snap.Messages, *m)
		}
		if m.Status == "queued" && m.Delivery == "mcp-inbox" {
			if pending == nil {
				pending = make(map[string]int)
			}
			pending[m.SessionKey]++
		}
	}
	if pending != nil {
		for i := range snap.Sessions {
			snap.Sessions[i].InboxPending = pending[snap.Sessions[i].Key]
		}
	}
	// Newest cross-agent threads first, capped. Replies live on their parent
	// and are skipped here so the UI shows each exchange once.
	for i := len(s.agentMsgs) - 1; i >= 0 && len(snap.AgentMessages) < 60; i-- {
		m := s.agentMsgs[i]
		if m == nil || m.ReplyTo != "" {
			continue
		}
		snap.AgentMessages = append(snap.AgentMessages, cloneAgentMessage(m))
	}
	if clients == nil {
		snap.Clients = []model.ClientInfo{}
	}
	if snap.Approvals == nil {
		snap.Approvals = []model.Approval{}
	}
	if snap.Messages == nil {
		snap.Messages = []model.Message{}
	}
	if snap.AgentMessages == nil {
		snap.AgentMessages = []model.AgentMessage{}
	}
	if includeHistory {
		snap.AgentReplies = s.snapshotAgentRepliesLocked()
		snap.Turns = s.snapshotTurnsLocked(hidden)
		snap.TurnsRev = s.turnsRev
		snap.Timeline = s.snapshotTimelineLocked(hidden)
	}
	return snap
}

// snapshotTimelineLocked returns timeline events for visible sessions ordered
// oldest to newest, capped so SSE snapshots stay small.
func (s *Store) snapshotTimelineLocked(hidden map[string]bool) []model.TimelineEvent {
	keys := make([]string, 0, len(s.sessions))
	for key, sess := range s.sessions {
		if sess != nil && !sess.IsInternal() && !hidden[sess.Agent] {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	out := make([]model.TimelineEvent, 0)
	for _, key := range keys {
		for _, ev := range s.timeline[key] {
			if ev != nil {
				out = append(out, *ev)
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At < out[j].At })
	if len(out) > maxTimelineSnapshot {
		out = out[len(out)-maxTimelineSnapshot:]
	}
	if out == nil {
		out = []model.TimelineEvent{}
	}
	return out
}
