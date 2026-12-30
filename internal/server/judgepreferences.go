package server

import (
	"encoding/json"
	"io"
	"net/http"
	"orbit/internal/hooks"
	"orbit/internal/persist"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const defaultJudgeKey = "@default"

// Native MiniMax Code models. ACP must echo both model and effort before prompting.
const flashJudge = "custom_provider:magpie/zcode~GLM-5.3-Flash"

// Built-in fallback when MiniMax Code's config.yaml is missing or unparsable.
var miniModels = []string{"minimax/MiniMax-M4", flashJudge, "minimax/DeepSeek-Flash", "minimax/MiniMax-M3.1-Flash", "minimax/MiniMax-M3#thinking", "minimax/MiniMax-M3#none-thinking"}

var fallbackMiniLevels = map[string][]string{
	flashJudge:           {"low", "medium", "high", "xhigh", "max"},
	"minimax/MiniMax-M4": {"low", "medium", "high", "xhigh", "max"},
}

type miniModel struct {
	ID     string
	Label  string
	Levels []string
}

func miniConfigPath() string {
	return filepath.Join(filepath.Dir(hooks.MiniMaxConfigPath()), "config.yaml")
}

// miniCatalog mirrors the models MiniMax Code itself exposes through ACP. Its
// config.yaml is what ACP reads for the model picker; the built-in list only
// fills in when the file is unavailable.
func miniCatalog() []miniModel {
	if models := readMiniConfig(miniConfigPath()); len(models) > 0 {
		return models
	}
	out := make([]miniModel, 0, len(miniModels))
	for _, id := range miniModels {
		out = append(out, miniModel{ID: id, Levels: slices.Clone(fallbackMiniLevels[id])})
	}
	return out
}

func miniModelIDs() []string {
	catalog := miniCatalog()
	ids := make([]string, 0, len(catalog))
	for _, m := range catalog {
		ids = append(ids, m.ID)
	}
	return ids
}

func miniModelLabels() map[string]string {
	labels := map[string]string{}
	for _, m := range miniCatalog() {
		if m.Label != "" {
			labels[m.ID] = m.Label
		}
	}
	return labels
}

func readMiniConfig(path string) []miniModel {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) > 4<<20 {
		return nil
	}
	var out []miniModel
	section, provider, prefix := "", "", ""
	inModels, enabled := false, true
	var cur *miniModel
	collect, collectIndent := false, 0
	orders := map[string][]string{}
	inOrder, orderIndent, orderPrefix := false, 0, ""
	var orderNames []string
	flushOrder := func() {
		if orderPrefix != "" && len(orderNames) > 0 {
			orders[orderPrefix] = orderNames
		}
		inOrder, orderPrefix, orderNames = false, "", nil
	}
	flush := func() {
		if cur != nil && cur.ID != "" {
			out = append(out, *cur)
		}
		cur, collect = nil, false
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		body := strings.TrimSpace(line)
		if body == "" || strings.HasPrefix(body, "#") {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if inOrder && indent <= orderIndent {
			flushOrder()
		}
		if inOrder && strings.HasPrefix(body, "- ") {
			orderNames = append(orderNames, yamlScalar(body[2:]))
			continue
		}
		if collect && indent <= collectIndent {
			collect = false
		}
		if collect && strings.HasPrefix(body, "- ") {
			if level := miniLevel(body[2:]); level != "" && cur != nil && !slices.Contains(cur.Levels, level) {
				cur.Levels = append(cur.Levels, level)
			}
			continue
		}
		key, value, _ := strings.Cut(body, ":")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch {
		case indent == 0:
			flush()
			section = key
			if section != "provider" && section != "custom_provider" {
				section = ""
			}
			provider, prefix, inModels, enabled = "", "", false, true
		case section == "":
		case indent == 2 && value == "":
			flush()
			provider = yamlScalar(key)
			prefix = provider + "/"
			if section == "custom_provider" {
				prefix = "custom_provider:" + provider + "/"
			}
			inModels, enabled = false, true
		case provider == "":
		case indent == 4:
			inModels = key == "models" && value == ""
			if inModels {
				flush()
			} else if key == "model_order" && value == "" {
				inOrder, orderIndent, orderPrefix, orderNames = true, indent, prefix, nil
			} else if (key == "enabled" && value == "false") || (key == "disabled" && value == "true") {
				enabled = false
			}
		case indent == 6 && inModels && value == "":
			flush()
			if enabled {
				cur = &miniModel{ID: prefix + yamlScalar(key)}
			}
		case indent > 6 && cur != nil:
			if indent == 8 && ((key == "enabled" && value == "false") || (key == "disabled" && value == "true")) {
				cur.ID = ""
				continue
			}
			if indent == 8 && key == "name" {
				cur.Label = yamlScalar(value)
				continue
			}
			if key == "effortOptions" {
				collectIndent = indent
				if strings.HasPrefix(value, "[") {
					if end := strings.LastIndex(value, "]"); end > 0 {
						for _, item := range strings.Split(value[1:end], ",") {
							if level := miniLevel(item); level != "" && !slices.Contains(cur.Levels, level) {
								cur.Levels = append(cur.Levels, level)
							}
						}
					}
				} else {
					collect = true
				}
			}
		}
	}
	flush()
	flushOrder()
	for prefix, names := range orders {
		rank := map[string]int{}
		for i, name := range names {
			id := prefix + name
			if strings.HasPrefix(name, prefix) {
				id = name
			}
			rank[id] = i
		}
		slots := []int{}
		for i, m := range out {
			if strings.HasPrefix(m.ID, prefix) {
				slots = append(slots, i)
			}
		}
		group := make([]miniModel, len(slots))
		for j, i := range slots {
			group[j] = out[i]
		}
		slices.SortStableFunc(group, func(a, b miniModel) int {
			ra, aok := rank[a.ID]
			rb, bok := rank[b.ID]
			if !aok {
				ra = len(rank)
			}
			if !bok {
				rb = len(rank)
			}
			return ra - rb
		})
		for j, i := range slots {
			out[i] = group[j]
		}
	}
	return out
}

func miniLevel(raw string) string {
	switch v := strings.ToLower(yamlScalar(raw)); v {
	case "minimal", "low", "medium", "high", "xhigh", "max", "ultra":
		return v
	}
	return ""
}

func yamlScalar(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 1 && (s[0] == '"' || s[0] == '\'') {
		if end := strings.IndexByte(s[1:], s[0]); end >= 0 {
			return s[1 : 1+end]
		}
	}
	if i := strings.Index(s, " #"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}

type codexModel struct {
	Slug       string
	Visibility string
	Levels     []struct{ Effort string } `json:"supported_reasoning_levels"`
}

// codexModelCatalog returns the model entries Codex itself uses. When
// config.toml sets model_catalog_json, Codex replaces the server-fetched
// models_cache.json with that catalog (Magpie writes this override).
func codexModelCatalog() []codexModel {
	home := codexHomeDir()
	if home == "" {
		return nil
	}
	if path := codexModelCatalogPath(home); path != "" {
		if models, ok := readCodexCatalog(path); ok {
			return models
		}
	}
	models, _ := readCodexCatalog(filepath.Join(home, "models_cache.json"))
	return models
}

func readCodexCatalog(path string) ([]codexModel, bool) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	var catalog struct{ Models []codexModel }
	if json.NewDecoder(io.LimitReader(f, 8<<20)).Decode(&catalog) != nil || catalog.Models == nil {
		return nil, false
	}
	return catalog.Models, true
}

// codexModelCatalogPath reads the top-level model_catalog_json value from
// Codex's config.toml; relative paths resolve against CODEX_HOME.
func codexModelCatalogPath(home string) string {
	raw, err := os.ReadFile(filepath.Join(home, "config.toml"))
	if err != nil || len(raw) > 1<<20 {
		return ""
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			break
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "model_catalog_json" {
			continue
		}
		value = strings.TrimSpace(value)
		path := ""
		if len(value) > 1 && (value[0] == '"' || value[0] == '\'') {
			quote := value[0]
			for i := 1; i < len(value); i++ {
				if quote == '"' && value[i] == '\\' {
					i++
					continue
				}
				if value[i] != quote {
					continue
				}
				if quote == '"' {
					if s, err := strconv.Unquote(value[:i+1]); err == nil {
						path = s
					}
				} else {
					path = value[1:i]
				}
				break
			}
		}
		path = strings.TrimSpace(path)
		if path == "" {
			return ""
		}
		if !filepath.IsAbs(path) {
			path = filepath.Join(home, path)
		}
		return filepath.Clean(path)
	}
	return ""
}

func judgeLevels() map[string][]string {
	levels := map[string][]string{}
	for _, m := range miniCatalog() {
		if len(m.Levels) > 0 {
			levels[m.ID] = slices.Clone(m.Levels)
		}
	}
	for _, m := range codexModelCatalog() {
		if m.Visibility != "list" || !judgeName.MatchString(m.Slug) {
			continue
		}
		for _, v := range m.Levels {
			switch v.Effort {
			case "minimal", "low", "medium", "high", "xhigh", "max", "ultra":
				if !slices.Contains(levels[m.Slug], v.Effort) {
					levels[m.Slug] = append(levels[m.Slug], v.Effort)
				}
			}
		}
	}
	return levels
}
func validEffort(agent, model, effort string) bool {
	if effort == "" {
		return true
	}
	if agent == "minimax-code" {
		for _, m := range miniCatalog() {
			if m.ID == model {
				return slices.Contains(m.Levels, effort)
			}
		}
		return false
	}
	return slices.Contains(judgeLevels()[model], effort)
}
func (s *Server) judgeDefaults() autoReport {
	a := &s.autoJudge
	a.Lock()
	defer a.Unlock()
	a.load()
	return a.Entries[defaultJudgeKey].autoReport
}
func inheritJudge(r judgeFile, p workProject, d autoReport) judgeFile {
	if r.Scope != judgeScope(p) {
		r = judgeFile{Scope: judgeScope(p)}
	}
	r.Agent = d.Agent
	r.Model = d.Model
	r.Effort = d.Effort
	r.Enabled = d.Enabled
	r.Inherited = true
	r.Failures = 0
	r.State = "等待新对话"
	return r
}
func (s *Server) inheritSettings(id string, ps []workProject) {
	a := &s.autoJudge
	a.Lock()
	defer a.Unlock()
	a.load()
	d := a.Entries[defaultJudgeKey]
	if !d.Enabled {
		return
	}
	if _, exists := a.Entries[id]; exists {
		return
	}
	for _, p := range ps {
		if p.ID == id && len(p.Folders) > 0 {
			a.save(id, inheritJudge(judgeFile{}, p, d.autoReport))
			break
		}
	}
}
func (s *Server) setJudgeDefaults(w http.ResponseWriter, projects []workProject, d autoReport) {
	a := &s.autoJudge
	a.Lock()
	defer a.Unlock()
	a.load()
	if a.LoadFailed {
		writeError(w, 500, "无法读取原设置")
		return
	}
	next := map[string]judgeFile{}
	for k, v := range a.Entries {
		next[k] = v
	}
	next[defaultJudgeKey] = judgeFile{autoReport: d}
	changed := []string{}
	for _, p := range projects {
		r, exists := next[p.ID]
		if len(p.Folders) == 0 || exists && (!r.Inherited || r.Scope != judgeScope(p)) {
			continue
		}
		next[p.ID] = inheritJudge(r, p, d)
		changed = append(changed, p.ID)
	}
	if persist.WriteCompactJSON(judgeFilePath(), next) != nil {
		writeError(w, 500, "无法保存默认设置")
		return
	}
	a.Entries = next
	for _, id := range changed {
		if a.Active == id && a.Cancel != nil {
			a.Cancel()
		}
		if d.Enabled {
			a.Dirty[id] = time.Now()
		} else {
			delete(a.Dirty, id)
			delete(a.First, id)
		}
	}
	writeJSON(w, 200, d)
}
