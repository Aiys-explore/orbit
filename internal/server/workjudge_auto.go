package server

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"orbit/internal/acp"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/persist"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const judgeBatch = 12
const judgeDaily = 20
const judgeQuiet = 45 * time.Second
const judgeInterval = 3 * time.Minute

type savedWork struct {
	SessionKeys []string `json:"sessionKeys,omitempty"`
	judgeWork
	Refs    []string `json:"refs"`
	Updated int64    `json:"updated"`
}
type autoReport struct {
	TurnMode     bool        `json:"turnMode,omitempty"`
	ContextReads int         `json:"contextReads,omitempty"`
	Covered      []int       `json:"covered,omitempty"`
	Effort       string      `json:"effort"`
	Inherited    bool        `json:"inherited"`
	Enabled      bool        `json:"enabled"`
	Agent        string      `json:"agent"`
	Model        string      `json:"model"`
	Updated      int64       `json:"updated"`
	Last         int         `json:"last"`
	Day          string      `json:"day"`
	Calls        int         `json:"calls"`
	State        string      `json:"state"`
	Works        []savedWork `json:"works"`
}
type judgeFile struct {
	Receipts []string
	Recheck  bool
	autoReport
	Scope    string
	Seen     []string
	Sources  map[string]string
	Imported map[string]int64
	Floor    int64
	Attempt  int64
	Failures int
}
type autoJudgeState struct {
	sync.Mutex
	Entries    map[string]judgeFile
	Dirty      map[string]time.Time
	First      map[string]time.Time
	Cancel     context.CancelFunc
	Active     string
	LoadFailed bool
}

func judgeFilePath() string { return filepath.Join(config.DataDir(), "work-judgments.json") }
func judgeHash(v any) string {
	b, _ := json.Marshal(v)
	return fmt.Sprintf("%x", sha256.Sum256(b))[:32]
}
func judgeScope(p workProject) string { return judgeHash([]any{p.Client, p.ID, p.Folders}) }
func (a *autoJudgeState) load() {
	if a.Entries != nil {
		return
	}
	a.Dirty = map[string]time.Time{}
	a.First = map[string]time.Time{}
	var db map[string]judgeFile
	raw, e := os.ReadFile(judgeFilePath())
	if e == nil {
		if len(raw) > 32<<20 || json.Unmarshal(raw, &db) != nil {
			a.LoadFailed = true
			db = nil
		}
	} else if !os.IsNotExist(e) {
		a.LoadFailed = true
	}
	if db == nil {
		db = map[string]judgeFile{}
	}
	a.Entries = db
	for id, r := range db {
		if r.Enabled && id != defaultJudgeKey {
			a.Dirty[id] = time.Now()
		}
	}
}
func (a *autoJudgeState) save(id string, r judgeFile) bool {
	if a.LoadFailed {
		return false
	}
	prev, ok := a.Entries[id]
	a.Entries[id] = r
	if persist.WriteCompactJSON(judgeFilePath(), a.Entries) == nil {
		return true
	}
	if ok {
		a.Entries[id] = prev
	} else {
		delete(a.Entries, id)
	}
	return false
}
func validEngine(agent, m string) bool {
	if agent == "minimax-code" {
		if m == "" {
			return true
		}
		for _, x := range miniCatalog() {
			if x.ID == m {
				return true
			}
		}
		return false
	}
	return (agent == "" || agent == "codex") && (m == "" || slices.Contains(judgeModels(), m))
}
func (s *Server) callJudge(ctx context.Context, folders []string, agent, m, effort string, lines []judgeLine) (string, error) {
	if s.judgeRunner != nil {
		return s.judgeRunner(ctx, m, lines)
	}
	if agent == "minimax-code" {
		return runMiniJudge(acp.WithEffort(ctx, effort), folders, m, lines)
	}
	return runJudgeAt(ctx, m, effort, lines)
}

// Folder reassignment ends the previous consent even if the old folders return.
func (s *Server) pauseJudgeOnMove(id string) error {
	a := &s.autoJudge
	a.Lock()
	defer a.Unlock()
	a.load()
	r, ok := a.Entries[id]
	if !ok || !r.Enabled {
		return nil
	}
	r.Enabled = false
	r.Inherited = false
	if !a.save(id, r) {
		return errDesk
	}
	delete(a.Dirty, id)
	delete(a.First, id)
	if a.Active == id && a.Cancel != nil {
		a.Cancel()
	}
	return nil
}
func (s *Server) markJudge(id string) {
	a := &s.autoJudge
	a.Lock()
	defer a.Unlock()
	a.load()
	if a.Entries[id].Enabled {
		// Do not let a busy conversation postpone all analysis indefinitely.
		if t, ok := a.Dirty[id]; !ok || time.Since(t) < judgeQuiet {
			if _, pending := a.First[id]; !pending {
				a.First[id] = time.Now()
			}
			if time.Since(a.First[id]) < judgeInterval {
				a.Dirty[id] = time.Now()
			}
		}
	}
}
func (s *Server) judgeReport(p workProject) *autoReport {
	a := &s.autoJudge
	a.Lock()
	defer a.Unlock()
	a.load()
	r, ok := a.Entries[p.ID]
	if !ok || r.Scope != judgeScope(p) {
		return nil
	}
	v := allowedHistory(r, p, s.boardRead()).autoReport
	if v.Day != time.Now().Format("2006-01-02") {
		v.Calls = 0
	}
	if !v.Enabled {
		v.State = "已暂停"
	} else if a.Active == p.ID {
		v.State = "分析中"
	} else if v.Calls >= judgeDaily {
		v.State = "已达今日上限"
	} else if _, ok := a.Dirty[p.ID]; ok && r.Failures == 0 {
		v.State = "等待合并新对话"
	}
	v.Works = slices.Clone(v.Works)
	hashes := make([]string, len(p.Signals))
	for i, sig := range p.Signals {
		hashes[i] = judgeHash(sig)
		if slices.Contains(r.Seen, hashes[i]) {
			v.Covered = append(v.Covered, i+1)
		}
	}
	for i, w := range v.Works {
		// Older builds sometimes recorded the lookup as its own job. Annotate it
		// only if a single prior delivered report in this same source is visible.
		if w.Change == "" && w.Status != "done" && legacyLookup.MatchString(w.Title) && len(w.Refs) > 0 {
			key := r.Sources[w.Refs[0]]
			if key != "" && !slices.ContainsFunc(w.Refs, func(h string) bool { return r.Sources[h] != key }) {
				var reports []string
				for _, x := range p.History {
					if x.Key != key {
						continue
					}
					for _, part := range x.Parts {
						if part.Status == "done" && strings.Contains(part.Title, "报告") && latestPoint(part) <= w.Updated {
							reports = append(reports, part.Title)
						}
					}
				}
				if len(reports) == 1 {
					v.Works[i].Change = "lookup"
					v.Works[i].Follow = &followUp{w.Status, "关联已交付 · " + reports[0], w.Wait}
				}
			}
		}
		for _, ref := range w.Refs {
			if key := r.Sources[ref]; key != "" && !slices.Contains(v.Works[i].SessionKeys, key) {
				v.Works[i].SessionKeys = append(v.Works[i].SessionKeys, key)
			}
		}
		v.Works[i].Evidence = nil
		v.Works[i].Refs = nil
		for j, hash := range hashes {
			if slices.Contains(w.Refs, hash) {
				v.Works[i].Evidence = append(v.Works[i].Evidence, j+1)
			}
		}
	}
	return &v
}
func (s *Server) handleAutoJudge(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in struct {
		Project, Agent, Model, Revision, Effort string
		Enabled, Confirm, Recheck               bool
	}
	if req.Header.Get("X-Orbit-Token") == "" || !s.authorized(req) {
		writeError(w, 401, "unauthorized")
		return
	}
	if !strings.HasPrefix(req.Header.Get("Content-Type"), "application/json") || json.NewDecoder(http.MaxBytesReader(w, req.Body, 4096)).Decode(&in) != nil || !in.Confirm || in.Project == "" || in.Enabled && (!validEngine(in.Agent, in.Model) || !validEffort(in.Agent, in.Model, in.Effort) || in.Agent == "") {
		writeError(w, 400, "请核对识别设置")
		return
	}
	projects, e := s.workProjects(true)
	if e != nil {
		writeError(w, 500, "项目不可用")
		return
	}
	if in.Recheck {
		a := &s.autoJudge
		a.Lock()
		defer a.Unlock()
		a.load()
		r, ok := a.Entries[in.Project]
		if !ok || !r.Enabled || len(r.Seen) == 0 || a.Active == in.Project || r.Recheck {
			writeError(w, 409, "请在自动分析完成后重试")
			return
		}
		if !slices.ContainsFunc(projects, func(p workProject) bool {
			return p.ID == in.Project && p.Revision == in.Revision && len(p.Folders) > 0 && r.Scope == judgeScope(p)
		}) {
			writeError(w, 409, "项目已变化，请刷新后重试")
			return
		}
		if r.Day == time.Now().Format("2006-01-02") && r.Calls >= judgeDaily {
			writeError(w, 429, "已达到今日分析上限")
			return
		}
		r.Recheck = true
		r.State = "等待重新归并"
		if !a.save(in.Project, r) {
			writeError(w, 500, "保存失败")
			return
		}
		a.Dirty[in.Project] = time.Now().Add(-judgeQuiet)
		writeJSON(w, 200, map[string]bool{"ok": true})
		return
	}
	if in.Project == defaultJudgeKey {
		s.setJudgeDefaults(w, projects, autoReport{Enabled: in.Enabled, Agent: in.Agent, Model: in.Model, Effort: in.Effort})
		return
	}
	for _, p := range projects {
		if p.ID != in.Project || p.Revision != in.Revision || len(p.Folders) == 0 {
			continue
		}
		a := &s.autoJudge
		a.Lock()
		a.load()
		r := a.Entries[p.ID]
		if r.Scope != judgeScope(p) {
			r = judgeFile{Scope: judgeScope(p)}
		}
		if in.Enabled {
			r.Agent = in.Agent
			r.Model = in.Model
			r.Effort = in.Effort
		}
		r.Inherited = false
		r.Recheck = false
		r.Enabled = in.Enabled
		r.Failures = 0
		r.State = "等待新对话"
		if !a.save(p.ID, r) {
			a.Unlock()
			writeError(w, 500, "保存失败，原设置未变")
			return
		}
		if a.Active == p.ID && a.Cancel != nil {
			a.Cancel()
		}
		if r.Enabled {
			a.Dirty[p.ID] = time.Now()
		} else {
			delete(a.Dirty, p.ID)
			delete(a.First, p.ID)
		}
		a.Unlock()
		writeJSON(w, 200, s.judgeReport(p))
		return
	}
	writeError(w, 409, "项目已变化，请刷新后重试")
}

// First use only the newest batch. Later take the oldest unseen lines first.
// A high water timestamp plus fingerprints handles events sharing a millisecond.
func nextJudge(p workProject, r judgeFile) []workSignal {
	rows := []workSignal{}
	historical := []workSignal{}
	for _, v := range p.Signals {
		switch strings.TrimSpace(v.Text) {
		case "谢谢", "谢谢。", "谢谢！", "收到", "收到。", "辛苦了":
			continue
		}
		if v.Kind != "user" && v.Kind != "assistant" || strings.TrimSpace(v.Text) == "" || slices.Contains(r.Seen, judgeHash(v)) {
			continue
		}
		if v.At < r.Floor {
			if link := p.Linked[v.Session]; link.At > r.Imported[v.Session] && len(historical) < judgeBatch {
				historical = append(historical, v)
			}
			continue
		}
		rows = append(rows, v)
	}
	if len(rows) == 0 && len(historical) > 0 {
		rows = historical
	}
	if r.Floor == 0 && len(rows) > judgeBatch {
		rows = rows[:judgeBatch]
	}
	slices.Reverse(rows)
	if len(rows) > judgeBatch {
		rows = rows[:judgeBatch]
	}
	return rows
}
func applyLinkHints(lines []judgeLine, rows []workSignal, p workProject) {
	for i, line := range lines {
		if line.N < 1 || line.N > len(rows) {
			continue
		}
		key := rows[line.N-1].Session
		l := p.Linked[key]
		if l.Work == "" {
			for _, h := range p.History {
				if h.Key == key && h.Group != "" {
					if name := workPreview(h.Goal); name != "" {
						lines[i].Text = "【同会话历史目标，若为同一成果请沿用原标题】" + name + "。" + line.Text
					}
					break
				}
			}
		}
		if l.Work != "" {
			if label := workPreview(l.Label); label != "" {
				lines[i].Text = "【手动关联工作 · " + model.Truncate(label, 120) + "】" + line.Text
			}
		}
	}
}
func deltaLines(rows []workSignal, r judgeFile) []judgeLine {
	lines, _ := judgeLines(rows, rows)
	if len(r.Works) == 0 {
		return lines
	}
	type hint struct {
		Title, Status, Summary, PriorID string
		Depends                         []string
	}
	hints := []hint{}
	for _, v := range r.Works {
		if v.Status == "done" && len(hints) > 4 {
			continue
		}
		hints = append(hints, hint{v.Title, v.Status, model.Truncate(v.Progress, 48), judgeHash(v.Title)[:12], v.Depends})
		if len(hints) == 12 {
			break
		}
	}
	compact, _ := json.Marshal(hints)
	return append([]judgeLine{{0, 0, "prior", "以下仅为历史索引，不是新证据。仅返回有变化或新出现的工作；沿用同一工作的原始标题，不要重复创建。evidence只引用正数。延续已有成果时附加 priorId，取索引的 PriorID，步骤或局部验证另附 checkpoint=true，保留主项等待及依赖。相同目标聚合为一项，不同客户、期间或独立交付分别记录。可引用索引中的前置标题。" + string(compact)}}, lines...)
}
func mergeUpdates(r judgeFile, rows []workSignal, result judgeResult, now time.Time) judgeFile {
	sources := map[string]string{}
	for k, v := range r.Sources {
		sources[k] = v
	}
	for _, row := range rows {
		sources[judgeHash(row)] = row.Session
	}
	r.Sources = map[string]string{}
	old := map[string]savedWork{}
	for _, w := range r.Works {
		old[w.Title] = w
	}
	for _, w := range result.Works {
		refs := slices.Clone(old[w.Title].Refs)
		for _, num := range w.Evidence {
			refs = append(refs, judgeHash(rows[num-1]))
		}
		if len(refs) > 24 {
			refs = refs[len(refs)-24:]
		}
		w.Evidence = nil
		old[w.Title] = savedWork{judgeWork: w, Refs: refs, Updated: now.UnixMilli()}
	}
	r.Works = nil
	for _, w := range old {
		before := len(w.Depends)
		w.Depends = slices.DeleteFunc(slices.Clone(w.Depends), func(d string) bool { return old[d].Status == "done" })
		if before != len(w.Depends) {
			w.Updated = now.UnixMilli()
			if separateHold(w.Wait, old[w.Title].Depends) {
				w.Ready = ""
				w.Status = "blocked"
			} else if len(w.Depends) == 0 {
				w.Status = "decision"
				w.Ready = "前置已完成 · " + strings.Join(old[w.Title].Depends, "、")
				w.Wait = ""
			} else {
				w.Wait = "等待 " + strings.Join(w.Depends, "、")
			}
		}
		r.Works = append(r.Works, w)
	}
	sort.Slice(r.Works, func(i, j int) bool {
		x, y := r.Works[i], r.Works[j]
		if (x.Status == "done") != (y.Status == "done") {
			return y.Status == "done"
		}
		if x.Updated == y.Updated {
			return x.Title < y.Title
		}
		return x.Updated > y.Updated
	})
	for len(r.Works) > 96 && r.Works[len(r.Works)-1].Status == "done" && (r.Works[len(r.Works)-1].Follow == nil || r.Works[len(r.Works)-1].Follow.Status == "done") {
		r.Works = r.Works[:len(r.Works)-1]
	}
	for _, x := range r.Works {
		for _, ref := range x.Refs {
			if sources[ref] != "" {
				r.Sources[ref] = sources[ref]
			}
		}
	}
	r.Seen = slices.Clone(r.Seen)
	for _, v := range rows {
		r.Floor = max(r.Floor, v.At)
		if h := judgeHash(v); !slices.Contains(r.Seen, h) {
			r.Seen = append(r.Seen, h)
		}
	}
	if len(r.Seen) > 160 {
		r.Seen = r.Seen[len(r.Seen)-160:]
	}
	r.Last = len(rows)
	r.Updated = now.UnixMilli()
	r.Failures = 0
	r.State = "已同步"
	return r
}
func (s *Server) WatchJudgments(ctx context.Context) {
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-tick.C:
			s.syncPatrol()
			s.judgeTick(ctx, t)
			s.reviewTick(ctx, t)
		}
	}
}
func (s *Server) judgeTick(parent context.Context, now time.Time) {
	a := &s.autoJudge
	a.Lock()
	a.load()
	day := now.Format("2006-01-02")
	id := ""
	for k, t := range a.Dirty {
		r := a.Entries[k]
		if !r.Enabled || now.Sub(t) < judgeQuiet || r.Day == day && r.Calls >= judgeDaily || now.Sub(time.UnixMilli(r.Attempt)) < retryDelay(r.Failures) {
			continue
		}
		if id == "" || t.Before(a.Dirty[id]) {
			id = k
		}
	}
	a.Unlock()
	if id == "" || !s.distilling.CompareAndSwap(false, true) {
		return
	}
	defer s.distilling.Store(false)
	snap, e := s.workSnapshot()
	if e != nil {
		return
	}
	var p workProject
	for _, x := range snap.Projects {
		if x.ID == id {
			p = x
			break
		}
	}
	a.Lock()
	if s.boardRead().Policy != snap.Board.Policy {
		a.Unlock()
		return
	}
	r := a.Entries[id]
	if !r.Enabled || r.Scope != judgeScope(p) {
		delete(a.Dirty, id)
		a.Unlock()
		return
	}
	if now.Sub(a.Dirty[id]) < judgeQuiet {
		a.Unlock()
		return
	}
	delete(a.First, id)
	rows := nextJudge(p, r)
	recheck := r.Recheck
	receipts := !recheck && len(rows) == 0
	if receipts {
		rows = missingReceipts(p, r)
	}
	if recheck {
		rows = reviewBatch(p, r)
		if len(rows) == 0 {
			r.Recheck = false
			r.State = "历史证据不足，保留原判断"
			a.save(id, r)
			if len(nextJudge(p, r)) == 0 {
				delete(a.Dirty, id)
			}
			a.Unlock()
			return
		}
	}
	if len(rows) == 0 {
		delete(a.Dirty, id)
		a.Unlock()
		return
	}
	if !validEngine(r.Agent, r.Model) || !validEffort(r.Agent, r.Model, r.Effort) {
		a.Dirty[id] = now
		r.State = "模型不可用，请检查设置"
		r.Failures = 1
		a.save(id, r)
		a.Unlock()
		return
	}
	if r.Day != day {
		r.Day = day
		r.Calls = 0
	}
	r.Calls++
	r.Attempt = now.UnixMilli()
	if !a.save(id, r) {
		a.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(parent, 210*time.Second)
	defer cancel()
	a.Active = id
	a.Cancel = cancel
	delete(a.Dirty, id)
	a.Unlock()
	history := allowedHistory(r, p, snap.Board)
	if recheck {
		history.Works = nil
	}
	var lines []judgeLine
	adaptive := !receipts && !recheck && !detailedTurn(rows)
	contextReads := 0
	if adaptive {
		lines, contextReads = turnLines(rows, p, history)
	} else {
		lines = deltaLines(rows, history)
	}
	if receipts {
		lines = receiptLines(rows, history)
	} else {
		s.reviewContext(rows, lines)
		applyLinkHints(lines, rows, p)
		if !recheck {
			anchorReplies(lines, rows, p, history)
		}
	}
	var out string
	var err error
	if adaptive && s.judgeRunner == nil {
		out, err = callTurn(ctx, p.Folders, r, lines)
	} else {
		out, err = s.callJudge(ctx, p.Folders, r.Agent, r.Model, r.Effort, lines)
	}
	prior := []judgeWork{}
	for _, v := range history.Works {
		prior = append(prior, v.judgeWork)
	}
	result, invalid := validateDelta(out, len(rows), prior)
	if invalid == nil && !receipts {
		if !recheck {
			result = guardTurns(result, prior, rows)
		} else {
			for i := range result.Works {
				normalizeWorkStatus(&result.Works[i])
			}
		}
		if b, e := json.Marshal(result); e == nil {
			_, invalid = validateDelta(string(b), len(rows), prior)
		}
	}
	a.Lock()
	defer a.Unlock()
	a.Active = ""
	a.Cancel = nil
	if ctx.Err() == context.Canceled {
		return
	}
	if err != nil || invalid != nil || ctx.Err() != nil || recheck && len(result.Works) == 0 && len(r.Works) > 0 {
		r.Failures++
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		r.State = failureLabel(err, invalid, out) + "，" + now.Add(retryDelay(r.Failures)).Format("15:04") + " 后重试"
		a.Dirty[id] = now
		if recheck {
			r.Recheck = false
			r.State = "重新归并失败，保留原判断"
			if len(nextJudge(p, r)) == 0 {
				delete(a.Dirty, id)
			}
		}
	} else {
		if recheck {
			r.Recheck = false
			r.Works = nil
			r.Sources = nil
		}
		if receipts {
			result = acceptReceipts(rows, r, result)
			r.Receipts = slices.Clone(r.Receipts)
			for _, row := range rows {
				if row.Kind == "assistant" {
					r.Receipts = append(r.Receipts, judgeHash(row))
				}
			}
			r.Receipts = r.Receipts[max(0, len(r.Receipts)-160):]
		}
		imported := map[string]int64{}
		for k, t := range r.Imported {
			imported[k] = t
		}
		for _, v := range rows {
			if link, ok := p.Linked[v.Session]; ok {
				imported[v.Session] = link.At
			}
		}
		r.Imported = imported
		r = mergeUpdates(r, rows, result, now)
		r.TurnMode = adaptive
		r.ContextReads = contextReads
		if receipts && len(result.Works)*2 < len(rows) {
			r.State = "部分试用交付待确认"
		}
		if len(nextJudge(p, r)) > 0 || len(missingReceipts(p, r)) > 0 {
			a.Dirty[id] = now
		}
	}
	if !a.save(id, r) {
		a.Dirty[id] = now
	}
}
