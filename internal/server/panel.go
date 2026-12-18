package server

import "net/http"

func (s *Server) handlePanelOpen(w http.ResponseWriter, r *http.Request) {
	if s.OpenPanel != nil {
		s.OpenPanel()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
