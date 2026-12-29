package server

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"weak"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/store"
)

type workSignal struct {
	At      int64  `json:"at"`
	Session string `json:"session"`
	Agent   string `json:"agent"`
	Text    string `json:"text"`
	Kind    string `json:"kind"`
}
type workProject struct {
	Patrol []patrolItem `json:",omitempty"`
	deskData
	HistoryEnabled bool
	History        []historyRow           `json:",omitempty"`
	Linked         map[string]sessionLink `json:"Linked,omitempty"`
	Analysis       *autoReport            `json:"analysis,omitempty"`
	Signals        []workSignal
}
type workSnapshot struct {
	Archived map[string]bool `json:"archived,omitempty"`
	Board    *boardData      `json:"board"`
	Projects []workProject   `json:"projects"`
	Sessions []model.Session `json:"sessions"`
}

// Keep only attribution for turns missed by the status-transition log.
// Weak owners isolate server instances without extending their lifetimes.
// The store remains the sole source of text, including after pruning.
type workBinding struct {
	owner         weak.Pointer[Server]
	project, turn string
}

var workBindings struct {
	sync.Mutex
	ring [store.MaxTurnsTotal]workBinding
	next int
}

func workRole(event string) string {
	switch event {
	case "UserPromptSubmit":
		return model.TurnRoleUser
	case "Stop":
		return model.TurnRoleAssistant
	}
	return ""
}

func workOwner(projects []workProject, sess model.Session, dirs map[string]int) int {
	if sess.SessionID == "" || sess.SessionID == "unknown" || sess.Agent == "" || sess.Key != sess.Agent+":"+sess.SessionID || sess.IsInternal() {
		return -1
	}
	if i, ok := dirs[sess.CWD]; ok {
		return i
	}
	found := -1
	for i := range projects {
		if projects[i].matches(sess) {
			if found >= 0 {
				return -1
			}
			found = i
		}
	}
	if dirs != nil {
		dirs[sess.CWD] = found
	}
	return found
}

// Copy under projectMu. Path resolution and HTTP writes run outside the lock.
func (s *Server) workProjects(logs bool) ([]workProject, error) {
	s.projectMu.Lock()
	defer s.projectMu.Unlock()
	desks, err := s.desksLocked()
	if err != nil {
		return nil, err
	}
	out := make([]workProject, 0, len(desks))
	for _, p := range desks {
		cp := workProject{Signals: []workSignal{}}
		cp.ID, cp.Client, cp.Folders = p.ID, p.Client, p.Folders
		if logs {
			cp.deskProject = p.copyConfig()
			cp.Events = append([]deskEvent{}, p.Events...)
			cp.Changes = append([]deskEvent{}, p.Changes...)
		}
		out = append(out, cp)
	}
	return out, nil
}

func (s *Server) recordWorkSignal(sess model.Session) {
	role := workRole(sess.LastEvent)
	if role == "" || sess.LastEventAt <= 0 || sess.IsInternal() || (!localDeskPath(sess.CWD) && s.boardRead().Links[sess.Key].Project == "") {
		return
	}
	turns := s.Store.TurnsForSession(sess.Key)
	if len(turns) == 0 {
		return
	}
	t := turns[len(turns)-1]
	if t.Role != role || t.At != sess.LastEventAt || t.SessionKey != sess.Key || t.ID == "" || model.Truncate(t.Text, 500) != sess.LastMessage {
		return
	}
	projects, err := s.workProjects(false)
	if err != nil {
		return
	}
	i := s.boardRead().owner(projects, sess, nil)
	// A negative binding prevents later folder assignment from silently
	// importing an unrelated prompt as the latest turn.
	project := ""
	if i >= 0 {
		project = projects[i].ID
	}
	current, ok := s.Store.GetSession(sess.Key)
	if !ok || current.IsInternal() || current.CWD != sess.CWD || current.LastEventAt != sess.LastEventAt || current.LastEvent != sess.LastEvent || current.LastMessage != sess.LastMessage {
		return
	}
	if project != "" && s.boardRead().allowed(sess.Key) {
		s.inheritSettings(project, projects)
		s.markJudge(project)
	}
	b := workBinding{weak.Make(s), project, t.ID}
	workBindings.Lock()
	defer workBindings.Unlock()
	workBindings.ring[workBindings.next] = b
	workBindings.next = (workBindings.next + 1) % len(workBindings.ring)
}

var workPrivate = regexp.MustCompile(`(?i)password|passwd|密[码钥]|口令|令牌|凭据|secret|private[ _-]?key|api[ _-]?key|token|authorization|bearer\s|cookie|sk-[a-z0-9_-]{12}|[a-z0-9_/-]{36,}`)

func workPreview(text string) string {
	if workPrivate.MatchString(text) || strings.HasPrefix(strings.TrimSpace(text), model.AgentMessagePrefix) || model.IsRuntimeNoticePrompt(text) {
		return ""
	}
	return model.Truncate(strings.Join(strings.Fields(text), " "), store.TurnPreviewRunes)
}

type workMoment struct {
	key string
	at  int64
}

func (s *Server) handleWorkSignals(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Orbit-Token") == "" || !s.authorized(r) {
		writeError(w, 401, "unauthorized")
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		writeError(w, 405, "method not allowed")
		return
	}
	out, err := s.workSnapshot()
	if err != nil {
		writeError(w, 500, errDesk.Error())
		return
	}
	for i := range out.Projects {
		p := &out.Projects[i]
		p.Analysis = s.judgeReport(*p)
	}
	archived, _ := s.archiveIndex(false)
	for _, p := range out.Projects {
		if p.Analysis != nil {
			for _, w := range p.Analysis.Works {
				for _, k := range w.SessionKeys {
					if _, ok := archived[k]; ok {
						out.Archived[k] = true
					}
				}
			}
		}
	}
	s.attachPatrol(&out)
	attachHistoryClocks(out.Projects)
	writeJSON(w, 200, out)
}

func (s *Server) workSnapshot() (workSnapshot, error) {
	projects, err := s.workProjects(true)
	if err != nil {
		return workSnapshot{}, err
	}
	owners := map[workMoment]string{}
	board := s.boardRead()
	if board.Revision < 0 {
		return workSnapshot{}, errDesk
	}
	out := workSnapshot{Board: board, Projects: []workProject{}, Sessions: []model.Session{}}
	for _, p := range projects {
		for _, ev := range p.Changes {
			m := workMoment{ev.Session, ev.At}
			if id, ok := owners[m]; ok && id != p.ID {
				owners[m] = ""
			} else {
				owners[m] = p.ID
			}
		}
		if !validClient(p.Client) {
			continue
		}
		fi, e := os.Lstat(filepath.Join(config.DataDir(), "projects", p.Client, "README.md"))
		if e == nil && fi.Mode().IsRegular() {
			p.Changes = board.filter(p.ID, p.Changes)
			out.Projects = append(out.Projects, p)
		}
	}
	sort.Slice(out.Projects, func(i, j int) bool { return out.Projects[i].ID < out.Projects[j].ID })
	bound := map[string]string{}
	owner := weak.Make(s)
	workBindings.Lock()
	for _, b := range workBindings.ring {
		if b.owner == owner {
			bound[b.turn] = b.project
		}
	}
	workBindings.Unlock()
	// Hooks can arrive without a project change record. Across restarts,
	// recover only previously judged signals in the exact same project scope.
	seen := map[string]map[string]bool{}
	a := &s.autoJudge
	a.Lock()
	a.load()
	for _, p := range out.Projects {
		if r, ok := a.Entries[p.ID]; ok && r.Scope == judgeScope(p) {
			seen[p.ID] = map[string]bool{}
			for _, h := range r.Seen {
				seen[p.ID][h] = true
			}
		}
	}
	a.Unlock()
	cutoff := time.Now().UnixMilli() - store.TurnRetentionMs
	// Resolve a shared working directory once per request, never across polls.
	history, _ := s.workRows(out.Projects, board)
	dirs := map[string]int{}
	for _, sess := range s.Store.Sessions() {
		if x, ok := history[sess.Key]; ok && x.resolve(board).Project == "" {
			continue
		}
		if !board.allowed(sess.Key) {
			continue
		}
		i := board.owner(out.Projects, sess, dirs)
		if i < 0 {
			continue
		}
		p := &out.Projects[i]
		if x, ok := history[sess.Key]; ok && x.resolve(board).Project != p.ID {
			continue
		}
		turns := s.Store.TurnsForSession(sess.Key)
		current, ok := s.Store.GetSession(sess.Key)
		if !ok || current.IsInternal() || current.CWD != sess.CWD || current.LastEventAt != sess.LastEventAt {
			continue
		}
		// Titles and LastMessage may have followed the session from another CWD.
		safe := model.Session{
			Key: sess.Key, Agent: sess.Agent, SessionID: sess.SessionID, CWD: sess.CWD,
			Status: sess.Status, LastEventAt: sess.LastEventAt, UpdatedAt: sess.UpdatedAt,
		}
		link := board.Links[sess.Key]
		if link.Project == p.ID {
			if p.Linked == nil {
				p.Linked = map[string]sessionLink{}
			}
			p.Linked[sess.Key] = link
			safe.Title = workPreview(sess.Title)
			safe.AppTitle = workPreview(sess.AppTitle)
			safe.CWD = ""
		}
		out.Sessions = append(out.Sessions, safe)
		at := sess.LastEventAt
		if at <= 0 {
			at = sess.UpdatedAt
		}
		if at > 0 && sess.Status != "" {
			p.Signals = append(p.Signals, workSignal{at, sess.Key, sess.Agent, string(sess.Status), "status"})
		}
		for j, t := range turns {
			if t.At < cutoff || t.SessionKey != sess.Key || (t.Role != model.TurnRoleUser && t.Role != model.TurnRoleAssistant) {
				continue
			}
			id, known := bound[t.ID]
			if !known {
				// Old turns have no CWD. Skip ambiguous millisecond collisions.
				if (j > 0 && turns[j-1].At == t.At) || (j+1 < len(turns) && turns[j+1].At == t.At) {
					continue
				}
				id, known = owners[workMoment{sess.Key, t.At}]
				if !known && len(seen[p.ID]) > 0 {
					if text := workPreview(t.Text); text != "" && seen[p.ID][judgeHash(workSignal{t.At, sess.Key, sess.Agent, text, t.Role})] {
						id, known = p.ID, true
					}
				}
				if !known && sess.UpdatedAt == sess.LastEventAt && t.At == sess.LastEventAt && t.Role == workRole(sess.LastEvent) && model.Truncate(t.Text, 500) == sess.LastMessage {
					id = p.ID
				}
			}
			if id != p.ID && link.Project != p.ID {
				continue
			}
			if text := workPreview(t.Text); text != "" {
				p.Signals = append(p.Signals, workSignal{t.At, sess.Key, sess.Agent, text, t.Role})
			}
		}
	}
	sort.Slice(out.Sessions, func(i, j int) bool { return out.Sessions[i].Key < out.Sessions[j].Key })
	for i := range out.Projects {
		list := out.Projects[i].Signals
		sort.SliceStable(list, func(i, j int) bool {
			if list[i].At != list[j].At {
				return list[i].At > list[j].At
			}
			return list[i].Session < list[j].Session
		})
		if len(list) > 120 {
			out.Projects[i].Signals = list[:120]
		}
	}
	s.attachHistory(&out)
	archived, _ := s.archiveIndex(false)
	out.Archived = map[string]bool{}
	mark := func(k string) {
		if _, ok := archived[k]; ok {
			out.Archived[k] = true
		}
	}
	for _, card := range board.Cards {
		for _, key := range card.Source {
			mark(key)
		}
	}
	for _, v := range out.Sessions {
		mark(v.Key)
	}
	for _, p := range out.Projects {
		for _, v := range p.Changes {
			mark(v.Session)
		}
	}
	return out, nil
}
