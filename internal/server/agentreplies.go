package server

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"orbit/internal/model"
)

func intArg(args map[string]any, key string) int {
	if args == nil {
		return 0
	}
	switch v := args[key].(type) {
	case float64:
		return int(v)
	case int:
		return v
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	}
	return 0
}

func (s *Server) agentGetReplies(r *http.Request, c agentCallerPayload, args map[string]any) (map[string]any, string) {
	caller, known := s.resolveCaller(c)
	if !known {
		return map[string]any{"messages": []map[string]any{}, "count": 0, "reason": noCallerReason}, ""
	}
	id := strings.TrimSpace(stringArg(args, "id"))
	wait := intArg(args, "wait")
	if wait < 0 {
		wait = 0
	}
	if wait > 20 {
		wait = 20
	}
	again := boolArg(args, "again")
	_, cursorMode := args["cursor"]
	cursor := strings.TrimSpace(stringArg(args, "cursor"))
	updates, cancel := s.Store.Subscribe()
	defer cancel()
	deadline := time.Now().Add(time.Duration(wait) * time.Second)
	var (
		rows   []map[string]any
		given  map[string][]string
		reason string
	)
	for {
		if c.inbox != "" {
			if _, ok := s.mailboxCaller(c); !ok {
				return nil, noMailbox
			}
		}
		rows, given, reason = s.agentReplyRows(caller.Key, id, again, cursor, cursorMode, s.nowMs())
		if wait == 0 || replyRowsSettled(rows) || !replyRowsWaiting(rows) || len(rows) == 0 || !time.Now().Before(deadline) {
			break
		}
		timer := time.NewTimer(time.Until(deadline))
		select {
		case <-updates:
			timer.Stop()
		case <-timer.C:
			timer.Stop()
		case <-r.Context().Done():
			timer.Stop()
			if c.inbox != "" {
				return nil, "请求已取消"
			}
			out := replyResponse(rows, reason, cursor, cursorMode)
			return out, ""
		}
	}
	if c.inbox != "" {
		m := &s.mailboxes
		m.Lock()
		defer m.Unlock()
		b := m.entries[c.inbox]
		sess, ok := s.Store.GetSession(caller.Key)
		if b == nil || b.key != caller.Key || b.agent != c.Client || b.connection != c.Connection ||
			!ok || sess.LastEvent == "SessionEnd" || b.until <= s.nowMs() {
			return nil, noMailbox
		}
	}
	if r.Context().Err() != nil {
		return nil, "请求已取消"
	}
	rows, reason = s.finalizeReplyRows(caller.Key, id, again, cursor, cursorMode, rows, given, reason)
	if c.inbox != "" {
		for _, row := range rows {
			if to, ok := row["to"].(map[string]any); ok {
				to["title"] = ""
			}
			if replies, ok := row["replies"].([]map[string]any); ok {
				for _, reply := range replies {
					if from, ok := reply["from"].(map[string]any); ok {
						from["title"] = ""
					}
				}
			}
		}
	}
	return replyResponse(rows, reason, cursor, cursorMode), ""
}

func replyResponse(rows []map[string]any, reason, cursor string, cursorMode bool) map[string]any {
	out := map[string]any{"messages": rows, "count": len(rows)}
	if reason != "" {
		out["reason"] = reason
	}
	if cursorMode {
		if len(rows) > 0 {
			if next, ok := rows[0]["cursor"].(string); ok {
				cursor = next
			}
		}
		out["cursor"] = cursor
	}
	return out
}

// finalizeReplyRows marks handed-out replies read. If a concurrent
// auto-delivery started after the rows were built, the store refuses to mark
// those replies read; refetch the rows so get_replies never returns a reply
// that is also being handed to the target's queue.
func (s *Server) finalizeReplyRows(callerKey, id string, again bool, cursor string, cursorMode bool, rows []map[string]any, given map[string][]string, reason string) ([]map[string]any, string) {
	for attempt := 0; attempt < 5 && len(given) > 0; attempt++ {
		if _, blocked := s.Store.ClaimAgentReplies(given, again || cursorMode); !blocked {
			return rows, reason
		}
		rows, given, reason = s.agentReplyRows(callerKey, id, again, cursor, cursorMode, s.nowMs())
	}
	if len(given) > 0 {
		return []map[string]any{}, "回复状态持续变化，请重试。"
	}
	return rows, reason
}

func replyRowsSettled(rows []map[string]any) bool {
	for _, row := range rows {
		switch row["state"] {
		case "waiting", "read":
		default:
			return true
		}
	}
	return false
}

func replyRowsWaiting(rows []map[string]any) bool {
	for _, row := range rows {
		if row["state"] == "waiting" {
			return true
		}
	}
	return false
}

func (s *Server) agentReplyRows(callerKey, id string, again bool, cursor string, cursorMode bool, now int64) ([]map[string]any, map[string][]string, string) {
	s.Store.ExpireQueuedAgentMessages(now)
	s.Store.PruneAgentReplies(now)
	msgs, positions := s.Store.AgentReplyFeed(callerKey, cursorMode)
	selected := make([]model.AgentMessage, 0)
	if id != "" {
		found := false
		for _, m := range msgs {
			if m.ID != id {
				continue
			}
			found = true
			if !m.Asked {
				return []map[string]any{{
					"id":       m.ID,
					"to":       partyRow(m.ToAgent, m.ToSessionID, m.ToTitle),
					"sentAtMs": m.SentAtMs,
					"state":    "notKept",
					"note":     "这条消息没有要求回复；其回复不会保留在 get_replies 中。",
				}}, map[string][]string{}, ""
			}
			selected = append(selected, m)
			break
		}
		if !found {
			return []map[string]any{}, map[string][]string{}, "没有找到你发送的消息 " + id
		}
	} else {
		for _, m := range msgs {
			if !m.Asked {
				continue
			}
			if len(m.Replies) > 0 || (!m.Replied && m.SentAtMs >= now-agentListWindowMs) {
				selected = append(selected, m)
			}
		}
		sort.SliceStable(selected, func(i, j int) bool {
			return selected[i].SentAtMs < selected[j].SentAtMs
		})
	}
	rows := make([]map[string]any, 0, len(selected))
	given := map[string][]string{}
	// A cursor belongs to the result set, not each individual parent.
	// Reusing it must not restart every other conversation from the beginning.
	next := cursor
	for _, m := range selected {
		rows = append(rows, s.replyRow(m, again, positions, positions[cursor], given))
		for _, replyID := range given[m.ID] {
			if positions[replyID] > positions[next] {
				next = replyID
			}
		}
	}
	if cursorMode {
		for _, row := range rows {
			row["cursor"] = next
		}
	}
	return rows, given, ""
}

func (s *Server) replyAutoStarted(r model.AgentReply) bool {
	if r.AutoDelivered || r.AutoPending {
		return true
	}
	switch s.Store.DeliveryStatus(r.DeliveryMessageID) {
	case "delivering", "delivered":
		return true
	}
	return false
}

func (s *Server) replyRow(m model.AgentMessage, again bool, positions map[string]int, after int, given map[string][]string) map[string]any {
	replies := m.Replies // cloned by AgentReplyFeed, in arrival order
	var givenList []model.AgentReply
	autoStarted := 0
	for _, r := range replies {
		if s.replyAutoStarted(r) {
			autoStarted++
			continue
		}
		if positions != nil {
			if positions[r.ID] <= after {
				continue
			}
		} else if r.Read && !again {
			continue
		}
		givenList = append(givenList, r)
	}
	before := len(replies) - len(givenList)
	row := map[string]any{
		"id":       m.ID,
		"to":       partyRow(m.ToAgent, m.ToSessionID, m.ToTitle),
		"sentAtMs": m.SentAtMs,
	}
	switch {
	case len(givenList) > 0:
		items := make([]map[string]any, 0, len(givenList))
		ids := make([]string, 0, len(givenList))
		for _, r := range givenList {
			items = append(items, map[string]any{
				"id":       r.ID,
				"from":     partyRow(r.FromAgent, r.FromSessionID, r.FromTitle),
				"text":     r.Text,
				"sentAtMs": r.SentAtMs,
			})
			ids = append(ids, r.ID)
		}
		row["state"] = "replied"
		row["replies"] = items
		if before > 0 {
			row["readBefore"] = before
		}
		given[m.ID] = ids
	case len(replies) > 0:
		row["state"] = "read"
		row["readBefore"] = len(replies)
		if autoStarted == len(replies) {
			row["note"] = "这些回复已自动投递回你的会话，不要重复处理。"
		} else {
			row["note"] = "这些回复已经给过你，或已自动投递回你的会话；不要重复处理。again: true 可重取已给过你的回复（回复到达后 1 小时内）。"
		}
	case m.Replied:
		row["state"] = "expired"
		row["note"] = "回复到达后已超过 1 小时，已过期；如仍需请重新询问对方。"
	case m.State == "failed":
		row["state"] = "refused"
		row["reason"] = m.Reason
	default:
		row["state"] = "waiting"
		row["note"] = "对方还没有回复；稍后可用 get_replies 再查，不要重复发送原消息。"
	}
	return row
}
