package server

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"orbit/internal/hooks"
	"orbit/internal/model"
)

// zcodeTasksDBPath returns ZCode's task index that stores the titles shown in
// the ZCode app.
func zcodeTasksDBPath() string {
	cfg := hooks.ZCodeConfigPath()
	return filepath.Join(filepath.Dir(filepath.Dir(cfg)), "v2", "tasks-index.sqlite")
}

// minimaxStateDBPath returns MiniMax Code's runtime state database that stores
// conversation titles.
func minimaxStateDBPath() string {
	cfg := hooks.MiniMaxConfigPath()
	return filepath.Join(filepath.Dir(cfg), "v2", "sqlite", "runtime-state.sqlite")
}

// zcodeSessionTitles reads the conversation titles shown by ZCode. The app
// displays title when title_overridden is 1, otherwise cli_title.
func zcodeSessionTitles() map[string]string {
	rows, err := sqliteRows(zcodeTasksDBPath(),
		"SELECT task_id, title, cli_title, title_overridden FROM tasks", 4)
	if err != nil {
		return nil
	}
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		id := strings.TrimSpace(row[0])
		if id == "" {
			continue
		}
		name := strings.TrimSpace(row[2])
		if strings.TrimSpace(row[3]) == "1" {
			name = strings.TrimSpace(row[1])
		}
		if name != "" {
			names[id] = name
		}
	}
	return names
}

// minimaxSessionTitles reads the conversation titles shown by MiniMax Code.
func minimaxSessionTitles() map[string]string {
	rows, err := sqliteRows(minimaxStateDBPath(),
		"SELECT session_id, title FROM local_runtime_sessions", 2)
	if err != nil {
		return nil
	}
	names := make(map[string]string, len(rows))
	for _, row := range rows {
		id := strings.TrimSpace(row[0])
		name := strings.TrimSpace(row[1])
		if id != "" && name != "" {
			names[id] = name
		}
	}
	return names
}

func hasAgentSession(sessions []model.Session, agent string) bool {
	for i := range sessions {
		if sessions[i].Agent == agent {
			return true
		}
	}
	return false
}

// applyAgentTitles replaces titles of one agent's sessions with the names
// shown in that agent's app. Sessions without an app title keep their existing
// hook title.
func applyAgentTitles(sessions []model.Session, agent string, names map[string]string) {
	if len(names) == 0 {
		return
	}
	for i := range sessions {
		if sessions[i].Agent != agent {
			continue
		}
		if name := names[sessions[i].SessionID]; name != "" {
			sessions[i].Title = name
			sessions[i].AppTitle = name
		}
	}
}

// TitleRefreshInterval bounds how often the agent apps' title stores are
// re-read. The HUD asks for a snapshot about ten times a second, while
// opening the title stores is comparatively expensive.
const TitleRefreshInterval = 5 * time.Second

type externalTitleCache struct {
	reloadMu   sync.Mutex
	indexPath  string
	indexStamp os.FileInfo
	indexedAt  time.Time
	mu         sync.RWMutex
	at         time.Time
	codex      map[string]string
	zcode      map[string]string
	minimax    map[string]string
}

func (c *externalTitleCache) read() (codex, zcode, minimax map[string]string, fresh bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	fresh = !c.at.IsZero() && time.Since(c.at) < TitleRefreshInterval
	return c.codex, c.zcode, c.minimax, fresh
}

// reload reads the title stores without holding the lock, then swaps the
// cached maps in. Blocking sqlite reads therefore never stall readers.
func (c *externalTitleCache) reload(now time.Time) (codex, zcode, minimax map[string]string) {
	// A panel refresh and the background timer can coincide. Serialize the
	// slow reads without taking the HUD's read lock.
	c.reloadMu.Lock()
	defer c.reloadMu.Unlock()
	if !c.at.IsZero() && !now.Before(c.at) && now.Sub(c.at) < time.Second {
		return c.codex, c.zcode, c.minimax
	}
	path := filepath.Join(codexHomeDir(), "session_index.jsonl")
	index, err := os.Stat(path)
	// Bound reuse even if a writer preserves the timestamp. SQLite stores
	// are still queried because changes can reside entirely in the WAL.
	if err == nil && path == c.indexPath && c.indexStamp != nil && now.Sub(c.indexedAt) < time.Minute && !now.Before(c.indexedAt) &&
		index.Size() == c.indexStamp.Size() && index.ModTime() == c.indexStamp.ModTime() {
		codex = c.codex
	} else {
		codex = codexThreadNames()
		c.indexPath, c.indexStamp, c.indexedAt = path, index, now
		if codex == nil {
			c.indexStamp = nil
		}
	}
	zcode = zcodeSessionTitles()
	minimax = minimaxSessionTitles()
	c.mu.Lock()
	c.codex, c.zcode, c.minimax, c.at = codex, zcode, minimax, now
	c.mu.Unlock()
	return codex, zcode, minimax
}

func applyTitleMaps(sessions []model.Session, codex, zcode, minimax map[string]string) {
	applyCodexThreadNamesWith(sessions, codex)
	if hasAgentSession(sessions, "zcode") {
		applyAgentTitles(sessions, "zcode", zcode)
	}
	if hasAgentSession(sessions, "minimax-code") {
		applyAgentTitles(sessions, "minimax-code", minimax)
	}
}

// ApplyTitles aligns session titles with the names shown in each agent app
// (Codex, ZCode, MiniMax Code) and records them as AppTitle. It refreshes the
// cached title maps when they are stale, so it must not be called on a UI
// thread; the HUD uses ApplyCachedTitles instead.
func (s *Server) ApplyTitles(sessions []model.Session) {
	codex, zcode, minimax, fresh := s.titles.read()
	if !fresh {
		codex, zcode, minimax = s.titles.reload(time.Now())
	}
	applyTitleMaps(sessions, codex, zcode, minimax)
}

// ApplyCachedTitles is the non-blocking variant used by the HUD snapshot
// callback: it only applies the last loaded title maps and never opens the
// agent apps' stores.
func (s *Server) ApplyCachedTitles(sessions []model.Session) {
	codex, zcode, minimax, _ := s.titles.read()
	applyTitleMaps(sessions, codex, zcode, minimax)
}

// RefreshTitles reloads the cached title maps in the background.
func (s *Server) RefreshTitles() {
	s.titles.reload(time.Now())
}
