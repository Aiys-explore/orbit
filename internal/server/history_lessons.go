package server

import (
	"regexp"
	"strings"
)

// Learn only from explicit board actions. Fingerprints omit action verbs
// and spacing, never client names, class numbers, currencies or dates.
type boardExample struct {
	Scope, Exact, Series string
}

var routePeriod = regexp.MustCompile(`(?i)(?:20[0-9]{2}[-/.年 ]?(?:[01]?[0-9]月?|Q[1-4])|[01]?[0-9]月|第[0-9一二三四五六七八九十百]+集|EP[0-9]{2,4}|Q[1-4])`)
var routeStart = regexp.MustCompile(`^(?:请帮我|帮我|麻烦|请|继续|再|复核|检查|修订|更新|跟进|修改|审阅|核对)+[ ：:]*`)

func routeKeys(title string) (string, string) {
	t := strings.ToLower(strings.Join(strings.Fields(routeStart.ReplaceAllString(strings.TrimSpace(title), "")), ""))
	if len([]rune(t)) < 6 || strings.Contains(t, "…") || workPreview(t) == "" {
		return "", ""
	}
	series := ""
	if routePeriod.MatchString(t) && len([]rune(routePeriod.ReplaceAllString(t, ""))) >= 6 {
		series = judgeHash(routePeriod.ReplaceAllString(t, "#"))
	}
	return judgeHash(t), series
}
func (s *Server) rememberBoard(next *boardData, keys []string) {
	ps, e := s.workProjects(true)
	if e != nil {
		return
	}
	raw, _ := s.nativeRows(ps)
	scope := map[string]string{}
	for _, p := range ps {
		scope[p.ID] = judgeScope(p)
	}
	copy := map[string]boardExample{}
	for k, v := range next.Examples {
		copy[k] = v
	}
	for _, key := range keys {
		delete(copy, key)
		if next.Choices[key] == "" {
			continue
		}
		x, ok := raw[key]
		if !ok {
			continue
		}
		a, b := routeKeys(x.Title)
		if a != "" && x.Title != x.Review {
			copy[key] = boardExample{scope[x.Project], a, b}
		}
	}
	next.Examples = copy
}

type routeChoice struct {
	Project, Work, Label string
	Notice               bool
}
type patterns struct {
	exact, series map[string]routeChoice
	scopes        map[string]string
	protected     map[string]bool
}

func learnPatterns(ps []workProject, raw map[string]historyRow, b *boardData) patterns {
	m := patterns{map[string]routeChoice{}, map[string]routeChoice{}, map[string]string{}, map[string]bool{}}
	for _, p := range ps {
		m.scopes[p.ID] = judgeScope(p)
	}
	add := func(scope, key, series string, to routeChoice) {
		if key == "" || scope == "" || to.Project == "" && !to.Notice {
			return
		}
		h := scope + key
		if prev, ok := m.exact[h]; ok && prev != to {
			m.exact[h] = routeChoice{}
		} else {
			m.exact[h] = to
		}
		// A new month or episode may inherit a project, never a work or exclusion.
		if series != "" {
			h = scope + series
			v := routeChoice{Project: to.Project}
			if to.Notice {
				v = routeChoice{}
			}
			if prev, ok := m.series[h]; ok && prev != v {
				v = routeChoice{}
			}
			m.series[h] = v
		}
	}
	for k, ex := range b.Examples {
		if b.Choices[k] == "" {
			continue
		}
		l := b.Links[k]
		to := routeChoice{Project: l.Project, Work: l.Work, Label: l.Label}
		if b.Choices[k] == "exclude" {
			to = routeChoice{Notice: true}
		} else if to.Project == "" {
			for id, v := range m.scopes {
				if v == ex.Scope {
					to.Project = id
				}
			}
		}
		add(ex.Scope, ex.Exact, ex.Series, to)
	}
	for id, c := range b.Cards {
		for _, k := range c.Source {
			m.protected[k] = true
		}
		if c.Merged == "" || id == c.Merged || c.Hidden {
			continue
		}
		to := routeChoice{Project: c.Project, Work: c.Merged}
		if d, ok := b.Cards[c.Merged]; ok {
			if d.Hidden || d.Merged != "" || d.Project != c.Project {
				continue
			}
			to.Label = d.Original
		}
		a, t := routeKeys(c.Original)
		add(m.scopes[c.Project], a, t, to)
		for _, k := range c.Source {
			if r, ok := raw[k]; ok && r.Project == c.Project && b.allowed(k) {
				a, t = routeKeys(r.Title)
				add(m.scopes[c.Project], a, t, to)
			}
		}
	}
	return m
}
func (m patterns) apply(x historyRow, b *boardData) (historyRow, bool) {
	if m.protected[x.Key] || b.Choices[x.Key] != "" || b.Links[x.Key].Project != "" || !b.allowed(x.Key) {
		return x, false
	}
	if x.Title == x.Review && x.Review != "" {
		return x, false
	}
	a, t := routeKeys(x.Title)
	scope := m.scopes[x.Project]
	to, ok := m.exact[scope+a]
	if !ok && t != "" {
		to, ok = m.series[scope+t]
	}
	if !ok {
		return x, false
	}
	if to.Notice {
		x.Notice = true
		x.Review = "仅提示"
		x.Via = "沿用手动仅提示"
		return x, true
	}
	if to.Project == "" {
		x.Via = "手动样例有冲突"
		x.Review = "归属待确认"
		return x, true
	}
	if m.scopes[to.Project] == "" {
		return x, false
	}
	if to.Work != "" {
		c := b.Cards[to.Work]
		if c.Hidden || c.Merged != "" || c.Status != nil && *c.Status == "done" || !b.targetOK(to.Work, to.Project) {
			return x, false
		}
	}
	x.Project = to.Project
	x.Work = to.Work
	x.Review = ""
	x.Via = "沿用手动归属"
	x.Group = ""
	x.Status = "unknown"
	x.Goal = x.Title
	x.Summary = "沿用相似会话的手动分类，进度待核实"
	if to.Work != "" {
		x.Via = "沿用手动归并"
		if to.Label != "" {
			x.Goal = to.Label
		}
	}
	return x, true
}
