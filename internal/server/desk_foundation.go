package server

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"
)

type deskOutput struct {
	Folder, Path string
	At, Size     int64
}
type deskDiscovery struct {
	Files    []deskFile   `json:"files"`
	Outputs  []deskOutput `json:"outputs"`
	Warnings []string     `json:"warnings"`
}

var errDeskMissing = errors.New("未找到项目")

// Snapshot ownership before scanning. Never hold projectMu across directory walks.
func (s *Server) deskScanFolders(in deskInput) ([]string, error) {
	if in.Action == "discover" {
		if len(in.Folders) == 0 || len(in.Folders) > 24 {
			return nil, errors.New("请选择 1 至 24 个文件夹")
		}
		for i, path := range in.Folders {
			dir, err := deskFolder(path)
			if err != nil {
				return nil, err
			}
			in.Folders[i] = dir
		}
	}
	s.projectMu.Lock()
	defer s.projectMu.Unlock()
	all, err := s.desksLocked()
	if err != nil {
		return nil, err
	}
	p := all[in.ID]
	if (in.ID != "" || in.Action == "files") && (p == nil || p.Client != in.Client) {
		return nil, errDeskMissing
	}
	if in.Action == "files" {
		return slices.Clone(p.Folders), nil
	}
	for _, dir := range in.Folders {
		for _, other := range all {
			if p == other {
				continue
			}
			for _, root := range other.Folders {
				if deskInside(root, dir) || deskInside(dir, root) {
					return nil, errors.New("这个目录与另一项目重叠，请先解除原关联")
				}
			}
		}
	}
	return in.Folders, nil
}

func deskFiles(p *deskData) ([]deskFile, []string) {
	d := deskDiscover(p.Folders, true)
	return d.Files, d.Warnings
}

func deskKind(name string) string {
	switch name {
	case "memory", "memories", "记忆", "项目记忆":
		return "memory"
	case "handoff", "handoffs", "交接", "交接记录":
		return "handoff"
	case "skill", "skills", "技能":
		return "skill"
	case "sop", "sops", "操作规程", "操作流程":
		return "sop"
	}
	return ""
}
func deskClass(path string) string {
	name := strings.ToLower(filepath.Base(path))
	ext := filepath.Ext(name)
	if name == "handoff" {
		return "handoff"
	}
	if ext != ".md" && ext != ".txt" {
		return ""
	}
	stem := strings.TrimSuffix(name, ext)
	if stem == "agents" || stem == "readme" && filepath.Dir(path) == "." {
		return stem
	}
	if strings.HasPrefix(stem, "sop") || strings.HasSuffix(stem, "sop") {
		return "sop"
	}
	for _, part := range strings.FieldsFunc(stem, func(r rune) bool { return strings.ContainsRune(" -_.（）()", r) }) {
		if kind := deskKind(part); kind != "" {
			return kind
		}
	}
	for _, word := range []string{"交接", "记忆", "操作规程", "操作流程"} {
		if strings.Contains(stem, word) {
			return deskKind(word)
		}
	}
	for dir := filepath.Dir(path); dir != "." && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if kind := deskKind(strings.ToLower(filepath.Base(dir))); kind != "" {
			return kind
		}
	}
	return ""
}

// Include common end products at the root and under named output directories.
// Only metadata is returned. Never open binaries or launch their handlers.
func deskIsOutput(path string) bool {
	name := strings.ToLower(filepath.Base(path))
	if strings.HasPrefix(name, "~") || strings.HasPrefix(name, ".") {
		return false
	}
	ext := filepath.Ext(name)
	switch ext {
	case ".xlsx", ".xlsm", ".xls", ".docx", ".doc", ".pptx", ".ppt", ".pdf", ".mp4", ".mov", ".zip", ".html", ".csv", ".png", ".jpg", ".jpeg", ".mp3", ".wav", ".md", ".txt":
	default:
		return false
	}
	if filepath.Dir(path) == "." && ext != ".md" && ext != ".txt" {
		return true
	}
	for _, part := range strings.Split(strings.ToLower(filepath.ToSlash(path)), "/") {
		if deskOutputDir(part) {
			return true
		}
	}
	return strings.Contains(name, "交付") || strings.Contains(name, "final")
}

func deskOutputDir(name string) bool {
	switch name {
	case "out", "output", "outputs", "deliverable", "deliverables", "export", "exports", "release", "reports", "final", "交付", "交付物", "输出", "成果", "成品", "报告":
		return true
	}
	return false
}

func deskPreview(root *os.Root, path string, info os.FileInfo, limit int) (string, bool, error) {
	f, err := root.Open(path)
	if err != nil {
		return "", false, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(actual, info) {
		return "", false, errDesk
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(limit+1)))
	if err != nil {
		return "", false, err
	}
	limited := len(b) > limit
	if limited {
		b = b[:limit]
		for len(b) > max(0, limit-4) && !utf8.Valid(b) {
			b = b[:len(b)-1]
		}
	}
	if !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		return "", false, errDesk
	}
	return strings.TrimPrefix(string(b), "\ufeff"), limited, nil
}

// Re-check the bound directory against the opened handle before using it.
func deskOpenRoot(dir string) (*os.Root, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	opened, e1 := root.Stat(".")
	current, e2 := os.Lstat(dir)
	resolved, e3 := deskFolder(dir)
	if e1 != nil || e2 != nil || e3 != nil || resolved != dir || !os.SameFile(opened, current) {
		root.Close()
		return nil, errors.New("目录已变化，请重新关联")
	}
	return root, nil
}

func deskDiscover(folders []string, preview bool) deskDiscovery {
	result := deskDiscovery{Files: []deskFile{}, Outputs: []deskOutput{}, Warnings: []string{}}
	budget, remaining := 196608, 4096
	for _, dir := range folders {
		warn := func(msg string) {
			if len(result.Warnings) < 32 {
				result.Warnings = append(result.Warnings, dir+" · "+msg)
			}
		}
		current, err := deskFolder(dir)
		if err != nil || current != dir {
			warn("路径已变化或不可用")
			continue
		}
		root, err := deskOpenRoot(dir)
		if err != nil {
			warn("无法打开")
			continue
		}
		queue := []string{"."}
		limited := false
		for dirs := 0; len(queue) > 0 && remaining > 0 && dirs < 128; dirs++ {
			base := queue[0]
			queue = queue[1:]
			d, err := root.Open(base)
			if err != nil {
				limited = true
				continue
			}
			entries, err := d.ReadDir(min(remaining, 512) + 1)
			d.Close()
			if err != nil && err != io.EOF {
				limited = true
			}
			if len(entries) > min(remaining, 512) {
				limited = true
				entries = entries[:min(remaining, 512)]
			}
			remaining -= len(entries)
			if deskKind(strings.ToLower(filepath.Base(base))) == "handoff" {
				times := map[string]int64{}
				for _, entry := range entries {
					if entry.Type().IsRegular() {
						if info, err := root.Lstat(filepath.Join(base, entry.Name())); err == nil {
							times[entry.Name()] = info.ModTime().UnixNano()
						}
					}
				}
				sort.SliceStable(entries, func(i, j int) bool { return times[entries[i].Name()] > times[entries[j].Name()] })
			} else {
				sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
			}
			var priority []string
			for _, entry := range entries {
				name := strings.ToLower(entry.Name())
				if strings.HasPrefix(name, ".") && name != ".agents" && name != ".claude" && name != ".codex" && name != ".orbit" {
					continue
				}
				if entry.Type()&os.ModeSymlink != 0 {
					continue
				}
				path := filepath.Join(base, entry.Name())
				if entry.IsDir() {
					switch name {
					case "node_modules", "vendor", "target", "__pycache__", "build", "dist", "venv":
						continue
					}
					if strings.Count(filepath.ToSlash(path), "/") >= 4 {
						limited = true
						continue
					}
					info, e := root.Lstat(path)
					if e != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
						continue
					}
					if deskKind(name) != "" || strings.HasPrefix(name, ".") || name == "docs" || deskOutputDir(name) {
						priority = append(priority, path)
					} else {
						queue = append(queue, path)
					}
					continue
				}
				kind := deskClass(path)
				if kind == "" && !deskIsOutput(path) {
					continue
				}
				info, e := root.Lstat(path)
				if e != nil || !info.Mode().IsRegular() {
					continue
				}
				if kind == "" {
					result.Outputs = append(result.Outputs, deskOutput{dir, path, info.ModTime().UnixMilli(), info.Size()})
					continue
				}
				if len(result.Files) >= 48 {
					limited = true
					continue
				}
				doc := deskFile{Folder: dir, Path: path, Kind: kind}
				if preview {
					if budget == 0 {
						limited = true
						doc.Limited = true
					} else {
						doc.Text, doc.Limited, e = deskPreview(root, path, info, min(budget, 16384))
						if e != nil {
							warn(path + " 无法预览，请检查权限或 UTF-8 编码")
							doc.Limited = true
						}
						budget -= len(doc.Text)
					}
				}
				result.Files = append(result.Files, doc)
			}
			queue = append(priority, queue...)
		}
		root.Close()
		if limited || remaining == 0 || len(queue) > 0 {
			warn("仅扫描部分目录或资料，请在原目录核对缺项")
		}
	}
	sort.SliceStable(result.Outputs, func(i, j int) bool { return result.Outputs[i].At > result.Outputs[j].At })
	if len(result.Outputs) > 80 {
		result.Outputs = result.Outputs[:80]
		result.Warnings = append(result.Warnings, "交付物只展示最近 80 个")
	}
	return result
}

func (p *deskData) createDocument(in deskInput) error {
	if !in.Confirm || in.Revision != p.Revision || !slices.Contains(p.Folders, in.Folder) {
		return errors.New("请刷新项目并确认写入目录")
	}
	if strings.TrimSpace(in.Body) == "" || len(in.Body) > 32768 || strings.ContainsRune(in.Body, 0) {
		return errors.New("请填写有效正文，最多 32 KiB")
	}
	switch in.Kind {
	case "memory", "handoff", "skill", "sop":
	default:
		return errors.New("不支持的资料类型")
	}
	stem := strings.ToUpper(in.Kind)
	if in.Filename != stem+".md" && !deskSupplement(stem, in.Filename) {
		return errors.New("资料文件名无效")
	}
	dir, err := deskFolder(in.Folder)
	if err != nil || dir != in.Folder {
		return errors.New("目录已变化，请重新关联")
	}
	root, err := deskOpenRoot(dir)
	if err != nil {
		return errDesk
	}
	defer root.Close()
	if err := projectWrite(root, in.Filename, in.Body); err != nil {
		if os.IsExist(err) {
			return errors.New("同名文件已存在，请刷新资料。原文件未修改")
		}
		return errors.New("创建失败，请检查目录权限和磁盘空间")
	}
	return nil
}
func deskSupplement(stem, name string) bool {
	n, ok := strings.CutPrefix(name, stem+"-")
	if !ok || len(n) != 6 || !strings.HasSuffix(n, ".md") {
		return false
	}
	return n[0] >= '0' && n[0] <= '9' && n[1] >= '0' && n[1] <= '9' && n[2] >= '0' && n[2] <= '9'
}
