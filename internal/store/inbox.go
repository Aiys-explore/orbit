package store

// NotifyViews refreshes observers after a volatile server-side pairing
// change. There is no persistent state change and no need to write to disk.
func (s *Store) NotifyViews() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.notifyLocked()
}

// ReadInbox selects and settles the oldest unread mailbox rows as one store
// operation. This shares the delivery state with get_replies, so concurrent
// readers cannot both take the same reply. No other delivery path is consumed.
func (s *Store) ReadInbox(key string, limit int) []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireQueuedAgentMessagesLocked(s.now().UnixMilli())
	rows := make([]map[string]any, 0)
	for _, m := range s.messages {
		if len(rows) >= limit {
			break
		}
		if m == nil || m.SessionKey != key || m.Status != "queued" || m.Delivery != "mcp-inbox" {
			continue
		}
		row := map[string]any{"id": m.ID, "text": m.Text, "from": m.From, "sentAtMs": m.CreatedAt, "expectReply": false}
		for i := len(s.agentMsgs) - 1; i >= 0; i-- {
			a := s.agentMsgs[i]
			if a != nil && a.DeliveryMessageID == m.ID && a.ToKey == key {
				row["id"], row["text"], row["from"], row["expectReply"] = a.ID, a.Text, a.FromKey, a.Asked
				if a.ReplyTo != "" {
					row["replyTo"] = a.ReplyTo
				}
				break
			}
		}
		m.Status = "delivered"
		m.DeliveredAt = s.now().UnixMilli()
		s.applyDeliveryLocked(m.ID, m.Status, "")
		rows = append(rows, row)
	}
	if len(rows) > 0 {
		s.changedLocked()
	}
	return rows
}
