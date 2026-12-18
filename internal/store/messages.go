package store

import "orbit/internal/model"

// FailQueuedMessages marks still-queued messages for a session as failed.
func (s *Store) FailQueuedMessages(sessionKey, delivery, errText string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, m := range s.messages {
		if m.SessionKey == sessionKey && m.Status == "queued" {
			m.Status = "failed"
			m.Delivery = delivery
			m.Error = errText
			s.applyDeliveryLocked(m.ID, "failed", errText)
			changed = true
		}
	}
	if changed {
		s.changedLocked()
	}
}

// AddMessage queues a message for a session.
func (s *Store) AddMessage(m model.Message) model.Message {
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
	cp := m
	s.messages = append(s.messages, &cp)
	if len(s.messages) > 500 {
		s.messages = s.messages[len(s.messages)-500:]
	}
	s.changedLocked()
	s.mu.Unlock()
	return cp
}

// ClaimMessage picks the oldest queued message for a session and marks it delivering.
func (s *Store) ClaimMessage(agent, sessionKey string) (model.Message, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.messages {
		if m.Status == "queued" && m.Agent == agent && m.SessionKey == sessionKey {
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
