package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

type judgeWork struct {
	Change     string    `json:"change,omitempty"`
	Follow     *followUp `json:"follow,omitempty"`
	Ready      string    `json:"ready,omitempty"`
	PriorID    string    `json:"priorId,omitempty"`
	Checkpoint bool      `json:"checkpoint,omitempty"`
	Title      string    `json:"title"`
	Status     string    `json:"status"`
	Progress   string    `json:"progress"`
	Next       string    `json:"next,omitempty"`
	Evidence   []int     `json:"evidence"`
	Wait       string    `json:"wait"`
	Depends    []string  `json:"depends"`
}
type judgeResult struct {
	Works []judgeWork `json:"works"`
}
type judgeInput struct {
	Effort  string       `json:"effort"`
	Agent   string       `json:"agent"`
	Project string       `json:"project"`
	Model   string       `json:"model"`
	Confirm bool         `json:"confirm"`
	Signals []workSignal `json:"signals"`
}

// Provider-qualified slugs (zcode/GLM-5.4, grok/grok-4.7@500k) are valid
// Codex model names; reject leading dashes and shell-significant characters.
var judgeName = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._@/-]{0,79}$")

func judgeModels() []string {
	models := []string{}
	for _, m := range codexModelCatalog() {
		if m.Visibility == "list" && judgeName.MatchString(m.Slug) && !slices.Contains(models, m.Slug) {
			models = append(models, m.Slug)
		}
	}
	return models
}
func judgeExcerpt(p workProject) []workSignal {
	rows := []workSignal{}
	for _, v := range p.Signals {
		if v.Kind != "user" && v.Kind != "assistant" || v.Text == "" {
			continue
		}
		rows = append(rows, v)
		if len(rows) == 24 {
			break
		}
	}
	slices.Reverse(rows)
	return rows
}
func judgeLines(source, selected []workSignal) ([]judgeLine, bool) {
	if len(selected) == 0 || len(selected) > 24 {
		return nil, false
	}
	threads := map[string]int{}
	lines := []judgeLine{}
	for _, item := range selected {
		k := slices.Index(source, item)
		if k < 0 {
			return nil, false
		}
		source = source[k+1:]
		if threads[item.Session] == 0 {
			threads[item.Session] = len(threads) + 1
		}
		lines = append(lines, judgeLine{len(lines) + 1, threads[item.Session], item.Kind, item.Text})
	}
	return lines, true
}
func validateJudge(text string, n int) (judgeResult, error) { return validateDelta(text, n, nil) }
func validateDelta(text string, n int, prior []judgeWork) (judgeResult, error) {
	var r judgeResult
	errBad := errors.New("模型结果含无效证据、状态或依赖，未应用")
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "\x60\x60\x60json") && strings.HasSuffix(text, "\x60\x60\x60") {
		text = text[7 : len(text)-3]
	}
	if len(text) > 48000 || json.Unmarshal([]byte(text), &r) != nil || r.Works == nil || len(r.Works) > 12 {
		return judgeResult{}, errBad
	}
	byName := map[string]judgeWork{}
	for idx, w := range r.Works {
		w.Ready = ""
		w.Follow = nil
		if !slices.Contains([]string{"followup", "rework", "released"}, w.Change) {
			w.Change = ""
		}
		r.Works[idx] = w
		if w.PriorID != "" || w.Checkpoint {
			i := slices.IndexFunc(prior, func(p judgeWork) bool { return judgeHash(p.Title)[:12] == w.PriorID })
			if i < 0 {
				return judgeResult{}, errBad
			}
			prev := prior[i]
			if w.Title != prev.Title && slices.ContainsFunc(prior, func(p judgeWork) bool { return p.Title == w.Title }) {
				return judgeResult{}, errBad
			}
			w.Title = prev.Title
			if w.Checkpoint {
				w.Status, w.Wait, w.Depends = prev.Status, prev.Wait, slices.Clone(prev.Depends)
				if w.Depends == nil {
					w.Depends = []string{}
				}
				if strings.TrimSpace(w.Progress) != "" {
					w.Progress = "检查点 · " + w.Progress
				}
			}
			w.PriorID = ""
			w.Checkpoint = false
			r.Works[idx] = w
		}
		if strings.TrimSpace(w.Title) == "" || w.Title != strings.TrimSpace(w.Title) || utf8.RuneCountInString(w.Title) > 100 || byName[w.Title].Title != "" || strings.TrimSpace(w.Progress) == "" || utf8.RuneCountInString(w.Progress) > 240 || utf8.RuneCountInString(w.Next) > 120 || utf8.RuneCountInString(w.Wait) > 200 || !slices.Contains([]string{"done", "decision", "active", "blocked", "unknown"}, w.Status) || len(w.Evidence) < 1 || w.Depends == nil || len(w.Depends) > 11 {
			return judgeResult{}, errBad
		}
		if w.Status == "done" && (w.Wait != "" || len(w.Depends) > 0) || len(w.Depends) > 0 && w.Status != "blocked" {
			return judgeResult{}, errBad
		}
		for i, k := range w.Evidence {
			if k < 1 || k > n || slices.Contains(w.Evidence[:i], k) {
				return judgeResult{}, errBad
			}
		}
		byName[w.Title] = w
	}
	for _, old := range prior {
		if _, ok := byName[old.Title]; ok {
			continue
		}
		old.Depends = slices.Clone(old.Depends)
		old.Depends = slices.DeleteFunc(old.Depends, func(d string) bool { return byName[d].Status == "done" })
		byName[old.Title] = old
	}
	visiting := map[string]int{}
	var walk func(string) bool
	walk = func(t string) bool {
		if visiting[t] != 0 {
			return visiting[t] == 2
		}
		visiting[t] = 1
		for i, d := range byName[t].Depends {
			v, ok := byName[d]
			if !ok || v.Status == "done" || slices.Contains(byName[t].Depends[:i], d) || !walk(d) {
				return false
			}
		}
		visiting[t] = 2
		return true
	}
	for t := range byName {
		if !walk(t) {
			return judgeResult{}, errBad
		}
	}
	return r, nil
}
func (s *Server) handleJudge(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Orbit-Token") == "" || !s.authorized(r) {
		writeError(w, 401, "unauthorized")
		return
	}
	if r.Method == "GET" {
		writeJSON(w, 200, map[string]any{"models": judgeModels(), "efforts": judgeLevels(), "miniModels": miniModelIDs(), "miniLabels": miniModelLabels(), "defaults": s.judgeDefaults()})
		return
	}
	var in judgeInput
	if r.Method != "POST" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&in) != nil || !in.Confirm || in.Project == "" || !validEngine(in.Agent, in.Model) || !validEffort(in.Agent, in.Model, in.Effort) {
		writeError(w, 400, "请确认项目、模型和片段")
		return
	}
	if !s.distilling.CompareAndSwap(false, true) {
		writeError(w, 409, "已有识别或记忆提炼任务在运行")
		return
	}
	defer s.distilling.Store(false)
	snapshot, e := s.workSnapshot()
	if e != nil {
		writeError(w, 500, "无法读取项目")
		return
	}
	var lines []judgeLine
	var project workProject
	for _, p := range snapshot.Projects {
		if p.ID == in.Project {
			project = p
			lines, _ = judgeLines(judgeExcerpt(p), in.Signals)
			applyLinkHints(lines, in.Signals, p)
			break
		}
	}
	if len(lines) == 0 {
		writeError(w, 409, "项目或片段已变化，请刷新后重新核对")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 210*time.Second)
	defer cancel()
	text, err := s.callJudge(ctx, project.Folders, in.Agent, in.Model, in.Effort, lines)
	if err != nil {
		writeError(w, 502, "Agent 识别失败，请检查登录、模型权限或超时。未切换模型。")
		return
	}
	result, err := validateJudge(text, len(lines))
	if err != nil {
		writeError(w, 422, err.Error())
		return
	}
	for i := range result.Works {
		normalizeWorkStatus(&result.Works[i])
	}
	writeJSON(w, 200, result)
}
