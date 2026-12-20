package mcpconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexTOMLInstallStatusUninstall(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(dir, "codex"))
	path := filepath.Join(dir, "codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	original := `# mine
model = "x"

[mcp_servers.other]
command = "npx"
args = ["--mcp"]

[mcp_servers.agent-hud]
command = 'C:\Users\old\AgentHUD\agent-hud.exe'
args = ["--mcp", "--client=codex"]
startup_timeout_sec = 30

[mcp_servers.after]
command = "y"
`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	exe := `C:\Apps\Orbit\orbit.exe`
	gotPath, err := Install("codex", exe)
	if err != nil || gotPath != path {
		t.Fatalf("Install = %q, %v", gotPath, err)
	}
	raw, _ := os.ReadFile(path)
	text := string(raw)
	for _, want := range []string{
		"# mine", `model = "x"`, "[mcp_servers.other]", "[mcp_servers.after]",
		"[mcp_servers.agent-hud]",
		"command = 'C:\\Apps\\Orbit\\orbit.exe'",
		`args = ["mcp", "--client=codex"]`,
		"startup_timeout_sec = 30",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("installed TOML missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "agent-hud.exe") || strings.Count(text, "[mcp_servers.agent-hud]") != 1 {
		t.Fatalf("old entry was not replaced cleanly:\n%s", text)
	}
	if !strings.Contains(text, "startup_timeout_sec = 30\n\n[mcp_servers.after]") {
		t.Fatalf("blank line before following section was not preserved:\n%s", text)
	}
	if ok, _ := Status("codex", exe); !ok {
		t.Fatal("Status should report installed")
	}
	if ok, _ := Status("codex", `C:\Elsewhere\orbit.exe`); !ok {
		t.Fatal("Status should recognize an orbit executable by name")
	}

	// Repeating Install is idempotent.
	if _, err := Install("codex", exe); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if strings.Count(string(raw), `command = 'C:\Apps\Orbit\orbit.exe'`) != 1 {
		t.Fatalf("repeated install duplicated command:\n%s", string(raw))
	}

	_, removed, err := Uninstall("codex", exe)
	if err != nil || !removed {
		t.Fatalf("Uninstall = %v, %v", removed, err)
	}
	raw, _ = os.ReadFile(path)
	text = string(raw)
	if strings.Contains(text, "[mcp_servers.agent-hud]") {
		t.Fatalf("uninstall left ours:\n%s", text)
	}
	for _, keep := range []string{"[mcp_servers.other]", "[mcp_servers.after]"} {
		if !strings.Contains(text, keep) {
			t.Fatalf("uninstall removed %s:\n%s", keep, text)
		}
	}
	if ok, _ := Status("codex", exe); ok {
		t.Fatal("Status should be false after uninstall")
	}

	// Appending when the section is absent.
	if err := os.WriteFile(path, []byte("[mcp_servers.other]\ncommand = \"y\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Install("codex", exe); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(path)
	if !strings.Contains(string(raw), "[mcp_servers.agent-hud]\ncommand = 'C:\\Apps\\Orbit\\orbit.exe'\nargs = [\"mcp\", \"--client=codex\"]\n") {
		t.Fatalf("append install:\n%s", string(raw))
	}
}

func TestCodexDoesNotAdoptOldAgentHUDEntry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CODEX_HOME", filepath.Join(dir, "codex"))
	path := filepath.Join(dir, "codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	old := "[mcp_servers.agent-hud]\ncommand = 'C:\\Users\\old\\AgentHUD\\agent-hud.exe'\nargs = [\"--mcp\", \"--client=codex\"]\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Status("codex", `C:\Apps\Orbit\orbit.exe`); ok {
		t.Fatal("old agent-hud.exe entry must not count as Orbit")
	}
	_, removed, err := Uninstall("codex", `C:\Apps\Orbit\orbit.exe`)
	if err != nil || removed {
		t.Fatalf("Uninstall old entry = %v, %v", removed, err)
	}
	raw, _ := os.ReadFile(path)
	if string(raw) != old {
		t.Fatalf("old entry changed:\n%s", string(raw))
	}
}

func TestZCodeJSONInstallStatusUninstall(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZCODE_CONFIG_DIR", filepath.Join(dir, "zcode"))
	path := filepath.Join(dir, "zcode", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	original := `{
  "hooks": {"enabled": true},
  "mcp": {
    "servers": {
      "agent-hud": {
        "type": "stdio",
        "command": "C:\\Users\\old\\AgentHUD\\agent-hud.exe",
        "args": ["--mcp", "--client=zcode"]
      },
      "magpie-image": {
        "type": "stdio",
        "command": "C:\\magpie\\magpie.exe",
        "args": ["mcp", "image"]
      }
    }
  }
}
`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	exe := `C:\Apps\Orbit\orbit.exe`
	if _, err := Install("zcode", exe); err != nil {
		t.Fatalf("Install zcode: %v", err)
	}
	root, err := readJSONMap(path)
	if err != nil {
		t.Fatal(err)
	}
	entry := zcodeEntry(root)
	if entry == nil || entry["command"] != exe || entry["type"] != "stdio" {
		t.Fatalf("zcode entry = %+v", entry)
	}
	args := toStringSlice(entry["args"])
	if len(args) != 2 || args[0] != "mcp" || args[1] != "--client=zcode" {
		t.Fatalf("zcode args = %+v", args)
	}
	mcp := root["mcp"].(map[string]any)
	servers := mcp["servers"].(map[string]any)
	if _, ok := servers["magpie-image"]; !ok {
		t.Fatalf("magpie entry removed: %+v", servers)
	}
	if _, ok := root["hooks"]; !ok {
		t.Fatalf("hooks removed: %+v", root)
	}
	if ok, _ := Status("zcode", exe); !ok {
		t.Fatal("Status should report zcode installed")
	}
	_, removed, err := Uninstall("zcode", exe)
	if err != nil || !removed {
		t.Fatalf("Uninstall zcode = %v, %v", removed, err)
	}
	root, _ = readJSONMap(path)
	servers = root["mcp"].(map[string]any)["servers"].(map[string]any)
	if _, ok := servers["agent-hud"]; ok {
		t.Fatalf("agent-hud still present: %+v", servers)
	}
	if _, ok := servers["magpie-image"]; !ok {
		t.Fatalf("magpie entry removed by uninstall: %+v", servers)
	}
	if ok, _ := Status("zcode", exe); ok {
		t.Fatal("Status should be false after uninstall")
	}
}

func TestZCodeUninstallCleansEmptyMCPContainers(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("ZCODE_CONFIG_DIR", filepath.Join(dir, "zcode"))
	path := filepath.Join(dir, "zcode", "config.json")
	exe := `C:\Apps\Orbit\orbit.exe`
	if _, err := Install("zcode", exe); err != nil {
		t.Fatalf("Install zcode: %v", err)
	}
	root, err := readJSONMap(path)
	if err != nil {
		t.Fatal(err)
	}
	if zcodeEntry(root) == nil {
		t.Fatalf("missing zcode entry: %+v", root)
	}
	_, removed, err := Uninstall("zcode", exe)
	if err != nil || !removed {
		t.Fatalf("Uninstall zcode = %v, %v", removed, err)
	}
	root, err = readJSONMap(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := root["mcp"]; ok {
		t.Fatalf("empty mcp containers left behind: %+v", root)
	}
	if ok, _ := Status("zcode", exe); ok {
		t.Fatal("Status should be false after uninstall")
	}
}

func TestMiniMaxMCPInstallStatusUninstall(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MINIMAX_DATA_DIR", filepath.Join(dir, "minimax"))
	path := filepath.Join(dir, "minimax", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	original := `{
  "theme": "dark",
  "mcpServers": {
    "agent-hud": {
      "type": "stdio",
      "enabled": true,
      "configured": true,
      "builtin": false,
      "description": "old",
      "command": "C:\\Users\\old\\AgentHUD\\agent-hud.exe",
      "args": ["--mcp", "--client=minimax-code"]
    },
    "magpie-image": {
      "type": "stdio",
      "command": "C:\\magpie\\magpie.exe",
      "args": ["mcp", "image"]
    }
  }
}
`
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	exe := `C:\Apps\Orbit\orbit.exe`
	gotPath, err := Install("minimax-code", exe)
	if err != nil || gotPath != path {
		t.Fatalf("Install = %q, %v", gotPath, err)
	}
	root, err := readJSONMap(path)
	if err != nil {
		t.Fatal(err)
	}
	entry := minimaxEntry(root)
	if entry == nil || entry["command"] != exe || entry["type"] != "stdio" {
		t.Fatalf("minimax entry = %+v", entry)
	}
	if entry["enabled"] != true || entry["configured"] != true || entry["builtin"] != false {
		t.Fatalf("minimax entry flags = %+v", entry)
	}
	if entry["description"] != miniMaxMCPDescription {
		t.Fatalf("minimax description = %v", entry["description"])
	}
	args := toStringSlice(entry["args"])
	if len(args) != 2 || args[0] != "mcp" || args[1] != "--client=minimax-code" {
		t.Fatalf("minimax args = %+v", args)
	}
	servers := root["mcpServers"].(map[string]any)
	if _, ok := servers["magpie-image"]; !ok {
		t.Fatalf("magpie entry removed: %+v", servers)
	}
	if root["theme"] != "dark" {
		t.Fatalf("unrelated setting removed: %+v", root)
	}
	if ok, _ := Status("minimax-code", exe); !ok {
		t.Fatal("Status should report minimax-code installed")
	}
	if strings.Contains(string(mustReadFile(t, path)), "agent-hud.exe") {
		t.Fatal("old executable reference remained")
	}
	if _, err := Install("minimax-code", exe); err != nil {
		t.Fatalf("repeat Install: %v", err)
	}
	root, _ = readJSONMap(path)
	if len(root["mcpServers"].(map[string]any)) != 2 {
		t.Fatalf("repeated install duplicated entries: %+v", root)
	}

	_, removed, err := Uninstall("minimax-code", exe)
	if err != nil || !removed {
		t.Fatalf("Uninstall minimax-code = %v, %v", removed, err)
	}
	root, _ = readJSONMap(path)
	servers = root["mcpServers"].(map[string]any)
	if _, ok := servers["agent-hud"]; ok {
		t.Fatalf("agent-hud still present: %+v", servers)
	}
	if _, ok := servers["magpie-image"]; !ok {
		t.Fatalf("magpie entry removed by uninstall: %+v", servers)
	}
	if ok, _ := Status("minimax-code", exe); ok {
		t.Fatal("Status should be false after uninstall")
	}
}

func TestMiniMaxMCPUninstallCleansEmptyContainers(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MINIMAX_DATA_DIR", filepath.Join(dir, "minimax"))
	path := filepath.Join(dir, "minimax", "mcp.json")
	exe := `C:\Apps\Orbit\orbit.exe`
	if _, err := Install("minimax-code", exe); err != nil {
		t.Fatalf("Install minimax-code: %v", err)
	}
	_, removed, err := Uninstall("minimax-code", exe)
	if err != nil || !removed {
		t.Fatalf("Uninstall minimax-code = %v, %v", removed, err)
	}
	root, err := readJSONMap(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := root["mcpServers"]; ok {
		t.Fatalf("empty mcpServers container left behind: %+v", root)
	}
}

func TestMiniMaxMCPDoesNotAdoptOldEntry(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MINIMAX_DATA_DIR", filepath.Join(dir, "minimax"))
	path := filepath.Join(dir, "minimax", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	old := `{"mcpServers":{"agent-hud":{"type":"stdio","command":"C:\\Users\\old\\AgentHUD\\agent-hud.exe","args":["--mcp","--client=minimax-code"]}}}` + "\n"
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, _ := Status("minimax-code", `C:\Apps\Orbit\orbit.exe`); ok {
		t.Fatal("old agent-hud.exe entry must not count as Orbit")
	}
	_, removed, err := Uninstall("minimax-code", `C:\Apps\Orbit\orbit.exe`)
	if err != nil || removed {
		t.Fatalf("Uninstall old entry = %v, %v", removed, err)
	}
	if got := string(mustReadFile(t, path)); got != old {
		t.Fatalf("old entry changed:\n%s", got)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
