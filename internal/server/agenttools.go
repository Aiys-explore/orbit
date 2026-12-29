package server

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"orbit/internal/hooks"
	"orbit/internal/model"
	"orbit/internal/store"
)

const (
	agentMessageMaxRunes     = 20000
	agentListWindowMs        = 24 * 60 * 60 * 1000
	agentMaxHop              = 8
	agentPairBurstWindowMs   = 10 * 60 * 1000
	agentPairBurstLimit      = 16
	agentIdempotencyKeyMax   = 200
	noCallerReason           = "Orbit 无法判断是哪个会话在调用（客户端没有提供会话标识，且进程不匹配任何已知会话），不会发送匿名消息。"
	agentHopLimitReason      = "跨 Agent 消息跳数已达上限，已停止继续转发以免形成循环。"
	agentPairBurstReason     = "这两个会话在短时间内互发次数过多，已停止继续发送以免形成循环。"
	agentIdempotencyKeyError = "idempotency_key 无效（最多 200 个字符，不能包含空白）"
)

type agentCallerPayload struct {
	HostSessionID string `json:"hostSessionId,omitempty"`
	Connection    string `json:"connection,omitempty"`
	inbox         string
	Client        string `json:"client"`
	MetaClient    string `json:"metaClient"`
	MetaSessionID string `json:"metaSessionId"`
	TurnID        string `json:"turnId"`
	EnvSessionID  string `json:"envSessionId"`
	Ancestors     []int  `json:"ancestors"`
}

type agentToolRequest struct {
	Arguments map[string]any     `json:"arguments"`
	Caller    agentCallerPayload `json:"caller"`
}

func (s *Server) handleAgentTool(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req agentToolRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if s.mailboxTool(w, r.Context(), name, &req) {
		return
	}
	var (
		result  any
		errText string
	)
	switch name {
	case "project_work":
		result, errText = s.agentProject(req.Caller, req.Arguments)
	case "list_sessions":
		result = s.agentListSessions(req.Caller)
	case "send_message":
		result, errText = s.agentSendMessage(req.Caller, req.Arguments)
	case "get_replies":
		result, errText = s.agentGetReplies(r, req.Caller, req.Arguments)
	case "run_task":
		result, errText = s.agentRunTask(r, req.Caller, req.Arguments)
	case "get_task":
		result, errText = s.agentGetTask(r, req.Arguments)
	case "cancel_task":
		result, errText = s.agentCancelTask(req.Arguments)
	default:
		writeError(w, http.StatusNotFound, "unknown tool: "+name)
		return
	}
	if errText != "" {
		writeError(w, http.StatusBadRequest, errText)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func normalizeClient(c string) string {
	c = strings.TrimSpace(strings.ToLower(c))
	switch c {
	case "claudecode", "claude-code", "claude":
		return "claude"
	case "minimax", "minimaxcode", "minimax-code", "mcode":
		return "minimax-code"
	case "deepseek-harness":
		return "deepseek"
	default:
		return c
	}
}

func (s *Server) resolveCaller(c agentCallerPayload) (model.Session, bool) {
	client := normalizeClient(c.Client)
	if hooks.IsExtended(client) {
		return s.mailboxCaller(c)
	}
	if client == "minimax-code" && strings.HasPrefix(c.EnvSessionID, "orbit-acp:") {
		if s.ACP == nil {
			return model.Session{}, false
		}
		key, ok := s.ACP.ResolveAlias(c.EnvSessionID)
		wrongSession := c.MetaSessionID != "" && key != client+":"+strings.TrimPrefix(c.MetaSessionID, client+":")
		wrongClient := c.MetaClient != "" && normalizeClient(c.MetaClient) != client
		if !ok || wrongSession || wrongClient {
			return model.Session{}, false
		}
		return s.Store.GetSession(key)
	}
	if hooks.IsExtended(normalizeClient(c.MetaClient)) {
		return model.Session{}, false
	}
	if id := strings.TrimSpace(c.MetaSessionID); id != "" {
		agent := normalizeClient(c.MetaClient)
		if agent == "" {
			agent = client
		}
		if agent == "" {
			agent = "codex"
		}
		if sess, ok := s.matchKnownSession(agent, id); ok {
			return sess, true
		}
		return s.Store.EnsureAgentSession(agent, strings.TrimPrefix(id, agent+":")), true
	}
	if id := strings.TrimSpace(c.EnvSessionID); id != "" && client != "" {
		if sess, ok := s.matchKnownSession(client, id); ok {
			return sess, true
		}
		// An env id (CLAUDE_CODE_SESSION_ID, ORBIT_MCP_SESSION_ID, ...) must
		// point at a session Orbit already knows about. Never turn a stale or
		// unknown id into a ghost session: fail closed instead.
		return model.Session{}, false
	}
	sessions := s.Store.Sessions()
	found := matchSessionsByChain(sessions, c.Ancestors)
	if len(found) == 0 {
		return model.Session{}, false
	}
	if client != "" {
		// The config entry names one client: never fall back to a session of
		// another client that merely shares an ancestor process.
		filtered := make([]model.Session, 0, len(found))
		for _, sess := range found {
			if sess.Agent == client {
				filtered = append(filtered, sess)
			}
		}
		found = filtered
		if len(found) == 0 {
			return model.Session{}, false
		}
	}
	if len(found) == 1 {
		return found[0], true
	}
	var active []model.Session
	for _, sess := range found {
		if sess.Status == model.StatusWorking || sess.Status == model.StatusWaitingApproval {
			active = append(active, sess)
		}
	}
	if len(active) == 1 {
		return active[0], true
	}
	return model.Session{}, false
}

func (s *Server) matchKnownSession(agent, id string) (model.Session, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return model.Session{}, false
	}
	if strings.HasPrefix(id, agent+":") {
		id = strings.TrimPrefix(id, agent+":")
	}
	for _, sess := range s.Store.Sessions() {
		if sess.Agent == agent && sess.SessionID == id {
			return sess, true
		}
	}
	return model.Session{}, false
}

func matchSessionsByChain(sessions []model.Session, chain []int) []model.Session {
	for _, pid := range chain {
		if pid <= 0 {
			continue
		}
		var found []model.Session
		for _, sess := range sessions {
			for _, hookPID := range sess.HookPIDs {
				if hookPID == pid {
					found = append(found, sess)
					break
				}
			}
		}
		if len(found) > 0 {
			return found
		}
	}
	return nil
}

func agentSessionState(status model.Status) string {
	switch status {
	case model.StatusWorking:
		return "running"
	case model.StatusWaitingApproval:
		return "waitingForApproval"
	default:
		return "idle"
	}
}

func partyRow(agent, sessionID, title string) map[string]any {
	return map[string]any{"client": agent, "sessionId": sessionID, "title": title}
}

func nullableString(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Server) agentListSessions(c agentCallerPayload) map[string]any {
	caller, known := s.resolveCaller(c)
	sessions := s.Store.Sessions()
	if !hooks.IsExtended(c.Client) {
		s.ApplyTitles(sessions)
	}
	// Agents that are no longer installed on this machine are not reachable
	// recipients; keep their old sessions out of list_sessions just like the
	// HUD and panel snapshots do.
	hidden := make(map[string]bool)
	for _, c := range hooks.AllStatus(s.Exe) {
		if !c.Installed {
			hidden[c.Agent] = true
		}
	}
	now := s.nowMs()
	cutoff := now - agentListWindowMs
	sort.SliceStable(sessions, func(i, j int) bool {
		return sessions[i].UpdatedAt > sessions[j].UpdatedAt
	})
	rows := make([]map[string]any, 0, len(sessions))
	for _, sess := range sessions {
		if sess.SessionID == "" || sess.SessionID == "unknown" || hidden[sess.Agent] {
			continue
		}
		self := known && sess.Key == caller.Key
		if !self && sess.UpdatedAt < cutoff {
			continue
		}
		live, liveReason := s.sessionLive(sess)
		var reachable any = false
		reason := liveReason
		if live {
			reachable, reason = s.liveAgentReachability(sess)
		}
		// A paired monitor needs addressing information, not other clients'
		// prompt-derived titles, model names or local project directories.
		if hooks.IsExtended(c.Client) {
			sess.Title, sess.CWD, sess.Model = "", "", ""
		}
		rows = append(rows, map[string]any{
			"id":          sess.Key,
			"key":         sess.Key,
			"sessionId":   sess.SessionID,
			"address":     sess.Key,
			"client":      sess.Agent,
			"title":       nullableString(sess.Title),
			"project":     nullableString(sess.CWD),
			"state":       agentSessionState(sess.Status),
			"model":       nullableString(sess.Model),
			"live":        live,
			"reachable":   reachable,
			"reason":      reason,
			"steerable":   false,
			"steerReason": "Orbit 暂不支持 steer（插入进行中的回合）",
			"self":        self,
			"updatedAt":   sess.UpdatedAt,
		})
	}
	return map[string]any{"sessions": rows, "count": len(rows)}
}

func (s *Server) findTargetSession(to string) (model.Session, string) {
	to = strings.TrimSpace(to)
	if to == "" {
		return model.Session{}, "收件人不能为空"
	}
	var exact []model.Session
	for _, sess := range s.Store.Sessions() {
		if sess.SessionID == to || sess.Key == to {
			exact = append(exact, sess)
		}
	}
	if len(exact) == 0 {
		if agent, sid, ok := splitQualifiedSessionID(to); ok {
			for _, sess := range s.Store.Sessions() {
				if sess.Agent == agent && sess.SessionID == sid {
					exact = append(exact, sess)
				}
			}
		}
	}
	if len(exact) == 1 {
		return exact[0], ""
	}
	if len(exact) > 1 {
		return model.Session{}, "id 对应多个会话，请改用 <agent>:<sessionId> 形式"
	}
	return model.Session{}, "没有找到 id 为 " + to + " 的会话；用 list_sessions 查看可用会话 id。"
}

func refusal(reason string) map[string]any {
	return map[string]any{"delivered": false, "reason": reason}
}

func stringArg(args map[string]any, key string) string {
	if args == nil {
		return ""
	}
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

func boolArg(args map[string]any, key string) bool {
	if args == nil {
		return false
	}
	if v, ok := args[key].(bool); ok {
		return v
	}
	return false
}

func splitQualifiedSessionID(id string) (agent, sessionID string, ok bool) {
	id = strings.TrimSpace(id)
	agent, sessionID, found := strings.Cut(id, ":")
	if !found {
		return "", "", false
	}
	agent = normalizeClient(agent)
	sessionID = strings.TrimSpace(sessionID)
	if agent == "" || sessionID == "" {
		return "", "", false
	}
	return agent, sessionID, true
}

func parseIdempotencyKey(args map[string]any) (string, string) {
	key := strings.TrimSpace(stringArg(args, "idempotency_key"))
	if key == "" {
		return "", ""
	}
	if len([]rune(key)) > agentIdempotencyKeyMax || strings.ContainsAny(key, " \t\r\n") {
		return "", agentIdempotencyKeyError
	}
	return key, ""
}

func sendMessageResultFromRecord(m model.AgentMessage) map[string]any {
	state := m.State
	if state == "" {
		state = "queued"
	}
	resp := map[string]any{
		"id":          m.ID,
		"to":          partyRow(m.ToAgent, m.ToSessionID, m.ToTitle),
		"delivered":   state != "failed" && state != "cancelled",
		"state":       state,
		"expectReply": m.Asked,
		"sentAtMs":    m.SentAtMs,
		"idempotent":  true,
	}
	if m.Reason != "" {
		resp["reason"] = m.Reason
	}
	if m.IdempotencyKey != "" {
		resp["idempotencyKey"] = m.IdempotencyKey
	}
	return resp
}

func (s *Server) agentSendMessage(c agentCallerPayload, args map[string]any) (map[string]any, string) {
	caller, known := s.resolveCaller(c)
	if !known {
		return refusal(noCallerReason), ""
	}
	s.Store.ExpireQueuedAgentMessages(s.nowMs())
	idemKey, idemErr := parseIdempotencyKey(args)
	if idemErr != "" {
		return nil, idemErr
	}
	// The pair limit and admission must be serialized for unkeyed sends too.
	s.sendMu.Lock()
	defer s.sendMu.Unlock()
	if idemKey != "" {
		if existing, ok := s.Store.AgentMessageByIdempotency(caller.Key, idemKey, s.nowMs(), store.AgentIdempotencyWindowMs); ok {
			if hooks.IsExtended(c.Client) {
				existing.ToTitle = ""
			}
			return sendMessageResultFromRecord(existing), ""
		}
	}
	text := stringArg(args, "text")
	if strings.TrimSpace(text) == "" {
		return nil, "text 不能为空"
	}
	if len([]rune(text)) > agentMessageMaxRunes {
		return nil, "text 过长（最多 20000 个字符）"
	}
	if delivery := strings.TrimSpace(stringArg(args, "delivery")); delivery != "" && delivery != "queue" {
		if delivery == "steer" {
			return refusal("Orbit 暂不支持 delivery: steer，请省略 delivery 或使用 queue。"), ""
		}
		return nil, "delivery 只能是 queue"
	}
	if model := strings.TrimSpace(stringArg(args, "model")); model != "" {
		return refusal("Orbit 暂不支持在 send_message 中指定 model，请省略该参数。"), ""
	}
	if replaces, ok := args["replaces"].([]any); ok && len(replaces) > 0 {
		return refusal("Orbit 暂不支持 replaces（撤回未投递消息），请省略该参数。"), ""
	}
	replyTo := strings.TrimSpace(stringArg(args, "reply_to"))
	requireReply := boolArg(args, "require_reply")
	var (
		target model.Session
		asked  bool
	)
	if replyTo != "" {
		parent, ok := s.Store.GetAgentMessage(replyTo)
		if !ok || parent.ToKey != caller.Key {
			return refusal("reply_to " + replyTo + " 不是你收到的一条消息。"), ""
		}
		if parent.FromKey == caller.Key {
			return refusal("不能回复自己发送的消息。"), ""
		}
		target = s.Store.EnsureAgentSession(parent.FromAgent, parent.FromSessionID)
		if to := strings.TrimSpace(stringArg(args, "to")); to != "" {
			named, why := s.findTargetSession(to)
			if why != "" {
				return refusal(why), ""
			}
			if named.Key != target.Key {
				return refusal("to 和 reply_to 指向不同的会话，请只填其中一个或让它们一致。"), ""
			}
		}
		asked = requireReply
	} else {
		to := strings.TrimSpace(stringArg(args, "to"))
		if to == "" {
			return nil, "to 必填（除非提供 reply_to 来回覆收到的消息）"
		}
		named, why := s.findTargetSession(to)
		if why != "" {
			return refusal(why), ""
		}
		target = named
		if target.Key == caller.Key {
			return refusal("那是你自己的会话。"), ""
		}
		asked = true
	}
	reachable, reachReason := s.agentReachability(target)
	if reachable == false {
		return refusal(reachReason), ""
	}
	hop := 1
	if replyTo != "" {
		parent, ok := s.Store.GetAgentMessage(replyTo)
		if !ok {
			return refusal("reply_to " + replyTo + " 对应的消息已不存在。"), ""
		}
		parentHop := parent.Hop
		if parentHop <= 0 {
			parentHop = 1
		}
		hop = parentHop + 1
	}
	if hop > agentMaxHop {
		return refusal(agentHopLimitReason), ""
	}
	now := s.nowMs()
	if s.Store.CountRecentAgentPairMessages(caller.Key, target.Key, now-agentPairBurstWindowMs) >= agentPairBurstLimit {
		return refusal(agentPairBurstReason), ""
	}
	id := store.NewID("am")
	dmID := store.NewID("msg")
	deliveredText := composeAgentMessage(caller, target, id, replyTo, asked, text)
	msg := model.AgentMessage{
		ID:                id,
		FromKey:           caller.Key,
		FromAgent:         caller.Agent,
		FromSessionID:     caller.SessionID,
		FromTitle:         caller.Title,
		ToKey:             target.Key,
		ToAgent:           target.Agent,
		ToSessionID:       target.SessionID,
		ToTitle:           target.Title,
		Text:              text,
		SentAtMs:          now,
		ReplyTo:           replyTo,
		Asked:             asked,
		State:             "queued",
		DeliveryMessageID: dmID,
		Hop:               hop,
		IdempotencyKey:    idemKey,
	}
	dm := model.Message{
		ID:         dmID,
		Agent:      target.Agent,
		SessionKey: target.Key,
		SessionID:  target.SessionID,
		From:       "agent:" + caller.Agent,
		Text:       deliveredText,
		Status:     "queued",
		Delivery:   "agent:" + caller.Agent,
		CreatedAt:  now,
	}
	if hooks.IsExtended(target.Agent) {
		dm.Delivery = "mcp-inbox"
	}
	if replyTo != "" {
		reply := model.AgentReply{
			ID:                id,
			MessageID:         replyTo,
			FromKey:           caller.Key,
			FromAgent:         caller.Agent,
			FromSessionID:     caller.SessionID,
			FromTitle:         caller.Title,
			Text:              text,
			SentAtMs:          now,
			DeliveryMessageID: dmID,
		}
		if _, ok := s.Store.RecordAgentReply(replyTo, reply, msg, &dm); !ok {
			return refusal("reply_to " + replyTo + " 对应的消息已不存在。"), ""
		}
	} else {
		s.Store.QueueAgentMessage(msg, dm)
	}
	state, reason := s.deliverSessionMessage(target, dm)
	if reason == "" {
		reason = reachReason
	}
	if hooks.IsExtended(c.Client) {
		target.Title = ""
	}
	resp := map[string]any{
		"id":          id,
		"to":          partyRow(target.Agent, target.SessionID, target.Title),
		"delivered":   state != "failed",
		"state":       state,
		"expectReply": asked,
		"sentAtMs":    now,
	}
	if reason != "" {
		resp["reason"] = reason
	}
	if state == "failed" {
		resp["reason"] = reason
	}
	if idemKey != "" {
		resp["idempotencyKey"] = idemKey
	}
	return resp, ""
}

func replyToolName(client string) string {
	switch client {
	case "codex", "claude", "deepseek", "zcode", "kimi", "qoder", "workbuddy", "codebuddy", "minimax-code":
		return "mcp__orbit__send_message"
	default:
		return "send_message"
	}
}

func composeAgentMessage(from, to model.Session, id, replyTo string, ask bool, text string) string {
	name := hooks.DisplayName(from.Agent)
	label := "[Orbit · 来自 " + name + " · " + id + " · 会话 " + from.SessionID
	if replyTo != "" {
		label += " · 回复 " + replyTo
	}
	label += "]"
	if !ask {
		return label + "\n\n" + text
	}
	tool := replyToolName(to.Agent)
	footer := "完成后请用 " + tool + " 回复，reply_to: " + id + "，即使只是说完成了；你的回复会回到发送方的会话。"
	return label + "\n\n" + text + "\n\n" + footer
}

func (s *Server) nowMs() int64 {
	return time.Now().UnixMilli()
}
