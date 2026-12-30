package server

import (
	"encoding/json"
	"io"
	"net/http"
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

var miniModels = []string{"minimax/MiniMax-M4", flashJudge, "minimax/DeepSeek-Flash", "minimax/MiniMax-M3.1-Flash", "minimax/MiniMax-M3#thinking", "minimax/MiniMax-M3#none-thinking"}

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
	levels := map[string][]string{flashJudge: {"low", "medium", "high", "xhigh", "max"}, "minimax/MiniMax-M4": {"low", "medium", "high", "xhigh", "max"}}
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
	if agent == "minimax-code" && model != "minimax/MiniMax-M4" && model != flashJudge {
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
