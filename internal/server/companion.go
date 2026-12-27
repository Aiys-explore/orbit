package server

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"time"

	"orbit/internal/hud"
)

func (s *Server) handleUsage(w http.ResponseWriter, r *http.Request) {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	d.DisallowUnknownFields()
	var sample *hud.GlanceSample
	if d.Decode(&sample) != nil || sample == nil || d.Decode(new(any)) != io.EOF || !s.Glance.Publish(*sample, time.Now()) {
		http.Error(w, "invalid usage summary", http.StatusBadRequest)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// Never put prompts, titles, paths, identifiers, or action parameters into
// the view consumed by a third-party host. Actions stay in the workbench.
func (s *Server) handleCompanion(w http.ResponseWriter, r *http.Request) {
	snap := s.HudSnapshot()
	s.mailboxSnapshot(&snap)
	summary := hud.Summarize(snap)
	agents := []map[string]any{}
	tasks := []map[string]any{}
	for _, m := range hud.DesktopAgents(snap) {
		connected := false
		for _, c := range snap.Clients {
			if c.Agent == m.Agent {
				connected = c.HooksInstalled
				break
			}
		}
		name := ""
		var latest int64
		paired := 0
		for _, v := range snap.Sessions {
			if v.Agent == m.Agent && v.Mailbox {
				paired++
			}
			if v.Agent == m.Agent && v.UpdatedAt >= latest {
				latest = v.UpdatedAt
				name = v.Model
			}
		}
		agents = append(agents, map[string]any{"agent": m.Agent, "model": name, "count": m.Count, "status": m.Status, "connected": connected, "paired": paired})
	}
	for i, t := range s.tasks.List() {
		if i >= 5 {
			break
		}
		tasks = append(tasks, map[string]any{"agent": t.Agent, "state": t.State, "durationMs": t.DurationMs})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]any{"agents": agents, "tasks": tasks, "working": summary.Working, "pending": summary.Pending,
		"hostStarted": os.Getenv("ORBIT_LAUNCHER") == "magpie"})
}
