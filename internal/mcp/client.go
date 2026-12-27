package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/procchain"
)

type callerPayload struct {
	Client        string `json:"client,omitempty"`
	Connection    string `json:"connection,omitempty"`
	HostSessionID string `json:"hostSessionId,omitempty"`
	MetaClient    string `json:"metaClient,omitempty"`
	MetaSessionID string `json:"metaSessionId,omitempty"`
	TurnID        string `json:"turnId,omitempty"`
	EnvSessionID  string `json:"envSessionId,omitempty"`
	Ancestors     []int  `json:"ancestors,omitempty"`
}

type toolRequest struct {
	Arguments map[string]any `json:"arguments"`
	Caller    callerPayload  `json:"caller"`
}

func buildCaller(client string, meta map[string]any) callerPayload {
	client = strings.TrimSpace(client)
	metaClient, metaSessionID, turnID := callerFromMeta(meta, client)
	return callerPayload{
		Client:        client,
		MetaClient:    metaClient,
		MetaSessionID: metaSessionID,
		TurnID:        turnID,
		EnvSessionID:  envSessionFor(client),
		Ancestors:     procchain.Parents(os.Getpid()),
	}
}

func envSessionFor(client string) string {
	if v := strings.TrimSpace(os.Getenv("ORBIT_MCP_SESSION_ID")); v != "" {
		return v
	}
	switch strings.ToLower(strings.TrimSpace(client)) {
	case "", "claude", "claudecode", "claude-code":
		return strings.TrimSpace(os.Getenv("CLAUDE_CODE_SESSION_ID"))
	}
	return ""
}

func callerFromMeta(meta map[string]any, client string) (metaClient, sessionID, turnID string) {
	if len(meta) == 0 {
		return "", "", ""
	}
	turn := parseMetaObject(meta["x-codex-turn-metadata"])
	if turn != nil {
		turnID = firstString(turn, "turn_id")
		if id := firstString(turn, "thread_id"); id != "" {
			return "codex", id, turnID
		}
	}
	if id := firstString(meta, "openai/threadId", "openai/thread_id", "codexThreadId", "codex_thread_id"); id != "" {
		return "codex", id, turnID
	}
	if id := firstString(meta, "threadId", "thread_id"); id != "" {
		c := strings.TrimSpace(client)
		if c == "" {
			c = "codex"
		}
		return c, id, turnID
	}
	return "", "", turnID
}

func parseMetaObject(v any) map[string]any {
	switch val := v.(type) {
	case map[string]any:
		return val
	case string:
		if strings.TrimSpace(val) == "" {
			return nil
		}
		var m map[string]any
		if json.Unmarshal([]byte(val), &m) == nil {
			return m
		}
	}
	return nil
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := v.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}

func newHTTPClient() *http.Client {
	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: 1500 * time.Millisecond}).DialContext,
	}
	return &http.Client{Transport: transport, Timeout: 35 * time.Second}
}

// callDaemon forwards a tool call to the Orbit daemon. It returns the response
// body, HTTP status code and any transport error.
func callDaemon(ctx context.Context, client *http.Client, tool string, args map[string]any, caller callerPayload) ([]byte, int, error) {
	info, err := config.ReadDaemonInfo()
	if err != nil || info.URL == "" {
		return nil, 0, fmt.Errorf("Orbit 后台未运行（读不到 daemon.json）")
	}
	body, err := json.Marshal(toolRequest{Arguments: args, Caller: caller})
	if err != nil {
		return nil, 0, err
	}
	endpoint := info.URL + "/api/agent-tools/" + url.PathEscape(tool)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Orbit-Token", info.Token)
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return data, resp.StatusCode, nil
}

func errorMessageFromBody(body []byte) string {
	if message := daemonError(body); message != "" {
		return message
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return "Orbit 后台返回了空响应"
	}
	if len(text) > 400 {
		text = text[:400]
	}
	return text
}

func daemonError(body []byte) string {
	var payload struct {
		Error  string `json:"error"`
		Reason string `json:"reason"`
	}
	if json.Unmarshal(body, &payload) == nil {
		if payload.Error != "" {
			return payload.Error
		}
		if payload.Reason != "" {
			return payload.Reason
		}
	}
	return ""
}
