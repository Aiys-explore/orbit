// Package mcpconfig writes Orbit's cross-agent MCP server entry into the
// client configs that may still point at a legacy executable.
package mcpconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"orbit/internal/hooks"
	"orbit/internal/model"
)

// ServerName is the MCP server key Orbit writes into client configs. It also
// determines the tool names clients expose, such as mcp__orbit__send_message.
const ServerName = "orbit"

// Supported reports whether Orbit knows where to write an MCP entry for agent.
func Supported(agent string) bool {
	return agent == "codex" || agent == "zcode" || agent == "minimax-code"
}

// Install writes or updates Orbit's MCP server entry for agent.
func Install(agent, exe string) (string, error) {
	switch agent {
	case "codex":
		return installCodex(exe)
	case "zcode":
		return installZCode(exe)
	case "minimax-code":
		return installMiniMax(exe)
	default:
		return "", fmt.Errorf("暂不支持为 %s 写入 MCP 配置", agent)
	}
}

// Uninstall removes Orbit's MCP server entry for agent when it is ours.
func Uninstall(agent, exe string) (string, bool, error) {
	switch agent {
	case "codex":
		path, removed, err := uninstallCodex(exe)
		return path, removed, err
	case "zcode":
		path, removed, err := uninstallZCode(exe)
		return path, removed, err
	case "minimax-code":
		path, removed, err := uninstallMiniMax(exe)
		return path, removed, err
	default:
		return "", false, nil
	}
}

// Status reports whether Orbit's MCP server entry is installed for agent.
func Status(agent, exe string) (bool, string) {
	switch agent {
	case "codex":
		path := hooks.CodexMCPConfigPath()
		data, err := os.ReadFile(path)
		if err != nil {
			return false, path
		}
		lines := splitLines(string(data))
		start, end := findCodexSection(lines, ServerName)
		if start < 0 {
			return false, path
		}
		cmd, args := parseCodexSection(lines[start:end])
		return isOrbitCommand(cmd, exe) && hasMCPArgs(args, "codex"), path
	case "zcode":
		path := hooks.ZCodeConfigPath()
		root, err := readJSONMap(path)
		if err != nil {
			return false, path
		}
		entry := zcodeEntry(root)
		if entry == nil {
			return false, path
		}
		cmd, _ := entry["command"].(string)
		args := toStringSlice(entry["args"])
		return isOrbitCommand(cmd, exe) && hasMCPArgs(args, "zcode"), path
	case "minimax-code":
		path := hooks.MiniMaxMCPConfigPath()
		root, err := readJSONMap(path)
		if err != nil {
			return false, path
		}
		entry := minimaxEntry(root)
		if entry == nil {
			return false, path
		}
		cmd, _ := entry["command"].(string)
		args := toStringSlice(entry["args"])
		return isOrbitCommand(cmd, exe) && hasMCPArgs(args, "minimax-code"), path
	default:
		return false, ""
	}
}

// ApplyStatus fills the MCP status fields of a client row for agents whose MCP
// config Orbit manages.
func ApplyStatus(info *model.ClientInfo, exe string) {
	if info == nil || !Supported(info.Agent) {
		return
	}
	ok, path := Status(info.Agent, exe)
	info.SupportsMCP = true
	info.MCPInstalled = ok
	info.MCPConfigPath = path
}

func serverArgs(agent string) []string {
	return []string{"mcp", "--client=" + agent}
}

func isOrbitCommand(cmd, exe string) bool {
	cmd = strings.TrimSpace(cmd)
	if cmd == "" {
		return false
	}
	if exe != "" && strings.EqualFold(filepath.Clean(cmd), filepath.Clean(exe)) {
		return true
	}
	base := strings.ToLower(filepath.Base(cmd))
	return base == "orbit.exe" || base == "orbit"
}

func hasMCPArgs(args []string, agent string) bool {
	hasMCP := false
	hasClient := false
	for _, a := range args {
		switch a {
		case "mcp", "--mcp":
			hasMCP = true
		case "--client=" + agent:
			hasClient = true
		}
	}
	return hasMCP && hasClient
}

// ---- Codex config.toml ----

var codexHeaderRe = regexp.MustCompile(`(?i)^\s*\[\s*mcp_servers\s*\.\s*(?:"([^"]+)"|'([^']+)'|([A-Za-z0-9_-]+))\s*\]\s*(?:#.*)?$`)
var codexKeyRe = regexp.MustCompile(`^\s*(command|args)\s*=`)

func splitLines(content string) []string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	lines := strings.Split(content, "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func joinLines(lines []string, sep string) string {
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, sep) + sep
}

func lineSep(content string) string {
	if strings.Contains(content, "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// codexHeaderKey returns the server key of a [mcp_servers.<key>] header line.
func codexHeaderKey(line string) (string, bool) {
	m := codexHeaderRe.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	for _, g := range m[1:] {
		if g != "" {
			return g, true
		}
	}
	return "", false
}

// findCodexSection locates a [mcp_servers.<key>] section matching key
// (case-insensitive) and returns [start, end). An empty key matches any.
func findCodexSection(lines []string, key string) (int, int) {
	start := -1
	for i, line := range lines {
		k, ok := codexHeaderKey(line)
		if !ok {
			continue
		}
		if key == "" || strings.EqualFold(k, key) {
			start = i
			break
		}
	}
	if start < 0 {
		return -1, -1
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "[") {
			end = i
			break
		}
	}
	return start, end
}

func codexSectionEnd(lines []string, start int) int {
	for i := start + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "[") {
			return i
		}
	}
	return len(lines)
}

// codexOrbitSection finds an existing mcp_servers section whose command and
// args launch Orbit for codex. When skipKey is non-empty, sections with that
// key are ignored.
func codexOrbitSection(lines []string, exe, skipKey string) (int, int) {
	for i := 0; i < len(lines); i++ {
		key, ok := codexHeaderKey(lines[i])
		if !ok {
			continue
		}
		end := codexSectionEnd(lines, i)
		if skipKey != "" && strings.EqualFold(key, skipKey) {
			i = end - 1
			continue
		}
		cmd, args := parseCodexSection(lines[i:end])
		if isOrbitCommand(cmd, exe) && hasMCPArgs(args, "codex") {
			return i, end
		}
		i = end - 1
	}
	return -1, -1
}

func parseCodexSection(section []string) (string, []string) {
	var cmd string
	var args []string
	for _, line := range section[1:] {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") {
			continue
		}
		if v, ok := strings.CutPrefix(t, "command"); ok {
			if strings.HasPrefix(strings.TrimSpace(v), "=") {
				cmd = parseTOMLString(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "=")))
			}
		}
		if v, ok := strings.CutPrefix(t, "args"); ok {
			if strings.HasPrefix(strings.TrimSpace(v), "=") {
				args = parseTOMLStringArray(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(v), "=")))
			}
		}
	}
	return cmd, args
}

func parseTOMLString(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'' {
		return s[1 : len(s)-1]
	}
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		var out string
		if json.Unmarshal([]byte(s), &out) == nil {
			return out
		}
		return s[1 : len(s)-1]
	}
	if i := strings.Index(s, " #"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	return s
}

func parseTOMLStringArray(s string) []string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "]"); i >= 0 {
		s = s[:i+1]
	}
	start := strings.Index(s, "[")
	if start < 0 {
		return nil
	}
	body := strings.TrimSpace(s[start+1 : len(s)-1])
	if body == "" {
		return nil
	}
	var out []string
	var cur strings.Builder
	quote := byte(0)
	escaped := false
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(body); i++ {
		c := body[i]
		if quote != 0 {
			if escaped {
				cur.WriteByte(c)
				escaped = false
				continue
			}
			if c == '\\' && quote == '"' {
				escaped = true
				continue
			}
			if c == quote {
				quote = 0
				flush()
				continue
			}
			cur.WriteByte(c)
			continue
		}
		if c == '"' || c == '\'' {
			quote = c
			continue
		}
	}
	return out
}

func tomlString(s string) string {
	if !strings.ContainsAny(s, "'\n\r") {
		return "'" + s + "'"
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func codexSectionLines(exe string) []string {
	return []string{
		"[mcp_servers." + ServerName + "]",
		"command = " + tomlString(exe),
		`args = ["mcp", "--client=codex"]`,
	}
}

func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".orbit.tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func installCodex(exe string) (string, error) {
	path := hooks.CodexMCPConfigPath()
	raw, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return path, err
	}
	content := string(raw)
	sep := lineSep(content)
	lines := splitLines(content)
	start, end := findCodexSection(lines, ServerName)
	if start < 0 {
		// Migrate an existing Orbit entry that was stored under another key.
		start, end = codexOrbitSection(lines, exe, "")
	}
	if start < 0 {
		for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, codexSectionLines(exe)...)
	} else {
		hasFollowingSection := end < len(lines)
		hadTrailingBlank := end > start+1 && strings.TrimSpace(lines[end-1]) == ""
		kept := make([]string, 0, end-start)
		for _, line := range lines[start+1 : end] {
			if codexKeyRe.MatchString(line) {
				continue
			}
			kept = append(kept, line)
		}
		// Drop leading/trailing blank lines inside the replaced section so we
		// don't accumulate empty lines on repeated installs.
		for len(kept) > 0 && strings.TrimSpace(kept[0]) == "" {
			kept = kept[1:]
		}
		for len(kept) > 0 && strings.TrimSpace(kept[len(kept)-1]) == "" {
			kept = kept[:len(kept)-1]
		}
		section := []string{"[mcp_servers." + ServerName + "]", "command = " + tomlString(exe), `args = ["mcp", "--client=codex"]`}
		section = append(section, kept...)
		if hasFollowingSection && hadTrailingBlank {
			section = append(section, "")
		}
		newLines := make([]string, 0, len(lines)-(end-start)+len(section))
		newLines = append(newLines, lines[:start]...)
		newLines = append(newLines, section...)
		newLines = append(newLines, lines[end:]...)
		lines = newLines
	}
	// Drop any duplicate Orbit entry stored under another key; entries that
	// launch other executables are left untouched.
	for {
		ls, le := codexOrbitSection(lines, exe, ServerName)
		if ls < 0 {
			break
		}
		lines = removeCodexSpan(lines, ls, le)
	}
	if err := writeFileAtomic(path, []byte(joinLines(lines, sep))); err != nil {
		return path, err
	}
	return path, nil
}

func removeCodexSpan(lines []string, start, end int) []string {
	newLines := append([]string{}, lines[:start]...)
	newLines = append(newLines, lines[end:]...)
	// Collapse a duplicated blank line left at the join point and trim
	// trailing blank lines when the section was at the end of the file.
	if start > 0 && start < len(newLines) && strings.TrimSpace(newLines[start-1]) == "" && strings.TrimSpace(newLines[start]) == "" {
		newLines = append(newLines[:start-1], newLines[start:]...)
	}
	for len(newLines) > 0 && strings.TrimSpace(newLines[len(newLines)-1]) == "" {
		newLines = newLines[:len(newLines)-1]
	}
	return newLines
}

func uninstallCodex(exe string) (string, bool, error) {
	path := hooks.CodexMCPConfigPath()
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return path, false, nil
		}
		return path, false, err
	}
	content := string(raw)
	sep := lineSep(content)
	lines := splitLines(content)
	removed := false
	for {
		start, end := codexOrbitSection(lines, exe, "")
		if start < 0 {
			break
		}
		lines = removeCodexSpan(lines, start, end)
		removed = true
	}
	if !removed {
		return path, false, nil
	}
	if err := writeFileAtomic(path, []byte(joinLines(lines, sep))); err != nil {
		return path, false, err
	}
	return path, true, nil
}

// ---- ZCode config.json ----

func readJSONMap(path string) (map[string]any, error) {
	root := map[string]any{}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return root, nil
		}
		return nil, err
	}
	if strings.TrimSpace(string(data)) == "" {
		return root, nil
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("%s 不是有效的 JSON: %w", path, err)
	}
	if root == nil {
		root = map[string]any{}
	}
	return root, nil
}

func ensureObject(parent map[string]any, key string) map[string]any {
	if v, ok := parent[key].(map[string]any); ok && v != nil {
		return v
	}
	v := map[string]any{}
	parent[key] = v
	return v
}

func zcodeServers(root map[string]any, create bool) map[string]any {
	mcp, ok := root["mcp"].(map[string]any)
	if !ok || mcp == nil {
		if !create {
			return nil
		}
		mcp = map[string]any{}
		root["mcp"] = mcp
	}
	servers, ok := mcp["servers"].(map[string]any)
	if !ok || servers == nil {
		if !create {
			return nil
		}
		servers = map[string]any{}
		mcp["servers"] = servers
	}
	return servers
}

func zcodeEntry(root map[string]any) map[string]any {
	servers := zcodeServers(root, false)
	if servers == nil {
		return nil
	}
	entry, ok := servers[ServerName].(map[string]any)
	if !ok {
		return nil
	}
	return entry
}

func toStringSlice(v any) []string {
	switch arr := v.(type) {
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	case []string:
		return arr
	}
	return nil
}

func writeJSONMap(path string, root map[string]any) error {
	data, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return writeFileAtomic(path, data)
}

// adoptEntry returns servers[ServerName], taking over an existing Orbit entry
// stored under another key in place when the current key is absent. Entries
// that launch other executables are left untouched. Install is an explicit
// request to manage Orbit's entry, so duplicate Orbit keys are removed.
func adoptEntry(servers map[string]any, exe, agent string) map[string]any {
	entry, _ := servers[ServerName].(map[string]any)
	if entry == nil {
		for key, raw := range servers {
			m, ok := raw.(map[string]any)
			if !ok || m == nil {
				continue
			}
			cmd, _ := m["command"].(string)
			args := toStringSlice(m["args"])
			if isOrbitCommand(cmd, exe) && hasMCPArgs(args, agent) {
				entry = m
				servers[ServerName] = m
				delete(servers, key)
				break
			}
		}
		if entry == nil {
			entry = map[string]any{}
			servers[ServerName] = entry
		}
	}
	for key, raw := range servers {
		if key == ServerName {
			continue
		}
		m, ok := raw.(map[string]any)
		if !ok || m == nil {
			continue
		}
		cmd, _ := m["command"].(string)
		args := toStringSlice(m["args"])
		if isOrbitCommand(cmd, exe) && hasMCPArgs(args, agent) {
			delete(servers, key)
		}
	}
	return entry
}

// removeOrbitJSONEntries deletes every entry that launches Orbit for agent.
// Entries that launch other executables are preserved.
func removeOrbitJSONEntries(servers map[string]any, exe, agent string) bool {
	removed := false
	for key, raw := range servers {
		entry, ok := raw.(map[string]any)
		if !ok || entry == nil {
			continue
		}
		cmd, _ := entry["command"].(string)
		args := toStringSlice(entry["args"])
		if !isOrbitCommand(cmd, exe) || !hasMCPArgs(args, agent) {
			continue
		}
		delete(servers, key)
		removed = true
	}
	return removed
}

func installZCode(exe string) (string, error) {
	path := hooks.ZCodeConfigPath()
	root, err := readJSONMap(path)
	if err != nil {
		return path, err
	}
	servers := zcodeServers(root, true)
	entry := adoptEntry(servers, exe, "zcode")
	entry["type"] = "stdio"
	entry["command"] = exe
	args := make([]any, 0, 2)
	for _, a := range serverArgs("zcode") {
		args = append(args, a)
	}
	entry["args"] = args
	if err := writeJSONMap(path, root); err != nil {
		return path, err
	}
	return path, nil
}

func uninstallZCode(exe string) (string, bool, error) {
	path := hooks.ZCodeConfigPath()
	root, err := readJSONMap(path)
	if err != nil {
		return path, false, err
	}
	servers := zcodeServers(root, false)
	if servers == nil {
		return path, false, nil
	}
	if !removeOrbitJSONEntries(servers, exe, "zcode") {
		return path, false, nil
	}
	if len(servers) == 0 {
		if mcp, ok := root["mcp"].(map[string]any); ok {
			delete(mcp, "servers")
			if len(mcp) == 0 {
				delete(root, "mcp")
			}
		}
	}
	if err := writeJSONMap(path, root); err != nil {
		return path, false, err
	}
	return path, true, nil
}

// ---- MiniMax Code mcp.json ----

const miniMaxMCPDescription = "Orbit 跨 Agent 工具：run_task/get_task/cancel_task、list_sessions/send_message/get_replies"

func minimaxServers(root map[string]any, create bool) map[string]any {
	servers, ok := root["mcpServers"].(map[string]any)
	if !ok || servers == nil {
		if !create {
			return nil
		}
		servers = map[string]any{}
		root["mcpServers"] = servers
	}
	return servers
}

func minimaxEntry(root map[string]any) map[string]any {
	servers := minimaxServers(root, false)
	if servers == nil {
		return nil
	}
	entry, ok := servers[ServerName].(map[string]any)
	if !ok {
		return nil
	}
	return entry
}

func installMiniMax(exe string) (string, error) {
	path := hooks.MiniMaxMCPConfigPath()
	root, err := readJSONMap(path)
	if err != nil {
		return path, err
	}
	servers := minimaxServers(root, true)
	entry := adoptEntry(servers, exe, "minimax-code")
	entry["type"] = "stdio"
	entry["enabled"] = true
	entry["configured"] = true
	entry["builtin"] = false
	entry["description"] = miniMaxMCPDescription
	entry["command"] = exe
	args := make([]any, 0, 2)
	for _, a := range serverArgs("minimax-code") {
		args = append(args, a)
	}
	entry["args"] = args
	if err := writeJSONMap(path, root); err != nil {
		return path, err
	}
	return path, nil
}

func uninstallMiniMax(exe string) (string, bool, error) {
	path := hooks.MiniMaxMCPConfigPath()
	root, err := readJSONMap(path)
	if err != nil {
		return path, false, err
	}
	servers := minimaxServers(root, false)
	if servers == nil {
		return path, false, nil
	}
	if !removeOrbitJSONEntries(servers, exe, "minimax-code") {
		return path, false, nil
	}
	if len(servers) == 0 {
		delete(root, "mcpServers")
	}
	if err := writeJSONMap(path, root); err != nil {
		return path, false, err
	}
	return path, true, nil
}
