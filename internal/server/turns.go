package server

import (
	"net/http"
	"strings"
)

// handleSessionTurns returns the full (non-preview) turn history of one
// visible session for the workbench conversation pane.
func (s *Server) handleSessionTurns(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("sessionKey"))
	if key == "" {
		key = strings.TrimSpace(r.URL.Query().Get("key"))
	}
	if key == "" {
		writeError(w, http.StatusBadRequest, "sessionKey 必填")
		return
	}
	sess, ok := s.Store.GetSession(key)
	if !ok || sess.IsInternal() {
		writeError(w, http.StatusNotFound, "找不到会话")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionKey": key,
		"turnsRev":   s.Store.TurnsRev(),
		"turns":      s.Store.TurnsForSession(key),
	})
}
