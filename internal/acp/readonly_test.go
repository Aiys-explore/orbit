package acp

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func TestReadOnlySession(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		fail        bool
	}{
		{"default", "", false}, {"effort", "", false}, {"wrong-effort", "", true}, {"explicit", "minimax/MiniMax-M4", false}, {"mismatch", "missing", true}, {"unsafe", "", true}, {"tool", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := net.Pipe()
			defer a.Close()
			defer b.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			done := make(chan int, 1)
			go func() {
				prompts := 0
				defer func() { done <- prompts }()
				dec, enc := json.NewDecoder(b), json.NewEncoder(b)
				current, permission := "client-default", "bypassPermissions"
				switchedMode := false
				effort := "default"
				for {
					var req struct {
						ID     int
						Method string
						Params map[string]any
					}
					if dec.Decode(&req) != nil {
						return
					}
					result := map[string]any{}
					switch req.Method {
					case "initialize":
						result["agentInfo"] = map[string]string{"name": "minimax-code"}
					case "session/new":
						if servers, ok := req.Params["mcpServers"].([]any); !ok || len(servers) != 0 || req.Params["cwd"] != "isolated" {
							return
						}
						result["sessionId"] = "fresh"
						result["models"] = map[string]string{"currentModelId": current}
					case "session/set_mode":
						switchedMode = true
					case "session/set_config_option":
						switch req.Params["configId"] {
						case "permissionMode":
							if tc.name != "unsafe" {
								permission, _ = req.Params["value"].(string)
							}
						case "thinkingEffort":
							if tc.name == "effort" {
								effort, _ = req.Params["value"].(string)
							}
						case "model":
							if tc.name == "explicit" {
								current, _ = req.Params["value"].(string)
							}
						}
						result["configOptions"] = []map[string]string{{"id": "model", "currentValue": current}, {"id": "permissionMode", "currentValue": permission}, {"id": "thinkingEffort", "currentValue": effort}}
					case "session/prompt":
						prompts++
						if tc.name == "effort" && effort != "medium" || switchedMode || permission != "default" || req.Params["sessionId"] != "fresh" {
							return
						}
						kind := "agent_message_chunk"
						if tc.name == "tool" {
							kind = "tool_call"
						}
						for _, id := range []string{"other", "fresh"} {
							enc.Encode(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": id, "update": map[string]any{"sessionUpdate": kind, "content": map[string]string{"text": strings.Repeat("a", 9000)}}}})
						}
						result["stopReason"] = "end_turn"
					default:
						return
					}
					if enc.Encode(map[string]any{"id": req.ID, "result": result}) != nil {
						return
					}
				}
			}()
			if tc.name == "effort" || tc.name == "wrong-effort" {
				ctx = WithEffort(ctx, "medium")
			}
			reply, actual, err := readOnlySession(ctx, a, a, "isolated", tc.model, "sample")
			a.Close()
			n := <-done
			expected := tc.model
			if expected == "" {
				expected = "client-default"
			}
			if tc.fail {
				if err == nil || reply != "" || tc.name != "tool" && n != 0 || tc.name == "tool" && n != 1 {
					t.Fatal(n, err)
				}
			} else if err != nil || actual != expected || len(reply) != 9000 || n != 1 {
				t.Fatal(n, actual, len(reply), err)
			}
		})
	}
}
