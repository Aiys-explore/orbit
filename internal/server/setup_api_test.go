package server

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"orbit/internal/hooks"
	"orbit/internal/mcpconfig"
	"orbit/internal/model"
)

func TestClientInstallUninstallCoversHooksAndMCP(t *testing.T) {
	e := newTestEnv(t)
	exe := e.srv.Exe
	for _, agent := range []string{"codex", "zcode", "minimax-code"} {
		t.Run(agent, func(t *testing.T) {
			code, raw := e.do(t, http.MethodPost, "/api/clients/"+agent+"/install", "{}")
			if code != http.StatusOK {
				t.Fatalf("install = %d %s", code, raw)
			}
			var installed map[string]any
			if err := json.Unmarshal(raw, &installed); err != nil {
				t.Fatal(err)
			}
			if installed["ok"] != true || installed["mcpInstalled"] != true {
				t.Fatalf("install response = %+v", installed)
			}
			if hint, _ := installed["hint"].(string); hint == "" {
				t.Fatalf("install response missing hint: %+v", installed)
			}
			if mpath, _ := installed["mcpConfigPath"].(string); mpath == "" {
				t.Fatalf("install response missing mcpConfigPath: %+v", installed)
			}
			if !hooks.Status(agent, exe).HooksInstalled {
				t.Fatalf("%s hooks not installed", agent)
			}
			if ok, _ := mcpconfig.Status(agent, exe); !ok {
				t.Fatalf("%s MCP not installed", agent)
			}

			code, raw = e.do(t, http.MethodGet, "/api/state", nil)
			if code != http.StatusOK {
				t.Fatalf("state = %d", code)
			}
			var snap model.Snapshot
			if err := json.Unmarshal(raw, &snap); err != nil {
				t.Fatal(err)
			}
			var row *model.ClientInfo
			for i := range snap.Clients {
				if snap.Clients[i].Agent == agent {
					row = &snap.Clients[i]
					break
				}
			}
			if row == nil || !row.SupportsMCP || !row.MCPInstalled || !row.HooksInstalled || row.MCPConfigPath == "" || row.Note == "" {
				t.Fatalf("client row after install = %+v", row)
			}

			code, raw = e.do(t, http.MethodPost, "/api/clients/"+agent+"/uninstall", "{}")
			if code != http.StatusOK {
				t.Fatalf("uninstall = %d %s", code, raw)
			}
			var uninstalled map[string]any
			if err := json.Unmarshal(raw, &uninstalled); err != nil {
				t.Fatal(err)
			}
			if uninstalled["ok"] != true || uninstalled["mcpRemoved"] != true {
				t.Fatalf("uninstall response = %+v", uninstalled)
			}
			if hint, _ := uninstalled["hint"].(string); hint == "" {
				t.Fatalf("uninstall response missing hint: %+v", uninstalled)
			}
			if hooks.Status(agent, exe).HooksInstalled {
				t.Fatalf("%s hooks still installed", agent)
			}
			if ok, _ := mcpconfig.Status(agent, exe); ok {
				t.Fatalf("%s MCP still installed", agent)
			}
		})
	}

	// Uninstall cleans up the files it owns: no Orbit MCP entries or hook
	// handlers remain, and empty MCP containers are removed.
	mcpJSON, err := os.ReadFile(hooks.MiniMaxMCPConfigPath())
	if err != nil {
		t.Fatalf("read minimax mcp.json: %v", err)
	}
	if strings.Contains(string(mcpJSON), "orbit") || strings.Contains(string(mcpJSON), "mcpServers") || strings.TrimSpace(string(mcpJSON)) != "{}" {
		t.Fatalf("minimax mcp.json not cleaned: %s", mcpJSON)
	}
	minimaxHooks, err := os.ReadFile(hooks.MiniMaxConfigPath())
	if err != nil {
		t.Fatalf("read minimax hooks.json: %v", err)
	}
	if strings.Contains(string(minimaxHooks), "minimax-code") || strings.TrimSpace(string(minimaxHooks)) != "{}" {
		t.Fatalf("minimax hooks.json still has Orbit entries: %s", minimaxHooks)
	}
	zcodeConfig, err := os.ReadFile(hooks.ZCodeConfigPath())
	if err != nil {
		t.Fatalf("read zcode config.json: %v", err)
	}
	if strings.Contains(string(zcodeConfig), "\"orbit\"") || strings.Contains(string(zcodeConfig), "orbit.exe") || strings.TrimSpace(string(zcodeConfig)) != "{}" {
		t.Fatalf("zcode config.json not cleaned: %s", zcodeConfig)
	}
	codexConfig, err := os.ReadFile(hooks.CodexMCPConfigPath())
	if err != nil {
		t.Fatalf("read codex config.toml: %v", err)
	}
	if strings.Contains(string(codexConfig), "orbit.exe") || strings.Contains(string(codexConfig), "[mcp_servers.orbit]") {
		t.Fatalf("codex config.toml not cleaned: %s", codexConfig)
	}
}

func TestClientUninstallRemovesOrphanedMCPEntry(t *testing.T) {
	e := newTestEnv(t)
	agent := "minimax-code"
	if _, err := mcpconfig.Install(agent, e.srv.Exe); err != nil {
		t.Fatalf("install MCP only: %v", err)
	}
	if ok, _ := mcpconfig.Status(agent, e.srv.Exe); !ok {
		t.Fatal("MCP entry not installed")
	}
	code, raw := e.do(t, http.MethodPost, "/api/clients/"+agent+"/uninstall", "{}")
	if code != http.StatusOK {
		t.Fatalf("uninstall = %d %s", code, raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if out["mcpRemoved"] != true {
		t.Fatalf("orphaned MCP not removed: %+v", out)
	}
	if ok, _ := mcpconfig.Status(agent, e.srv.Exe); ok {
		t.Fatal("MCP entry still present after uninstall")
	}
}
