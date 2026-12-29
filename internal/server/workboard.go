package server

import (
	"encoding/json"
	"net/http"
	"orbit/internal/config"
	"orbit/internal/persist"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Snapshots are immutable after publication. The agent never writes this file.
type boardState struct {
	sync.Mutex
	current *boardData
}
type boardData struct {
	ProjectTags map[string][]string     `json:",omitempty"`
	Examples    map[string]boardExample `json:",omitempty"`
	Revision    int64
	Policy      int64
	Manual      bool
	Choices     map[string]string
	Links       map[string]sessionLink
	Cards       map[string]boardCard
	Order       []string
}
type boardCard struct {
	Project    string
	Original   string
	Source     []string
	Custom     bool
	Hidden     bool
	Merged     string
	Parent     string
	Title      *string
	Status     *string
	Notes      *string
	Due        *int64
	Estimate   *float64
	Importance *int
	Waiting    *string
	Tags       *string
	Depends    *[]string
}

func (b *boardData) allowed(key string) bool {
	return key == "" || b.Choices[key] == "include" || (!b.Manual && b.Choices[key] != "exclude")
}
func (b *boardData) restricted() bool {
	if b.Manual || len(b.Links) > 0 {
		return true
	}
	for _, x := range b.Choices {
		if x == "exclude" {
			return true
		}
	}
	return false
}
func boardPath() string { return filepath.Join(config.DataDir(), "work-board.json") }
func (s *Server) boardRead() *boardData {
	a := &s.board
	a.Lock()
	defer a.Unlock()
	if a.current == nil {
		b := &boardData{}
		raw, e := os.ReadFile(boardPath())
		if e != nil && !os.IsNotExist(e) || e == nil && json.Unmarshal(raw, b) != nil {
			return &boardData{Revision: -1, Manual: true}
		}
		a.current = b
	}
	return a.current
}
func (b *boardData) valid() bool {
	for id, c := range b.Cards {
		if id == "" || c.Project == "" || c.Title != nil && strings.TrimSpace(*c.Title) == "" || c.Importance != nil && (*c.Importance < 1 || *c.Importance > 3) || c.Estimate != nil && (*c.Estimate < 0 || *c.Estimate > 100000) || c.Due != nil && (*c.Due < 0 || *c.Due > 253402300799999) {
			return false
		}
		if c.Status != nil {
			switch *c.Status {
			case "todo", "active", "blocked", "decision", "done", "unknown":
			default:
				return false
			}
		}
		for _, k := range []string{c.Merged, c.Parent} {
			if k != "" && (k == id || b.Cards[k].Project != c.Project) {
				return false
			}
		}
	}
	for _, chain := range []bool{true, false} {
		seen := map[string]int{}
		var visit func(string) bool
		visit = func(k string) bool {
			if k == "" || seen[k] == 2 {
				return true
			}
			if seen[k] == 1 {
				return false
			}
			seen[k] = 1
			c := b.Cards[k]
			if chain {
				if !visit(c.Merged) || !visit(c.Parent) {
					return false
				}
			} else if c.Depends != nil {
				for _, dep := range *c.Depends {
					if !visit(dep) {
						return false
					}
				}
			}
			seen[k] = 2
			return true
		}
		for k := range b.Cards {
			if !visit(k) {
				return false
			}
		}
	}
	return true
}
func (s *Server) handleBoard(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Orbit-Token") == "" || !s.authorized(r) {
		writeError(w, 401, "unauthorized")
		return
	}
	old := s.boardRead()
	if old.Revision < 0 {
		writeError(w, 500, "工作记录无法读取，已暂停写入")
		return
	}
	var in struct {
		Revision             int64
		Action, Key, Choice  string
		Keys                 []string
		Projects             []string
		Project, Work, Label string
		Manual               bool
		Cards                map[string]boardCard
		Order                []string
	}
	if r.Method != "POST" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&in) != nil {
		writeError(w, 400, "无效请求")
		return
	}
	next := *old
	switch in.Action {
	case "tags":
		if len(in.Keys) < 1 || len(in.Keys) > 500 || len(in.Projects) > 64 {
			writeError(w, 400, "请核对标签数量")
			return
		}
		projects, e := s.workProjects(false)
		allowed := map[string]bool{}
		for _, p := range projects {
			allowed[p.ID] = true
		}
		for _, id := range in.Projects {
			if !allowed[id] || e != nil {
				writeError(w, 400, "项目已变化，请刷新")
				return
			}
			delete(allowed, id)
		}
		next.ProjectTags = map[string][]string{}
		for k, v := range old.ProjectTags {
			next.ProjectTags[k] = v
		}
		for _, k := range in.Keys {
			if len(k) > 4096 || (!strings.HasPrefix(k, "session:") && !strings.HasPrefix(k, "work:")) {
				writeError(w, 400, "无效的标签目标")
				return
			}
			if len(in.Projects) == 0 {
				delete(next.ProjectTags, k)
			} else {
				next.ProjectTags[k] = in.Projects
			}
		}
	case "cards":
		if in.Cards == nil {
			writeError(w, 400, "缺少工作")
			return
		}
		next.Cards = in.Cards
		next.Order = in.Order
		if !next.valid() {
			writeError(w, 400, "请检查工作属性或循环依赖")
			return
		}
	case "batch":
		if len(in.Keys) == 0 || len(in.Keys) > 5000 || len(in.Label) > 2048 || len(in.Work) > 4096 {
			writeError(w, 400, "请核对会话数量和目标")
			return
		}
		if in.Project != "" {
			ps, e := s.workProjects(false)
			ok := false
			for _, p := range ps {
				if p.ID == in.Project {
					ok = true
				}
			}
			if e != nil || !ok || in.Choice != "include" || in.Work != "" && (!old.targetOK(in.Work, in.Project) || strings.TrimSpace(in.Label) == "") {
				writeError(w, 409, "目标已变化，请刷新后重试")
				return
			}
		} else if in.Work != "" {
			writeError(w, 400, "请选择项目")
			return
		}
		next.Choices = map[string]string{}
		for k, v := range old.Choices {
			next.Choices[k] = v
		}
		next.Links = map[string]sessionLink{}
		for k, v := range old.Links {
			next.Links[k] = v
		}
		for _, key := range in.Keys {
			sess, ok := s.librarySession(key)
			if !ok || sess.IsInternal() || key == "" {
				writeError(w, 409, "部分会话已不可用，未更新任何会话")
				return
			}
			switch in.Choice {
			case "include", "exclude":
				next.Choices[key] = in.Choice
			case "auto":
				delete(next.Choices, key)
				delete(next.Links, key)
			default:
				writeError(w, 400, "无效选择")
				return
			}
			if in.Project != "" {
				next.Links[key] = sessionLink{Project: in.Project, Work: in.Work, Label: in.Label, At: time.Now().UnixMilli()}
			}
		}
		next.Policy++
	case "session", "default":
		next.Choices = map[string]string{}
		for k, v := range old.Choices {
			next.Choices[k] = v
		}
		if in.Action == "default" {
			next.Manual = in.Manual
		} else {
			sess, ok := s.librarySession(in.Key)
			if !ok || sess.IsInternal() || in.Key == "" {
				writeError(w, 400, "会话不可用")
				return
			}
			switch in.Choice {
			case "include", "exclude":
				next.Choices[in.Key] = in.Choice
			case "auto":
				delete(next.Choices, in.Key)
				next.Links = map[string]sessionLink{}
				for k, v := range old.Links {
					if k != in.Key {
						next.Links[k] = v
					}
				}
			default:
				writeError(w, 400, "选择无效")
				return
			}
		}
		next.Policy++
	default:
		writeError(w, 400, "未知操作")
		return
	}
	if in.Action == "batch" {
		s.rememberBoard(&next, in.Keys)
	} else if in.Action == "session" {
		s.rememberBoard(&next, []string{in.Key})
	}
	next.Revision++
	j := &s.autoJudge
	if next.Policy != old.Policy {
		j.Lock()
		defer j.Unlock()
	}
	a := &s.board
	a.Lock()
	defer a.Unlock()
	if old != a.current || old.Revision != in.Revision {
		writeError(w, 409, "工作已在其他窗口更新，请刷新后重试")
		return
	}
	if persist.WriteCompactJSON(boardPath(), &next) != nil {
		writeError(w, 500, "未能保存工作")
		return
	}
	a.current = &next
	if next.Policy != old.Policy {
		j.load()
		if j.Cancel != nil {
			j.Cancel()
		}
		for id, r := range j.Entries {
			if r.Enabled && id != defaultJudgeKey {
				j.Dirty[id] = time.Now()
			}
		}
	}
	writeJSON(w, 200, &next)
}

// With exclusions active, never reuse a summary with excluded or unverifiable evidence.
func allowedHistory(r judgeFile, p workProject, b *boardData) judgeFile {
	if !b.restricted() {
		return r
	}
	visible := map[string]bool{}
	for _, sig := range p.Signals {
		visible[judgeHash(sig)] = true
	}
	allowed := map[string]bool{}
	var works []savedWork
	for _, w := range r.Works {
		ok := len(w.Refs) > 0
		for _, ref := range w.Refs {
			key := r.Sources[ref]
			if key == "" && !visible[ref] || !b.visible(key, p.ID) {
				ok = false
				break
			}
		}
		if ok {
			allowed[w.Title] = true
			works = append(works, w)
		}
	}
	for i, w := range works {
		var deps []string
		for _, d := range w.Depends {
			if allowed[d] {
				deps = append(deps, d)
			}
		}
		if len(deps) != len(w.Depends) {
			works[i].Depends = deps
			works[i].Wait = "请核对前置条件"
			works[i].Status = "unknown"
		}
	}
	r.Works = works
	return r
}

func (b *boardData) filter(project string, events []deskEvent) []deskEvent {
	if !b.restricted() {
		return events
	}
	out := make([]deskEvent, 0, len(events))
	for _, e := range events {
		if b.visible(e.Session, project) {
			out = append(out, e)
		}
	}
	return out
}
