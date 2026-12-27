package store

import (
	"strings"

	"orbit/internal/model"
)

// AgentReplyKeepMs is how long a reply stays readable through get_replies
// after it arrived.
const AgentReplyKeepMs int64 = 60 * 60 * 1000

// AgentQueuedTTLMs is how long a queued cross-agent delivery may wait before
// Orbit marks it expired instead of injecting a stale message.
const AgentQueuedTTLMs int64 = 60 * 60 * 1000

// AgentIdempotencyWindowMs is how long send_message remembers an
// idempotency_key and returns the original result on retry.
const AgentIdempotencyWindowMs int64 = 24 * 60 * 60 * 1000

const maxAgentMessages = 1000

const expiredQueuedAgentReason = "消息排队超过 1 小时未投递，已过期"

func cloneAgentMessage(m *model.AgentMessage) model.AgentMessage {
	cp := *m
	if len(m.Replies) > 0 {
		cp.Replies = append([]model.AgentReply(nil), m.Replies...)
	}
	return cp
}

// Sessions returns copies of every known session.
func (s *Store) Sessions() []model.Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Session, 0, len(s.sessions))
	for _, sess := range s.sessions {
		if sess == nil || sess.IsInternal() {
			continue
		}
		cp := *sess
		if len(sess.HookPIDs) > 0 {
			cp.HookPIDs = append([]int(nil), sess.HookPIDs...)
		}
		out = append(out, cp)
	}
	return out
}

// EnsureAgentSession returns the session with the given agent and session id,
// creating an idle MCP-sourced entry when Orbit has not seen it through hooks.
func (s *Store) EnsureAgentSession(agent, sid string) model.Session {
	key := agent + ":" + sid
	now := s.now().UnixMilli()
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[key]
	if sess == nil {
		sess = &model.Session{
			Key:       key,
			Agent:     agent,
			SessionID: sid,
			Status:    model.StatusIdle,
			Source:    "mcp",
			UpdatedAt: now,
		}
		s.sessions[key] = sess
		s.changedLocked()
	}
	cp := *sess
	if len(sess.HookPIDs) > 0 {
		cp.HookPIDs = append([]int(nil), sess.HookPIDs...)
	}
	return cp
}

// AddAgentMessage records a cross-agent message.
func (s *Store) AddAgentMessage(m model.AgentMessage) model.AgentMessage {
	return s.addAgentMessage(m, nil)
}

// QueueAgentMessage publishes the thread and carrier together. A waiter or
// a restarted store must never see just one half of an accepted send.
func (s *Store) QueueAgentMessage(m model.AgentMessage, dm model.Message) model.AgentMessage {
	if dm.ID == "" {
		dm.ID = NewID("msg")
	}
	m.DeliveryMessageID = dm.ID
	return s.addAgentMessage(m, &dm)
}

func (s *Store) addAgentMessage(m model.AgentMessage, dm *model.Message) model.AgentMessage {
	if m.ID == "" {
		m.ID = NewID("am")
	}
	if m.SentAtMs == 0 {
		m.SentAtMs = s.now().UnixMilli()
	}
	if m.State == "" {
		m.State = "queued"
	}
	s.mu.Lock()
	s.appendAgentMessageLocked(m, dm)
	s.changedLocked()
	s.mu.Unlock()
	return m
}

func (s *Store) appendAgentMessageLocked(m model.AgentMessage, dm *model.Message) {
	cp := cloneAgentMessage(&m)
	s.agentMsgs = append(s.agentMsgs, &cp)
	if len(s.agentMsgs) > maxAgentMessages {
		s.agentMsgs = s.agentMsgs[len(s.agentMsgs)-maxAgentMessages:]
	}
	if dm != nil && dm.ID != "" {
		carrier := *dm
		if carrier.Status == "" {
			carrier.Status = "queued"
		}
		if carrier.CreatedAt == 0 {
			carrier.CreatedAt = s.now().UnixMilli()
		}
		s.appendMessageLocked(carrier)
	}
}

// GetAgentMessage returns a copy of one cross-agent message.
func (s *Store) GetAgentMessage(id string) (model.AgentMessage, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.agentMsgs {
		if m != nil && m.ID == id {
			return cloneAgentMessage(m), true
		}
	}
	return model.AgentMessage{}, false
}

// RecordAgentReply stores a reply, attaches it to its parent message and,
// when dm.ID is set, queues the delivery message in the same atomic change.
func (s *Store) RecordAgentReply(parentID string, reply model.AgentReply, replyMsg model.AgentMessage, dm *model.Message) (model.AgentMessage, bool) {
	now := s.now().UnixMilli()
	if reply.ID == "" {
		reply.ID = replyMsg.ID
	}
	if reply.MessageID == "" {
		reply.MessageID = parentID
	}
	if reply.SentAtMs == 0 {
		reply.SentAtMs = now
	}
	if replyMsg.ID == "" {
		replyMsg.ID = reply.ID
	}
	if replyMsg.SentAtMs == 0 {
		replyMsg.SentAtMs = now
	}
	if replyMsg.State == "" {
		replyMsg.State = "queued"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var parent *model.AgentMessage
	for _, m := range s.agentMsgs {
		if m != nil && m.ID == parentID {
			parent = m
			break
		}
	}
	if parent == nil {
		return model.AgentMessage{}, false
	}
	parent.Replies = append(parent.Replies, reply)
	parent.Replied = true
	s.appendAgentMessageLocked(replyMsg, dm)
	s.changedLocked()
	return cloneAgentMessage(parent), true
}

// MarkAgentReplyPending marks replies carried by deliveryMsgID as being
// handed to a client queue, so get_replies does not hand them out a second
// time while that hand-off is in flight.
func (s *Store) MarkAgentReplyPending(deliveryMsgID string) {
	if deliveryMsgID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := false
	for _, m := range s.agentMsgs {
		if m == nil {
			continue
		}
		for i := range m.Replies {
			r := &m.Replies[i]
			if r.DeliveryMessageID == deliveryMsgID && !r.AutoDelivered && !r.Read && !r.AutoPending {
				r.AutoPending = true
				changed = true
			}
		}
	}
	if changed {
		s.changedLocked()
	}
}

// BeginDelivery atomically turns a still-queued delivery message into
// "delivering" before handing it to ACP or codex queue. It returns false when
// get_replies already consumed and cancelled the delivery, so the caller does
// not inject it a second time.
func (s *Store) BeginDelivery(deliveryMsgID, delivery string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireQueuedAgentMessagesLocked(s.now().UnixMilli())
	for _, m := range s.messages {
		if m == nil || m.ID != deliveryMsgID || m.Status != "queued" || m.Delivery == "mcp-inbox" {
			continue
		}
		m.Status = "delivering"
		if delivery != "" {
			m.Delivery = delivery
		}
		s.applyDeliveryLocked(deliveryMsgID, "delivering", "")
		s.changedLocked()
		return true
	}
	return false
}

// applyDeliveryLocked mirrors a delivery message status onto agent messages
// and their attached replies. The caller holds s.mu.
func (s *Store) applyDeliveryLocked(deliveryMsgID, status, errText string) bool {
	if deliveryMsgID == "" {
		return false
	}
	changed := false
	for _, m := range s.agentMsgs {
		if m == nil {
			continue
		}
		if m.DeliveryMessageID == deliveryMsgID {
			switch status {
			case "delivered":
				m.State = "delivered"
				m.Reason = ""
				changed = true
			case "failed":
				m.State = "failed"
				m.Reason = errText
				changed = true
			case "cancelled":
				m.State = "cancelled"
				changed = true
			case "delivering":
				if m.State == "" || m.State == "queued" {
					m.State = "delivering"
					changed = true
				}
			}
		}
		for i := range m.Replies {
			r := &m.Replies[i]
			if r.DeliveryMessageID != deliveryMsgID {
				continue
			}
			switch status {
			case "delivering":
				if !r.AutoDelivered && !r.Read && !r.AutoPending {
					r.AutoPending = true
					changed = true
				}
			case "delivered":
				if !r.AutoDelivered || r.AutoPending {
					r.AutoDelivered = true
					r.AutoPending = false
					changed = true
				}
			case "failed", "cancelled":
				if r.AutoPending || r.AutoDelivered {
					r.AutoPending = false
					r.AutoDelivered = false
					changed = true
				}
			}
		}
	}
	return changed
}

// DeliveryStatus returns the current status of a queued delivery message.
func (s *Store) DeliveryStatus(id string) string {
	if id == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.messages {
		if m.ID == id {
			return m.Status
		}
	}
	return ""
}

// CancelAgentDelivery cancels a delivery message that is still queued, used
// when the reply has already been handed to its sender through get_replies.
func (s *Store) CancelAgentDelivery(deliveryMsgID string) bool {
	if deliveryMsgID == "" {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.messages {
		if m.ID != deliveryMsgID || m.Status != "queued" {
			continue
		}
		m.Status = "cancelled"
		m.Delivery = "get_replies"
		m.Error = "已在 get_replies 中读取"
		s.applyDeliveryLocked(deliveryMsgID, "cancelled", m.Error)
		s.changedLocked()
		return true
	}
	return false
}

// MarkAgentRepliesRead retains the single-thread API for callers which
// explicitly allow an already read reply.
func (s *Store) MarkAgentRepliesRead(parentID string, replyIDs []string) (marked, blocked bool) {
	return s.ClaimAgentReplies(map[string][]string{parentID: replyIDs}, true)
}

// ClaimAgentReplies validates a complete get_replies response before changing
// any rows. If another reader or delivery won, the caller can safely rebuild
// the whole response without losing the uncontested replies in that batch.
func (s *Store) ClaimAgentReplies(given map[string][]string, replay bool) (marked, blocked bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	type claim struct {
		reply *model.AgentReply
		dm    *model.Message
	}
	var claims []claim
	remaining := 0
	for _, ids := range given {
		remaining += len(ids)
	}
	for _, m := range s.agentMsgs {
		if m == nil || len(given[m.ID]) == 0 {
			continue
		}
		want := make(map[string]bool, len(given[m.ID]))
		for _, id := range given[m.ID] {
			want[id] = true
		}
		for i := range m.Replies {
			r := &m.Replies[i]
			if !want[r.ID] {
				continue
			}
			delete(want, r.ID)
			remaining--
			if r.AutoDelivered || r.AutoPending || (r.Read && !replay) {
				return false, true
			}
			var dm *model.Message
			if r.DeliveryMessageID != "" {
				for _, candidate := range s.messages {
					if candidate != nil && candidate.ID == r.DeliveryMessageID {
						dm = candidate
						break
					}
				}
			}
			if dm != nil && (dm.Status == "delivering" || dm.Status == "delivered") {
				return false, true
			}
			if !r.Read {
				claims = append(claims, claim{r, dm})
			}
		}
	}
	if remaining != 0 {
		return false, true // pruned while building the response
	}
	for _, c := range claims {
		c.reply.Read = true
		if dm := c.dm; dm != nil && dm.Status == "queued" {
			dm.Status = "cancelled"
			dm.Delivery = "get_replies"
			dm.Error = "已在 get_replies 中读取"
			s.applyDeliveryLocked(dm.ID, "cancelled", dm.Error)
		}
	}
	if len(claims) > 0 {
		s.changedLocked()
	}
	return len(claims) > 0, false
}

// PruneAgentReplies drops kept replies older than the keep window.
func (s *Store) PruneAgentReplies(now int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	cutoff := now - AgentReplyKeepMs
	changed := false
	for _, m := range s.agentMsgs {
		if m == nil || len(m.Replies) == 0 {
			continue
		}
		kept := m.Replies[:0]
		for _, r := range m.Replies {
			if r.SentAtMs >= cutoff {
				kept = append(kept, r)
			} else {
				changed = true
			}
		}
		m.Replies = kept
	}
	if changed {
		s.changedLocked()
	}
	return changed
}

// AgentMessagesBySender returns copies of the messages sent from fromKey.
func (s *Store) AgentMessagesBySender(fromKey string) []model.AgentMessage {
	msgs, _ := s.AgentReplyFeed(fromKey, false)
	return msgs
}

// AgentReplyFeed snapshots a sender's threads and, for cursor reads, the
// append positions of incoming replies. Random IDs cannot order two replies
// written in the same millisecond, including replies on different parents.
func (s *Store) AgentReplyFeed(fromKey string, cursorMode bool) ([]model.AgentMessage, map[string]int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.AgentMessage, 0)
	var positions map[string]int
	if cursorMode {
		positions = make(map[string]int)
	}
	for _, m := range s.agentMsgs {
		if m == nil || m.FromKey != fromKey {
			continue
		}
		out = append(out, cloneAgentMessage(m))
		if cursorMode {
			// Legacy records may have embedded replies only.
			for _, r := range m.Replies {
				positions[r.ID] = len(positions) + 1
			}
		}
	}
	if cursorMode {
		base := len(positions)
		for i, m := range s.agentMsgs {
			if m != nil && m.ReplyTo != "" && positions[m.ID] != 0 {
				positions[m.ID] = base + i + 1
			}
		}
	}
	return out, positions
}

// AgentMessageByIdempotency returns the original send_message record for a
// caller and idempotency key inside the deduplication window.
func (s *Store) AgentMessageByIdempotency(fromKey, key string, now, windowMs int64) (model.AgentMessage, bool) {
	fromKey = strings.TrimSpace(fromKey)
	key = strings.TrimSpace(key)
	if fromKey == "" || key == "" {
		return model.AgentMessage{}, false
	}
	if windowMs <= 0 {
		windowMs = AgentIdempotencyWindowMs
	}
	cutoff := now - windowMs
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.agentMsgs) - 1; i >= 0; i-- {
		m := s.agentMsgs[i]
		if m == nil || m.FromKey != fromKey || m.IdempotencyKey != key {
			continue
		}
		if m.SentAtMs > 0 && m.SentAtMs < cutoff {
			continue
		}
		return cloneAgentMessage(m), true
	}
	return model.AgentMessage{}, false
}

// CountRecentAgentPairMessages counts cross-agent messages exchanged between
// two sessions since cutoff, in either direction.
func (s *Store) CountRecentAgentPairMessages(aKey, bKey string, cutoff int64) int {
	if aKey == "" || bKey == "" {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, m := range s.agentMsgs {
		if m == nil || m.SentAtMs < cutoff {
			continue
		}
		if (m.FromKey == aKey && m.ToKey == bKey) || (m.FromKey == bKey && m.ToKey == aKey) {
			n++
		}
	}
	return n
}

// ExpireQueuedAgentMessages fails still-queued cross-agent deliveries that
// have waited longer than AgentQueuedTTLMs. It returns the number expired.
func (s *Store) ExpireQueuedAgentMessages(now int64) int {
	if now <= 0 {
		now = s.now().UnixMilli()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expireQueuedAgentMessagesLocked(now)
}

func (s *Store) expireQueuedAgentMessagesLocked(now int64) int {
	expired := s.failExpiredAgentMessagesLocked(now)
	if expired > 0 {
		s.changedLocked()
	}
	return expired
}

// During startup, defer persistence until turns and timeline are loaded too.
func (s *Store) failExpiredAgentMessagesLocked(now int64) int {
	cutoff := now - AgentQueuedTTLMs
	expired := 0
	for _, m := range s.messages {
		if m == nil || m.Status != "queued" || m.CreatedAt <= 0 || m.CreatedAt >= cutoff {
			continue
		}
		if !isAgentDeliveryMessage(m) {
			continue
		}
		m.Status = "failed"
		m.Error = expiredQueuedAgentReason
		s.applyDeliveryLocked(m.ID, "failed", m.Error)
		expired++
	}
	return expired
}

func isAgentDeliveryMessage(m *model.Message) bool {
	if m == nil {
		return false
	}
	return strings.HasPrefix(m.From, "agent:") || strings.HasPrefix(m.Delivery, "agent:")
}
