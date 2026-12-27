package hooks

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"orbit/internal/model"
)

func isolateExtended(t testing.TB, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	t.Setenv("APPDATA", filepath.Join(dir, "roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "local"))
	t.Setenv("PATH", filepath.Join(dir, "bin"))
	for _, k := range []string{"COPILOT_HOME", "GEMINI_CLI_HOME", "QWEN_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(k, "")
	}
}

// Estimate the cost of a cold client list without consulting real PATH
// entries. The filesystem cache may be warm across benchmark iterations.
func BenchmarkAllStatusMissingCommands(b *testing.B) {
	dir := isolateAgentConfigs(b)
	var dirs []string
	for i := 0; i < 40; i++ {
		d := filepath.Join(dir, fmt.Sprintf("bin-%02d", i))
		if err := os.Mkdir(d, 0700); err != nil {
			b.Fatal(err)
		}
		dirs = append(dirs, d)
	}
	b.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if rows := AllStatus(""); len(rows) != 10 {
			b.Fatal("missing client rows")
		}
	}
}

func fixtureFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestExtendedDiscovery(t *testing.T) {
	dir := isolateAgentConfigs(t)
	if !slices.Equal(SupportedAgents, []string{"claude", "codex", "zcode", "minimax-code", "deepseek"}) ||
		!slices.Equal(ExtendedAgents, []string{"gemini", "cursor", "opencode", "copilot", "qwen"}) {
		t.Fatal("bulk set or display order changed")
	}
	for _, folder := range []string{".gemini", ".cursor", ".config/opencode", ".copilot", ".qwen", "bin/gemini.exe"} {
		if err := os.MkdirAll(filepath.Join(dir, folder), 0700); err != nil {
			t.Fatal(err)
		}
	}
	fixtureFile(t, filepath.Join(dir, "bin", "qwen.exe.txt"), "not a command")
	fixtureFile(t, filepath.Join(dir, ".copilot", "auth.json"), "not a marker")
	fixtureFile(t, filepath.Join(dir, ".copilot", "config.json"), "{}") // A shared profile alone is not a CLI.
	names := []string{"Gemini CLI", "Cursor", "OpenCode", "GitHub Copilot CLI", "Qwen Code"}
	for i, row := range AllStatus("")[5:] {
		if row.Agent != ExtendedAgents[i] || row.DisplayName != names[i] || row.Installed || row.HooksInstalled ||
			row.SupportsBlock || row.SupportsMCP || row.MCPInstalled || row.MCPConfigPath != "" || !IsExtended(row.Agent) {
			t.Fatalf("unexpected client %+v", row)
		}
		if row.SupportsHook != (i == 0 || i == 1 || i == 4) {
			t.Fatalf("wrong setup capability for %s", row.Agent)
		}
	}
	for _, cmd := range []string{"gemini.cmd", "cursor-agent.exe", "opencode.bat", "copilot.ps1", "qwen.exe"} {
		fixtureFile(t, filepath.Join(dir, "bin", cmd), "test marker only")
	}
	t.Setenv("PATH", strings.Join([]string{".", "", filepath.Join(dir, "bin"), filepath.Join(dir, "bin")}, string(os.PathListSeparator)))
	for _, row := range AllStatus("")[5:] {
		if !row.Installed || row.HooksInstalled || !Status(row.Agent, "").Installed {
			t.Errorf("did not detect %s through command file", row.Agent)
		}
	}
	t.Setenv("PATH", "")
	for _, file := range []string{".gemini/settings.json", "local/Programs/cursor/Cursor.exe", ".config/opencode/opencode.jsonc", "local/GitHub CLI/copilot/copilot.exe", ".qwen/settings.json"} {
		fixtureFile(t, filepath.Join(dir, file), "{}")
	}
	for _, row := range AllStatus("")[5:] {
		if !row.Installed || row.HooksInstalled {
			t.Errorf("incorrect file detection for %s", row.Agent)
		}
	}
	for _, agent := range []string{"opencode", "copilot"} {
		if ConfigPath(agent) != "" {
			t.Fatal("bridge has a writable config")
		}
		if _, err := Install(agent, filepath.Join(dir, "orbit.exe")); err == nil {
			t.Fatal("bridge installation should be manual")
		}
		if _, err := Uninstall(agent); err == nil {
			t.Fatal("bridge removal should be manual")
		}
	}
}

func TestExtendedOverrides(t *testing.T) {
	dir := isolateAgentConfigs(t)
	for _, env := range []string{"GEMINI_CLI_HOME", "QWEN_HOME", "COPILOT_HOME", "XDG_CONFIG_HOME"} {
		t.Setenv(env, filepath.Join(dir, env))
	}
	for agent, rel := range map[string]string{"gemini": "GEMINI_CLI_HOME/.gemini/settings.json", "qwen": "QWEN_HOME/settings.json", "cursor": ".cursor/hooks.json", "copilot": "COPILOT_HOME/settings.json", "opencode": "XDG_CONFIG_HOME/opencode/opencode.json"} {
		path := filepath.Join(dir, rel)
		if got := ConfigPath(agent); got != "" && got != path {
			t.Errorf("%s path: %s", agent, got)
		}
		fixtureFile(t, path, "{}")
		if !Status(agent, "").Installed {
			t.Errorf("missing marker for %s", agent)
		}
	}
	t.Setenv("QWEN_HOME", "relative")
	if _, err := Install("qwen", filepath.Join(dir, "orbit.exe")); err == nil {
		t.Fatal("unsafe relative config accepted")
	}
}

func TestExtendedInputOnlyCarriesStatus(t *testing.T) {
	check := func(agent, name, key, want string) {
		t.Helper()
		raw := []byte("{\"hook_event_name\":\"" + name + "\",\"" + key + "\":\"ses_A-42\",\"model\":\"secret\",\"cwd\":\"private\",\"prompt\":\"private\",\"source\":\"private\",\"tool_input\":{\"deep\":[1,2,3]},\"last_assistant_message\":\"private\",\"tool_name\":\"private\",\"decision\":\"block\",\"reason\":\"private\"}")
		ev, err := ParseInput(agent, raw)
		if err != nil || !reflect.DeepEqual(ev, model.HookEvent{Agent: agent, Name: want, SessionID: "ses_A-42"}) {
			t.Fatalf("%s %s: unexpected event or error %v", agent, name, err)
		}
	}
	for _, a := range ExtendedAgents {
		for _, event := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "Stop", "SessionEnd"} {
			check(a, event, "session_id", event)
		}
		if string(PermissionResponse(a, "allow_once", "private")) != "{}" || string(PermissionResponse(a, "deny", "private")) != "{}" {
			t.Fatalf("%s emitted an approval", a)
		}
	}
	for alias, canonical := range map[string]string{"BeforeAgent": "UserPromptSubmit", "BeforeTool": "PreToolUse", "AfterTool": "PostToolUse", "AfterAgent": "Stop"} {
		check("gemini", alias, "session_id", canonical)
	}
	for alias, canonical := range map[string]string{"sessionStart": "SessionStart", "beforeSubmitPrompt": "UserPromptSubmit", "preToolUse": "PreToolUse", "postToolUse": "PostToolUse", "stop": "Stop", "sessionEnd": "SessionEnd"} {
		check("cursor", alias, "conversation_id", canonical)
	}
}

func TestExtendedInputRejectsAmbiguousEvents(t *testing.T) {
	for _, agent := range ExtendedAgents {
		reject := func(body string) {
			t.Helper()
			got, err := ParseInput(agent, []byte(body))
			if err == nil || !reflect.DeepEqual(got, model.HookEvent{}) || strings.Contains(err.Error(), "private") {
				t.Fatalf("%s accepted or echoed invalid event: %v", agent, err)
			}
		}
		for _, id := range []any{"", " 1", "1 ", "../private", "id:private", "a/b", "a\\b", "x\n", "x\x00", "é", "unknown", "NULL", strings.Repeat("a", 129), nil, 9, true, []int{1}} {
			b, _ := json.Marshal(id)
			reject("{\"hook_event_name\":\"Stop\",\"session_id\":" + string(b) + "}")
		}
		for _, name := range []string{"PermissionRequest", "PreCompact", "SubagentStop", "Notification", "stop ", "unknown", "private"} {
			reject("{\"hook_event_name\":\"" + name + "\",\"session_id\":\"abc\"}")
		}
		for _, body := range []string{"", "null", "[]", "{}", "private", "{\"hook_event_name\":\"Stop\"}", "{\"hook_event_name\":\"Stop\",\"session_id\":\"abc\",\"session_id\":\"abc\"}", "{\"hook_event_name\":\"PermissionRequest\",\"hook_event_name\":\"Stop\",\"session_id\":\"abc\"}", "{\"hook_event_name\":\"Stop\",\"session_id\":\"abc\"}{}"} {
			reject(body)
		}
		if agent == "cursor" {
			reject("{\"hook_event_name\":\"stop\",\"session_id\":\"abc\",\"conversation_id\":\"xyz\"}")
		} else {
			reject("{\"hook_event_name\":\"Stop\",\"conversation_id\":\"abc\"}")
		}
	}
}
