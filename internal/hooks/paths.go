package hooks

import (
	"os"
	"path/filepath"
	"strings"
)

func homeDir() string {
	if h, err := os.UserHomeDir(); err == nil {
		return h
	}
	return "."
}

func envDir(env, fallbackRel string) string {
	if d := strings.TrimSpace(os.Getenv(env)); d != "" {
		return d
	}
	return filepath.Join(homeDir(), fallbackRel)
}

func ClaudeConfigPath() string {
	if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); d != "" {
		return filepath.Join(d, "settings.json")
	}
	return filepath.Join(homeDir(), ".claude", "settings.json")
}

func CodexConfigPath() string {
	return filepath.Join(envDir("CODEX_HOME", ".codex"), "hooks.json")
}

// CodexMCPConfigPath returns Codex's config.toml where mcp_servers are listed.
func CodexMCPConfigPath() string {
	return filepath.Join(envDir("CODEX_HOME", ".codex"), "config.toml")
}

func ZCodeConfigPath() string {
	if d := strings.TrimSpace(os.Getenv("ZCODE_CONFIG_DIR")); d != "" {
		return filepath.Join(d, "config.json")
	}
	return filepath.Join(homeDir(), ".zcode", "cli", "config.json")
}

func MiniMaxConfigPath() string {
	return filepath.Join(envDir("MINIMAX_DATA_DIR", ".minimax"), "hooks.json")
}

// MiniMaxMCPConfigPath returns MiniMax Code's mcp.json where MCP servers live.
func MiniMaxMCPConfigPath() string {
	return filepath.Join(envDir("MINIMAX_DATA_DIR", ".minimax"), "mcp.json")
}

// DSHHome returns the DeepSeek Harness data directory.
func DSHHome() string {
	return envDir("DSH_HOME", ".dsh")
}

// DSHConfigPath returns the hooks config read by the DSH Claude Code bridge.
func DSHConfigPath() string {
	return filepath.Join(DSHHome(), "hooks.json")
}

// ConfigPath returns the hook config path for an agent.
func ConfigPath(agent string) string {
	if spec, ok := extendedClients[agent]; ok && spec.config != "" {
		home := userHome()
		switch agent {
		case "gemini":
			home = configBase("GEMINI_CLI_HOME", home)
		case "qwen":
			return localFile(configBase("QWEN_HOME", localFile(home, ".qwen")), "settings.json")
		}
		return localFile(home, spec.config)
	}
	switch agent {
	case "claude":
		return ClaudeConfigPath()
	case "codex":
		return CodexConfigPath()
	case "zcode":
		return ZCodeConfigPath()
	case "minimax-code":
		return MiniMaxConfigPath()
	case "deepseek":
		return DSHConfigPath()
	default:
		return ""
	}
}
