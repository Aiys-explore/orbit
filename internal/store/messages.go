package store

import "orbit/internal/model"

// FailPendingMessages marks still-queued and in-flight ("delivering") messages
// for a session as failed. Queued messages were never sent; delivering
// messages may or may not have reached the agent, so they keep distinct error
// text and must not be retried automatically.
func (s *Store) FailPendingMessages(sessionKey, delivery, queuedErr, deliveringErr string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, m := range s.messages {
		if m == nil || m.SessionKey != sessionKey {
			continue
		}
		var errText string
		switch m.Status {
		case "queued":
			errText = queuedErr
		case "delivering":
			errText = deliveringErr
		default:
			continue
		}
		m.Status = "failed"
		if delivery != "" {
			m.Delivery = delivery
		}
		m.Error = errText
		s.applyDeliveryLocked(m.ID, "failed", errText)
		changed = true
	}
	if changed {
		s.changedLocked()
	}
}

// FailQueuedMessage marks a still-queued message as failed. It deliberately
// leaves cancelled or other terminal messages untouched so an enqueue error
// cannot overwrite the outcome of a concurrent get_replies cancellation.
func (s *Store) FailQueuedMessage(id, delivery, errText string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.messages {
		if m == nil || m.ID != id {
			continue
		}
		if m.Status != "queued" {
			return false
		}
		m.Status = "failed"
		if delivery != "" {
			m.Delivery = delivery
		}
		m.Error = errText
		s.applyDeliveryLocked(m.ID, "failed", errText)
		s.changedLocked()
		return true
	}
	return false
}

// AddMessage queues a message for a session.
func (s *Store) AddMessage(m model.Message) model.Message {
	out, _ := s.enqueueMessage(m, nil)
	return out
}

// DispatchMessage reserves a free session against the revision shown in a
// handoff preview. Normal chat messages may still queue behind a busy turn.
func (s *Store) DispatchMessage(m model.Message, revision int64) (model.Message, bool) {
	return s.enqueueMessage(m, &revision)
}

func (s *Store) enqueueMessage(m model.Message, revision *int64) (model.Message, bool) {
	if m.ID == "" {
		m.ID = NewID("msg")
	}
	if m.CreatedAt == 0 {
		m.CreatedAt = s.now().UnixMilli()
	}
	if m.From == "" {
		m.From = "user"
	}
	if m.Status == "" {
		m.Status = "queued"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if revision != nil {
		x := s.sessions[m.SessionKey]
		if x == nil || x.IsInternal() || x.Agent != m.Agent || x.SessionID != m.SessionID || x.UpdatedAt != *revision || x.ExternalWait || (x.Status != model.StatusIdle && x.Status != model.StatusDone) || s.hasPendingApprovalLocked(m.SessionKey, "") {
			return model.Message{}, false
		}
		for _, old := range s.messages {
			if old.SessionKey == m.SessionKey && (old.Status == "queued" || old.Status == "delivering") {
				return model.Message{}, false
			}
		}
	}
	s.appendMessageLocked(m)
	s.changedLocked()
	// A waiting reader may already be updating the stored copy. Return the original enqueue snapshot.
	return m, true
}

func (s *Store) appendMessageLocked(m model.Message) {
	s.messages = append(s.messages, &m)
	if len(s.messages) > 500 {
		drop := len(s.messages) - 500
		for _, old := range s.messages[:drop] {
			if old != nil {
				delete(s.claimedUserMsg, old.ID)
			}
		}
		clear(s.messages[:drop])
		s.messages = s.messages[drop:]
	}
}

// ClaimMessage picks the oldest queued message for a session and marks it delivering.
func (s *Store) ClaimMessage(agent, sessionKey string) (model.Message, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireQueuedAgentMessagesLocked(s.now().UnixMilli())
	for _, m := range s.messages {
		if m != nil && m.Status == "queued" && m.Delivery != "mcp-inbox" && m.Agent == agent && m.SessionKey == sessionKey {
			m.Status = "delivering"
			s.applyDeliveryLocked(m.ID, "delivering", "")
			cp := *m
			s.changedLocked()
			return cp, true
		}
	}
	return model.Message{}, false
}

// MarkMessage updates delivery status.
func (s *Store) MarkMessage(id, status, delivery, errText string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.messages {
		if m.ID != id {
			continue
		}
		m.Status = status
		if delivery != "" {
			m.Delivery = delivery
		}
		m.Error = errText
		if status == "delivered" {
			m.DeliveredAt = s.now().UnixMilli()
		}
		s.applyDeliveryLocked(id, status, errText)
		s.changedLocked()
		return
	}
}
