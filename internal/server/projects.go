package server

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/store"
)

// Each note is the record itself. Only the first line is machine-readable;
// collaborators can read the rest as ordinary Markdown. Files are never
// overwritten, and names supplied by the user never become path components.
type deskRef struct{ Session, Turn string }
type projectNote struct {
	Task      string    `json:",omitempty"`
	Workspace string    `json:",omitempty"`
	Sources   []deskRef `json:",omitempty"`
	ID        string
	Client    string
	Branch    string
	Kind      string
	Title     string
	Group     string
	Agent     string
	At        int64
	Body      string `json:",omitempty"`
}

var projectKey = regexp.MustCompile(`^(client|branch)-[a-f0-9]{16}$`)
var noteNames = map[string]string{"client": "客户档案", "note": "共享备忘", "open": "新建任务", "cycle": "周期任务", "claim": "认领", "handoff": "交接", "review": "复核", "merge": "并回主线", "close": "独立结束", "next": "下一期"}

func readProjectNote(dir *os.Root, path string) (projectNote, error) {
	var n projectNote
	f, err := dir.Open(path)
	if err != nil {
		return n, err
	}
	defer f.Close()
	r := bufio.NewReader(io.LimitReader(f, 65536))
	header, err := r.ReadString('\n')
	if err != nil || !strings.HasPrefix(header, "<!-- orbit ") || !strings.HasSuffix(header, " -->\n") {
		return n, errors.New("invalid project record")
	}
	if err := json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimPrefix(header, "<!-- orbit "), " -->\n")), &n); err != nil {
		return n, err
	}
	if _, err = r.ReadString('\n'); err != nil {
		return n, err
	}
	body, err := io.ReadAll(r)
	n.Body = strings.TrimSpace(string(body))
	return n, err
}

func projectWrite(dir *os.Root, path, content string) error {
	f, err := dir.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, e := io.WriteString(f, content)
	err = f.Close()
	if e != nil {
		return e
	}
	return err
}

func writeProjectNote(dir *os.Root, path string, n projectNote) error {
	body := n.Body
	n.Body = ""
	header, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return projectWrite(dir, path, fmt.Sprintf("<!-- orbit %s -->\n# %s · %s · %s %s\n\n%s\n", header, time.UnixMilli(n.At).Format("2006-01-02 15:04"), noteNames[n.Kind], n.Title, n.Agent, body))
}

func projectEvents(root *os.Root, id string) ([]projectNote, error) {
	first, err := readProjectNote(root, filepath.Join(id, "README.md"))
	if err != nil || first.Client != id || first.Kind != "client" {
		return nil, errors.New("invalid project")
	}
	notes := []projectNote{first}
	// Read only Orbit's note folders. No traversal of work files or attachments.
	scan := func(branch string) error {
		rel := filepath.Join(id, "shared")
		if branch != "" {
			rel = filepath.Join(id, "tasks", branch, "handoff")
		}
		f, e := root.Open(rel)
		if e != nil {
			return e
		}
		defer f.Close()
		items, e := f.ReadDir(-1)
		if e != nil {
			return e
		}
		for _, item := range items {
			if !item.Type().IsRegular() || !strings.HasPrefix(item.Name(), "note-") || !strings.HasSuffix(item.Name(), ".md") {
				continue
			}
			n, e := readProjectNote(root, filepath.Join(rel, item.Name()))
			if e != nil || n.Client != id || n.Branch != branch || noteNames[n.Kind] == "" {
				return errors.New("invalid project note")
			}
			notes = append(notes, n)
		}
		return nil
	}
	if err := scan(""); err != nil {
		return nil, err
	}
	tasks, err := root.Open(filepath.Join(id, "tasks"))
	if err != nil {
		return nil, err
	}
	defer tasks.Close()
	dirs, err := tasks.ReadDir(-1)
	if err != nil {
		return nil, err
	}
	for _, d := range dirs {
		if !d.IsDir() || !strings.HasPrefix(d.Name(), "branch-") || !projectKey.MatchString(d.Name()) {
			continue
		}
		if err := scan(d.Name()); err != nil {
			return nil, err
		}
	}
	sort.Slice(notes, func(i, j int) bool { return notes[i].At < notes[j].At })
	return notes, nil
}

func (s *Server) handleProjects(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	s.projectMu.Lock()
	defer s.projectMu.Unlock()
	path := filepath.Join(config.DataDir(), "projects")
	var input struct {
		projectNote
		Revision string
	}
	post := r.Method == http.MethodPost
	id := r.URL.Query().Get("client")
	if post {
		if r.Header.Get("X-Orbit-Token") == "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&input) != nil {
			writeError(w, 400, "无效的记录")
			return
		}
		id = input.Client
	}
	if id != "" && (!projectKey.MatchString(id) || !strings.HasPrefix(id, "client-")) {
		writeError(w, 400, "无效的客户")
		return
	}
	fail := func() { writeError(w, 500, "无法读写项目记录，请检查目录权限与文件完整性") }
	if post && input.Kind == "client" {
		if err := os.MkdirAll(path, 0700); err != nil {
			fail()
			return
		}
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		if !post && id == "" && os.IsNotExist(err) {
			writeJSON(w, 200, []projectNote{})
			return
		}
		fail()
		return
	}
	defer root.Close()
	if !post && id == "" {
		dirs, err := os.ReadDir(path)
		if err != nil {
			fail()
			return
		}
		list := []projectNote{}
		for _, d := range dirs {
			if !d.IsDir() || !strings.HasPrefix(d.Name(), "client-") || !projectKey.MatchString(d.Name()) {
				continue
			}
			n, e := readProjectNote(root, filepath.Join(d.Name(), "README.md"))
			if e != nil || n.Client != d.Name() {
				fail()
				return
			}
			list = append(list, projectNote{Client: n.Client, Title: n.Title, At: n.At})
		}
		sort.Slice(list, func(i, j int) bool { return list[i].At > list[j].At })
		writeJSON(w, 200, list)
		return
	}
	var notes []projectNote
	if id != "" {
		notes, err = projectEvents(root, id)
		if err != nil {
			fail()
			return
		}
	}
	if post {
		n := input.projectNote
		if n.Workspace != "" || len(n.Sources) > 0 || n.Task != "" {
			all, e := s.desksLocked()
			space := all[n.Workspace]
			if e != nil || n.Kind != "note" || space == nil || space.Client != id || len(n.Sources) > 24 {
				writeError(w, 400, "请核对项目及来源，会话摘录不能超过 24 条")
				return
			}
			if n.Task != "" {
				finished := false
				for _, t := range space.tasks() {
					if t.Task == n.Task && t.Kind == "finish" {
						finished = true
					}
				}
				for _, prev := range notes {
					if prev.Task == n.Task && prev.Workspace == n.Workspace {
						finished = false
					}
				}
				if !finished || n.Title == "" {
					writeError(w, 409, "请选择已结束且尚未并回的任务")
					return
				}
			}
			for _, ref := range n.Sources {
				valid := false
				if sess, ok := s.Store.GetSession(ref.Session); ok && space.matches(sess) {
					for _, turn := range s.Store.TurnsForSession(ref.Session) {
						if turn.ID == ref.Turn {
							valid = true
							break
						}
					}
				}
				if !valid {
					writeError(w, 409, "来源会话已失效或移出项目，请重新选择")
					return
				}
			}
		}
		n.Title = strings.TrimSpace(n.Title)
		n.Body = strings.TrimSpace(n.Body)
		n.Group = strings.TrimSpace(n.Group)
		n.Agent = strings.TrimSpace(n.Agent)
		if noteNames[n.Kind] == "" || len(n.Title) > 300 || len(n.Group) > 240 || len(n.Agent) > 160 || len(n.Body) > 40000 || strings.ContainsAny(n.Agent+n.Title+n.Group, "\n\r") || (n.Kind == "client") != (id == "") {
			writeError(w, 400, "请核对记录类型、名称和内容长度")
			return
		}
		n.At = time.Now().UnixMilli()
		n.ID = store.NewID("note")
		if len(notes) > 0 {
			last := notes[len(notes)-1]
			if input.Revision != last.ID {
				writeError(w, 409, "时间线已更新，请重新读取再写入")
				return
			}
			n.At = max(n.At, last.At+1)
		}
		create := n.Kind == "client" || n.Kind == "open" || n.Kind == "cycle"
		if (create && n.Title == "") || (!create && n.Body == "") || ((n.Kind == "claim" || n.Kind == "handoff") && n.Agent == "") {
			writeError(w, 400, "请补齐名称、记录内容或交接人")
			return
		}
		var rel string
		switch n.Kind {
		case "client":
			id = store.NewID("client")
			n.Client = id
			n.Branch = ""
			for _, part := range []string{"", "shared", "tasks", "agent"} {
				if root.Mkdir(filepath.Join(id, part), 0700) != nil {
					fail()
					return
				}
			}
			if projectWrite(root, filepath.Join(id, "agent", "README.md"), "# Agent 协作\n\n客户备忘在 shared，任务记录在 tasks 下的 handoff。仅查阅本次授权的材料。任务的结束与并回由负责人确认。\n") != nil {
				fail()
				return
			}
			rel = filepath.Join(id, "README.md")
		case "note":
			n.Branch = ""
			rel = filepath.Join(id, "shared", n.ID+".md")
		case "open", "cycle":
			n.Branch = store.NewID("branch")
			dir := filepath.Join(id, "tasks", n.Branch)
			if root.Mkdir(dir, 0700) != nil || root.Mkdir(filepath.Join(dir, "handoff"), 0700) != nil {
				fail()
				return
			}
			if projectWrite(root, filepath.Join(dir, "README.md"), fmt.Sprintf("# %s\n\n所属项目　%s\n\n记录类型　%s\n\n认领、交接和复核记录按时间保存在 handoff 目录。请从 Orbit 时间线追加记录。\n", n.Title, n.Group, noteNames[n.Kind])) != nil {
				fail()
				return
			}
			rel = filepath.Join(dir, "handoff", n.ID+".md")
		default:
			var first, last projectNote
			for _, entry := range notes {
				if entry.Branch == n.Branch && n.Branch != "" {
					if first.ID == "" {
						first = entry
					}
					last = entry
				}
			}
			if first.ID == "" || last.Kind == "close" || last.Kind == "merge" || n.Kind == "next" && first.Kind != "cycle" {
				writeError(w, 409, "请选择仍在进行的任务，只有周期任务可以进入下一期")
				return
			}
			n.Title = first.Title
			n.Group = first.Group
			rel = filepath.Join(id, "tasks", n.Branch, "handoff", n.ID+".md")
		}
		if writeProjectNote(root, rel, n) != nil {
			fail()
			return
		}
		notes = append(notes, n)
	}
	if len(notes) == 0 {
		writeError(w, 400, "请选择客户")
		return
	}
	writeJSON(w, 200, map[string]any{"Client": id, "Path": filepath.Join(path, id), "Notes": notes})
}
