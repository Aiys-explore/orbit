package store

import "orbit/internal/model"

// SessionRetentionMs is how long inactive sessions stay in state before
// cleanup (30 days).
const SessionRetentionMs int64 = 30 * 24 * 60 * 60 * 1000

// PruneInactiveSessions removes sessions whose last activity is older than
// maxAgeMs and that are not working or waiting for approval. Sessions with a
// pending approval or an in-flight message are kept. It returns the number of
// removed sessions.
func (s *Store) PruneInactiveSessions(nowMs, maxAgeMs int64) int {
	if maxAgeMs <= 0 || nowMs <= 0 {
		return 0
	}
	cutoff := nowMs - maxAgeMs
	s.mu.Lock()
	defer s.mu.Unlock()
	removed := 0
	for key, sess := range s.sessions {
		if sess == nil {
			delete(s.sessions, key)
			delete(s.timeline, key)
			removed++
			continue
		}
		if sess.Status == model.StatusWorking || sess.Status == model.StatusWaitingApproval {
			continue
		}
		ts := sess.UpdatedAt
		if sess.LastEventAt > ts {
			ts = sess.LastEventAt
		}
		if ts <= 0 || ts >= cutoff {
			continue
		}
		if s.sessionBusyLocked(key) {
			continue
		}
		delete(s.sessions, key)
		delete(s.timeline, key)
		delete(s.turns, key)
		removed++
	}
	turnChanged := s.pruneTurnsLocked(nowMs)
	if turnChanged {
		s.turnsRev++
	}
	if removed > 0 || turnChanged {
		s.changedLocked()
	}
	return removed
}

func (s *Store) sessionBusyLocked(key string) bool {
	for _, a := range s.approvals {
		if a != nil && a.SessionKey == key && a.Status == "pending" {
			return true
		}
	}
	for _, m := range s.messages {
		if m != nil && m.SessionKey == key && (m.Status == "queued" || m.Status == "delivering") {
			return true
		}
	}
	return false
}
