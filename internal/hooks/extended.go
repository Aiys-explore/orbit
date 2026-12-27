package hooks

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"orbit/internal/model"
)

// ExtendedAgents use opt-in status adapters and paired mailboxes, never bulk setup.
var ExtendedAgents = []string{"gemini", "cursor", "opencode", "copilot", "qwen"}

var statusEvents = []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "Stop", "SessionEnd"}

type extendedClient struct {
	name   string
	config string   // relative to the home directory; empty for external bridges
	events []string // names in the host's own config
}

var extendedClients = map[string]extendedClient{
	"gemini": {"Gemini CLI", ".gemini/settings.json", []string{"SessionStart", "BeforeAgent", "BeforeTool", "AfterTool", "AfterAgent", "SessionEnd"}},
	// preToolUse requires a permission decision and beforeSubmitPrompt can
	// veto a prompt. Accept relayed events, but never register those gates.
	"cursor":   {"Cursor", ".cursor/hooks.json", []string{"sessionStart", "postToolUse", "stop", "sessionEnd"}},
	"opencode": {"OpenCode", "", statusEvents},
	"copilot":  {"GitHub Copilot CLI", "", statusEvents},
	"qwen":     {"Qwen Code", ".qwen/settings.json", statusEvents},
}

// IsExtended reports whether hooks are restricted to sanitized status events.
func IsExtended(agent string) bool {
	_, ok := extendedClients[agent]
	return ok
}

func userHome() string {
	home, _ := os.UserHomeDir()
	return home
}

// Do not search the current project, UNC shares or Windows device namespaces.
func localFile(base, name string) string {
	if !filepath.IsAbs(base) || strings.HasPrefix(filepath.ToSlash(base), "//") {
		return ""
	}
	return filepath.Join(base, name)
}

func configBase(env, fallback string) string {
	if d := strings.TrimSpace(os.Getenv(env)); d != "" {
		return d
	}
	return fallback
}

func hasMarker(base string, names ...string) bool {
	if localFile(base, "") == "" || !localVolume(filepath.VolumeName(base)) {
		return false
	}
	for _, name := range names {
		path := filepath.Join(base, name)
		if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// Check file metadata only. Never launch a CLI, inspect account files or
// enumerate sessions. A directory left behind after uninstall is insufficient.
func clientPresent(agent string) bool {
	home := userHome()
	switch agent {
	case "cursor":
		if hasMarker(os.Getenv("LOCALAPPDATA"), "Programs/cursor/Cursor.exe") ||
			hasMarker(os.Getenv("APPDATA"), "Cursor/User/settings.json") {
			return true
		}
	case "opencode":
		if hasMarker(configBase("XDG_CONFIG_HOME", localFile(home, ".config")), "opencode/opencode.json", "opencode/opencode.jsonc") ||
			hasMarker(home, ".opencode/bin/opencode.exe") {
			return true
		}
	case "copilot":
		// The default .copilot config is shared with other tools and can
		// outlive the CLI. gh alone can download the CLI on demand.
		if hasMarker(os.Getenv("COPILOT_HOME"), "config.json", "settings.json") ||
			hasMarker(os.Getenv("LOCALAPPDATA"), "GitHub CLI/copilot/copilot.exe", "GitHub CLI/copilot.exe", "Microsoft/WinGet/Links/copilot.exe") ||
			hasMarker(home, ".local/bin/copilot.exe") {
			return true
		}
	}
	return false
}

// Only known command names. Never interpolate a caller-supplied agent into PATH.
var clientCommands = map[string][]string{
	"claude": {"claude"}, "codex": {"codex"}, "zcode": {"zcode"},
	"minimax-code": {"mcode"}, "deepseek": {"dsh"},
	"gemini": {"gemini"}, "cursor": {"cursor", "cursor-agent"},
	"opencode": {"opencode"}, "copilot": {"copilot"}, "qwen": {"qwen"},
}

// A single pass per snapshot. Skip duplicates, relative paths, remote
// locations, and every client already accounted for by a file marker.
func detectCommands(rows []model.ClientInfo) {
	remaining := 0
	for _, row := range rows {
		if !row.Installed && len(clientCommands[row.Agent]) != 0 {
			remaining++
		}
	}
	if remaining == 0 {
		return
	}
	seen := map[string]bool{}
	local := map[string]bool{}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if remaining == 0 {
			return
		}
		dir = localFile(dir, "")
		key := dir
		if runtime.GOOS == "windows" {
			key = strings.ToLower(dir)
		}
		if dir == "" || seen[key] {
			continue
		}
		seen[key] = true
		volume := filepath.VolumeName(key)
		if _, ok := local[volume]; !ok {
			local[volume] = localVolume(volume)
		}
		if !local[volume] {
			continue
		}
		for i := range rows {
			row := &rows[i]
			if row.Installed {
				continue
			}
			for _, name := range clientCommands[row.Agent] {
				if commandIn(dir, name) {
					row.Installed = true
					if row.Agent == "deepseek" {
						row.Note = "已检测到 dsh 命令，尚未发现 DSH 配置目录。请先初始化 DSH 并配置桥接插件。"
					}
					remaining--
					break
				}
			}
		}
	}
}

func extendedStatus(agent, exe string) model.ClientInfo {
	spec := extendedClients[agent]
	info := model.ClientInfo{
		Agent: agent, DisplayName: spec.name, ConfigPath: ConfigPath(agent),
		SupportsHook: spec.config != "", Events: EventNames(agent),
		Note: "Hook 只上报状态，可另行配对 MCP 收件箱。不处理审批或自动续写。",
	}
	if !info.SupportsHook {
		info.Note += InstallHint(agent)
	} else if info.ConfigPath == "" {
		info.Note += "未找到安全的本地配置路径。"
	} else {
		data, err := readStatusConfig(info.ConfigPath)
		info.Installed = data != nil && !emptyHookStub(data)
		if err != nil {
			info.Note += "无法安全读取 Hook 配置。"
		} else if data != nil {
			info.HooksInstalled, err = checkStatusHooks(data, agent, exe)
			if err != nil {
				info.Note += err.Error()
			}
		}
		if agent == "cursor" {
			info.Note += "仅安装会话开始、工具完成、停止和会话结束事件。"
		}
	}
	info.Installed = info.Installed || clientPresent(agent)
	return info
}
