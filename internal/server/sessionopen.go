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
	sess, ok := s.Store.GetSession(key)
	if !ok {
		writeError(w, http.StatusNotFound, "会话不存在")
		return
	}
	resp := map[string]any{
		"ok":        false,
		"agent":     sess.Agent,
		"sessionId": sess.SessionID,
	}
	defer func() {
		entry := map[string]any{
			"op":        "open-session",
			"key":       key,
			"agent":     sess.Agent,
			"sessionId": sess.SessionID,
			"action":    resp["action"],
			"ok":        resp["ok"],
		}
		if reason, ok := resp["reason"].(string); ok && reason != "" {
			entry["reason"] = reason
		}
		appendActionLog(entry)
	}()
	switch sess.Agent {
	case "codex":
		resp["action"] = "deep-link"
		if !isUUID(sess.SessionID) {
			resp["reason"] = "该会话 ID 不是 Codex 线程 UUID，无法直接跳转"
			writeJSON(w, http.StatusOK, resp)
			return
		}
		if s.OpenURL == nil {
			resp["reason"] = "当前环境不支持打开会话链接"
			writeJSON(w, http.StatusOK, resp)
			return
		}
		link := "codex://threads/" + sess.SessionID
		if err := s.OpenURL(link); err != nil {
			resp["reason"] = "无法打开 Codex 会话：" + err.Error()
			writeJSON(w, http.StatusOK, resp)
			return
		}
		resp["ok"] = true
	case "zcode", "minimax-code":
		resp["action"] = "foreground"
		if s.FocusApp == nil {
			resp["reason"] = "当前环境不支持窗口前置"
			writeJSON(w, http.StatusOK, resp)
			return
		}
		result := s.FocusApp(sess.Agent)
		if !result.OK {
			reason := result.Reason
			if reason == "" {
				reason = "未能前置应用窗口"
			}
			resp["reason"] = reason
			writeJSON(w, http.StatusOK, resp)
			return
		}
		resp["ok"] = true
	default:
		resp["action"] = "none"
		resp["reason"] = "该 Agent 暂不支持从 Orbit 跳转"
	}
	writeJSON(w, http.StatusOK, resp)
}
