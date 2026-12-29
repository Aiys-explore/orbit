package server

import (
	"net/http"
	"orbit/internal/model"
	"sort"
	"strings"
	"time"
)

type sessionLink struct {
	Project, Work, Label string
	At                   int64
}

func (b *boardData) targetOK(id, p string) bool {
	if c, ok := b.Cards[id]; ok {
		return c.Project == p && !c.Hidden && c.Merged == ""
	}
	return strings.HasPrefix(id, p+":") || strings.HasPrefix(id, "auto:"+p+":")
}
func (b *boardData) visible(key, id string) bool {
	link := b.Links[key]
	return b.allowed(key) && (link.Project == "" || link.Project == id)
}

// An explicit link is only for work attribution. It never authorizes a new
// working directory, tool access, MCP task claims or injected project briefs.
func (b *boardData) matches(p *deskData, sess model.Session) bool {
	if !b.visible(sess.Key, p.ID) {
		return false
	}
	return b.Links[sess.Key].Project == p.ID || p.matches(sess)
}
func (b *boardData) owner(ps []workProject, sess model.Session, dirs map[string]int) int {
	if l := b.Links[sess.Key]; l.Project != "" {
		for i, p := range ps {
			if p.ID == l.Project {
				return i
			}
		}
		return -1
	}
	return workOwner(ps, sess, dirs)
}
func (s *Server) handleLibrary(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Orbit-Token") == "" || !s.authorized(r) {
		writeError(w, 401, "unauthorized")
		return
	}
	ps, e := s.workProjects(true)
	b := s.boardRead()
	if e != nil || b.Revision < 0 {
		writeError(w, 500, "无法读取工作范围")
		return
	}
	type item struct {
		Key, Agent, Title, Folder, Project, Choice, Work, Label string
		At                                                      int64
		Review, Goal, Via, Reason                               string
		Native                                                  bool
		Included, Pinned                                        bool
	}
	rows := []item{}
	native, warning := s.effectiveRows(ps, b)
	for _, v := range native {
		x := v.resolve(b)
		l := b.Links[x.Key]
		rows = append(rows, item{Key: x.Key, Agent: x.Agent, Title: x.Title, Folder: x.Folder, Project: x.Project, Choice: b.Choices[x.Key], Work: l.Work, Label: l.Label, At: x.At, Via: x.Via, Reason: x.Reason, Included: b.allowed(x.Key) && !x.Notice, Pinned: l.Project != "", Native: true, Review: x.Review, Goal: x.Goal})
	}
	dirs := map[string]int{}
	stored := s.Store.Sessions()
	s.ApplyTitles(stored)
	archived, _ := s.archiveIndex(false)
	for _, v := range stored {
		if _, ok := archived[v.Key]; ok {
			continue
		}
		if _, ok := native[v.Key]; ok {
			continue
		}
		if v.IsInternal() {
			continue
		}
		title := v.AppTitle
		if title == "" {
			title = v.Title
		}
		if title == "" {
			title = v.LastMessage
		}
		title = workPreview(title)
		if title == "" {
			title = v.Agent + " · " + model.Truncate(v.SessionID, 12)
		}
		l := b.Links[v.Key]
		x := item{Key: v.Key, Agent: v.Agent, Title: model.Truncate(title, 120), Folder: v.CWD, At: max(v.LastEventAt, v.UpdatedAt), Choice: b.Choices[v.Key], Work: l.Work, Label: l.Label, Pinned: l.Project != ""}
		if i := b.owner(ps, v, dirs); i >= 0 {
			x.Project = ps[i].ID
		}
		x.Included = b.allowed(v.Key)
		rows = append(rows, x)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].At == rows[j].At {
			return rows[i].Key < rows[j].Key
		}
		return rows[i].At > rows[j].At
	})
	book, busy := s.reviewSettings()
	state := book.State
	if book.Enabled && book.Day == time.Now().Format("2006-01-02") && book.Calls >= 12 {
		state = "今日复核已达 12 批，明日继续"
	}
	if busy {
		state = "复核中"
	}
	writeJSON(w, 200, map[string]any{"projectTags": b.ProjectTags, "review": map[string]any{"enabled": book.Enabled, "learn": book.Learn, "state": state, "examples": len(b.Examples)}, "warning": warning, "rows": rows, "revision": b.Revision})
}
