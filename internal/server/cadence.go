package server

import (
	"context"
	"errors"
	"net/http"
	"orbit/internal/model"
	"orbit/internal/persist"
	"orbit/internal/store"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Rules live in the project, while each real occurrence is an ordinary job.
// Event rules never infer work from a dormant conversation.
type workRule struct {
	ID, Title, Next, Later, Notified string
	Months, Day                      int
	Paused                           bool
}
type notice struct{ ID, At, Notified string }

func moment(date string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02T15:04", date, time.Local)
	return t
}
func (r workRule) due() string {
	if r.Paused || r.Months == 0 {
		return ""
	}
	if r.Later != "" {
		return r.Later
	}
	return r.Next
}
func (r *workRule) advance() {
	t := moment(r.Next)
	first := time.Date(t.Year(), t.Month()+time.Month(r.Months), 1, t.Hour(), t.Minute(), 0, 0, time.Local)
	last := first.AddDate(0, 1, -1).Day()
	r.Next = first.AddDate(0, 0, min(last, r.Day)-1).Format("2006-01-02T15:04")
	r.Later = ""
	r.Notified = ""
}
func (p *deskData) copyConfig() deskProject {
	cfg := p.deskProject
	cfg.Rules = append([]workRule{}, cfg.Rules...)
	cfg.Notices = append([]notice{}, cfg.Notices...)
	return cfg
}
func (p *deskData) persistConfig(cfg deskProject) error {
	if persist.WriteJSON(filepath.Join(deskDir(p.Client, p.ID), "project.json"), cfg) != nil {
		return errDesk
	}
	p.deskProject = cfg
	return nil
}
func (p *deskData) cadence(in deskInput, now time.Time) error {
	if in.Revision != p.Revision {
		return errors.New("工作已更新，请刷新")
	}
	cfg := p.copyConfig()
	cfg.Revision = store.NewID("revision")
	title := strings.TrimSpace(in.Title)
	valid := func(v string) bool {
		t := moment(v)
		return !t.IsZero() && t.Year() >= 2000 && t.Year() <= 2200 && t.Format("2006-01-02T15:04") == v
	}
	bad := errors.New("请核对工作名称、周期和提醒时间")
	switch in.Action {
	case "rule":
		if title == "" || len(title) > 180 || strings.ContainsAny(title, "\n\r") || len(cfg.Rules) >= 100 {
			return bad
		}
		r := workRule{ID: store.NewID("rule"), Title: title, Months: in.Months}
		switch r.Months {
		case 0:
		case 1, 3, 12:
			if !valid(in.When) {
				return bad
			}
			r.Next = in.When
			r.Day = moment(in.When).Day()
		default:
			return bad
		}
		cfg.Rules = append(cfg.Rules, r)
	case "remind", "silence":
		found := false
		for _, job := range p.tasks() {
			if job.Task == in.Task && job.Kind != "finish" {
				found = true
			}
		}
		if !found {
			return bad
		}
		list := []notice{}
		for _, v := range cfg.Notices {
			if v.ID != in.Task {
				list = append(list, v)
			}
		}
		if in.Action == "remind" {
			if !valid(in.When) || !moment(in.When).After(now) {
				return bad
			}
			list = append(list, notice{ID: in.Task, At: in.When})
		}
		cfg.Notices = list
	default:
		var r *workRule
		for i := range cfg.Rules {
			if cfg.Rules[i].ID == in.Rule {
				r = &cfg.Rules[i]
			}
		}
		if r == nil || (r.Paused && in.Action != "pause") {
			return bad
		}
		switch in.Action {
		case "pause":
			r.Paused = !r.Paused
		case "snooze":
			if r.Months == 0 || !valid(in.When) || !moment(in.When).After(now) {
				return bad
			}
			r.Later = in.When
			r.Notified = ""
		case "skip":
			if r.Months == 0 {
				return bad
			}
			r.advance()
		case "occur":
			label := strings.Replace(r.Next, "T", " ", 1)
			if r.Months == 0 {
				if title == "" {
					return errors.New("请填写本次事件，例如账单号")
				}
				label = title
			}
			// The event and the rule are separate files. Recover from a failed
			// config write without creating the same occurrence twice.
			slot := r.Next
			if slot == "" {
				slot = cfg.ID + in.Revision
			}
			found := false
			for _, e := range p.Events {
				if e.Rule == r.ID && e.Slot == slot {
					found = true
					break
				}
			}
			if !found {
				_, err := p.appendWork(deskInput{Action: "offer", Title: r.Title + " · " + label, Body: in.Body, Rule: r.ID, Source: slot}, model.Session{Agent: "我"})
				if err != nil {
					return err
				}
			}
			if r.Months > 0 {
				r.advance()
			}
		default:
			return bad
		}
	}
	return p.persistConfig(cfg)
}
func (p *deskData) dueNow(now time.Time) int {
	n := 0
	p.pending(now, func(_ string, _ *string) { n++ })
	return n
}
func (p *deskData) pending(now time.Time, fn func(string, *string)) {
	check := func(at string, stamp *string) {
		if t := moment(at); !t.IsZero() && !t.After(now) {
			fn(at, stamp)
		}
	}
	for i := range p.Rules {
		r := &p.Rules[i]
		check(r.due(), &r.Notified)
	}
	if len(p.Notices) == 0 {
		return
	}
	active := map[string]bool{}
	for _, v := range p.tasks() {
		active[v.Task] = v.Kind != "finish"
	}
	for i := range p.Notices {
		v := &p.Notices[i]
		if active[v.ID] {
			check(v.At, &v.Notified)
		}
	}
}
func (s *Server) notifyDue(now time.Time, send func(int) bool) {
	s.projectMu.Lock()
	defer s.projectMu.Unlock()
	all, err := s.desksLocked()
	if err != nil {
		return
	}
	updates := map[*deskData]deskProject{}
	count := 0
	for _, p := range all {
		copy := &deskData{p.copyConfig(), p.deskLog}
		copy.pending(now, func(at string, stamp *string) {
			if *stamp != at {
				*stamp = at
				count++
				updates[p] = copy.deskProject
			}
		})
	}
	if count > 0 && send(count) {
		for p, cfg := range updates {
			_ = p.persistConfig(cfg)
		}
	}
}
func (s *Server) WatchReminders(ctx context.Context, send func(int) bool) {
	timer := time.NewTimer(6 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			s.notifyDue(time.Now(), send)
			timer.Reset(30 * time.Second)
		}
	}
}

func (s *Server) handleDue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.projectMu.Lock()
	defer s.projectMu.Unlock()
	all, e := s.desksLocked()
	if e != nil {
		writeError(w, 500, e.Error())
		return
	}
	type row struct {
		Client, ID, Name string
		Count            int
	}
	out := []row{}
	now := time.Now()
	for _, p := range all {
		if n := p.dueNow(now); n > 0 {
			out = append(out, row{p.Client, p.ID, p.Name, n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	writeJSON(w, 200, out)
}
