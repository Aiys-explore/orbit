package server

import (
	"encoding/json"
	"net/http"
	"orbit/internal/hooks"
)

// Return only Orbit's own fragment. Never inspect the host's MCP config,
// which may contain credentials for unrelated servers.
func (s *Server) handleMailboxConfig(w http.ResponseWriter, r *http.Request) {
	agent := r.PathValue("agent")
	if !hooks.IsExtended(agent) {
		writeError(w, 404, "不支持该收件箱")
		return
	}
	location := map[string]string{
		"gemini":   "~/.gemini/settings.json",
		"qwen":     "~/.qwen/settings.json",
		"cursor":   "~/.cursor/mcp.json",
		"copilot":  "~/.copilot/mcp-config.json",
		"opencode": "~/.config/opencode/opencode.json",
	}[agent]
	args := []string{"mcp", "--client", agent}
	section := "mcpServers"
	entry := map[string]any{"command": s.Exe, "args": args}
	switch agent {
	case "gemini", "qwen":
		entry["trust"] = false
	case "cursor":
		entry["type"] = "stdio"
	case "opencode":
		section = "mcp"
		entry = map[string]any{"type": "local", "command": append([]string{s.Exe}, args...), "protocol": "legacy", "codemode": false}
	case "copilot":
		entry["type"] = "local"
		entry["tools"] = []string{"request_pairing", "list_sessions", "read_inbox", "send_message", "get_replies"}
	}
	servers := map[string]any{"orbit": entry}
	if agent == "opencode" {
		servers = map[string]any{"servers": servers}
	}
	snippet, err := json.MarshalIndent(map[string]any{section: servers}, "", "  ")
	if err != nil {
		writeError(w, 500, "无法生成配置片段")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, 200, map[string]string{"location": location, "snippet": string(snippet)})
}
