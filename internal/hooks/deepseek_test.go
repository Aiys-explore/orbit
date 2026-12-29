package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeepSeekInstallUninstall(t *testing.T) {
	isolateAgentConfigs(t)
	dsh := os.Getenv("DSH_HOME")
	profile := filepath.Join(dsh, "profiles", "desktop")
	bridgeDir := filepath.Join(profile, "node_modules", "@deepseek-ai", "dsh-hooks-claude-code")
	if err := os.MkdirAll(bridgeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bridgeDir, "package.json"), []byte(`{"name":"@deepseek-ai/dsh-hooks-claude-code"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	patchPath := filepath.Join(profile, "cordis.patch.yml")
	existingPatch := "# user config\n- insert:\n    - id: other\n      name: '@deepseek-ai/other'\n"
	if err := os.WriteFile(patchPath, []byte(existingPatch), 0o600); err != nil {
		t.Fatal(err)
	}
	// A second profile without the bridge plugin must not be patched.
	webPatch := filepath.Join(dsh, "profiles", "web", "cordis.patch.yml")
	if err := os.MkdirAll(filepath.Dir(webPatch), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(webPatch, []byte("# web\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath := DSHConfigPath()
	if err := os.MkdirAll(filepath.Dir(cfgPath), 0o700); err != nil {
		t.Fatal(err)
	}
	seed := map[string]any{"hooks": map[string]any{
		"Stop": []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "other-tool", "timeout": 5}}}},
	}}
	if err := writeJSONObject(cfgPath, seed); err != nil {
		t.Fatal(err)
	}
	exe := `C:\Tools\Orbit\orbit.exe`
	if _, err := Install("deepseek", exe); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := Install("deepseek", exe); err != nil {
		t.Fatalf("second install: %v", err)
	}
	root, _ := readJSONObject(cfgPath)
	hooks := root["hooks"].(map[string]any)
	if len(hooks) != len(deepseekEvents) {
		t.Fatalf("deepseek events = %v", keysOf(hooks))
	}
	if len(groupsAsSlice(hooks["Stop"])) != 2 {
		t.Fatalf("Stop groups = %d", len(groupsAsSlice(hooks["Stop"])))
	}
	h := findHandler(t, hooks["Stop"], "deepseek")
	if h == nil || h["type"] != "command" || h["name"] != "Orbit" || h["timeout"] != json.Number("10") {
		t.Fatalf("Stop handler = %+v", h)
	}
	if _, hasArgs := h["args"]; hasArgs {
		t.Fatalf("DSH bridge only runs shell-form hooks: %+v", h)
	}
	if cmd, _ := h["command"].(string); !strings.Contains(cmd, strings.ReplaceAll(exe, `\`, `/`)) || !strings.Contains(cmd, "hook --agent deepseek") {
		t.Fatalf("command = %q", cmd)
	}
	patch, _ := os.ReadFile(patchPath)
	patchText := string(patch)
	if !strings.Contains(patchText, existingPatch) && !strings.Contains(patchText, strings.TrimSpace(existingPatch)) {
		t.Fatalf("existing patch content changed:\n%s", patchText)
	}
	if strings.Count(patchText, "id: orbit-hooks") != 1 || !strings.Contains(patchText, "'@deepseek-ai/dsh-hooks-claude-code'") || !strings.Contains(patchText, cfgPath) {
		t.Fatalf("patch = %s", patchText)
	}
	if web, _ := os.ReadFile(webPatch); string(web) != "# web\n" {
		t.Fatalf("profile without bridge was patched: %s", web)
	}
	info := Status("deepseek", exe)
	if !info.HooksInstalled || !info.Installed || !info.SupportsHook || !info.SupportsBlock || len(info.Events) != len(deepseekEvents) {
		t.Fatalf("status = %+v", info)
	}
	if _, err := Uninstall("deepseek"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	root, _ = readJSONObject(cfgPath)
	hooks = root["hooks"].(map[string]any)
	if len(groupsAsSlice(hooks["Stop"])) != 1 || len(hooks) != 1 {
		t.Fatalf("hooks after uninstall = %+v", hooks)
	}
	patch, _ = os.ReadFile(patchPath)
	if strings.Contains(string(patch), "orbit-hooks") || !strings.Contains(string(patch), "id: other") {
		t.Fatalf("patch after uninstall = %s", patch)
	}
	if Status("deepseek", exe).HooksInstalled {
		t.Fatal("still reports installed after uninstall")
	}
}

func TestDeepSeekRequiresDSHAndBridge(t *testing.T) {
	isolateAgentConfigs(t)
	if _, err := Install("deepseek", "x"); err == nil {
		t.Fatal("install without DSH home should fail")
	}
	info := Status("deepseek", "x")
	if !info.SupportsHook || info.HooksInstalled || info.Installed {
		t.Fatalf("status without DSH = %+v", info)
	}
	profile := filepath.Join(os.Getenv("DSH_HOME"), "profiles", "web")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		t.Fatal(err)
	}
	patchPath := filepath.Join(profile, "cordis.patch.yml")
	if err := os.WriteFile(patchPath, []byte("# keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Install("deepseek", "x")
	if err == nil || !strings.Contains(err.Error(), "dsh plugin --profile web add npm:@deepseek-ai/dsh-hooks-claude-code") {
		t.Fatalf("install without bridge err = %v", err)
	}
	if _, statErr := os.Stat(DSHConfigPath()); !os.IsNotExist(statErr) {
		t.Fatalf("hooks.json should not be written without bridge: %v", statErr)
	}
	if patch, _ := os.ReadFile(patchPath); string(patch) != "# keep\n" {
		t.Fatalf("patch modified without bridge: %s", patch)
	}
}
