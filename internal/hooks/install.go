package hooks

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"

	"orbit/internal/model"
)

// SupportedAgents is the historical bulk install/uninstall set.
var SupportedAgents = []string{"claude", "codex", "zcode", "minimax-code", "deepseek"}

// ManagedAgents includes all clients for which Orbit can write notifications.
// Manual bridges are deliberately excluded from cleanup.
func ManagedAgents() []string {
	ids := append([]string(nil), SupportedAgents...)
	for _, agent := range ExtendedAgents {
		if ConfigPath(agent) != "" {
			ids = append(ids, agent)
		}
	}
	return ids
}

// InstallHint returns the reminder shown after installing an agent, covering
// hook trust/restart steps and any related plugin or MCP requirements.
func InstallHint(agent string) string {
	switch agent {
	case "gemini", "qwen", "cursor":
		return "重启 " + DisplayName(agent) + "，按提示允许 Orbit 同步状态。审批和回复仍在原助手中完成。"
	case "opencode", "copilot":
		return "请单独配置状态桥接器。"
	case "claude":
		return "请重新打开 Claude Code，新建会话核对工作状态。"
	case "codex":
		return "重启 Codex，输入 /hooks，逐项核对并仅信任 Orbit 的连接。SessionStart 带入背景，UserPromptSubmit 标记开始，Stop 标记完成，SessionEnd 标记关闭，PermissionRequest 转交审批。之后新开会话。"
	case "zcode":
		return "重新打开 ZCode，新会话就能同步状态和接收消息。"
	case "minimax-code":
		return "重新打开 MiniMax Code，新建会话检查状态。审批仍在 MiniMax Code 中完成。"
	case "deepseek":
		return "重启 DeepSeek Harness 以加载 Orbit hooks；如尚未安装桥接插件，请先运行 dsh plugin --profile <profile> add " + dshPluginSpec + " 并重启 DSH。"
	default:
		return ""
	}
}

// UninstallHint returns the reminder shown after uninstalling an agent.
func UninstallHint(agent string) string {
	switch agent {
	case "gemini", "qwen", "cursor":
		return "重启 " + DisplayName(agent) + " 以停止上报状态。"
	case "opencode", "copilot":
		return "请在客户端单独移除状态桥接器。"
	case "claude":
		return "重启 Claude Code 后卸载生效。"
	case "codex":
		return "重启 Codex 后卸载生效并停止已启动的 Orbit MCP 进程。"
	case "zcode":
		return "重启 ZCode 后卸载生效并停止已启动的 Orbit MCP 进程。"
	case "minimax-code":
		return "重启 MiniMax Code 后卸载生效并停止已启动的 Orbit MCP 进程。"
	case "deepseek":
		return "重启 DeepSeek Harness 后卸载生效；DSH 桥接插件保留，如不再需要请在 DSH 中移除 " + dshPluginSpec + "。"
	default:
		return ""
	}
}

// DisplayName maps an agent id to its UI label.
func DisplayName(agent string) string {
	if spec, ok := extendedClients[agent]; ok {
		return spec.name
	}
	switch agent {
	case "claude":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "zcode":
		return "ZCode"
	case "minimax-code":
		return "MiniMax Code"
	case "deepseek":
		return "DeepSeek Harness"
	default:
		return agent
	}
}

type eventSpec struct {
	Name    string
	Timeout int
	Async   bool
}

var claudeEvents = []eventSpec{
	{Name: "SessionStart", Timeout: 5},
	{Name: "UserPromptSubmit", Timeout: 5},
	{Name: "PreToolUse", Timeout: 5},
	{Name: "PermissionRequest", Timeout: 86400},
	{Name: "PostToolUse", Timeout: 5},
	{Name: "Stop", Timeout: 10},
	{Name: "SubagentStart", Timeout: 5},
	{Name: "SubagentStop", Timeout: 5},
	{Name: "PreCompact", Timeout: 5},
	{Name: "SessionEnd", Timeout: 5},
}

// Codex runs hooks only after the user trusts them, and each trusted command
// is reviewed again when it changes. Only the events that drive status,
// approvals and Stop continuation are installed; per-tool hooks are skipped so
// every tool call does not pay a PowerShell startup.
var codexEvents = []eventSpec{
	{Name: "PermissionRequest", Timeout: 86400},
	{Name: "Stop", Timeout: 10},
	{Name: "SessionStart", Timeout: 5},
	{Name: "UserPromptSubmit", Timeout: 5, Async: true},
	// Codex caps SessionEnd at 3 seconds and always runs it synchronously, so
	// it is registered synchronously with a 3 second timeout.
	{Name: "SessionEnd", Timeout: 3},
}

var zcodeEvents = []eventSpec{
	{Name: "PermissionRequest", Timeout: 86400},
	{Name: "PostToolUse", Timeout: 5},
	{Name: "Stop", Timeout: 10},
	{Name: "UserPromptSubmit", Timeout: 5},
}

var minimaxEvents = []eventSpec{
	{Name: "SessionStart", Timeout: 5},
	{Name: "SessionEnd", Timeout: 3},
	{Name: "UserPromptSubmit", Timeout: 5},
	{Name: "PreToolUse", Timeout: 5},
	{Name: "PermissionRequest", Timeout: 5},
	{Name: "PostToolUse", Timeout: 5},
	{Name: "SubagentStart", Timeout: 5},
	{Name: "SubagentStop", Timeout: 5},
	{Name: "Stop", Timeout: 5},
	{Name: "PreCompact", Timeout: 5},
	{Name: "PostCompact", Timeout: 5},
}

// EventNames returns the events hooked for an agent.
func EventNames(agent string) []string {
	if spec, ok := extendedClients[agent]; ok {
		return append([]string(nil), spec.events...)
	}
	var specs []eventSpec
	switch agent {
	case "claude":
		specs = claudeEvents
	case "codex":
		specs = codexEvents
	case "zcode":
		specs = zcodeEvents
	case "minimax-code":
		specs = minimaxEvents
	case "deepseek":
		specs = deepseekEvents
	default:
		return nil
	}
	out := make([]string, 0, len(specs))
	for _, s := range specs {
		out = append(out, s.Name)
	}
	return out
}

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// powershellEncoded builds a PowerShell -EncodedCommand that runs exe with args.
func powershellEncoded(exe string, args ...string) string {
	var b strings.Builder
	b.WriteString("[Console]::OutputEncoding=[System.Text.UTF8Encoding]::new($false); & ")
	b.WriteString(psQuote(exe))
	for _, a := range args {
		b.WriteString(" ")
		b.WriteString(psQuote(a))
	}
	units := utf16.Encode([]rune(b.String()))
	raw := make([]byte, 0, len(units)*2)
	for _, u := range units {
		raw = append(raw, byte(u), byte(u>>8))
	}
	return "powershell.exe -NoLogo -NoProfile -NonInteractive -EncodedCommand " + base64.StdEncoding.EncodeToString(raw)
}

// Install writes Orbit's handlers into the agent's hook config.
func Install(agent, exe string) (string, error) {
	if exe == "" {
		return "", errors.New("executable path is empty")
	}
	if IsExtended(agent) {
		return editStatusHooks(agent, exe, true)
	}
	switch agent {
	case "claude":
		return installClaude(exe)
	case "codex":
		return installCodex(exe)
	case "zcode":
		return installZCode(exe)
	case "minimax-code":
		return installMiniMax(exe)
	case "deepseek":
		return installDeepSeek(exe)
	default:
		return "", fmt.Errorf("不支持的 Agent: %s", agent)
	}
}

// Uninstall removes only Orbit handlers from the agent's hook config.
func Uninstall(agent string) (string, error) {
	if IsExtended(agent) {
		return editStatusHooks(agent, "", false)
	}
	switch agent {
	case "claude", "codex", "zcode", "minimax-code":
		path := ConfigPath(agent)
		if _, statErr := os.Stat(path); errors.Is(statErr, os.ErrNotExist) {
			return path, nil
		}
		root, err := readJSONObject(path)
		if err != nil {
			return path, err
		}
		if !containsOurs(root, agent) {
			return path, nil
		}
		removeOursFromRoot(root, agent, agent == "zcode")
		if err := writeJSONObject(path, root); err != nil {
			return path, err
		}
		return path, nil
	case "deepseek":
		return uninstallDeepSeek()
	default:
		return "", fmt.Errorf("不支持的 Agent: %s", agent)
	}
}

func installClaude(exe string) (string, error) {
	path := ClaudeConfigPath()
	root, err := readJSONObject(path)
	if err != nil {
		return path, err
	}
	hooks := ensureObject(root, "hooks")
	for _, ev := range claudeEvents {
		handler := map[string]any{
			"type":    "command",
			"command": exe,
			"args":    []any{"hook", "--agent", "claude"},
			"timeout": ev.Timeout,
		}
		addGroupHandler(hooks, ev.Name, "claude", handler)
	}
	if err := writeJSONObject(path, root); err != nil {
		return path, err
	}
	return path, nil
}

func installCodex(exe string) (string, error) {
	path := CodexConfigPath()
	root, err := readJSONObject(path)
	if err != nil {
		return path, err
	}
	hooks := ensureObject(root, "hooks")
	args := []string{"hook", "--agent", "codex"}
	for _, ev := range codexEvents {
		handler := map[string]any{
			"type":           "command",
			"command":        fmt.Sprintf("'%s' hook --agent codex", strings.ReplaceAll(exe, "'", "'\\''")),
			"commandWindows": powershellEncoded(exe, args...),
			"timeout":        ev.Timeout,
		}
		if ev.Async {
			handler["async"] = true
		}
		addGroupHandler(hooks, ev.Name, "codex", handler)
	}
	if err := writeJSONObject(path, root); err != nil {
		return path, err
	}
	return path, nil
}

func installZCode(exe string) (string, error) {
	path := ZCodeConfigPath()
	root, err := readJSONObject(path)
	if err != nil {
		return path, err
	}
	hooks := ensureObject(root, "hooks")
	hooks["enabled"] = true
	events := ensureObject(hooks, "events")
	for _, ev := range zcodeEvents {
		handler := map[string]any{
			"type":    "process",
			"command": exe,
			"args":    []any{"hook", "--agent", "zcode"},
			"timeout": ev.Timeout,
		}
		addNestedHandler(events, ev.Name, "zcode", handler)
	}
	if err := writeJSONObject(path, root); err != nil {
		return path, err
	}
	return path, nil
}

func installMiniMax(exe string) (string, error) {
	path := MiniMaxConfigPath()
	root, err := readJSONObject(path)
	if err != nil {
		return path, err
	}
	root["enabled"] = true
	hooks := ensureObject(root, "hooks")
	args := []string{"hook", "--agent", "minimax-code"}
	for _, ev := range minimaxEvents {
		handler := map[string]any{
			"type":           "command",
			"name":           "Orbit",
			"command":        fmt.Sprintf("\"%s\" hook --agent minimax-code", strings.ReplaceAll(exe, "\"", "\\\"")),
			"commandWindows": powershellEncoded(exe, args...),
			"timeout":        ev.Timeout,
		}
		addGroupHandler(hooks, ev.Name, "minimax-code", handler)
	}
	if err := writeJSONObject(path, root); err != nil {
		return path, err
	}
	return path, nil
}

// Status reports installation state for one agent.
func Status(agent, exe string) model.ClientInfo {
	row := []model.ClientInfo{statusFromConfig(agent, exe)}
	detectCommands(row)
	return row[0]
}

func statusFromConfig(agent, exe string) model.ClientInfo {
	if IsExtended(agent) {
		return extendedStatus(agent, exe)
	}
	if agent == "deepseek" {
		return deepSeekStatus(exe)
	}
	info := model.ClientInfo{
		Agent:         agent,
		DisplayName:   DisplayName(agent),
		SupportsHook:  true,
		SupportsBlock: true,
	}
	switch agent {
	case "claude":
		info.ConfigPath = ClaudeConfigPath()
		info.Note = "使用官方文档确认的 exec form 与输出格式；本机未安装 Claude Code，尚未真机实测；安装或修改后需重启 Claude Code"
	case "codex":
		info.ConfigPath = CodexConfigPath()
		info.Note = "打开下方的连接指南，只确认 Orbit 的项目。配置完成后，请在 Codex 新开会话。"
	case "zcode":
		info.ConfigPath = ZCodeConfigPath()
		info.Note = "ZCode 使用 process runner；安装或修改后需重启 ZCode 以加载 hooks 与 MCP；消息在 Stop hook 时注入"
	case "minimax-code":
		info.ConfigPath = MiniMaxConfigPath()
		info.Note = "hooks 提供状态跟踪（人工审批仍在 MiniMax Code 内）；MCP 提供 run_task 等跨 Agent 工具；安装或修改后需重启 MiniMax Code；ACP 模式可提供完整审批/回复"
	default:
		info.SupportsHook = false
		info.SupportsBlock = false
	}
	if info.ConfigPath == "" {
		return info
	}
	if dirExists(filepath.Dir(info.ConfigPath)) {
		info.Installed = true
	}
	root, err := readJSONObject(info.ConfigPath)
	if err == nil {
		info.HooksInstalled = hooksInstalledFor(root, agent, exe)
		info.OtherHookPath = !info.HooksInstalled && hooksInstalledFor(root, agent, "")
	}
	info.Events = EventNames(agent)
	return info
}

// AllStatus returns status rows in display order.
func AllStatus(exe string) []model.ClientInfo {
	out := make([]model.ClientInfo, 0, len(SupportedAgents)+len(ExtendedAgents))
	for _, agents := range [][]string{SupportedAgents, ExtendedAgents} {
		for _, a := range agents {
			out = append(out, statusFromConfig(a, exe))
		}
	}
	detectCommands(out)
	return out
}
