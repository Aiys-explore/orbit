package hooks

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"orbit/internal/model"
)

// The DSH Claude Code bridge runs shell-form command hooks only (no args),
// supports this event subset, and reads its config once at process start.
var deepseekEvents = []eventSpec{
	{Name: "SessionStart", Timeout: 5},
	{Name: "UserPromptSubmit", Timeout: 5},
	{Name: "PreToolUse", Timeout: 5},
	{Name: "PostToolUse", Timeout: 5},
	{Name: "Stop", Timeout: 10},
	{Name: "SubagentStart", Timeout: 5},
	{Name: "SubagentStop", Timeout: 5},
}

const (
	dshPluginPackage = "@deepseek-ai/dsh-hooks-claude-code"
	dshPluginSpec    = "npm:" + dshPluginPackage
	dshMountID       = "orbit-hooks"
)

type dshProfile struct {
	Name      string
	Dir       string
	PatchPath string
	HasBridge bool
	Mounted   bool
}

func dshProfiles() []dshProfile {
	root := filepath.Join(DSHHome(), "profiles")
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	sharedBridge := fileExists(filepath.Join(root, "node_modules", "@deepseek-ai", "dsh-hooks-claude-code", "package.json"))
	var out []dshProfile
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == "node_modules" || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		if !looksLikeDSHProfile(dir) {
			continue
		}
		patchPath := filepath.Join(dir, "cordis.patch.yml")
		text, _ := os.ReadFile(patchPath)
		out = append(out, dshProfile{
			Name:      entry.Name(),
			Dir:       dir,
			PatchPath: patchPath,
			HasBridge: sharedBridge || fileExists(filepath.Join(dir, "node_modules", "@deepseek-ai", "dsh-hooks-claude-code", "package.json")),
			Mounted:   hasDSHBlock(string(text)),
		})
	}
	rank := func(name string) int {
		switch name {
		case "desktop":
			return 0
		case "web":
			return 1
		case "local-dsh":
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := rank(out[i].Name), rank(out[j].Name)
		if ri != rj {
			return ri < rj
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func looksLikeDSHProfile(dir string) bool {
	for _, name := range []string{"cordis.patch.yml", "cordis.yml", "package.json"} {
		if fileExists(filepath.Join(dir, name)) {
			return true
		}
	}
	return false
}

func quoteShellExe(exe string) string {
	// Forward slashes work in cmd.exe, PowerShell and Git Bash; DSH's shell
	// backend can be any of them on Windows.
	slashed := strings.ReplaceAll(exe, `\`, `/`)
	return `"` + strings.ReplaceAll(slashed, `"`, `\"`) + `"`
}

func installDeepSeek(exe string) (string, error) {
	home := DSHHome()
	if !dirExists(home) {
		return "", fmt.Errorf("未检测到 DeepSeek Harness（%s 不存在）", home)
	}
	profiles := dshProfiles()
	var eligible []dshProfile
	for _, p := range profiles {
		if p.HasBridge {
			eligible = append(eligible, p)
		}
	}
	if len(eligible) == 0 {
		profile := "web"
		if len(profiles) > 0 {
			profile = profiles[0].Name
		}
		return "", fmt.Errorf("DeepSeek Harness 尚未安装 hooks 桥接插件。请先运行 dsh plugin --profile %s add %s 并重启 DSH 后重试", profile, dshPluginSpec)
	}
	path := DSHConfigPath()
	root, err := readJSONObject(path)
	if err != nil {
		return path, err
	}
	hooks := ensureObject(root, "hooks")
	for _, ev := range deepseekEvents {
		handler := map[string]any{
			"type":    "command",
			"name":    "Orbit",
			"command": quoteShellExe(exe) + " hook --agent deepseek",
			"timeout": ev.Timeout,
		}
		addGroupHandler(hooks, ev.Name, "deepseek", handler)
	}
	if err := writeJSONObject(path, root); err != nil {
		return path, err
	}
	for _, p := range eligible {
		if err := writeDSHMount(p.PatchPath, path); err != nil {
			return path, err
		}
	}
	return path, nil
}

func uninstallDeepSeek() (string, error) {
	path := DSHConfigPath()
	root, err := readJSONObject(path)
	if err != nil {
		return path, err
	}
	if containsOurs(root, "deepseek") {
		removeOursFromRoot(root, "deepseek", false)
		if err := writeJSONObject(path, root); err != nil {
			return path, err
		}
	}
	for _, p := range dshProfiles() {
		data, err := os.ReadFile(p.PatchPath)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return path, err
		}
		out, changed := removeDSHBlock(string(data))
		if !changed {
			continue
		}
		if strings.TrimSpace(out) == "" {
			if err := os.Remove(p.PatchPath); err != nil {
				return path, err
			}
			continue
		}
		if err := os.WriteFile(p.PatchPath, []byte(out), 0o600); err != nil {
			return path, err
		}
	}
	return path, nil
}

func deepSeekStatus(exe string) model.ClientInfo {
	info := model.ClientInfo{
		Agent:         "deepseek",
		DisplayName:   DisplayName("deepseek"),
		ConfigPath:    DSHConfigPath(),
		SupportsHook:  true,
		SupportsBlock: true,
		Events:        EventNames("deepseek"),
	}
	home := DSHHome()
	info.Installed = dirExists(home)
	profiles := dshProfiles()
	eligible, mounted := 0, false
	for _, p := range profiles {
		if p.HasBridge {
			eligible++
		}
		if p.Mounted {
			mounted = true
		}
	}
	root, err := readJSONObject(info.ConfigPath)
	hookFile := err == nil && hooksInstalledFor(root, "deepseek", exe)
	info.HooksInstalled = hookFile && mounted
	switch {
	case !info.Installed:
		info.Note = "未检测到 DeepSeek Harness（" + home + " 不存在）"
	case eligible == 0:
		info.Note = "需要先安装 DSH 的 hooks 桥接插件：dsh plugin --profile <profile> add " + dshPluginSpec
	case !info.HooksInstalled:
		info.Note = "通过 DSH hooks 桥接插件运行，支持状态跟踪与 Stop 消息注入；重启 DSH 后生效，不支持审批弹窗"
	default:
		info.Note = "已通过 DSH hooks 桥接插件接入；修改后需重启 DeepSeek Harness；不支持审批弹窗"
	}
	return info
}

func dshMountBlock(hooksPath string) string {
	escaped := strings.ReplaceAll(hooksPath, "'", "''")
	return strings.Join([]string{
		"- insert:",
		"    - id: " + dshMountID,
		"      name: '" + dshPluginPackage + "'",
		"      config:",
		"        configPath: '" + escaped + "'",
	}, "\n")
}

func hasDSHBlock(text string) bool {
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	for _, line := range strings.Split(norm, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "- id: "+dshMountID || trimmed == "id: "+dshMountID {
			return true
		}
	}
	return false
}

func writeDSHMount(patchPath, hooksPath string) error {
	existing, err := os.ReadFile(patchPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	text, _ := removeDSHBlock(string(existing))
	newline := "\n"
	if strings.Contains(text, "\r\n") {
		newline = "\r\n"
	}
	text = strings.TrimRight(text, "\r\n")
	block := dshMountBlock(hooksPath)
	if newline != "\n" {
		block = strings.ReplaceAll(block, "\n", newline)
	}
	if text != "" {
		text += newline + newline
	}
	text += block + newline
	if err := os.MkdirAll(filepath.Dir(patchPath), 0o700); err != nil {
		return err
	}
	tmp := patchPath + ".orbit.tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, patchPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// removeDSHBlock removes the top-level YAML list item that mounts our hooks.
func removeDSHBlock(text string) (string, bool) {
	if !hasDSHBlock(text) {
		return text, false
	}
	crlf := strings.Contains(text, "\r\n")
	norm := strings.ReplaceAll(text, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	var starts []int
	for i, line := range lines {
		if strings.HasPrefix(line, "- ") {
			starts = append(starts, i)
		}
	}
	if len(starts) == 0 {
		return text, false
	}
	var kept []string
	prev, removed := 0, false
	for si, start := range starts {
		end := len(lines)
		if si+1 < len(starts) {
			end = starts[si+1]
		}
		mine := false
		for _, line := range lines[start:end] {
			trimmed := strings.TrimSpace(line)
			if trimmed == "- id: "+dshMountID || trimmed == "id: "+dshMountID {
				mine = true
				break
			}
		}
		if mine {
			kept = append(kept, lines[prev:start]...)
			prev = end
			removed = true
		}
	}
	if !removed {
		return text, false
	}
	kept = append(kept, lines[prev:]...)
	out := strings.Join(kept, "\n")
	out = strings.TrimRight(out, "\n")
	if strings.TrimSpace(out) == "" {
		return "", true
	}
	for strings.Contains(out, "\n\n\n") {
		out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
	}
	out += "\n"
	if crlf {
		out = strings.ReplaceAll(out, "\n", "\r\n")
	}
	return out, true
}
