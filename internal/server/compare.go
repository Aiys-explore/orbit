package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"orbit/internal/config"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

type matchPair struct{ Scope, Title, Local, From, Remote, Reason string }
type comparison struct {
	Orbit, Magpie int
	Pairs         []matchPair
	Limited       bool
}
type reference struct{ From, Text string }

var entryRE = regexp.MustCompile("(?m)^\\[(m_[^\\]]+)\\] [^\\n]*?[0-9]{4}-[0-9-]+T[^\\n]+?: (.+)$")
var amounts = regexp.MustCompile("[0-9]+(?:[.][0-9]+)?")
var negative = regexp.MustCompile("不要|禁止|不可|不需要|不允许|无需|不得|不再|不能|不用|不附|不含|不接受|never |do not ")

func pairsOf(s string) map[string]bool {
	r := []rune(strings.Map(func(v rune) rune {
		if unicode.IsLetter(v) || unicode.IsDigit(v) {
			return unicode.ToLower(v)
		}
		return -1
	}, s))
	out := map[string]bool{}
	for i := 1; i < len(r); i++ {
		out[string(r[i-1:i+1])] = true
	}
	return out
}
func reason(a, b string) string {
	if strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) {
		return "可能重复"
	}
	x, y := pairsOf(a), pairsOf(b)
	common := 0
	for token := range x {
		if y[token] {
			common++
		}
	}
	if common < 3 || common*3 < min(len(x), len(y)) {
		return ""
	}
	if negative.MatchString(strings.ToLower(a)) != negative.MatchString(strings.ToLower(b)) {
		return "要求可能相反"
	}
	aa, bb := amounts.FindAllString(a, -1), amounts.FindAllString(b, -1)
	if len(aa) > 0 && len(bb) > 0 && strings.Join(aa, "/") != strings.Join(bb, "/") {
		return "日期或数字有差异"
	}
	return "措辞相近，核对适用范围"
}

// Invoke the locally installed memory server directly. No user-specified
// executable, model, gateway, memory write or project contents are sent.
func lookupMagpie(ctx context.Context, dirs []string) ([]reference, bool, error) {
	fail := errors.New("未能读取 Magpie 记忆，请检查桌面版与本机记忆服务。未更改任何记录")
	base := os.Getenv("LOCALAPPDATA")
	if !filepath.IsAbs(base) || len(dirs) == 0 {
		return nil, false, fail
	}
	exe := filepath.Join(base, "Programs", "magpie", "magpie.exe")
	var req bytes.Buffer
	send := func(v any) { _ = json.NewEncoder(&req).Encode(v) }
	send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"protocolVersion": "2024-11-05", "clientInfo": map[string]string{"name": "orbit", "version": "0.2"}, "capabilities": map[string]any{}}})
	send(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	labels := map[int]string{}
	for i, dir := range append([]string{""}, dirs...) {
		args := map[string]any{"scope": "global", "limit": 50}
		labels[i+2] = "全局"
		if dir != "" {
			actual, e := deskFolder(dir)
			if e != nil || actual != dir {
				return nil, false, fail
			}
			args["project"] = dir
			args["scope"] = "project"
			labels[i+2] = filepath.Base(dir)
		}
		send(map[string]any{"jsonrpc": "2.0", "id": i + 2, "method": "tools/call", "params": map[string]any{"name": "memory_search", "arguments": args}})
	}
	cmd := exec.CommandContext(ctx, exe, "mcp", "memory")
	cmd.Dir = filepath.Dir(exe)
	cmd.Stdin = &req
	buf := limitedBuffer{limit: 4 << 20}
	cmd.Stdout = &buf
	cmd.WaitDelay = time.Second
	if cmd.Run() != nil {
		return nil, false, fail
	}
	return readEntries(buf.Bytes(), labels)
}
func readEntries(raw []byte, labels map[int]string) ([]reference, bool, error) {
	fail := errors.New("Magpie 返回内容不完整，无法核对")
	rows := []reference{}
	limited := false
	seen := map[string]bool{}
	lines := bufio.NewScanner(bytes.NewReader(raw))
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		var msg struct {
			ID     int
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if json.Unmarshal(lines.Bytes(), &msg) != nil {
			continue
		}
		label, ok := labels[msg.ID]
		if !ok {
			continue
		}
		if msg.Result.IsError || len(msg.Result.Content) == 0 {
			return nil, false, fail
		}
		delete(labels, msg.ID)
		total := 0
		for _, part := range msg.Result.Content {
			matches := entryRE.FindAllStringSubmatch(part.Text, -1)
			if len(matches) == 0 && !strings.HasPrefix(part.Text, "Nothing is remembered") && !strings.HasPrefix(part.Text, "Nothing remembered") && !strings.HasPrefix(part.Text, "No memories") {
				return nil, false, fail
			}
			total += len(matches)
			for _, m := range matches {
				if seen[m[1]] {
					continue
				}
				seen[m[1]] = true
				text, _, _ := strings.Cut(m[2], " (why:")
				rows = append(rows, reference{label, text})
			}
		}
		if total >= 50 {
			limited = true
		}
	}
	if len(labels) != 0 || lines.Err() != nil {
		return nil, false, fail
	}
	return rows, limited, nil
}
func (p *deskData) approved() ([]projectNote, error) {
	root, err := os.OpenRoot(filepath.Join(config.DataDir(), "projects"))
	if err != nil {
		return nil, errDesk
	}
	defer root.Close()
	notes, err := projectEvents(root, p.Client)
	if err != nil {
		return nil, errDesk
	}
	r, err := p.readReview()
	if err != nil {
		return nil, err
	}
	list := append([]projectNote{}, r.Local...)
	for _, n := range notes {
		if n.Kind == "note" || n.Kind == "merge" {
			list = append(list, n)
		}
	}
	return list, nil
}
func compareNotes(notes []projectNote, refs []reference, limited bool) comparison {
	out := comparison{len(notes), len(refs), []matchPair{}, limited}
	budget := 5000
	for _, n := range notes {
		body := n.Body
		if n.Workspace != "" {
			body, _, _ = strings.Cut(body, "\n\n项目　")
		}
		scope := "客户共用"
		if n.Kind == "project" {
			scope = "仅本项目"
		}
		for _, m := range refs {
			budget--
			if budget < 0 || len(out.Pairs) >= 40 {
				out.Limited = true
				return out
			}
			if why := reason(body, m.Text); why != "" {
				out.Pairs = append(out.Pairs, matchPair{scope, n.Title, body, m.From, m.Text, why})
			}
		}
	}
	return out
}
func (s *Server) compareLocked(w http.ResponseWriter, r *http.Request, p *deskData, version string) {
	if version != p.Revision {
		writeError(w, 409, "请刷新项目")
		return
	}
	dirs := append([]string{}, p.Folders...)
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	s.projectMu.Unlock()
	rows, limited, e := lookupMagpie(ctx, dirs)
	s.projectMu.Lock()
	if e != nil {
		writeError(w, 502, e.Error())
		return
	}
	if version != p.Revision {
		writeError(w, 409, "关联目录已变化")
		return
	}
	list, e := p.approved()
	if e != nil {
		writeError(w, 500, e.Error())
		return
	}
	writeJSON(w, 200, compareNotes(list, rows, limited))
}
