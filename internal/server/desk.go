package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/persist"
	"orbit/internal/store"
)

// Each linked project has one client, any number of task handoffs and a
// bounded index of session state transitions. Never mirror transcript text.
type deskProject struct {
	Icon                       string
	Rules                      []workRule
	Notices                    []notice
	Carry                      bool
	ID, Client, Name, Revision string
	Folders                    []string
	Agents                     bool
}
type deskEvent struct {
	Rule, Slot                                          string
	ID, Kind, Task, Title, Body, Actor, Session, Target string
	At                                                  int64
}
type deskLog struct {
	Events  []deskEvent
	Changes []deskEvent
}
type deskData struct {
	deskProject
	deskLog
}
type deskFile struct {
	Folder, Path, Text, Kind string
	Limited                  bool
}
type deskInput struct {
	Icon                                                                           *string
	Folder, Kind, Filename                                                         string
	Confirm                                                                        bool
	Rule, When                                                                     string
	Months                                                                         int
	Carry                                                                          bool
	Action, Client, ID, Name, Revision, Task, Title, Body, Target, Session, Source string
	Folders                                                                        []string
	Agents                                                                         bool
}

var deskID = regexp.MustCompile("^project-[0-9a-f]{16}$")
var errDesk = errors.New("无法读取项目，请检查本机档案和权限")

func deskDir(client, id string) string {
	return filepath.Join(config.DataDir(), "projects", client, "workspaces", id)
}

func (s *Server) desksLocked() (map[string]*deskData, error) {
	if s.desks != nil {
		return s.desks, nil
	}
	result := map[string]*deskData{}
	clients, err := os.ReadDir(filepath.Join(config.DataDir(), "projects"))
	if err != nil && !os.IsNotExist(err) {
		return nil, errDesk
	}
	for _, c := range clients {
		if !c.IsDir() || !validClient(c.Name()) {
			continue
		}
		dirs, err := os.ReadDir(deskDir(c.Name(), ""))
		if err != nil && !os.IsNotExist(err) {
			return nil, errDesk
		}
		for _, d := range dirs {
			if !d.IsDir() || !deskID.MatchString(d.Name()) {
				continue
			}
			dir := deskDir(c.Name(), d.Name())
			p := new(deskData)
			raw, err := os.ReadFile(filepath.Join(dir, "project.json"))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil || json.Unmarshal(raw, &p.deskProject) != nil || p.Client != c.Name() || p.ID != d.Name() {
				return nil, errDesk
			}
			raw, err = os.ReadFile(filepath.Join(dir, "activity.json"))
			if !os.IsNotExist(err) && (err != nil || json.Unmarshal(raw, &p.Changes) != nil) {
				return nil, errDesk
			}
			files, err := os.ReadDir(filepath.Join(dir, "handoff"))
			if err != nil {
				return nil, errDesk
			}
			for _, f := range files {
				if !f.Type().IsRegular() || !strings.HasPrefix(f.Name(), "event-") || !strings.HasSuffix(f.Name(), ".md") {
					continue
				}
				raw, err := os.ReadFile(filepath.Join(dir, "handoff", f.Name()))
				var ev deskEvent
				line, body, ok := strings.Cut(string(raw), "\n\n")
				if err != nil || !ok || json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(line, "<!-- orbit "), " -->")), &ev) != nil || ev.ID+".md" != f.Name() {
					return nil, errDesk
				}
				_, text, _ := strings.Cut(body, "\n")
				ev.Body = strings.TrimSpace(text)
				p.Events = append(p.Events, ev)
			}
			sort.Slice(p.Events, func(i, j int) bool { return p.Events[i].At < p.Events[j].At })
			result[p.ID] = p
		}
	}
	s.desks = result
	return result, nil
}
func validClient(id string) bool {
	return projectKey.MatchString(id) && strings.HasPrefix(id, "client-")
}

func localDeskPath(path string) bool {
	return filepath.IsAbs(path) && !strings.HasPrefix(path, `\\`) && !strings.HasPrefix(path, "//") && !strings.Contains(strings.TrimPrefix(path, filepath.VolumeName(path)), ":")
}
func deskInside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && filepath.IsLocal(rel)
}
func deskFolder(path string) (string, error) {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	if !localDeskPath(path) {
		return "", errors.New("请填写本机文件夹的绝对路径")
	}
	path = filepath.Clean(path)
	real, e := filepath.EvalSymlinks(path)
	if e != nil || !localDeskPath(real) || filepath.Dir(real) == real {
		return "", errors.New("请选可读取的本机项目子目录")
	}
	fi, e := os.Stat(real)
	if e != nil || !fi.IsDir() {
		return "", errors.New("文件夹不可用")
	}
	return real, nil
}
func (s *Server) saveDeskLocked(all map[string]*deskData, in deskInput) (*deskData, error) {
	p := all[in.ID]
	create := in.ID == ""
	if create {
		p = &deskData{deskProject: deskProject{ID: store.NewID("project"), Client: in.Client}}
	} else if p == nil || p.Client != in.Client || p.Revision != in.Revision {
		return nil, errors.New("项目已变化，请刷新")
	}
	cfg := p.deskProject
	if in.Icon != nil {
		switch *in.Icon {
		case "", "📁", "📊", "📚", "💼", "🧩", "🎬", "🛠️", "🌱":
			cfg.Icon = *in.Icon
		default:
			return nil, errors.New("请选择列表中的图标")
		}
	}
	cfg.Name = strings.TrimSpace(in.Name)
	cfg.Revision = store.NewID("revision")
	cfg.Agents = in.Agents
	cfg.Carry = in.Carry
	cfg.Folders = []string{}
	if cfg.Name == "" || len(cfg.Name) > 320 || strings.ContainsAny(cfg.Name, "\n\r") || len(in.Folders) > 24 || create && len(in.Folders) == 0 {
		return nil, errors.New("请给项目起名并选择 1 至 24 个文件夹")
	}
	for _, f := range in.Folders {
		dir, err := deskFolder(f)
		if err != nil {
			return nil, err
		}
		overlap := func(other string) bool { return deskInside(dir, other) || deskInside(other, dir) }
		for _, other := range all {
			if other.ID == p.ID {
				continue
			}
			for _, folder := range other.Folders {
				if overlap(folder) {
					return nil, errors.New("这个目录与另一项目重叠，请先解除原关联")
				}
			}
		}
		for _, folder := range cfg.Folders {
			if overlap(folder) {
				return nil, errors.New("同一目录或其子目录无需重复添加")
			}
		}
		cfg.Folders = append(cfg.Folders, dir)
	}
	if !create && !slices.Equal(p.Folders, cfg.Folders) {
		if err := s.pauseJudgeOnMove(p.ID); err != nil {
			return nil, err
		}
	}
	dir := deskDir(cfg.Client, cfg.ID)
	if os.MkdirAll(filepath.Join(dir, "handoff"), 0700) != nil || persist.WriteJSON(filepath.Join(dir, "project.json"), cfg) != nil {
		return nil, errDesk
	}
	p.deskProject = cfg
	all[p.ID] = p
	return p, nil
}

// Check both the reported directory and the resolved directory. Do not
// attribute sessions through junctions into another project.
func (p *deskData) matches(sess model.Session) bool {
	if sess.IsInternal() || !localDeskPath(sess.CWD) {
		return false
	}
	cwd := deskLongPath(sess.CWD)
	for _, root := range p.Folders {
		root = deskLongPath(root)
		if !deskInside(root, cwd) {
			continue
		}
		real, err := filepath.EvalSymlinks(sess.CWD)
		if err == nil && deskInside(root, real) {
			return true
		}
	}
	return false
}
func (s *Server) syncDeskLocked(p *deskData) error {
	if len(p.Folders) == 0 {
		return nil
	}
	latest := map[string]string{}
	for _, ev := range p.Changes {
		latest[ev.Session] = ev.Kind
	}
	var add []deskEvent
	for _, sess := range s.Store.Sessions() {
		if latest[sess.Key] == string(sess.Status) || !s.boardRead().matches(p, sess) {
			continue
		}
		at := sess.LastEventAt
		if at <= 0 {
			at = sess.UpdatedAt
		}
		add = append(add, deskEvent{ID: store.NewID("change"), Kind: string(sess.Status), Session: sess.Key, Actor: sess.Agent, At: at})
	}
	if len(add) == 0 {
		return nil
	}
	changes := append(p.Changes, add...)
	sort.SliceStable(changes, func(i, j int) bool { return changes[i].At < changes[j].At })
	if len(changes) > 600 {
		changes = changes[len(changes)-600:]
	}
	if persist.WriteJSON(filepath.Join(deskDir(p.Client, p.ID), "activity.json"), changes) != nil {
		return errDesk
	}
	p.Changes = changes
	return nil
}
func (s *Server) WatchProjects(ctx context.Context) {
	updates, stop := s.Store.Subscribe()
	defer stop()
	for {
		s.projectMu.Lock()
		all, _ := s.desksLocked()
		for _, p := range all {
			_ = s.syncDeskLocked(p)
		}
		s.projectMu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-updates:
		}
	}
}

// The user opts into sharing individual assignments with MCP clients.
// Only the task queue is visible via MCP, never memoranda or chat content.
func (p *deskData) tasks() []deskEvent {
	result := []deskEvent{}
	index := map[string]int{}
	for _, ev := range p.Events {
		if ev.Kind == "offer" {
			index[ev.Task] = len(result)
			result = append(result, ev)
			continue
		}
		if i, ok := index[ev.Task]; ok {
			prev := result[i]
			if ev.Kind == "progress" {
				ev.Target = prev.Target
			}
			result[i] = ev
		}
	}
	return result
}
func (p *deskData) appendWork(in deskInput, who model.Session) (deskEvent, error) {
	fail := func(msg string) (deskEvent, error) { return deskEvent{}, errors.New(msg) }
	ev := deskEvent{ID: store.NewID("event"), Kind: in.Action, Task: in.Task, Title: strings.TrimSpace(in.Title), Body: strings.TrimSpace(in.Body), Actor: who.Agent, Session: who.Key, Target: strings.TrimSpace(in.Target), At: time.Now().UnixMilli()}
	if n := len(p.Events); n > 0 {
		ev.At = max(ev.At, p.Events[n-1].At+1)
	}
	if len(ev.Title) > 320 || strings.ContainsAny(ev.Title+ev.Target, "\r\n") || len(ev.Body) > 12000 || len(ev.Target) > 120 {
		return fail("请精简标题和说明")
	}
	if ev.Kind == "offer" {
		if who.Key != "" || ev.Title == "" {
			return fail("请填写待办事项")
		}
		ev.Task = store.NewID("job")
		ev.Rule, ev.Slot = in.Rule, in.Source
	} else {
		var prev deskEvent
		for _, t := range p.tasks() {
			if t.Task == ev.Task {
				prev = t
			}
		}
		if prev.ID == "" || prev.Kind == "finish" {
			return fail("未找到可操作的任务")
		}
		if prev.ID != in.Revision {
			return fail("任务已更新，请重新读取")
		}
		ev.Title = prev.Title
		ev.Rule, ev.Slot = prev.Rule, prev.Slot
		free := prev.Kind == "offer" || prev.Kind == "handoff"
		switch ev.Kind {
		case "claim":
			if who.Key == "" || !free || (prev.Target != "" && prev.Target != who.Agent && prev.Target != who.Key) {
				return fail("任务已被认领或指定了其他接手人")
			}
			ev.Target = ""
			if ev.Body == "" {
				ev.Body = prev.Body
			}
		case "handoff", "progress", "finish":
			if who.Key != "" && (free || prev.Session != who.Key || ev.Kind == "finish") {
				return fail("只有认领会话可更新或交接，结束需用户确认")
			}
			if ev.Body == "" {
				return fail("请写明进度或交接说明")
			}
			if ev.Kind != "handoff" {
				ev.Target = ""
			}
		default:
			return fail("不支持的任务操作")
		}
	}
	if ev.Target != "" {
		switch ev.Target {
		case "codex", "minimax-code", "claude", "zcode", "deepseek":
		default:
			return fail("请选择支持的接手 Agent")
		}
	}
	dir, err := os.OpenRoot(filepath.Join(deskDir(p.Client, p.ID), "handoff"))
	if err != nil {
		return deskEvent{}, errDesk
	}
	defer dir.Close()
	meta := ev
	meta.Body = ""
	header, _ := json.Marshal(meta)
	text := "<!-- orbit " + string(header) + " -->\n\n# " + time.UnixMilli(ev.At).Format("2006-01-02 15:04") + " · " + ev.Title + " · " + ev.Actor + " · " + ev.Kind + "\n\n" + ev.Body + "\n"
	if projectWrite(dir, ev.ID+".md", text) != nil {
		return deskEvent{}, errDesk
	}
	p.Events = append(p.Events, ev)
	return ev, nil
}

func (s *Server) agentProject(c agentCallerPayload, args map[string]any) (any, string) {
	who, ok := s.resolveCaller(c)
	if !ok || who.CWD == "" || who.IsInternal() || (c.Client != "" && normalizeClient(c.Client) != who.Agent) {
		return nil, "未识别到当前项目会话"
	}
	s.projectMu.Lock()
	defer s.projectMu.Unlock()
	all, err := s.desksLocked()
	if err != nil {
		return nil, err.Error()
	}
	for _, p := range all {
		if !s.boardRead().allowed(who.Key) || !p.Agents || !p.matches(who) {
			continue
		}
		str := func(k string) string { v, _ := args[k].(string); return v }
		action := str("action")
		var brief deskBrief
		if p.Carry && (action == "list" || action == "claim") && (c.MetaSessionID != "" || c.EnvSessionID != "") {
			brief, err = p.briefLocked()
			if err != nil {
				return nil, err.Error()
			}
		}
		switch action {
		case "list":
			tasks := []deskEvent{}
			for _, t := range p.tasks() {
				if t.Kind != "finish" {
					tasks = append(tasks, t)
				}
			}
			res := map[string]any{"tasks": tasks, "self": who.Key}
			if brief.Text != "" {
				res["context"] = brief.Text
			}
			return res, ""
		case "claim", "progress", "handoff":
			ev, e := p.appendWork(deskInput{Action: action, Task: str("task"), Revision: str("revision"), Body: str("body"), Target: str("target")}, who)
			if e != nil {
				return nil, e.Error()
			}
			if brief.Text != "" {
				return struct {
					deskEvent
					Context string `json:"context"`
				}{ev, "认领前的交接背景，以本次认领结果为准。\n" + brief.Text}, ""
			}
			return ev, ""
		default:
			return nil, "仅支持查看、认领、进度和交接"
		}
	}
	return nil, "当前会话目录未关联，或项目未开放 Agent 协作"
}

type deskSession struct {
	Key, Agent, Title, Status string
	At                        int64
}

func (s *Server) handleDesk(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in deskInput
	if r.Header.Get("X-Orbit-Token") == "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&in) != nil || !validClient(in.Client) {
		writeError(w, 400, "请选择客户档案")
		return
	}
	if fi, e := os.Stat(filepath.Join(config.DataDir(), "projects", in.Client, "README.md")); e != nil || !fi.Mode().IsRegular() {
		writeError(w, 404, "客户档案不存在")
		return
	}
	if in.Action == "pickFolder" {
		folder, err := deskPickFolder()
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
		writeJSON(w, 200, map[string]string{"folder": folder})
		return
	}
	if in.Action == "discover" || in.Action == "files" {
		folders, err := s.deskScanFolders(in)
		if err != nil {
			status := http.StatusBadRequest
			if err == errDeskMissing {
				status = http.StatusNotFound
			}
			if err == errDesk {
				status = http.StatusInternalServerError
			}
			writeError(w, status, err.Error())
			return
		}
		writeJSON(w, 200, deskDiscover(folders, in.Action == "files"))
		return
	}
	s.projectMu.Lock()
	defer s.projectMu.Unlock()
	all, err := s.desksLocked()
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if in.Action == "list" {
		items := []deskProject{}
		for _, p := range all {
			if p.Client == in.Client {
				items = append(items, p.deskProject)
			}
		}
		sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
		writeJSON(w, 200, items)
		return
	}
	p := all[in.ID]
	if in.Action == "save" {
		p, err = s.saveDeskLocked(all, in)
		if err != nil {
			writeError(w, 400, err.Error())
			return
		}
	} else if p == nil || p.Client != in.Client {
		writeError(w, 404, "未找到项目")
		return
	}
	switch in.Action {
	case "compare":
		s.compareLocked(w, r, p, in.Revision)
		return
	case "createDocument":
		if err := p.createDocument(in); err != nil {
			writeError(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]string{"created": in.Filename})
		return
	case "turns":
		sess, ok := s.Store.GetSession(in.Session)
		if !ok || !s.boardRead().matches(p, sess) {
			writeError(w, 409, "会话目录已变化")
			return
		}
		writeJSON(w, 200, s.Store.TurnsForSession(sess.Key))
		return
	case "rule", "occur", "snooze", "skip", "pause", "remind", "silence":
		if e := p.cadence(in, time.Now()); e != nil {
			writeError(w, 409, e.Error())
			return
		}
	case "offer", "finish", "handoff":
		in.Rule = ""
		in.Source = ""
		if _, err := p.appendWork(in, model.Session{Agent: "我"}); err != nil {
			writeError(w, 409, err.Error())
			return
		}
	case "read", "save":
	default:
		writeError(w, 400, "不支持的项目操作")
		return
	}
	if s.syncDeskLocked(p) != nil {
		writeError(w, 500, errDesk.Error())
		return
	}
	sessions := []deskSession{}
	models := []model.Session{}
	board := s.boardRead()
	var spaces []workProject
	for _, d := range all {
		var q workProject
		q.deskProject = d.copyConfig()
		spaces = append(spaces, q)
	}
	native, _ := s.effectiveRows(spaces, board)
	for _, v := range native {
		if x := v.resolve(board); board.allowed(x.Key) && x.Project == p.ID {
			sessions = append(sessions, deskSession{Key: x.Key, Agent: x.Agent, Title: x.Title, Status: "历史", At: x.At})
		}
	}
	archived, _ := s.archiveIndex(false)
	for _, sess := range s.Store.Sessions() {
		if _, ok := archived[sess.Key]; ok {
			continue
		}
		if _, ok := native[sess.Key]; ok {
			continue
		}
		if board.matches(p, sess) {
			if in.Action == "read" {
				sess.HookPIDs = nil
				models = append(models, sess)
			}
			title := sess.AppTitle
			if title == "" {
				title = model.Truncate(sess.Title, 100)
			}
			sessions = append(sessions, deskSession{Key: sess.Key, Agent: sess.Agent, Title: title, Status: string(sess.Status), At: sess.LastEventAt})
		}
	}
	sort.Slice(sessions, func(i, j int) bool { return sessions[i].At > sessions[j].At })
	writeJSON(w, 200, map[string]any{"project": p.deskProject, "sessions": sessions, "projectSessions": models, "changes": board.filter(p.ID, p.Changes), "events": p.Events, "tasks": p.tasks(), "due": p.dueNow(time.Now())})
}
