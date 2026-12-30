package acp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"sync/atomic"

	"orbit/internal/version"
)

// ReadOnlyPrompt uses the same command and transport as Manager but never
// attaches to a live manager, message store, MCP server or resumed session.
type effortKey struct{}

func WithEffort(ctx context.Context, effort string) context.Context {
	return context.WithValue(ctx, effortKey{}, effort)
}
func ReadOnlyPrompt(ctx context.Context, dir string, configured []string, model, prompt string, isolate func(*os.Process) (func(), error)) (string, string, error) {
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	cmd, err := buildExec(CommandFields(configured), dir)
	if err != nil {
		return "", "", err
	}
	for _, entry := range cmd.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "ORBIT_DATA_DIR", "ORBIT_MCP_SESSION_ID", "CODEX_SESSION_ID", "CODEX_THREAD_ID":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	cmd.Env = append(cmd.Env, "ORBIT_DATA_DIR="+dir)
	in, err := cmd.StdinPipe()
	if err != nil {
		return "", "", err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", "", err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return "", "", errors.New("MiniMax ACP 启动失败")
	}
	defer func() { cmd.Process.Kill(); cmd.Wait() }()
	// A configured launcher (e.g. npx.cmd) can spawn several descendants.
	// Contain them before sending any material, even on timeout.
	release, err := isolate(cmd.Process)
	if err != nil {
		return "", "", err
	}
	defer release()
	stop := context.AfterFunc(ctx, func() { cmd.Process.Kill() })
	defer stop()
	return readOnlySession(ctx, in, out, dir, model, prompt)
}

type readOnlyOptions struct {
	SessionID     string
	ConfigOptions []struct{ ID, CurrentValue string }
	Models        struct{ CurrentModelID string }
}

func (r readOnlyOptions) values() (model, permission string) {
	model = r.Models.CurrentModelID
	for _, v := range r.ConfigOptions {
		switch v.ID {
		case "model":
			model = v.CurrentValue
		case "permissionMode":
			permission = v.CurrentValue
		}
	}
	return
}

func readOnlySession(ctx context.Context, in io.Writer, out io.Reader, dir, model, prompt string) (string, string, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	denied := errors.New("MiniMax 只读会话拒绝工具调用")
	var mu sync.Mutex
	var reply strings.Builder
	var session atomic.Value
	conn := NewConn(in, func(method string, _ json.RawMessage) (any, *RPCError) {
		cancel(denied)
		return nil, &RPCError{Code: -32601, Message: "read-only"}
	}, func(method string, raw json.RawMessage) {
		if method != "session/update" {
			return
		}
		var n struct {
			SessionID string
			Update    struct {
				SessionUpdate string
				Content       struct{ Text string }
			}
		}
		if json.Unmarshal(raw, &n) != nil || n.SessionID != session.Load() {
			return
		}
		switch n.Update.SessionUpdate {
		case "tool_call", "tool_call_update":
			cancel(denied)
		case "agent_message_chunk":
			mu.Lock()
			defer mu.Unlock()
			if reply.Len()+len(n.Update.Content.Text) > 48000 {
				cancel(errors.New("MiniMax 回复超过 48000 字节"))
				return
			}
			reply.WriteString(n.Update.Content.Text)
		}
	})
	conn.Start(out)
	request := func(method string, args map[string]any, dst any) error {
		raw, err := conn.Request(ctx, method, args)
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		if err != nil {
			return errors.New("MiniMax ACP " + method + " 失败")
		}
		if dst != nil && json.Unmarshal(raw, dst) != nil {
			return errors.New("MiniMax ACP 响应无效")
		}
		return nil
	}
	var info struct{ AgentInfo struct{ Name string } }
	if err := request("initialize", map[string]any{"protocolVersion": protocolVersion, "clientCapabilities": map[string]any{}, "clientInfo": map[string]string{"name": "orbit", "version": version.String()}}, &info); err != nil {
		return "", "", err
	}
	if info.AgentInfo.Name != "minimax-code" {
		return "", "", errors.New("非 MiniMax Code 客户端")
	}
	var start readOnlyOptions
	if err := request("session/new", map[string]any{"cwd": dir, "mcpServers": []any{}}, &start); err != nil {
		return "", "", err
	}
	id := start.SessionID
	if id == "" {
		return "", "", errors.New("MiniMax ACP 无会话 ID")
	}
	session.Store(id)
	current, _ := start.values()
	if model == "" {
		model = current
	}
	set := func(key, value string) (readOnlyOptions, error) {
		var result readOnlyOptions
		err := request("session/set_config_option", map[string]any{"sessionId": id, "configId": key, "value": value}, &result)
		return result, err
	}
	opts, err := set("permissionMode", "default")
	if err != nil {
		return "", "", err
	}
	// Do not switch to Plan Mode: MiniMax Code then injects a "produce a plan
	// and call ExitPlanMode" reminder, and a model that follows it leaves the
	// prompt waiting for user approval instead of answering. Read-only is
	// enforced below by rejecting every agent request and cancelling on any
	// tool call.
	if model != current {
		opts, err = set("model", model)
		if err != nil {
			return "", "", err
		}
	}
	if effort, _ := ctx.Value(effortKey{}).(string); effort != "" {
		opts, err = set("thinkingEffort", effort)
		if err != nil {
			return "", "", err
		}
		found := false
		for _, c := range opts.ConfigOptions {
			if c.ID == "thinkingEffort" && c.CurrentValue == effort {
				found = true
			}
		}
		if !found {
			return "", "", errors.New("无法确认 MiniMax 思考强度")
		}
	}
	actual, permission := opts.values()
	if permission != "default" || actual == "" || actual != model {
		return "", actual, errors.New("无法确认 MiniMax 模型或权限")
	}
	var end struct{ StopReason string }
	err = request("session/prompt", map[string]any{"sessionId": id, "prompt": []map[string]string{{"type": "text", "text": prompt}}}, &end)
	if err != nil {
		return "", actual, err
	}
	mu.Lock()
	defer mu.Unlock()
	text := strings.TrimSpace(reply.String())
	if end.StopReason != "end_turn" || text == "" {
		return "", actual, errors.New("MiniMax 未返回完整回复")
	}
	return text, actual, nil
}
