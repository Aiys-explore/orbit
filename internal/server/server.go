package server

import (
	"crypto/subtle"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"orbit/docs"
	"orbit/internal/acp"
	"orbit/internal/agentlogo"
	"orbit/internal/brand"
	"orbit/internal/config"
	"orbit/internal/hooks"
	"orbit/internal/hud"
	"orbit/internal/mcpconfig"
	"orbit/internal/model"
	"orbit/internal/openapp"
	"orbit/internal/store"
	"orbit/internal/update"
	"orbit/internal/web"
)

// Server exposes the local HTTP API and web UI.
type Server struct {
	Glance          hud.GlanceStore
	Store           *store.Store
	Token           string
	Exe             string
	ACP             *acp.Manager
	Version         string
	OpenURL         func(string) error
	FocusApp        func(string) openapp.FocusResult
	OpenPanel       func()
	Desktop         http.HandlerFunc
	Shutdown        func()
	RestartArgs     []string
	UpdateClient    *update.Client
	tasks           *taskManager
	mux             *http.ServeMux
	titles          externalTitleCache
	transcripts     transcriptCache
	hudClientsCache hudClientCache
	mailboxes       mailboxRegistry
	pidAlive        func(int) bool
	sendMu          sync.Mutex
	taskIdemMu      sync.Mutex
}

// New builds the HTTP handler.
func New(st *store.Store, token, exe, version string, acpMgr *acp.Manager) *Server {
	s := &Server{
		Store:    st,
		Token:    token,
		Exe:      exe,
		ACP:      acpMgr,
		Version:  version,
		OpenURL:  openapp.OpenURL,
		FocusApp: openapp.FocusAgent,
		tasks:    newTaskManager(config.TasksFile(), agentTaskMaxConcurrent),
		pidAlive: defaultPIDAlive,
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", s.handleIndex)
	mux.HandleFunc("GET /hooks-harness.html", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
		_, _ = w.Write([]byte(docs.HooksHarness))
	})
	mux.HandleFunc("GET /app.js", s.handleAsset("app.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /bot.js", s.handleAsset("bot.js", "text/javascript; charset=utf-8"))
	mux.HandleFunc("GET /style.css", s.handleAsset("style.css", "text/css; charset=utf-8"))
	mux.HandleFunc("GET /logo/{agent}", s.handleLogo)
	mux.HandleFunc("GET /brand-icon.png", s.handleBrandIcon)
	mux.HandleFunc("GET /favicon.ico", s.handleFavicon)
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/companion", s.auth(s.handleCompanion))
	mux.HandleFunc("POST /api/companion/usage", s.auth(s.handleUsage))
	mux.HandleFunc("GET /api/state", s.auth(s.handleState))
	for _, method := range []string{"GET", "POST"} {
		mux.HandleFunc(method+" /api/hud", s.auth(func(w http.ResponseWriter, r *http.Request) {
			if s.Desktop == nil {
				writeError(w, http.StatusServiceUnavailable, "桌面灵动岛未启动")
				return
			}
			s.Desktop(w, r)
		}))
	}
	mux.HandleFunc("GET /api/events", s.auth(s.handleEvents))
	mux.HandleFunc("POST /api/hooks/{agent}", s.auth(s.handleHook))
	mux.HandleFunc("POST /api/approvals/{id}/resolve", s.auth(s.handleResolveApproval))
	mux.HandleFunc("POST /api/messages", s.auth(s.handleMessage))
	mux.HandleFunc("POST /api/mailbox/pair", s.auth(s.handleMailbox))
	mux.HandleFunc("POST /api/mailbox/revoke", s.auth(s.handleMailbox))
	mux.HandleFunc("GET /api/mailbox/config/{agent}", s.auth(s.handleMailboxConfig))
	mux.HandleFunc("GET /api/sessions/turns", s.auth(s.handleSessionTurns))
	mux.HandleFunc("GET /api/sessions/transcript", s.auth(s.handleSessionTranscript))
	mux.HandleFunc("POST /api/sessions/open", s.auth(s.handleOpenSession))
	mux.HandleFunc("POST /api/panel/open", s.auth(s.handlePanelOpen))
	mux.HandleFunc("POST /api/shutdown", s.auth(s.handleShutdown))
	mux.HandleFunc("GET /api/update", s.auth(s.handleUpdateCheck))
	mux.HandleFunc("POST /api/update", s.auth(s.handleUpdateApply))
	mux.HandleFunc("POST /api/agent-tools/{name}", s.auth(s.handleAgentTool))
	mux.HandleFunc("GET /api/agent-tasks", s.auth(s.handleAgentTasksList))
	mux.HandleFunc("POST /api/agent-tasks", s.auth(s.handleAgentTaskCreate))
	mux.HandleFunc("POST /api/clients/{agent}/install", s.auth(s.handleInstall))
	mux.HandleFunc("POST /api/clients/{agent}/uninstall", s.auth(s.handleUninstall))
	mux.HandleFunc("POST /api/acp/start", s.auth(s.handleACPStart))
	mux.HandleFunc("POST /api/acp/stop", s.auth(s.handleACPStop))
	mux.HandleFunc("GET /api/settings", s.auth(s.handleGetSettings))
	mux.HandleFunc("POST /api/settings", s.auth(s.handleSaveSettings))
	mux.HandleFunc("GET /api/autostart", s.auth(s.handleGetAutostart))
	mux.HandleFunc("POST /api/autostart", s.auth(s.handleSetAutostart))
	s.mux = mux
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !allowLocalRequest(r.Host, r.Header.Get("Origin")) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	s.mux.ServeHTTP(w, r)
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(r) {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func (s *Server) authorized(r *http.Request) bool {
	token := r.Header.Get("X-Orbit-Token")
	if token == "" {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
			token = strings.TrimPrefix(auth, "Bearer ")
		}
	}
	if token == "" {
		token = r.URL.Query().Get("token")
	}
	if token == "" || s.Token == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(token), []byte(s.Token)) == 1
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	s.serveAsset(w, r, "index.html", "text/html; charset=utf-8")
}

func (s *Server) handleAsset(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.serveAsset(w, r, name, contentType)
	}
}

func (s *Server) handleLogo(w http.ResponseWriter, r *http.Request) {
	data, ok := agentlogo.PNG(r.PathValue("agent"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(data)
}

func (s *Server) handleBrandIcon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(brand.PNG())
}

func (s *Server) handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "image/x-icon")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(brand.ICO())
}

func (s *Server) serveAsset(w http.ResponseWriter, r *http.Request, name, contentType string) {
	data, err := fs.ReadFile(web.Assets(), name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"version": s.Version,
		"pid":     os.Getpid(),
	})
}

// handleShutdown lets the local CLI or uninstaller stop a running daemon.
// The response is written before the shutdown hook runs.
func (s *Server) handleShutdown(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	if s.Shutdown != nil {
		go s.Shutdown()
	}
}

func (s *Server) snapshot() model.Snapshot {
	return s.snapshotWithClients(hooks.AllStatus(s.Exe))
}

func (s *Server) snapshotWithClients(discovered []model.ClientInfo) model.Snapshot {
	settings := config.LoadSettings()
	clients := slices.Clone(discovered)
	for i := range clients {
		mcpconfig.ApplyStatus(&clients[i], s.Exe)
	}
	acpStatus := s.ACP.Status(settings.ACPCommand)
	snap := s.Store.Snapshot(clients, acpStatus)
	s.ApplyTitles(snap.Sessions)
	s.mailboxSnapshot(&snap)
	return snap
}

// hudClientRefreshInterval bounds how often the HUD snapshot refreshes the
// per-Agent installation rows. The HUD polls about ten times a second; a
// short cache avoids reading hook configs on every tick while still dropping
// an uninstalled Agent from the capsule within a few seconds.
const hudClientRefreshInterval = 8 * time.Second

type hudClientCache struct {
	mu         sync.Mutex
	at         time.Time
	clients    []model.ClientInfo
	refreshing bool
}

func (s *Server) hudClients(now time.Time) []model.ClientInfo {
	c := &s.hudClientsCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.clients == nil {
		c.clients = hooks.AllStatus(s.Exe)
		c.at = now
	} else if !c.refreshing && (now.Before(c.at) || now.Sub(c.at) >= hudClientRefreshInterval) {
		// Never scan a large PATH on a Win32 render tick. Readers can safely
		// use the previous immutable discovery rows until this pass finishes.
		c.refreshing = true
		go func() {
			next := hooks.AllStatus(s.Exe)
			c.mu.Lock()
			c.clients, c.at, c.refreshing = next, now, false
			c.mu.Unlock()
		}()
	}
	return c.clients
}

// HudSnapshot returns the lightweight snapshot polled by the floating HUD. It
// carries no panel-only ACP status and filters sessions of agents that are no
// longer installed, using the cached installation rows above.
func (s *Server) HudSnapshot() model.Snapshot {
	snap := s.Store.HUDSnapshot(s.hudClients(time.Now()))
	// Preserve unknown legacy records in storage, but don't count them
	// as activity for roles outside the installed catalog.
	present := func(id string) bool {
		return slices.ContainsFunc(snap.Clients, func(c model.ClientInfo) bool { return c.Agent == id && c.Installed })
	}
	snap.Sessions = slices.DeleteFunc(snap.Sessions, func(v model.Session) bool { return !present(v.Agent) })
	snap.Approvals = slices.DeleteFunc(snap.Approvals, func(a model.Approval) bool { return !present(a.Agent) })
	s.ApplyCachedTitles(snap.Sessions)
	return snap
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.snapshot())
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}
