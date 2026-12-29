package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestStatusPreservesUnrelatedFormatting(t *testing.T) {
	dir := isolateAgentConfigs(t)
	path := ConfigPath("gemini")
	before := " \r\n{ \r\n\t\"ui\"  : { \"theme\" : \"warm\" },\r\n\t\"hooks\": { \"custom\" : [] },\r\n\t\"big\" : 901234567890123456789\r\n}\r\n"
	fixtureFile(t, path, before)
	if _, err := Install("gemini", filepath.Join(dir, "orbit.exe")); err != nil {
		t.Fatal(err)
	}
	if _, err := Uninstall("gemini"); err != nil {
		t.Fatal(err)
	}
	if string(readFixture(t, path)) != before {
		t.Fatal("unrelated whitespace or numeric literal changed")
	}
}

func TestConcurrentStatusSetup(t *testing.T) {
	dir := isolateAgentConfigs(t)
	path := ConfigPath("cursor")
	exe := filepath.Join(dir, "orbit.exe")
	fixtureFile(t, path, "{}")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := Install("cursor", exe); err != nil {
				t.Errorf("install: %v", err)
			}
			_ = AllStatus(exe)
		}()
	}
	wg.Wait()
	if !Status("cursor", exe).HooksInstalled {
		t.Fatal("concurrent setup left incomplete or duplicate entries")
	}
	checkBackups(t, path, []byte("{}"))
}

func TestEditedHandlerIsUserManaged(t *testing.T) {
	dir := isolateAgentConfigs(t)
	for _, agent := range []string{"cursor", "gemini", "qwen"} {
		exe := filepath.Join(dir, "orbit.exe")
		path := ConfigPath(agent)
		entry := statusHandler(agent, exe)
		if agent == "cursor" {
			entry["timeout"] = 7
		} else {
			entry["matcher"] = "user-filter"
		}
		first := EventNames(agent)[0]
		fixture := map[string]any{"version": 1, "hooks": map[string]any{first: []any{entry}}}
		raw, _ := json.Marshal(fixture)
		fixtureFile(t, path, string(raw))
		if _, err := Uninstall(agent); err != nil || !bytes.Equal(raw, readFixture(t, path)) {
			t.Fatalf("%s modified user-managed hook: %v", agent, err)
		}
		checkBackups(t, path)
	}
}

func TestLegacyPathDetection(t *testing.T) {
	dir := isolateAgentConfigs(t)
	for _, cmd := range []string{"claude.cmd", "codex.exe", "zcode.exe", "mcode.cmd", "dsh.exe"} {
		fixtureFile(t, filepath.Join(dir, "bin", cmd), "marker")
	}
	for _, row := range AllStatus("")[:5] {
		if !row.Installed || row.HooksInstalled || !Status(row.Agent, "").Installed {
			t.Errorf("%s: PATH-only state incorrect", row.Agent)
		}
		if row.Agent == "deepseek" && !strings.Contains(row.Note, "已检测到 dsh") {
			t.Fatal("stale missing-client note")
		}
	}
	t.Setenv("PATH", "")
	for _, a := range SupportedAgents {
		if Status(a, "").Installed {
			t.Fatalf("%s stale PATH result", a)
		}
		if err := os.MkdirAll(filepath.Dir(ConfigPath(a)), 0700); err != nil {
			t.Fatal(err)
		}
		if !Status(a, "").Installed {
			t.Fatalf("%s lost legacy directory detection", a)
		}
	}
}

func readFixture(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func checkBackups(t *testing.T, path string, originals ...[]byte) {
	t.Helper()
	files, err := filepath.Glob(path + ".orbit-*.bak")
	if err != nil || len(files) != len(originals) {
		t.Fatalf("got %d backups, want %d (%v)", len(files), len(originals), err)
	}
	for _, original := range originals {
		if !slices.ContainsFunc(files, func(f string) bool { return bytes.Equal(readFixture(t, f), original) }) {
			t.Fatal("backup missing or changed")
		}
	}
}

func TestStatusHookRoundTrip(t *testing.T) {
	for _, agent := range []string{"gemini", "qwen", "cursor"} {
		t.Run(agent, func(t *testing.T) {
			dir := isolateAgentConfigs(t)
			exe := filepath.Join(dir, "Orbit's 桌面 🌙 & 100%", "orbit.exe")
			path := ConfigPath(agent)
			events := EventNames(agent)
			foreign := `{"matcher":"custom","hooks":[{"command":"other orbit.exe hook --agent ` + agent + `","type":"command"}]}`
			if agent == "cursor" {
				foreign = `{"command":"other orbit.exe hook --agent cursor","timeout":5}`
			}
			initial := `{"version":1,"big":9007199254740993000123,"keep":{"a": "<%ENV%>"},"hooks":{"unrelated":[],"` + events[0] + `":[` + foreign + `]}}`
			fixtureFile(t, path, initial)
			if _, err := Install(agent, exe); err != nil {
				t.Fatal(err)
			}
			first := readFixture(t, path)
			if !bytes.Contains(first, []byte(foreign)) || !bytes.Contains(first, []byte("9007199254740993000123")) || !bytes.Contains(first, []byte(`{"a": "<%ENV%>"}`)) {
				t.Fatal("foreign values changed")
			}
			if _, err := Install(agent, exe); err != nil || !bytes.Equal(first, readFixture(t, path)) {
				t.Fatalf("not idempotent: %v", err)
			}
			checkBackups(t, path, []byte(initial))
			info := Status(agent, exe)
			if !info.HooksInstalled || !info.Installed || info.SupportsBlock || info.SupportsMCP || info.ConfigPath != path {
				t.Fatalf("status: %+v", info)
			}
			root, err := readJSONObject(path)
			if err != nil {
				t.Fatal(err)
			}
			h := root["hooks"].(map[string]any)
			if len(h) != len(events)+1 || h["PermissionRequest"] != nil || h["preToolUse"] != nil || h["beforeSubmitPrompt"] != nil {
				t.Fatal("unexpected active event")
			}
			for _, event := range events {
				groups := h[event].([]any)
				handler := groups[len(groups)-1].(map[string]any)
				if agent != "cursor" {
					handler = handler["hooks"].([]any)[0].(map[string]any)
				}
				command := handler["command"].(string)
				timeout := json.Number("5")
				if agent == "gemini" {
					timeout = json.Number("5000")
				}
				if handler["type"] != "command" || handler["timeout"] != timeout {
					t.Fatal("incorrect type or timeout")
				}
				if agent == "qwen" {
					if command != exe || !reflect.DeepEqual(handler["args"], []any{"hook", "--agent", agent}) {
						t.Fatal("bad exec arguments")
					}
				} else if !strings.HasSuffix(decodePS(command), psQuote(exe)+" 'hook' '--agent' '"+agent+"'") {
					t.Fatal("bad PowerShell argument quoting")
				}
			}
			newExe := filepath.Join(dir, "new", "orbit.exe")
			if Status(agent, newExe).HooksInstalled {
				t.Fatal("stale path reported connected")
			}
			if _, err := Install(agent, newExe); err != nil || !Status(agent, newExe).HooksInstalled || Status(agent, exe).HooksInstalled {
				t.Fatalf("failed migration %v", err)
			}
			second := readFixture(t, path)
			if _, err := Uninstall(agent); err != nil {
				t.Fatal(err)
			}
			if Status(agent, newExe).HooksInstalled {
				t.Fatal("still installed")
			}
			var before, after any
			if json.Unmarshal([]byte(initial), &before) != nil || json.Unmarshal(readFixture(t, path), &after) != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("foreign configuration changed")
			}
			if _, err := Uninstall(agent); err != nil {
				t.Fatal(err)
			}
			checkBackups(t, path, []byte(initial), first, second)
		})
	}
}

func TestStatusFreshAndPartial(t *testing.T) {
	for _, agent := range []string{"gemini", "qwen", "cursor"} {
		dir := isolateAgentConfigs(t)
		path := ConfigPath(agent)
		exe := filepath.Join(dir, "orbit.exe")
		if _, err := Uninstall(agent); err != nil || fileExists(path) {
			t.Fatalf("unexpected creation %v", err)
		}
		if _, err := Install(agent, exe); err != nil || !Status(agent, exe).HooksInstalled {
			t.Fatalf("fresh install %s: %v", agent, err)
		}
		checkBackups(t, path)
		root, _ := readJSONObject(path)
		if agent == "cursor" && root["version"] != json.Number("1") {
			t.Fatal("cursor version")
		}
		h := root["hooks"].(map[string]any)
		delete(h, EventNames(agent)[1])
		if err := writeJSONObject(path, root); err != nil {
			t.Fatal(err)
		}
		if Status(agent, exe).HooksInstalled {
			t.Fatal("partial hooks reported installed")
		}
		if _, err := Install(agent, exe); err != nil || !Status(agent, exe).HooksInstalled {
			t.Fatalf("partial repair %s: %v", agent, err)
		}
	}
}

func TestStatusConfigRefusesUnsafeUpdates(t *testing.T) {
	dir := isolateAgentConfigs(t)
	exe := filepath.Join(dir, "orbit.exe")
	for _, tc := range []struct{ agent, body string }{
		{"gemini", ""}, {"gemini", "null"}, {"gemini", "{"}, {"gemini", `{"hooks":false}`},
		{"gemini", `{"hooks":{"BeforeTool":{}}}`}, {"gemini", `{"hooks":{},"hooks":{}}`},
		{"gemini", `{"hooksConfig":{"enabled":false}}`}, {"qwen", `{"disableAllHooks":true}`},
		{"qwen", `{"hooks":{"Stop":null}}`}, {"qwen", `{"hooks":{"disabled":["Orbit status"]}}`},
		{"cursor", `{"version":2}`}, {"cursor", `{"version":1,"hooks":{"stop":[false]}}`},
	} {
		path := ConfigPath(tc.agent)
		fixtureFile(t, path, tc.body)
		if _, err := Install(tc.agent, exe); err == nil {
			t.Fatalf("accepted %s", tc.body)
		}
		if string(readFixture(t, path)) != tc.body {
			t.Fatal("changed unsafe configuration")
		}
		checkBackups(t, path)
	}
	path := ConfigPath("gemini")
	fixtureFile(t, path, `{"fresh":true}`)
	if err := saveStatusConfig(path, []byte("{}"), []byte(`{"hooks":{}}`)); !errors.Is(err, errConfigChanged) {
		t.Fatalf("stale write: %v", err)
	}
	if !strings.Contains(string(readFixture(t, path)), "fresh") {
		t.Fatal("concurrent edit overwritten")
	}
	checkBackups(t, path)
}
