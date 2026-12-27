package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"orbit/internal/hooks"
)

func isUUID(text string) bool {
	if len(text) != 36 {
		return false
	}
	for i := 0; i < len(text); i++ {
		b := text[i]
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if b != '-' {
				return false
			}
			continue
		}
		if !((b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')) {
			return false
		}
	}
	return true
}

// SessionOpenResult describes the outcome of a session jump. Action is
// "deep-link" when a Codex thread URL opened, or "foreground" when the
// Agent's window was raised as the primary or fallback action.
type SessionOpenResult struct {
	OK        bool   `json:"ok"`
	Agent     string `json:"agent"`
	SessionID string `json:"sessionId"`
	Action    string `json:"action,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// OpenSession jumps to a tracked session. found is false when key is unknown.
// Each attempt is appended to actions.log.
func (s *Server) OpenSession(key string) (SessionOpenResult, bool) {
	key = strings.TrimSpace(key)
	sess, ok := s.Store.GetSession(key)
	if !ok {
		return SessionOpenResult{}, false
	}
	return s.openSessionTarget(sess.Agent, sess.SessionID, key), true
}

// OpenSessionByID jumps to an agent session by its native id even when Orbit
// is not tracking it (for example a run_task child session).
func (s *Server) OpenSessionByID(agent, sessionID string) SessionOpenResult {
	agent = strings.ToLower(strings.TrimSpace(agent))
	sessionID = strings.TrimSpace(sessionID)
	return s.openSessionTarget(agent, sessionID, agent+":"+sessionID)
}

// openSessionTarget uses the Codex deep link when available and falls back to
// foregrounding the Agent window for every other Agent or failed deep link.
func (s *Server) openSessionTarget(agent, sessionID, key string) SessionOpenResult {
	res := SessionOpenResult{Agent: agent, SessionID: sessionID}
	defer func() {
		entry := map[string]any{
			"op":        "open-session",
			"key":       key,
			"agent":     agent,
			"sessionId": sessionID,
			"action":    res.Action,
			"ok":        res.OK,
		}
		if res.Reason != "" {
			entry["reason"] = res.Reason
		}
		appendActionLog(entry)
	}()

	if hooks.IsExtended(agent) {
		res.Reason = "仅同步状态，请在原应用查看会话"
		return res
	}
	var deepErr string
	if agent == "codex" {
		switch {
		case !isUUID(sessionID):
			deepErr = "该会话 ID 不是 Codex 线程 UUID，无法直接跳转"
		case s.OpenURL == nil:
			deepErr = "当前环境不支持打开会话链接"
		default:
			if err := s.OpenURL("codex://threads/" + sessionID); err == nil {
				res.OK = true
				res.Action = "deep-link"
				return res
			} else {
				deepErr = "无法打开 Codex 会话：" + err.Error()
			}
		}
	}

	// Unsupported deep link (or non-deep-link Agent): foreground the window.
	res.Action = "foreground"
	if s.FocusApp == nil {
		res.Reason = "当前环境不支持窗口前置"
		if deepErr != "" {
			res.Reason = deepErr
		}
		return res
	}
	result := s.FocusApp(agent)
	if result.OK {
		res.OK = true
		return res
	}
	reason := result.Reason
	if reason == "" {
		reason = "未能前置应用窗口"
	}
	if deepErr != "" {
		reason = deepErr + "；" + reason
	}
	res.Reason = reason
	return res
}

func (s *Server) handleOpenSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key       string `json:"key"`
		Agent     string `json:"agent"`
		SessionID string `json:"sessionId"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	key := strings.TrimSpace(body.Key)
	agent := strings.TrimSpace(body.Agent)
	sessionID := strings.TrimSpace(body.SessionID)
	if key == "" {
		if agent == "" || sessionID == "" {
			writeError(w, http.StatusBadRequest, "缺少会话标识")
			return
		}
		if len(agent) > 64 || len(sessionID) > 200 || strings.ContainsAny(sessionID, " \t\r\n") {
			writeError(w, http.StatusBadRequest, "会话标识无效")
			return
		}
		writeJSON(w, http.StatusOK, s.OpenSessionByID(agent, sessionID))
		return
	}
	res, found := s.OpenSession(key)
	if !found {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	}
	writeJSON(w, http.StatusOK, res)
}
