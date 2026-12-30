package server

import (
	"encoding/json"
	"net/http"
	"orbit/internal/config"
	"orbit/internal/hooks"
	"orbit/internal/model"
	"orbit/internal/persist"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Native history is a read-only index. Never insert old messages into the
// hook store, dispatch queue, project briefs or automatic cloud analysis.
type historyEntry struct {
	Group, Title, Goal, Status, Summary, Review string
	At                                          int64
}
type historyProfile struct {
	Scope   string
	Enabled bool
	Entries map[string]historyEntry
}
type historyRow struct {
	Clock   *historyClock `json:",omitempty"`
	Pending bool          `json:",omitempty"`
	Parts   []segmentPart `json:",omitempty"`
	historyEntry
	Key, Agent, Folder, Project, Work string
	fingerprint                       string
	Via, Reason                       string
	Notice, Empty                     bool
	fresh                             bool
}
type historyIndex struct {
	sync.Mutex
	profiles map[string]historyProfile
	retained map[string]historyRow
	rows     map[string]historyRow
	next     time.Time
	scope    string
	warning  string
}

func historyPath() string { return filepath.Join(config.DataDir(), "history-index.json") }
func (h *historyIndex) load() bool {
	if h.profiles != nil {
		return true
	}
	data, e := os.ReadFile(historyPath())
	m := map[string]historyProfile{}
	if !os.IsNotExist(e) && (e != nil || json.Unmarshal(data, &m) != nil || m == nil) {
		return false
	}
	h.profiles = m
	return true
}
func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Project, Revision string
		Enabled           bool
	}
	if r.Header.Get("X-Orbit-Token") == "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&in) != nil {
		writeError(w, 400, "请核对项目")
		return
	}
	ps, e := s.workProjects(true)
	if e == nil {
		for _, p := range ps {
			if p.ID != in.Project || p.Revision != in.Revision || len(p.Folders) == 0 {
				continue
			}
			h := &s.history
			h.Lock()
			defer h.Unlock()
			if !h.load() {
				writeError(w, 500, "历史配置不可用")
				return
			}
			m := map[string]historyProfile{}
			for k, v := range h.profiles {
				m[k] = v
			}
			v := m[p.ID]
			if v.Scope != judgeScope(p) {
				v = historyProfile{Scope: judgeScope(p)}
			}
			v.Enabled = in.Enabled
			m[p.ID] = v
			if persist.WriteCompactJSON(historyPath(), m) != nil {
				writeError(w, 500, "历史配置保存失败")
				return
			}
			h.profiles = m
			h.next = time.Time{}
			h.scope = ""
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
	}
	writeError(w, 409, "项目已变化，请刷新")
}

var historyNoise = regexp.MustCompile(`(?i)清理.{0,6}(磁盘|[c-d]盘)|[c-d]盘.{0,8}清理|卸载软件|乱码修复|重装驱动|^new (chat|session)|^untitled|^新对话|^# |^https?://`)
var historyID = regexp.MustCompile(`^[a-zA-Z0-9_-]{6,150}$`)

// Only group identical, specific deliverables with an explicit period or
// episode. Generic project names and recurring tasks are unsafe merge keys.
var specificPeriod = regexp.MustCompile(`(?i)(?:20[0-9]{2}[-/.年 ]?(?:[01]?[0-9]月?|Q[1-4])|第[0-9一二三四五六七八九十百]+集|\bEP[0-9]{2,4}\b)`)
var stagePrefix = regexp.MustCompile(`^(?:请帮我|请|继续|复核|检查|修订|更新|制作|整理|编写|生成|完成|跟进|修改|审阅|验收)+\s*`)

// Parallel chapter batches share one delivery. Retain the review stage:
// a writing assignment and its independent check are different deliverables.
var batchSeries = regexp.MustCompile(`^(.{3,32}课)(初稿|制作接续|制作)\s*[·｜：:]\s*B[0-9]{2}(?:\s*与\s*B[0-9]{2})?$`)
var parallelReview = regexp.MustCompile(`^(.{4,36}独立(?:文字|画面)复核)\s*[·｜：:]\s*[甲乙丙丁]$`)

func nativeBatch(name string) string {
	if m := batchSeries.FindStringSubmatch(name); m != nil {
		return m[1] + "制作"
	}
	if m := parallelReview.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return ""
}
func nativeGroup(name string) string {
	key := strings.ToLower(strings.Join(strings.Fields(stagePrefix.ReplaceAllString(name, "")), ""))
	if len([]rune(key)) >= 9 && specificPeriod.MatchString(key) {
		return "period:" + key
	}
	return ""
}
func genericSeriesTag(project, name string) bool {
	clean := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }
	head, tail, ok := strings.Cut(name, "-")
	return ok && clean(head) == clean(project) && len([]rune(strings.TrimSpace(tail))) <= 5
}
func classifyNative(project, partition, title string, at int64, prev historyEntry) historyEntry {
	if prev.Title != "" {
		// Retain reviewed group identity, but don't claim an old result still applies.
		if at > prev.At && prev.At > 0 && prev.Review == "" {
			prev.Status = "unknown"
			prev.Summary = "会话有新内容，进度待核实"
		}
		prev.At = at
		return prev
	}
	name := workPreview(title)
	x := historyEntry{Title: model.Truncate(name, 88), At: at, Status: "unknown"}
	switch {
	case name == "" || len([]rune(name)) < 4:
		x.Review = "信息不足"
	case historyNoise.MatchString(name):
		x.Review = "建议仅提示"
	case partition != "" && !strings.EqualFold(project, partition):
		x.Review = "分区与项目不同"
	case strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(project)) || genericSeriesTag(project, name):
		x.Review = "只有项目名"
	case partition == "" && !strings.Contains(strings.ToLower(strings.ReplaceAll(name, " ", "")), strings.ToLower(strings.ReplaceAll(project, " ", ""))):
		x.Review = "仅目录匹配"
	default:
		x.Goal = x.Title
		x.Group = nativeGroup(name)
		x.Summary = "原生分区或标题与项目一致，进度待核实"
		if batch := nativeBatch(name); batch != "" {
			x.Goal = batch
			x.Group = "batch:" + batch
			x.Summary = "同系列分批工作，整批进度待核实"
		}
	}
	return x
}

// MiniMax judge sessions now run in the user's project folder so MiniMax
// groups them under that project. Exclude those prompts from Orbit's own
// work-history index; a user conversation merely mentioning a marker later in
// the text is not matched.
func minimaxJudgeFilter() string {
	markers := model.MiniJudgePromptMarkers()
	conds := make([]string, 0, len(markers))
	for _, marker := range markers {
		marker = strings.ReplaceAll(marker, "'", "''")
		conds = append(conds, `instr(m.data_json,'"msg_content":"`+marker+`')>0`)
	}
	return ` AND NOT EXISTS (SELECT 1 FROM local_runtime_message_rows m WHERE m.session_id=s.session_id AND m.role='user' AND (` + strings.Join(conds, " OR ") + `))`
}

func nativeSources() ([][]string, []string) {
	var all [][]string
	var warnings []string
	root := filepath.Dir(hooks.CodexConfigPath())
	sources := []struct{ agent, path, sql string }{
		{"codex", filepath.Join(root, "state_5.sqlite"), "SELECT id,cwd,substr(coalesce(nullif(name,''),title),1,240),coalesce(updated_at_ms,updated_at*1000),'' FROM threads WHERE archived=0 AND source IN ('vscode','cli') ORDER BY updated_at DESC LIMIT 5000"},
		{"minimax-code", minimaxStateDBPath(), "SELECT s.session_id,s.workspace_dir,substr(s.title,1,240),s.updated_at_ms,p.display_name FROM local_runtime_sessions s LEFT JOIN local_runtime_projects p ON s.project_id=p.project_id WHERE s.archived=0 AND s.visibility='visible' AND s.session_kind='conversation' ORDER BY s.updated_at_ms DESC LIMIT 5000"},
	}
	for _, src := range sources {
		if _, err := os.Stat(src.path); os.IsNotExist(err) {
			continue
		}
		var data [][]string
		var e error
		if src.agent == "codex" {
			sql := strings.Replace(src.sql, "'' FROM threads", "'',CASE WHEN tokens_used=0 AND coalesce(first_user_message,'')='' AND coalesce(title,'')='' AND (attached_thread_parent_id IS NOT NULL OR coalesce(name,'')='') THEN 'empty' ELSE '' END FROM threads", 1)
			data, e = sqliteRows(src.path, sql, 6)
		}
		if src.agent == "minimax-code" {
			sql := strings.Replace(src.sql, " ORDER BY ", minimaxJudgeFilter()+" ORDER BY ", 1)
			data, e = sqliteRows(src.path, sql, 5)
		}
		if data == nil || e != nil {
			data, e = sqliteRows(src.path, src.sql, 5)
		}
		if e != nil {
			warnings = append(warnings, src.agent)
			continue
		}
		for _, a := range data {
			if len(a) == 5 {
				a = append(a, "")
			}
			all = append(all, []string{a[0], a[1], a[2], a[3], a[4], src.agent, a[5]})
		}
	}
	return all, warnings
}
func (s *Server) nativeRows(ps []workProject) (map[string]historyRow, string) {
	h := &s.history
	h.Lock()
	defer h.Unlock()
	if !h.load() {
		return nil, "历史配置无法读取"
	}
	var scopes []string
	for i, p := range ps {
		if v := h.profiles[p.ID]; v.Enabled && v.Scope == judgeScope(p) {
			ps[i].HistoryEnabled = true
			scopes = append(scopes, v.Scope)
		}
	}
	if len(scopes) == 0 {
		return nil, ""
	}
	slices.Sort(scopes)
	sig := strings.Join(scopes, ";")
	if time.Now().Before(h.next) && sig == h.scope {
		return h.rows, h.warning
	}
	rows := map[string]historyRow{}
	sources, warn := nativeSources()
	archived, _ := s.archiveIndex(false)
	retained := map[string]historyRow{}
	for k, dir := range archived {
		if !localDeskPath(dir) {
			continue
		}
		agent, sid, _ := strings.Cut(k, ":")
		for _, p := range ps {
			if !p.HistoryEnabled {
				continue
			}
			if prev, ok := h.rows[k]; ok && sig == h.scope && prev.Project == p.ID && prev.Folder == dir {
				retained[k] = prev
				break
			}
			if prev, ok := h.retained[k]; ok && sig == h.scope && prev.Project == p.ID && prev.Folder == dir {
				retained[k] = prev
				break
			}
			if old, ok := h.profiles[p.ID].Entries[k]; ok && old.Title != "" {
				i := workOwner(ps, model.Session{Key: k, Agent: agent, SessionID: sid, CWD: dir}, map[string]int{})
				if i >= 0 && ps[i].ID == p.ID {
					retained[k] = historyRow{historyEntry: old, Key: k, Agent: agent, Folder: dir, Project: p.ID}
				}
			}
		}
	}
	h.retained = retained
	dirs := map[string]int{}
	for _, a := range sources {
		if !historyID.MatchString(a[0]) {
			continue
		}
		key := a[5] + ":" + a[0]
		dir := strings.TrimPrefix(a[1], `\\?\`)
		if !localDeskPath(dir) {
			continue
		}
		i := workOwner(ps, model.Session{Agent: a[5], SessionID: a[0], Key: key, CWD: dir}, dirs)
		if i < 0 || !ps[i].HistoryEnabled {
			continue
		}
		p := ps[i]
		at, _ := strconv.ParseInt(a[3], 10, 64)
		if r, ok := h.rows[key]; ok && sig == h.scope && r.Project == p.ID && r.At == at && dir == r.Folder && r.fingerprint == judgeHash(a) {
			rows[key] = r
			continue
		}
		old := h.profiles[p.ID].Entries[key]
		x := classifyNative(p.Name, a[4], a[2], at, old)
		if at > old.At && old.Review != "" && old.At > 0 && workPreview(a[2]) != "" {
			x.Title = model.Truncate(workPreview(a[2]), 88)
		}
		if x.Title == "" {
			x.Title = a[5] + " · " + model.Truncate(a[0], 12)
		}
		rows[key] = historyRow{historyEntry: x, Key: key, Agent: a[5], Folder: dir, Project: p.ID, fingerprint: judgeHash(a), Empty: a[6] == "empty" && (a[2] == "" || genericSeriesTag(p.Name, a[2]) || old.Review == "旁支或空记录"), fresh: old.Title == ""}
	}
	h.warning = ""
	if len(warn) > 0 {
		h.warning = strings.Join(warn, "、") + " 索引读取失败"
		if sig == h.scope {
			for k, v := range h.rows {
				for _, a := range warn {
					if v.Agent == a {
						rows[k] = v
					}
				}
			}
		}
	}
	for k := range archived {
		delete(rows, k)
	}
	h.rows = rows
	h.scope = sig
	h.next = time.Now().Add(90 * time.Second)
	return rows, h.warning
}
func (s *Server) librarySession(key string) (model.Session, bool) {
	if v, ok := s.Store.GetSession(key); ok {
		return v, true
	}
	ps, e := s.workProjects(true)
	if e != nil {
		return model.Session{}, false
	}
	m, _ := s.nativeRows(ps)
	x, ok := m[key]
	return model.Session{Key: key, SessionID: strings.TrimPrefix(key, x.Agent+":"), Agent: x.Agent, Title: x.Title, CWD: x.Folder}, ok
}
func (x historyRow) resolve(b *boardData) historyRow {
	if x.Notice {
		x.Project = ""
		return x
	}
	if l := b.Links[x.Key]; l.Project != "" {
		if l.Project != x.Project || l.Work != "" {
			x.Group = ""
			x.Goal = x.Title
			x.Summary = "手动指定归属"
			x.Status = "unknown"
		}
		x.Project = l.Project
		x.Work = l.Work
		x.Review = ""
	} else if x.Review != "" && b.Choices[x.Key] != "include" {
		x.Project = ""
	}
	if x.Goal == "" {
		x.Goal = x.Title
	}
	if x.Work == "" && x.Project != "" {
		k := x.Key
		if x.Group != "" {
			k = x.Group
		}
		x.Work = x.Project + ":history:" + judgeHash(k)
	}
	return x
}

func (s *Server) attachHistory(out *workSnapshot) {
	m, _ := s.workRows(out.Projects, out.Board)
	if len(m) == 0 {
		return
	}
	b := out.Board
	idx := map[string]int{}
	for i := range out.Projects {
		idx[out.Projects[i].ID] = i
	}
	sessions := out.Sessions[:0]
	for _, v := range out.Sessions {
		if _, yes := m[v.Key]; !yes {
			sessions = append(sessions, v)
		}
	}
	out.Sessions = sessions
	for _, raw := range m {
		if !b.allowed(raw.Key) {
			continue
		}
		x := raw.resolve(b)
		i, ok := idx[x.Project]
		if !ok {
			continue
		}
		p := &out.Projects[i]
		p.History = append(p.History, x)
		out.Sessions = append(out.Sessions, model.Session{Key: x.Key, Agent: x.Agent, Title: x.Title, SessionID: strings.TrimPrefix(x.Key, x.Agent+":"), UpdatedAt: x.At})
	}
	s.attachSegments(out.Projects, b, m)
	for i := range out.Projects {
		p := &out.Projects[i]
		sort.Slice(p.History, func(i, j int) bool {
			a, b := p.History[i], p.History[j]
			if a.At == b.At {
				return a.Key < b.Key
			}
			return a.At < b.At
		})
	}
}
