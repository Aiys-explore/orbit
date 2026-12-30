package server

import (
	"context"
	"encoding/json"
	"net/http"
	"orbit/internal/config"
	"orbit/internal/persist"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

type routeDecision struct {
	Deep                                        bool
	Fingerprint, Action, Why, Goal, Work, Group string
}
type reviewBook struct {
	Segments       map[string]segmentRecord `json:",omitempty"`
	Enabled, Learn bool
	Scopes         map[string]string
	Decisions      map[string]routeDecision
	Day            string
	Calls          int
	Last           int64
	State          string
}
type routingState struct {
	sync.Mutex
	loaded bool
	book   reviewBook
	busy   bool
	cancel context.CancelFunc
}

func reviewPath() string { return filepath.Join(config.DataDir(), "history-review.json") }
func (r *routingState) load() {
	if r.loaded {
		return
	}
	data, e := os.ReadFile(reviewPath())
	var v reviewBook
	if os.IsNotExist(e) {
		v.Learn = true
	} else if e != nil || json.Unmarshal(data, &v) != nil {
		r.book.State = "复核配置读取失败"
		return
	}
	r.loaded = true
	r.book = v
}
func (r *routingState) save(v reviewBook) bool {
	if !r.loaded || persist.WriteCompactJSON(reviewPath(), v) != nil {
		return false
	}
	r.book = v
	return true
}
func (s *Server) reviewSettings() (reviewBook, bool) {
	r := &s.routing
	r.Lock()
	defer r.Unlock()
	r.load()
	return r.book, r.busy
}
func (s *Server) handleRouting(w http.ResponseWriter, req *http.Request) {
	var in struct {
		Enabled, Learn *bool
		Confirm        bool
	}
	if req.Header.Get("X-Orbit-Token") == "" || !strings.HasPrefix(req.Header.Get("Content-Type"), "application/json") || json.NewDecoder(http.MaxBytesReader(w, req.Body, 1024)).Decode(&in) != nil || !in.Confirm || in.Enabled == nil || in.Learn == nil {
		writeError(w, 400, "请确认复核范围")
		return
	}
	ps, e := s.workProjects(true)
	if e != nil {
		writeError(w, 500, "项目不可用")
		return
	}
	s.nativeRows(ps)
	r := &s.routing
	r.Lock()
	defer r.Unlock()
	r.load()
	v := r.book
	v.Enabled = *in.Enabled
	v.Learn = *in.Learn
	v.Scopes = map[string]string{}
	for _, p := range ps {
		if p.HistoryEnabled {
			v.Scopes[p.ID] = judgeScope(p)
		}
	}
	if v.Enabled && len(v.Scopes) == 0 {
		writeError(w, 409, "请先开启历史导入")
		return
	}
	v.State = ""
	if !r.save(v) {
		writeError(w, 500, "复核设置保存失败")
		return
	}
	if r.cancel != nil {
		r.cancel()
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func routeStamp(x historyRow, scope string) string {
	return judgeHash([]any{scope, x.Key, x.At, x.Title, x.Review, x.Empty})
}
func applyDecision(x historyRow, d routeDecision) historyRow {
	x.Via = "Agent 复核"
	if d.Deep {
		x.Via = "Agent 二次复核"
	}
	if x.Empty {
		x.Via = "本机空记录检查"
	}
	x.Reason = d.Why
	switch d.Action {
	case "notice":
		x.Notice = true
		x.Review = "仅提示"
	case "hold":
		x.Review = "待确认"
	case "merge", "new":
		x.Review = ""
		x.Goal = d.Goal
		x.Work = d.Work
		if d.Deep {
			x.Group = ""
		}
		if d.Group != "" {
			x.Group = d.Group
		}
		if d.Action == "merge" {
			x.Group = d.Goal
		}
		x.Status = "unknown"
		x.Summary = d.Why
	}
	return x
}

// Always derive the view from unchanged native evidence, manual decisions
// and an immutable model snapshot. Reversing an edit removes its influence.
func (s *Server) effectiveRows(ps []workProject, b *boardData) (map[string]historyRow, string) {
	raw, warning := s.nativeRows(ps)
	return s.resolveRows(ps, b, raw, warning)
}
func (s *Server) workRows(ps []workProject, b *boardData) (map[string]historyRow, string) {
	raw, warning := s.nativeRows(ps)
	h := &s.history
	h.Lock()
	var scopes []string
	for _, p := range ps {
		if p.HistoryEnabled {
			scopes = append(scopes, judgeScope(p))
		}
	}
	slices.Sort(scopes)
	if len(h.retained) > 0 && len(scopes) > 0 && strings.Join(scopes, ";") == h.scope {
		combined := map[string]historyRow{}
		for k, v := range h.retained {
			combined[k] = v
		}
		for k, v := range raw {
			combined[k] = v
		}
		raw = combined
	}
	h.Unlock()
	return s.resolveRows(ps, b, raw, warning)
}
func (s *Server) resolveRows(ps []workProject, b *boardData, raw map[string]historyRow, warning string) (map[string]historyRow, string) {
	v, _ := s.reviewSettings()
	if len(raw) == 0 {
		return raw, warning
	}
	m := learnPatterns(ps, raw, b)
	out := make(map[string]historyRow, len(raw))
	targets := map[string]historyRow{}
	for k, x := range raw {
		if d := v.Decisions[k]; d.Action == "new" && d.Fingerprint == routeStamp(x, m.scopes[x.Project]) && b.Choices[k] == "" && b.Links[k].Project == "" && !m.protected[k] {
			x = applyDecision(x, d)
		}
		y := x.resolve(b)
		if b.allowed(k) && y.Project != "" {
			targets[y.Work] = y
		}
	}
	for k, x := range raw {
		out[k] = x
		if b.Choices[k] != "" || b.Links[k].Project != "" || m.protected[k] || !b.allowed(k) {
			continue
		}
		if v.Learn && x.needsReview() {
			if z, ok := m.apply(x, b); ok {
				out[k] = z
				continue
			}
		}
		if !x.needsReview() {
			continue
		}
		scope := m.scopes[x.Project]
		if d, ok := v.Decisions[k]; ok && d.Fingerprint == routeStamp(x, scope) {
			if d.Action == "merge" {
				target, ok := targets[d.Work]
				c := b.Cards[d.Work]
				if !ok || target.Project != x.Project || c.Hidden || c.Merged != "" || c.Status != nil && *c.Status == "done" {
					continue
				}
			}
			out[k] = applyDecision(x, d)
		}
	}
	return out, warning
}
func (s *Server) routeModel(p workProject) autoReport {
	a := &s.autoJudge
	a.Lock()
	defer a.Unlock()
	a.load()
	if r, ok := a.Entries[p.ID]; ok {
		if r.Scope != judgeScope(p) {
			return autoReport{}
		}
		return r.autoReport
	}
	return a.Entries[defaultJudgeKey].autoReport
}
func (s *Server) routeLine(x historyRow, n int) routeInput {
	row := routeInput{ID: n, Title: routeText(x.Title), Hint: routeText(x.Review)}
	sess, ok := s.Store.GetSession(x.Key)
	if !ok || sess.IsInternal() || !strings.EqualFold(filepath.Clean(sess.CWD), filepath.Clean(x.Folder)) {
		return row
	}
	turns := s.Store.TurnsForSession(x.Key)
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if t.Role == "assistant" && t.SessionKey == x.Key {
			row.Excerpt = routeText(strings.SplitN(t.Text, "\n", 2)[0])
			break
		}
	}
	return row
}
func checkRoute(x historyRow, a routeAnswer, targets []historyRow, scope string) routeDecision {
	d := routeDecision{Fingerprint: routeStamp(x, scope), Why: a.Why, Action: "hold"}
	if x.Empty {
		d.Action = "notice"
		d.Why = "原生索引无独立请求和模型用量，有新活动将再检查"
		return d
	}
	if a.Confidence < 90 || a.Why == "" {
		return d
	}
	switch a.Action {
	case "notice":
		if historyNoise.MatchString(x.Title) || x.Review == "建议仅提示" {
			d.Action = "notice"
		}
	case "new":
		if a.Goal != "" && len([]rune(x.Title)) >= 5 && x.Review != "旁支或空记录" && x.Review != "分区与项目不同" && x.Review != "信息不足" {
			d.Action = "new"
			d.Goal = a.Goal
		}
	case "merge":
		if a.Target > 0 && a.Target <= len(targets) && a.Confidence >= 95 {
			target := targets[a.Target-1]
			key, _ := routeKeys(x.Title)
			name, _ := routeKeys(target.Title)
			goal, _ := routeKeys(target.Goal)
			if target.Project == x.Project && target.Work != "" && target.Status != "done" && key != "" && (key == goal || key == name || sameProduction(x.Title, target.Title, target.Goal)) {
				d.Action = "merge"
				d.Work = target.Work
				d.Goal = target.Goal
			}
		}
	}
	return d
}

func (x historyRow) needsReview() bool { return x.Review != "" || x.fresh }
func (s *Server) reviewTick(parent context.Context, now time.Time) {
	v, busy := s.reviewSettings()
	if !v.Enabled || busy || now.Sub(time.UnixMilli(v.Last)) < time.Minute {
		return
	}
	day := now.Format("2006-01-02")
	if v.Day == day && v.Calls >= 12 {
		return
	}
	ps, e := s.workProjects(true)
	b := s.boardRead()
	if e != nil || b.Revision < 0 {
		return
	}
	raw, warn := s.nativeRows(ps)
	if warn != "" || len(raw) == 0 {
		return
	}
	memory := learnPatterns(ps, raw, b)
	for _, p := range ps {
		scope := judgeScope(p)
		if v.Scopes[p.ID] != scope || !p.HistoryEnabled {
			continue
		}
		var batch, targets, pending, segmentBatch []historyRow
		for k, x := range raw {
			if x.Project != p.ID || !b.allowed(k) {
				continue
			}
			if d := v.Decisions[k]; d.Action == "new" && d.Fingerprint == routeStamp(x, scope) && b.Choices[k] == "" && b.Links[k].Project == "" && !memory.protected[k] {
				x = applyDecision(x, d)
				x.fresh = false
			}
			y := x.resolve(b)
			if y.Project == p.ID && y.Work != "" && y.Goal != "" && !b.Cards[y.Work].Hidden && b.Cards[y.Work].Merged == "" && !x.needsReview() {
				targets = append(targets, y)
				if now.UnixMilli()-x.At >= 60000 && segmentEligible(x, b, memory) && v.Segments[k].Stamp != segmentStamp(scope, x) {
					segmentBatch = append(segmentBatch, y)
				}
			}
			if !x.needsReview() || b.Choices[k] != "" || memory.protected[k] || b.Links[k].Project != "" || now.UnixMilli()-x.At < 60000 {
				continue
			}
			if v.Learn {
				if _, ok := memory.apply(x, b); ok {
					continue
				}
			}
			if d := v.Decisions[k]; d.Fingerprint == routeStamp(x, scope) {
				if d.Action == "hold" && !d.Deep && !x.Empty && x.Review != "旁支或空记录" && x.Review != "建议仅提示" && x.Review != "分区与项目不同" && !historyNoise.MatchString(x.Title) {
					pending = append(pending, x)
				}
				continue
			}
			batch = append(batch, x)
		}
		deep := len(batch) == 0 && len(pending) > 0
		if deep {
			batch = pending
			targets = nil
		}
		segmentMode := len(batch) == 0 && len(segmentBatch) > 0 && s.routeRunner == nil
		if segmentMode {
			if v.Day == day && v.Calls > 10 {
				continue
			}
			batch = segmentBatch
			targets = nil
		}
		if len(batch) == 0 {
			continue
		}
		model := s.routeModel(p)
		if !model.Enabled || !validEngine(model.Agent, model.Model) || !validEffort(model.Agent, model.Model, model.Effort) {
			continue
		}
		sort.Slice(batch, func(i, j int) bool { return batch[i].Key < batch[j].Key })
		limit := 32
		if segmentMode {
			limit = 4
		}
		if deep {
			limit = 12
		}
		batch = batch[:min(limit, len(batch))]
		sort.Slice(targets, func(i, j int) bool {
			if targets[i].Goal == targets[j].Goal {
				return targets[i].Key < targets[j].Key
			}
			return targets[i].Goal < targets[j].Goal
		})
		q := routeRequest{Project: routeText(p.Name), Existing: map[int]string{}, folders: p.Folders}
		filtered := []historyRow{}
		for _, x := range targets {
			name := routeText(x.Goal)
			if name == "" || name == q.Existing[len(filtered)] || len(filtered) >= 32 {
				continue
			}
			filtered = append(filtered, x)
			q.Existing[len(filtered)] = name
		}
		changes := map[string]routeDecision{}
		var selected []historyRow
		var delta [][]segmentLine
		prior := map[string]segmentRecord{}
		segmentChanges := map[string]segmentRecord{}
		count := 0
		for _, x := range batch {
			if x.Empty {
				changes[x.Key] = checkRoute(x, routeAnswer{}, nil, scope)
				continue
			}
			if segmentMode {
				if parent.Err() != nil {
					return
				}
				old := priorSegments(x, scope, v.Segments[x.Key])
				prior[x.Key] = old
				lines := unseenLines(old, segmentSource(x.Key))
				if len(lines) == 0 {
					old.Stamp = segmentStamp(scope, x)
					old.Scope = scope
					segmentChanges[x.Key] = old
					continue
				}
				if count+len(lines) > 48 {
					break
				}
				count += len(lines)
				selected = append(selected, x)
				delta = append(delta, lines)
				continue
			}
			line := s.routeLine(x, len(selected)+1)
			if deep {
				line.Excerpt = ""
				line.Context = s.routeContext(x, p.Name)
				if len(line.Context) == 0 {
					d := v.Decisions[x.Key]
					d.Deep = true
					d.Why = "没有更多可用的对话片段，保留待确认"
					changes[x.Key] = d
					continue
				}
			}
			selected = append(selected, x)
			q.Rows = append(q.Rows, line)
		}
		if !s.distilling.CompareAndSwap(false, true) {
			return
		}
		defer s.distilling.Store(false)
		r := &s.routing
		ctx, cancel := context.WithCancel(parent)
		defer cancel()
		r.Lock()
		if r.busy || r.book.Last != v.Last || !r.book.Enabled || r.book.Scopes[p.ID] != scope || s.boardRead() != b {
			r.Unlock()
			return
		}
		v = r.book
		if day != v.Day {
			v.Day = day
			v.Calls = 0
		}
		if len(selected) > 0 {
			v.Calls++
			if segmentMode {
				v.Calls++
			}
		}
		v.Last = now.UnixMilli()
		v.State = "待同步"
		if !r.save(v) {
			r.Unlock()
			return
		}
		r.busy = true
		r.cancel = cancel
		r.Unlock()
		var answers []routeAnswer
		if len(selected) > 0 && segmentMode {
			iq := identityRequest(p.Name, selected, delta, prior)
			var result identityReply
			result, e = runIdentity(ctx, model, iq, p.Folders)
			if e == nil {
				records := applyIdentity(scope, selected, iq, prior, result)
				units := checkUnits(selected, records)
				hasNew := slices.ContainsFunc(units, func(u checkpointUnit) bool {
					return !slices.ContainsFunc(prior[selected[u.Thread-1].Key].Parts, func(w segmentPart) bool { return w.Title == u.Title })
				})
				if !hasNew {
					v.Calls--
				}
				if hasNew && ctx.Err() == nil && s.boardRead() == b {
					var proposal checkpointPlan
					proposal, e = planChecks(ctx, model, units, p.Folders)
					if e == nil {
						// Existing identities may have been tagged or linked; only new candidates can be folded.
						var safe checkpointPlan
						for _, pair := range proposal.Pairs {
							if len(pair) != 2 || pair[0] < 1 || pair[0] > len(units) {
								continue
							}
							u := units[pair[0]-1]
							if !slices.ContainsFunc(prior[selected[u.Thread-1].Key].Parts, func(w segmentPart) bool { return w.Title == u.Title }) {
								safe.Pairs = append(safe.Pairs, pair)
							}
						}
						applyChecks(selected, records, units, safe)
					}
				}
				for k, d := range records {
					segmentChanges[k] = d
				}
			}
		} else if len(selected) > 0 {
			run := s.routeRunner
			if run == nil {
				run = runRouting
			}
			answers, e = run(ctx, model, q)
		}
		after, _ := s.workProjects(true)
		valid := false
		for _, z := range after {
			if z.ID == p.ID && judgeScope(z) == scope {
				a := s.routeModel(z)
				valid = a.Enabled && a.Agent == model.Agent && a.Model == model.Model && a.Effort == model.Effort
			}
		}
		latest, _ := s.nativeRows(after)
		r.Lock()
		defer r.Unlock()
		r.busy = false
		r.cancel = nil
		if ctx.Err() != nil || s.boardRead() != b || !valid || !r.book.Enabled || r.book.Scopes[p.ID] != scope {
			return
		}
		if e != nil {
			v.State = "复核失败，原归属未变"
			v.Last = now.Add(4 * time.Minute).UnixMilli()
			r.save(v)
			return
		}
		if segmentMode {
			updated := map[string]segmentRecord{}
			for k, record := range v.Segments {
				if _, ok := latest[k]; ok {
					updated[k] = record
				}
			}
			for k, record := range segmentChanges {
				if x, ok := latest[k]; ok && x.Project == p.ID && record.Stamp == segmentStamp(scope, x) {
					updated[k] = record
				}
			}
			v.Segments = updated
			v.State = "已复核工作片段"
			r.save(v)
			return
		}
		for i, a := range answers {
			x := selected[i]
			if deep {
				changes[x.Key] = secondDecision(x, v.Decisions[x.Key], q.Rows[i], a)
			} else {
				changes[x.Key] = checkRoute(x, a, filtered, scope)
			}
		}
		if !deep {
			groupAnswers(selected, answers, changes)
		}
		merged := map[string]routeDecision{}
		for k, d := range v.Decisions {
			merged[k] = d
		}
		for k, d := range changes {
			if y, ok := latest[k]; ok && y.Project == p.ID && routeStamp(y, scope) == d.Fingerprint {
				merged[k] = d
			}
		}
		v.Decisions = merged
		v.State = "已复核"
		if deep {
			v.State = "已二次复核"
		}
		r.save(v)
		return
	}
}
