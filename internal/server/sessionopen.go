package server

import (
	"encoding/json"
	"net/http"
	"strings"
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

// OpenSession jumps to a tracked session. Codex threads use their deep link
// when the id is a UUID and the launcher succeeds; every other Agent — and
// any Codex session whose deep link cannot be used — falls back to bringing
// the Agent's window to the foreground. found is false when key is unknown.
// Each attempt is appended to actions.log.
func (s *Server) OpenSession(key string) (res SessionOpenResult, found bool) {
	key = strings.TrimSpace(key)
	sess, ok := s.Store.GetSession(key)
	if !ok {
		return SessionOpenResult{}, false
	}
	res = SessionOpenResult{Agent: sess.Agent, SessionID: sess.SessionID}
	defer func() {
		entry := map[string]any{
			"op":        "open-session",
			"key":       key,
			"agent":     sess.Agent,
			"sessionId": sess.SessionID,
			"action":    res.Action,
			"ok":        res.OK,
		}
		if res.Reason != "" {
			entry["reason"] = res.Reason
		}
		appendActionLog(entry)
	}()

	var deepErr string
	if sess.Agent == "codex" {
		switch {
		case !isUUID(sess.SessionID):
			deepErr = "该会话 ID 不是 Codex 线程 UUID，无法直接跳转"
		case s.OpenURL == nil:
			deepErr = "当前环境不支持打开会话链接"
		default:
			if err := s.OpenURL("codex://threads/" + sess.SessionID); err == nil {
				res.OK = true
				res.Action = "deep-link"
				return res, true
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
		return res, true
	}
	result := s.FocusApp(sess.Agent)
	if result.OK {
		res.OK = true
		return res, true
	}
	reason := result.Reason
	if reason == "" {
		reason = "未能前置应用窗口"
	}
	if deepErr != "" {
		reason = deepErr + "；" + reason
	}
	res.Reason = reason
	return res, true
}

func (s *Server) handleOpenSession(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	key := strings.TrimSpace(body.Key)
	if key == "" {
		writeError(w, http.StatusBadRequest, "缺少会话标识")
		return
	}
	res, found := s.OpenSession(key)
	if !found {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	}
	writeJSON(w, http.StatusOK, res)
}
