package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"time"

	"orbit/internal/model"
)

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	updates, cancel := s.Store.Subscribe()
	defer cancel()

	var last []model.ClientInfo
	send := func(changesOnly bool) bool {
		clients := s.hudClients(time.Now())
		if changesOnly && reflect.DeepEqual(last, clients) {
			return true
		}
		last = clients
		data, err := json.Marshal(s.snapshotWithClients(clients))
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: state\ndata: %s\n\n", data); err != nil {
			return false
		}
		if target := s.pendingView.Load(); target != nil && time.Now().Before(target.until) {
			if _, err := fmt.Fprint(w, "event: panel-target\ndata: ready\n\n"); err != nil {
				return false
			}
		}
		flusher.Flush()
		return true
	}
	if !send(false) {
		return
	}
	// Detect installs/removals even when no session produces an event.
	discovery := time.NewTicker(2 * time.Second)
	defer discovery.Stop()
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-discovery.C:
			s.expireMailboxes()
			if !send(true) {
				return
			}
		case <-updates:
			if !send(false) {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}
