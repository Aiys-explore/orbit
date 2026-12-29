package server

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"orbit/internal/config"
	"orbit/internal/store"
)

// Persist only reusable assignments. The workbench origin changes on restart.
type workflow struct {
	Name  string `json:"name"`
	Scene int    `json:"scene"`
	Mode  string `json:"mode"`
	Roles []struct {
		Agent string `json:"agent"`
		Job   string `json:"job"`
	} `json:"roles"`
}

func (v workflow) valid() bool {
	validText := func(x string, limit int) bool {
		return x != "" && x == strings.TrimSpace(x) && !strings.ContainsAny(x, "\r\n\x00") && utf8.RuneCountInString(x) <= limit
	}
	if !validText(v.Name, 40) || v.Scene < 0 || v.Scene > 3 || (v.Mode != "split" && v.Mode != "audit") || len(v.Roles) < 2 || len(v.Roles) > 4 {
		return false
	}
	for _, role := range v.Roles {
		if (role.Agent != "codex" && role.Agent != "minimax-code" && role.Agent != "zcode") || !validText(role.Job, 180) {
			return false
		}
	}
	return true
}
func (s *Server) handleOfficeTemplates(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.projectMu.Lock()
	defer s.projectMu.Unlock()
	var input workflow
	post := r.Method == http.MethodPost
	if post {
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		d.DisallowUnknownFields()
		if r.Header.Get("X-Orbit-Token") == "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || d.Decode(&input) != nil || d.Decode(&struct{}{}) != io.EOF || !input.valid() {
			writeError(w, 400, "请检查模板名、场景和分工")
			return
		}
	}
	path := filepath.Join(config.DataDir(), "workflows")
	fail := func() { writeError(w, 500, "无法读写本机工作流模板") }
	data := []workflow{}
	if post && os.MkdirAll(path, 0700) != nil {
		fail()
		return
	}
	items, err := os.ReadDir(path)
	if !post && os.IsNotExist(err) {
		writeJSON(w, 200, data)
		return
	}
	if err != nil {
		fail()
		return
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		fail()
		return
	}
	defer root.Close()
	for _, item := range items {
		if !item.Type().IsRegular() || !strings.HasPrefix(item.Name(), "workflow-") || !strings.HasSuffix(item.Name(), ".json") {
			continue
		}
		f, err := root.Open(item.Name())
		if err != nil {
			fail()
			return
		}
		var v workflow
		err = json.NewDecoder(io.LimitReader(f, 16384)).Decode(&v)
		f.Close()
		if err != nil || !v.valid() {
			fail()
			return
		}
		if post && v.Name == input.Name {
			writeError(w, 409, "模板名已存在，请另取名称")
			return
		}
		data = append(data, v)
	}
	if post {
		raw, err := json.Marshal(input)
		if err != nil || projectWrite(root, store.NewID("workflow")+".json", string(raw)) != nil {
			fail()
			return
		}
		data = append(data, input)
	}
	writeJSON(w, 200, data)
}
