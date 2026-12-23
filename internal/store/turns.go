package store

import (
	"sort"
	"strings"
	"unicode/utf8"

	"orbit/internal/model"
)

const (
	// MaxTurnsPerSession bounds the kept conversation for one session.
	MaxTurnsPerSession = 40
	// MaxTurnsTotal bounds the persisted turn history across all sessions.
	MaxTurnsTotal = 2000
	// MaxTurnSnapshot bounds the compact previews included in /api/state.
	MaxTurnSnapshot = 200
	// TurnPreviewRunes bounds each preview text in /api/state and the stream.
	TurnPreviewRunes = 160
	// TurnUserMaxRunes and TurnAssistantMaxRunes bound stored turn text.
	TurnUserMaxRunes      = 2000
	TurnAssistantMaxRunes = 4000
	// TurnRetentionMs is how long a turn stays stored (7 days).
	TurnRetentionMs int64 = 7 * 24 * 60 * 60 * 1000
	// TurnDedupeMs is the window for repeated identical hook/assistant turns.
	TurnDedupeMs int64 = 10 * 1000

	maxAgentReplySnapshot = 200
	maxTurnClaimAgeMs     = 24 * 60 * 60 * 1000
)

func normalizeTurnText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}

func turnNormKey(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func clampTurnText(s string, max int) string {
	if max <= 0 {
		return ""
	}
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	runes := []rune(s)
	if max == 1 {
		return "…"
	}
	return string(runes[:max-1]) + "…"
}

func isRole(r string) bool {
	return r == model.TurnRoleUser || r == model.TurnRoleAssistant
}

func (s *Store) loadTurns(saved map[string][]*model.Turn) bool {
	s.turns = map[string][]*model.Turn{}
	changed := false
	for key, list := range saved {
		sess := s.sessions[key]
		if sess == nil || sess.IsInternal() {
			changed = true
			continue
		}
		out := make([]*model.Turn, 0, len(list))
		seen := map[string]bool{}
		for _, t := range list {
			if t == nil {
				changed = true
				continue
			}
			cp := *t
			cp.SessionKey = key
			cp.Text = normalizeTurnText(cp.Text)
			cp.Truncated = false
			if cp.At <= 0 || cp.Text == "" || !isRole(cp.Role) {
				changed = true
				continue
			}
			if cp.Role == model.TurnRoleUser && model.IsRuntimeNoticePrompt(cp.Text) {
				changed = true
				continue
			}
			if cp.ID == "" {
				cp.ID = NewID("turn")
				changed = true
			}
			if seen[cp.ID] {
				changed = true
				continue
			}
			seen[cp.ID] = true
			if cp.Role == model.TurnRoleUser {
				cp.Text = clampTurnText(cp.Text, TurnUserMaxRunes)
			} else {
				cp.Text = clampTurnText(cp.Text, TurnAssistantMaxRunes)
			}
			out = append(out, &cp)
		}
		sort.SliceStable(out, func(i, j int) bool {
			return out[i].At < out[j].At
		})
		if len(out) > MaxTurnsPerSession {
			out = out[len(out)-MaxTurnsPerSession:]
			changed = true
		}
		if len(out) > 0 {
			s.turns[key] = out
		}
	}
	if s.pruneTurnsLocked(s.now().UnixMilli()) {
		changed = true
	}
	return changed
}

// pruneTurnsLocked drops expired turns, turns for removed/internal sessions,
// applies per-session caps and finally the global cap. The caller holds s.mu.
// It returns whether anything changed; it does not touch turnsRev.
func (s *Store) pruneTurnsLocked(now int64) bool {
	changed := false
	cutoff := now - TurnRetentionMs
	for key, list := range s.turns {
		sess := s.sessions[key]
		if sess == nil || sess.IsInternal() {
			delete(s.turns, key)
			changed = true
			continue
		}
		kept := make([]*model.Turn, 0, len(list))
		for _, t := range list {
			if t == nil || t.At < cutoff {
				changed = true
				continue
			}
			kept = append(kept, t)
		}
		if len(kept) > MaxTurnsPerSession {
			kept = kept[len(kept)-MaxTurnsPerSession:]
			changed = true
		}
		if len(kept) == 0 {
			delete(s.turns, key)
			changed = true
		} else {
			s.turns[key] = kept
		}
	}
	total := 0
	for _, list := range s.turns {
		total += len(list)
	}
	if total > MaxTurnsTotal {
		type ref struct {
			key string
			at  int64
			id  string
		}
		all := make([]ref, 0, total)
		for key, list := range s.turns {
			for _, t := range list {
				all = append(all, ref{key: key, at: t.At, id: t.ID})
			}
		}
		sort.SliceStable(all, func(i, j int) bool {
			if all[i].at != all[j].at {
				return all[i].at < all[j].at
			}
			return all[i].id < all[j].id
		})
		drop := make(map[string]bool, total-MaxTurnsTotal)
		for i := 0; i < total-MaxTurnsTotal; i++ {
			drop[all[i].key+"\x00"+all[i].id] = true
		}
		for key, list := range s.turns {
			kept := list[:0]
			for _, t := range list {
				if !drop[key+"\x00"+t.ID] {
					kept = append(kept, t)
				}
			}
			if len(kept) == 0 {
				delete(s.turns, key)
			} else {
				s.turns[key] = kept
			}
		}
		changed = true
	}
	return changed
}

// claimUserMessagePromptLocked reports whether a hook prompt matches a recent
// panel/API user message that was already recorded as a turn. The matching
// message is claimed so a second delivery of the same prompt cannot skip a
// later genuine turn. The caller holds s.mu.
func (s *Store) claimUserMessagePromptLocked(sessionKey, norm string, now int64) bool {
	if s.claimedUserMsg == nil {
		s.claimedUserMsg = map[string]bool{}
	}
	for i := len(s.messages) - 1; i >= 0; i-- {
		m := s.messages[i]
		if m == nil || m.SessionKey != sessionKey || m.From != "user" || m.ID == "" {
			continue
		}
		if s.claimedUserMsg[m.ID] {
			continue
		}
		if m.Status == "failed" || m.Status == "cancelled" {
			continue
		}
		if m.CreatedAt > 0 && m.CreatedAt < now-maxTurnClaimAgeMs {
			continue
		}
		if turnNormKey(m.Text) != norm {
			continue
		}
		s.claimedUserMsg[m.ID] = true
		return true
	}
	return false
}

// addTurnLocked appends one normalized turn. The caller holds s.mu and is
// responsible for saving/notifying when it returns true.
func (s *Store) addTurnLocked(sessionKey, role, text, source string, now int64) (model.Turn, bool) {
	text = normalizeTurnText(text)
	if sessionKey == "" || text == "" || !isRole(role) {
		return model.Turn{}, false
	}
	if strings.HasPrefix(text, model.AgentMessagePrefix) {
		return model.Turn{}, false
	}
	// Runtime-injected notices (e.g. MiniMax Code background-task completion)
	// arrive through UserPromptSubmit but are not written by the user, so they
	// never become user turns or count toward the turn window/search.
	if role == model.TurnRoleUser && model.IsRuntimeNoticePrompt(text) {
		return model.Turn{}, false
	}
	if s.turns == nil {
		s.turns = map[string][]*model.Turn{}
	}
	sess := s.sessions[sessionKey]
	if sess == nil || sess.IsInternal() {
		return model.Turn{}, false
	}
	if role == model.TurnRoleUser && model.IsCodexInternalPrompt(sess.Agent, text) {
		return model.Turn{}, false
	}
	if role == model.TurnRoleUser {
		text = clampTurnText(text, TurnUserMaxRunes)
	} else {
		text = clampTurnText(text, TurnAssistantMaxRunes)
	}
	norm := turnNormKey(text)
	list := s.turns[sessionKey]
	if norm != "" {
		switch {
		case role == model.TurnRoleUser && source == "hook":
			if s.claimUserMessagePromptLocked(sessionKey, norm, now) {
				return model.Turn{}, false
			}
			if n := len(list); n > 0 {
				last := list[n-1]
				if last.Role == model.TurnRoleUser && now-last.At <= TurnDedupeMs &&
					turnNormKey(last.Text) == norm {
					return model.Turn{}, false
				}
			}
		case role == model.TurnRoleAssistant:
			if n := len(list); n > 0 {
				last := list[n-1]
				if last.Role == model.TurnRoleAssistant && now-last.At <= TurnDedupeMs &&
					turnNormKey(last.Text) == norm {
					return model.Turn{}, false
				}
			}
		}
	}
	t := model.Turn{
		ID:         NewID("turn"),
		SessionKey: sessionKey,
		Role:       role,
		Text:       text,
		At:         now,
	}
	s.turns[sessionKey] = append(list, &t)
	if len(s.turns[sessionKey]) > MaxTurnsPerSession {
		trimmed := s.turns[sessionKey]
		s.turns[sessionKey] = trimmed[len(trimmed)-MaxTurnsPerSession:]
	}
	s.pruneTurnsLocked(now)
	s.turnsRev++
	return t, true
}

// AddTurn records one user or assistant turn for a session.
func (s *Store) AddTurn(sessionKey, role, text, source string) (model.Turn, bool) {
	if sessionKey == "" {
		return model.Turn{}, false
	}
	now := s.now().UnixMilli()
	s.mu.Lock()
	t, ok := s.addTurnLocked(sessionKey, role, text, source, now)
	if ok {
		s.changedLocked()
	}
	s.mu.Unlock()
	return t, ok
}

// TurnsForSession returns a copy of one session's full turns, oldest first.
func (s *Store) TurnsForSession(sessionKey string) []model.Turn {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess := s.sessions[sessionKey]
	if sess == nil || sess.IsInternal() {
		return []model.Turn{}
	}
	list := s.turns[sessionKey]
	out := make([]model.Turn, 0, len(list))
	for _, t := range list {
		if t == nil {
			continue
		}
		cp := *t
		cp.Truncated = false
		out = append(out, cp)
	}
	return out
}

// TurnsRev returns the monotonic revision of the turn history.
func (s *Store) TurnsRev() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turnsRev
}

// PruneTurns drops expired or over-cap turns and reports whether anything
// changed.
func (s *Store) PruneTurns(nowMs int64) bool {
	if nowMs <= 0 {
		nowMs = s.now().UnixMilli()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.pruneTurnsLocked(nowMs) {
		return false
	}
	s.turnsRev++
	s.changedLocked()
	return true
}

func (s *Store) snapshotTurnsLocked(hidden map[string]bool) []model.Turn {
	out := make([]model.Turn, 0, MaxTurnSnapshot)
	// Collect only turns belonging to visible sessions, in deterministic key
	// order so stable sorting keeps in-session insertion order for equal At.
	keys := make([]string, 0, len(s.turns))
	for key := range s.turns {
		sess := s.sessions[key]
		if sess == nil || sess.IsInternal() || hidden[sess.Agent] {
			continue
		}
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		return out
	}
	sort.Strings(keys)
	all := make([]model.Turn, 0)
	for _, key := range keys {
		for _, t := range s.turns[key] {
			if t == nil {
				continue
			}
			cp := *t
			cp.Text = clampTurnText(cp.Text, TurnPreviewRunes)
			cp.Truncated = len([]rune(t.Text)) > TurnPreviewRunes
			all = append(all, cp)
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		return all[i].At < all[j].At
	})
	if len(all) > MaxTurnSnapshot {
		all = all[len(all)-MaxTurnSnapshot:]
	}
	return append(out, all...)
}

func (s *Store) snapshotAgentRepliesLocked() []model.AgentMessage {
	out := make([]model.AgentMessage, 0)
	for i := len(s.agentMsgs) - 1; i >= 0 && len(out) < maxAgentReplySnapshot; i-- {
		m := s.agentMsgs[i]
		if m == nil || m.ReplyTo == "" {
			continue
		}
		out = append(out, cloneAgentMessage(m))
	}
	return out
}
