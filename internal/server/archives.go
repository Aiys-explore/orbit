package server

import (
	"net/http"
	"orbit/internal/hooks"
	"orbit/internal/model"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Published maps are immutable. Absence from the limited active index never proves archival.
type archiveCache struct {
	sync.Mutex
	next    time.Time
	rows    map[string]string
	warning string
}

func (s *Server) archiveIndex(force bool) (map[string]string, string) {
	c := &s.archives
	c.Lock()
	defer c.Unlock()
	if !force && time.Now().Before(c.next) {
		return c.rows, c.warning
	}
	next := map[string]string{}
	var warnings []string
	for _, src := range []struct{ agent, path, query string }{
		{"codex", filepath.Join(filepath.Dir(hooks.CodexConfigPath()), "state_5.sqlite"), "SELECT id,cwd FROM threads WHERE archived=1"},
		{"minimax-code", minimaxStateDBPath(), "SELECT session_id,workspace_dir FROM local_runtime_sessions WHERE archived=1 AND session_kind='conversation'"},
	} {
		prefix := src.agent + ":"
		if _, err := os.Stat(src.path); os.IsNotExist(err) && c.rows == nil {
			continue
		}
		data, err := sqliteRows(src.path, src.query, 2)
		if err != nil {
			missing := false
			for k, v := range c.rows {
				if strings.HasPrefix(k, prefix) {
					next[k] = v
					missing = true
				}
			}
			if _, stat := os.Stat(src.path); missing || !os.IsNotExist(stat) {
				warnings = append(warnings, src.agent)
			}
			continue
		}
		for _, a := range data {
			next[prefix+a[0]] = strings.TrimPrefix(a[1], `\\?\`)
		}
	}
	c.rows, c.next, c.warning = next, time.Now().Add(90*time.Second), strings.Join(warnings, "、")
	return c.rows, c.warning
}

func (s *Server) filterArchived(snap *model.Snapshot) {
	archived, _ := s.archiveIndex(false)
	if len(archived) == 0 {
		return
	}
	snap.Sessions = slices.DeleteFunc(snap.Sessions, func(v model.Session) bool {
		_, ok := archived[v.Key]
		return ok && !slices.ContainsFunc(snap.Approvals, func(a model.Approval) bool { return a.SessionKey == v.Key })
	})
}

func (s *Server) syncSessions(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Orbit-Token") == "" {
		writeError(w, 401, "unauthorized")
		return
	}
	ps, err := s.workProjects(true)
	if err != nil {
		writeError(w, 500, "无法读取项目")
		return
	}
	_, warn := s.archiveIndex(true)
	s.history.Lock()
	s.history.next = time.Time{}
	s.history.Unlock()
	_, warning := s.nativeRows(ps)
	if warn != "" {
		warning = warn + " 归档索引不可用，已保留上次状态"
	}
	writeJSON(w, 200, map[string]string{"warning": warning})
}
