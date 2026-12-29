package hooks

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf16"
)

func isolateAgentConfigs(t testing.TB) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(dir, "claude"))
	t.Setenv("CODEX_HOME", filepath.Join(dir, "codex"))
	t.Setenv("ZCODE_CONFIG_DIR", filepath.Join(dir, "zcode"))
	t.Setenv("MINIMAX_DATA_DIR", filepath.Join(dir, "minimax"))
	t.Setenv("DSH_HOME", filepath.Join(dir, "dsh"))
	isolateExtended(t, dir)
	return dir
}

func decodePS(encoded string) string {
	const prefix = "powershell.exe -NoLogo -NoProfile -NonInteractive -EncodedCommand "
	b64 := strings.TrimPrefix(encoded, prefix)
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return ""
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = uint16(raw[2*i]) | uint16(raw[2*i+1])<<8
	}
	return string(utf16.Decode(units))
}

func findHandler(t *testing.T, groups any, agent string) map[string]any {
	t.Helper()
	s := groupsAsSlice(groups)
	for _, g := range s {
		group, _ := g.(map[string]any)
		for _, h := range groupsAsSlice(group["hooks"]) {
			if isOurs(h, agent) {
				if m, ok := h.(map[string]any); ok {
					return m
				}
			}
		}
	}
	return nil
}

func TestConfigPathsUseEnvOverrides(t *testing.T) {
	isolateAgentConfigs(t)
	if got := ConfigPath("claude"); got != filepath.Join(os.Getenv("CLAUDE_CONFIG_DIR"), "settings.json") {
		t.Fatalf("claude path = %q", got)
	}
	if got := ConfigPath("codex"); got != filepath.Join(os.Getenv("CODEX_HOME"), "hooks.json") {
		t.Fatalf("codex path = %q", got)
	}
	if got := ConfigPath("zcode"); got != filepath.Join(os.Getenv("ZCODE_CONFIG_DIR"), "config.json") {
		t.Fatalf("zcode path = %q", got)
	}
	if got := ConfigPath("minimax-code"); got != filepath.Join(os.Getenv("MINIMAX_DATA_DIR"), "hooks.json") {
		t.Fatalf("minimax path = %q", got)
	}
	if got := ConfigPath("deepseek"); got != filepath.Join(os.Getenv("DSH_HOME"), "hooks.json") {
		t.Fatalf("deepseek path = %q", got)
	}
}

func TestClaudeInstallUninstallPreservesOtherSettings(t *testing.T) {
	isolateAgentConfigs(t)
	path := ClaudeConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	existing := map[string]any{
		"permissions": map[string]any{"allow": []any{"Read"}},
		"hooks": map[string]any{
			"UserPromptSubmit": []any{
				map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "other-tool --hook", "timeout": 5}}},
			},
			"PostToolUse": []any{
				map[string]any{"matcher": "Write", "hooks": []any{
					map[string]any{"type": "command", "command": `C:\Program Files\OtherTool\other-hook.exe --client=claude`},
					map[string]any{"type": "command", "command": `C:\Program Files\OtherTool\other-hook-cli.exe`, "args": []any{"hook", "--agent", "claude"}},
				}},
			},
		},
	}
	if err := writeJSONObject(path, existing); err != nil {
		t.Fatal(err)
	}
	exe := `C:\Program Files\Orbit\orbit.exe`
	if _, err := Install("claude", exe); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := Install("claude", exe); err != nil {
		t.Fatalf("second install: %v", err)
	}
	root, err := readJSONObject(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := root["permissions"]; !ok {
		t.Fatal("permissions dropped")
	}
	hooks := root["hooks"].(map[string]any)
	if len(groupsAsSlice(hooks["UserPromptSubmit"])) != 2 {
		t.Fatalf("UserPromptSubmit groups = %d, want 2", len(groupsAsSlice(hooks["UserPromptSubmit"])))
	}
	if len(groupsAsSlice(hooks["PostToolUse"])) != 2 {
		t.Fatalf("PostToolUse groups = %d, want 2", len(groupsAsSlice(hooks["PostToolUse"])))
	}
	for _, ev := range EventNames("claude") {
		if findHandler(t, hooks[ev], "claude") == nil {
			t.Fatalf("missing our handler for %s", ev)
		}
	}
	h := findHandler(t, hooks["PermissionRequest"], "claude")
	if h["timeout"] != json.Number("86400") || h["command"] != exe {
		t.Fatalf("handler = %+v", h)
	}
	info := Status("claude", exe)
	if !info.HooksInstalled || !info.Installed || len(info.Events) != 10 {
		t.Fatalf("status = %+v", info)
	}

	if _, err := Uninstall("claude"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	root, _ = readJSONObject(path)
	hooks = root["hooks"].(map[string]any)
	if len(groupsAsSlice(hooks["UserPromptSubmit"])) != 1 {
		t.Fatalf("UserPromptSubmit groups after uninstall = %d", len(groupsAsSlice(hooks["UserPromptSubmit"])))
	}
	if len(groupsAsSlice(hooks["PostToolUse"])) != 1 {
		t.Fatalf("PostToolUse groups after uninstall = %d", len(groupsAsSlice(hooks["PostToolUse"])))
	}
	if g, _ := groupsAsSlice(hooks["PostToolUse"])[0].(map[string]any); len(groupsAsSlice(g["hooks"])) != 2 {
		t.Fatalf("old handlers changed: %+v", g)
	}
	if _, ok := hooks["Stop"]; ok {
		t.Fatal("Stop key should be removed when only ours was present")
	}
	if findHandler(t, hooks["PostToolUse"], "claude") != nil {
		t.Fatal("foreign handler should be preserved untouched")
	}
	if Status("claude", exe).HooksInstalled {
		t.Fatal("still reports installed after uninstall")
	}
}

func TestCodexInstallUninstall(t *testing.T) {
	isolateAgentConfigs(t)
	path := CodexConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	existing := map[string]any{
		"hooks": map[string]any{
			"SessionStart": []any{
				map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "rtk hook codex", "timeout": 5}}},
			},
		},
	}
	if err := writeJSONObject(path, existing); err != nil {
		t.Fatal(err)
	}
	exe := `C:\Program Files\Orbit's App\orbit.exe`
	if _, err := Install("codex", exe); err != nil {
		t.Fatalf("install: %v", err)
	}
	root, _ := readJSONObject(path)
	hooks := root["hooks"].(map[string]any)
	if len(hooks) != 5 {
		t.Fatalf("codex hook keys = %v", keysOf(hooks))
	}
	if len(groupsAsSlice(hooks["SessionStart"])) != 2 {
		t.Fatalf("SessionStart groups = %d", len(groupsAsSlice(hooks["SessionStart"])))
	}
	h := findHandler(t, hooks["SessionStart"], "codex")
	if h == nil {
		t.Fatal("our codex handler missing")
	}
	if h["async"] != nil || h["timeout"] != json.Number("5") {
		t.Fatalf("SessionStart handler = %+v", h)
	}
	ps := h["commandWindows"].(string)
	decoded := strings.ReplaceAll(decodePS(ps), "''", "'")
	if !strings.Contains(decoded, exe) || !strings.Contains(decoded, "'hook'") || !strings.Contains(decoded, "'--agent'") {
		t.Fatalf("decoded command = %q", decoded)
	}
	perm := findHandler(t, hooks["PermissionRequest"], "codex")
	if perm == nil || perm["timeout"] != json.Number("86400") || perm["async"] != nil {
		t.Fatalf("PermissionRequest handler = %+v", perm)
	}
	stop := findHandler(t, hooks["Stop"], "codex")
	if stop == nil || stop["timeout"] != json.Number("10") || stop["async"] != nil {
		t.Fatalf("Stop handler = %+v", stop)
	}
	end := findHandler(t, hooks["SessionEnd"], "codex")
	if end == nil || end["timeout"] != json.Number("3") || end["async"] != nil {
		t.Fatalf("SessionEnd handler = %+v", end)
	}
	if Status("codex", exe).HooksInstalled != true {
		t.Fatal("codex not reported installed")
	}
	if _, err := Uninstall("codex"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	root, _ = readJSONObject(path)
	hooks = root["hooks"].(map[string]any)
	if _, ok := hooks["PermissionRequest"]; ok {
		t.Fatal("PermissionRequest should be removed")
	}
	if len(groupsAsSlice(hooks["SessionStart"])) != 1 {
		t.Fatalf("SessionStart groups after uninstall = %d", len(groupsAsSlice(hooks["SessionStart"])))
	}
	if Status("codex", exe).HooksInstalled {
		t.Fatal("still reports installed after uninstall")
	}
}

func TestStatusDetectsStaleHookExecutable(t *testing.T) {
	isolateAgentConfigs(t)
	oldExe := `C:\Users\me\OrbitBackup\orbit.exe`
	newExe := `C:\Users\me\Orbit\orbit.exe`
	cases := []struct {
		agent string
		path  string
	}{
		{"codex", CodexConfigPath()},
		{"minimax-code", MiniMaxConfigPath()},
	}
	for _, tc := range cases {
		if _, err := Install(tc.agent, oldExe); err != nil {
			t.Fatalf("%s install old: %v", tc.agent, err)
		}
		if !Status(tc.agent, oldExe).HooksInstalled {
			t.Fatalf("%s not reported installed for its own exe", tc.agent)
		}
		if Status(tc.agent, newExe).HooksInstalled {
			t.Fatalf("%s stale hooks reported installed for new exe", tc.agent)
		}
		// Half-migrated config: the plain command was updated, the encoded
		// commandWindows entry still points at the removed executable.
		root, err := readJSONObject(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		h := findHandler(t, root["hooks"].(map[string]any)["Stop"], tc.agent)
		cmd, _ := h["command"].(string)
		h["command"] = strings.ReplaceAll(cmd, oldExe, newExe)
		if err := writeJSONObject(tc.path, root); err != nil {
			t.Fatal(err)
		}
		if Status(tc.agent, newExe).HooksInstalled {
			t.Fatalf("%s half-migrated hooks reported installed", tc.agent)
		}
		if _, err := Install(tc.agent, newExe); err != nil {
			t.Fatalf("%s reinstall: %v", tc.agent, err)
		}
		if !Status(tc.agent, newExe).HooksInstalled {
			t.Fatalf("%s not reported installed after reinstall", tc.agent)
		}
		root, err = readJSONObject(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		h = findHandler(t, root["hooks"].(map[string]any)["Stop"], tc.agent)
		decoded := decodePS(h["commandWindows"].(string))
		if !strings.Contains(decoded, newExe) || strings.Contains(decoded, oldExe) {
			t.Fatalf("%s decoded command = %q", tc.agent, decoded)
		}
	}
}

func TestZCodeInstallUninstall(t *testing.T) {
	isolateAgentConfigs(t)
	path := ZCodeConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	existing := map[string]any{
		"theme": "dark",
		"mcp":   map[string]any{"servers": map[string]any{"other": map[string]any{"command": "x"}}},
		"hooks": map[string]any{
			"enabled": false,
			"events": map[string]any{
				"PostToolUse": []any{
					map[string]any{"hooks": []any{map[string]any{"type": "process", "command": "other", "args": []any{"x"}}}},
				},
			},
		},
	}
	if err := writeJSONObject(path, existing); err != nil {
		t.Fatal(err)
	}
	exe := `C:\Tools\orbit.exe`
	if _, err := Install("zcode", exe); err != nil {
		t.Fatalf("install: %v", err)
	}
	root, _ := readJSONObject(path)
	if root["theme"] != "dark" || root["mcp"] == nil {
		t.Fatalf("unrelated settings changed: %+v", root)
	}
	hooks := root["hooks"].(map[string]any)
	if hooks["enabled"] != true {
		t.Fatal("hooks.enabled not set")
	}
	events := hooks["events"].(map[string]any)
	if len(events) != 4 {
		t.Fatalf("zcode events = %v", keysOf(events))
	}
	if len(groupsAsSlice(events["PostToolUse"])) != 2 {
		t.Fatalf("PostToolUse groups = %d", len(groupsAsSlice(events["PostToolUse"])))
	}
	h := findHandler(t, events["PermissionRequest"], "zcode")
	if h == nil || h["type"] != "process" || h["command"] != exe || h["timeout"] != json.Number("86400") {
		t.Fatalf("handler = %+v", h)
	}
	args, _ := h["args"].([]any)
	if len(args) != 3 || args[0] != "hook" || args[1] != "--agent" || args[2] != "zcode" {
		t.Fatalf("args = %+v", args)
	}
	if !Status("zcode", exe).HooksInstalled {
		t.Fatal("zcode not reported installed")
	}
	if _, err := Uninstall("zcode"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	root, _ = readJSONObject(path)
	hooks = root["hooks"].(map[string]any)
	events = hooks["events"].(map[string]any)
	if len(events) != 1 || len(groupsAsSlice(events["PostToolUse"])) != 1 {
		t.Fatalf("events after uninstall = %+v", events)
	}
	if root["theme"] != "dark" || root["mcp"] == nil {
		t.Fatal("unrelated settings changed after uninstall")
	}
}

func TestMiniMaxInstallUninstall(t *testing.T) {
	isolateAgentConfigs(t)
	path := MiniMaxConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	existing := map[string]any{
		"enabled": false,
		"hooks": map[string]any{
			"Stop": []any{
				map[string]any{"hooks": []any{map[string]any{"type": "command", "name": "Other", "command": "other.exe", "timeout": 5}}},
			},
		},
	}
	if err := writeJSONObject(path, existing); err != nil {
		t.Fatal(err)
	}
	exe := `C:\Tools\Orbit\orbit.exe`
	if _, err := Install("minimax-code", exe); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := Install("minimax-code", exe); err != nil {
		t.Fatalf("second install: %v", err)
	}
	root, _ := readJSONObject(path)
	if root["enabled"] != true {
		t.Fatal("top-level enabled not set")
	}
	hooks := root["hooks"].(map[string]any)
	if len(hooks) != 11 {
		t.Fatalf("minimax events = %d (%v)", len(hooks), keysOf(hooks))
	}
	if len(groupsAsSlice(hooks["Stop"])) != 2 {
		t.Fatalf("Stop groups = %d", len(groupsAsSlice(hooks["Stop"])))
	}
	h := findHandler(t, hooks["PermissionRequest"], "minimax-code")
	if h == nil || h["name"] != "Orbit" || h["timeout"] != json.Number("5") {
		t.Fatalf("PermissionRequest handler = %+v", h)
	}
	decoded := decodePS(h["commandWindows"].(string))
	if !strings.Contains(decoded, exe) || !strings.Contains(decoded, "'hook'") || !strings.Contains(decoded, "'--agent'") || !strings.Contains(decoded, "'minimax-code'") {
		t.Fatalf("decoded command = %q", decoded)
	}
	for ev, v := range hooks {
		hh := findHandler(t, v, "minimax-code")
		if hh == nil {
			t.Fatalf("missing handler for %s", ev)
		}
		timeout, err := hh["timeout"].(json.Number).Int64()
		if err != nil || timeout < 1 || timeout > 10 {
			t.Fatalf("%s timeout = %v", ev, timeout)
		}
	}
	if !Status("minimax-code", exe).HooksInstalled {
		t.Fatal("minimax not reported installed")
	}
	if _, err := Uninstall("minimax-code"); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	root, _ = readJSONObject(path)
	hooks = root["hooks"].(map[string]any)
	if len(groupsAsSlice(hooks["Stop"])) != 1 || len(hooks) != 1 {
		t.Fatalf("hooks after uninstall = %+v", hooks)
	}
}

func TestIsOursMatchesOnlyOurHandlers(t *testing.T) {
	oursArgs := map[string]any{"type": "command", "command": `C:\Apps\Orbit\orbit.exe`, "args": []any{"hook", "--agent", "zcode"}}
	if !isOurs(oursArgs, "zcode") {
		t.Fatal("args handler should match")
	}
	if isOurs(oursArgs, "codex") {
		t.Fatal("args handler should not match a different agent")
	}
	oursCmd := map[string]any{"type": "command", "command": `"C:\Apps\Orbit\orbit.exe" hook --agent codex`}
	if !isOurs(oursCmd, "codex") {
		t.Fatal("command handler should match")
	}
	other := map[string]any{"type": "command", "command": "rtk hook codex"}
	if isOurs(other, "codex") {
		t.Fatal("foreign handler matched")
	}
	noExe := map[string]any{"type": "command", "command": "/bin/x", "args": []any{"hook", "--agent", "zcode"}}
	if isOurs(noExe, "zcode") {
		t.Fatal("handler without orbit.exe should not be treated as ours")
	}
	foreignCmd := map[string]any{"type": "command", "command": `C:\Program Files\OtherTool\other-hud.exe hook --agent codex`}
	if isOurs(foreignCmd, "codex") {
		t.Fatal("foreign command handler should not be treated as ours")
	}
	foreignArgs := map[string]any{"type": "command", "command": `C:\Program Files\OtherTool\other-hud-go.exe`, "args": []any{"hook", "--agent", "claude"}}
	if isOurs(foreignArgs, "claude") {
		t.Fatal("foreign args handler should not be treated as ours")
	}
	foreignShell := map[string]any{"type": "command", "command": `'C:\Users\me\LegacyTools\other-hud.exe' hook --agent codex`}
	if isOurs(foreignShell, "codex") {
		t.Fatal("single-quoted foreign handler should not be treated as ours")
	}
	foreignQuoted := map[string]any{"type": "command", "command": `'C:\Program Files\OtherTool\other-hud.exe' --permission-hook codex`}
	if isOurs(foreignQuoted, "codex") {
		t.Fatal("single-quoted foreign perm handler should not be treated as ours")
	}
	// The containing folder may have any name; only the executable name matters.
	nested := map[string]any{"type": "command", "command": `C:\Users\me\LegacyTools\orbit.exe`, "args": []any{"hook", "--agent", "claude"}}
	if !isOurs(nested, "claude") {
		t.Fatal("orbit.exe under another folder should be treated as ours")
	}
	shell := map[string]any{"type": "command", "command": `"C:/Users/me/LegacyTools/orbit.exe" hook --agent deepseek`, "name": "Orbit"}
	if !isOurs(shell, "deepseek") {
		t.Fatal("shell-form orbit handler under another folder should be treated as ours")
	}
}

func TestParseInput(t *testing.T) {
	raw := `{"hook_event_name":"PreToolUse","session_id":"sid-1","turn_id":"t1","cwd":"C:\\work","model":"MiniMax-M3","tool_name":"bash","tool_input":{"command":"ls"},"tool_use_id":"call_1"}`
	ev, err := ParseInput("minimax-code", []byte(raw))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if ev.Agent != "minimax-code" || ev.Name != "PreToolUse" || ev.SessionID != "sid-1" || ev.TurnID != "t1" {
		t.Fatalf("event = %+v", ev)
	}
	if ev.CWD != `C:\work` || ev.Model != "MiniMax-M3" || ev.ToolName != "bash" || ev.ToolUseID != "call_1" {
		t.Fatalf("event = %+v", ev)
	}
	if !strings.Contains(string(ev.ToolInput), "ls") {
		t.Fatalf("tool input = %s", ev.ToolInput)
	}
	camel := `{"hookEventName":"UserPromptSubmit","sessionId":"abc","prompt":"hi","threadId":"th"}`
	ev, err = ParseInput("codex", []byte(camel))
	if err != nil || ev.Name != "UserPromptSubmit" || ev.SessionID != "abc" || ev.Prompt != "hi" {
		t.Fatalf("camel event = %+v err=%v", ev, err)
	}
	ev, err = ParseInput("codex", []byte(`{"session_id":"only"}`))
	if err != nil || ev.Name != "Unknown" {
		t.Fatalf("default event = %+v err=%v", ev, err)
	}
	if _, err := ParseInput("codex", nil); err == nil {
		t.Fatal("empty input should fail")
	}
}

func TestOutputFormats(t *testing.T) {
	var body map[string]any
	if err := json.Unmarshal(PermissionResponse("codex", "allow_once", ""), &body); err != nil {
		t.Fatal(err)
	}
	out := body["hookSpecificOutput"].(map[string]any)
	decision := out["decision"].(map[string]any)
	if out["hookEventName"] != "PermissionRequest" || decision["behavior"] != "allow" || decision["message"] != nil {
		t.Fatalf("allow response = %s", PermissionResponse("codex", "allow_once", ""))
	}
	if err := json.Unmarshal(PermissionResponse("codex", "deny", "nope"), &body); err != nil {
		t.Fatal(err)
	}
	decision = body["hookSpecificOutput"].(map[string]any)["decision"].(map[string]any)
	if decision["behavior"] != "deny" || decision["message"] != "nope" {
		t.Fatalf("deny decision = %+v", decision)
	}
	if string(PermissionResponse("codex", "", "")) != "{}" {
		t.Fatal("empty decision should produce {}")
	}
	if err := json.Unmarshal(StopContinuationResponse("继续"), &body); err != nil {
		t.Fatal(err)
	}
	if body["decision"] != "block" || body["reason"] != "继续" {
		t.Fatalf("stop response = %+v", body)
	}
	if string(EmptyResponse()) != "{}" {
		t.Fatal("empty response must be {}")
	}
}

func TestAllStatusOrder(t *testing.T) {
	isolateAgentConfigs(t)
	all := AllStatus("C:\\Tools\\orbit.exe")
	expected := []string{"claude", "codex", "zcode", "minimax-code", "deepseek", "gemini", "cursor", "opencode", "copilot", "qwen"}
	if len(all) != len(expected) || len(SupportedAgents) != 5 || len(ExtendedAgents) != 5 {
		t.Fatalf("len = %d", len(all))
	}
	for i, agent := range expected {
		if all[i].Agent != agent {
			t.Fatalf("all[%d] = %s, want %s", i, all[i].Agent, agent)
		}
	}
	if all[0].DisplayName != "Claude Code" || all[3].DisplayName != "MiniMax Code" {
		t.Fatalf("display names = %+v", all)
	}
}

func keysOf(m map[string]any) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestInstallAndUninstallHintsCoverAllAgents(t *testing.T) {
	for _, agent := range SupportedAgents {
		if got := InstallHint(agent); got == "" {
			t.Fatalf("InstallHint(%q) is empty", agent)
		}
		if got := UninstallHint(agent); got == "" {
			t.Fatalf("UninstallHint(%q) is empty", agent)
		}
	}
	if !strings.Contains(InstallHint("deepseek"), dshPluginSpec) {
		t.Fatalf("deepseek install hint should mention the DSH plugin: %q", InstallHint("deepseek"))
	}
	if !strings.Contains(UninstallHint("deepseek"), dshPluginSpec) {
		t.Fatalf("deepseek uninstall hint should mention the retained DSH plugin: %q", UninstallHint("deepseek"))
	}
	if !strings.Contains(InstallHint("codex"), "/hooks") {
		t.Fatalf("codex install hint should mention hook trust: %q", InstallHint("codex"))
	}
}

func TestUninstallMissingConfigDoesNotCreateFile(t *testing.T) {
	isolateAgentConfigs(t)
	for _, agent := range []string{"claude", "codex", "zcode", "minimax-code"} {
		if _, err := Uninstall(agent); err != nil {
			t.Fatalf("uninstall %s: %v", agent, err)
		}
		if _, err := os.Stat(ConfigPath(agent)); !os.IsNotExist(err) {
			t.Fatalf("%s uninstall created %s (err=%v)", agent, ConfigPath(agent), err)
		}
	}
}

func TestUninstallRemovesEmptyHooksContainer(t *testing.T) {
	isolateAgentConfigs(t)
	exe := `C:\Tools\orbit.exe`
	for _, agent := range []string{"claude", "minimax-code"} {
		if _, err := Install(agent, exe); err != nil {
			t.Fatalf("install %s: %v", agent, err)
		}
		if _, err := Uninstall(agent); err != nil {
			t.Fatalf("uninstall %s: %v", agent, err)
		}
		root, err := readJSONObject(ConfigPath(agent))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := root["hooks"]; ok {
			t.Fatalf("%s left empty hooks container: %+v", agent, root)
		}
	}
	if _, err := Install("zcode", exe); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall("zcode"); err != nil {
		t.Fatal(err)
	}
	root, err := readJSONObject(ZCodeConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if hooks, ok := root["hooks"].(map[string]any); ok {
		if _, hasEvents := hooks["events"]; hasEvents {
			t.Fatalf("zcode left empty events container: %+v", hooks)
		}
	}
}

func TestUninstallMixedNotifications(t *testing.T) {
	isolateAgentConfigs(t)
	path := CodexConfigPath()
	other := map[string]any{"command": "C:/tools/other-orbit.exe hook --agent codex"}
	win := map[string]any{"commandWindows": powershellEncoded("C:/old/orbit.exe", "hook", "--agent", "codex")}
	group := map[string]any{"hooks": []any{other, win}}
	root := map[string]any{"hooks": map[string]any{"Stop": []any{group}, "flags": true, "unused": []any{}}, "other": json.Number("9007199254740993")}
	if err := writeJSONObject(path, root); err != nil {
		t.Fatal(err)
	}
	if _, err := Install("codex", "C:/new/orbit.exe"); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall("codex"); err != nil {
		t.Fatal(err)
	}
	group["hooks"] = []any{other}
	want, _ := json.Marshal(root)
	got, e := readJSONObject(path)
	actual, _ := json.Marshal(got)
	if e != nil || string(actual) != string(want) {
		t.Fatalf("unexpected changes %s vs %s", actual, want)
	}
	if err := os.WriteFile(path, want, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall("codex"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != string(want) {
		t.Fatal("rewrote unrelated config")
	}
}
