package mcp

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
)

// Options configures the stdio MCP server.
type Options struct {
	Client  string
	Version string
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// Run serves newline-delimited MCP JSON-RPC over stdin/stdout until stdin
// closes. Nothing but protocol messages is written to stdout.
func Run(opts Options) int {
	in := opts.Stdin
	if in == nil {
		in = os.Stdin
	}
	out := opts.Stdout
	if out == nil {
		out = os.Stdout
	}
	reader := bufio.NewReaderSize(in, 64*1024)
	httpClient := newHTTPClient()
	for {
		line, err := reader.ReadBytes('\n')
		if trimmed := strings.TrimSpace(string(line)); trimmed != "" {
			if resp := handleMessage([]byte(trimmed), opts, httpClient); len(resp) > 0 {
				resp = append(resp, '\n')
				if _, werr := out.Write(resp); werr != nil {
					return 1
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				return 0
			}
			return 1
		}
	}
}

func handleMessage(raw []byte, opts Options, httpClient *http.Client) []byte {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return marshalResponse(json.RawMessage("null"), nil, &rpcError{Code: -32700, Message: "Parse error"})
	}
	if len(req.ID) == 0 {
		// Notifications (notifications/initialized, notifications/cancelled, ...)
		// need no response.
		return nil
	}
	if req.Method == "" {
		return marshalResponse(req.ID, nil, &rpcError{Code: -32600, Message: "Invalid Request"})
	}
	result, rerr := dispatch(req, opts, httpClient)
	return marshalResponse(req.ID, result, rerr)
}

func dispatch(req rpcRequest, opts Options, httpClient *http.Client) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &params)
		}
		return map[string]any{
			"protocolVersion": chooseProtocolVersion(params.ProtocolVersion),
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "orbit",
				"version": versionOrDev(opts.Version),
			},
			"instructions": "Orbit 跨 Agent 工具：list_sessions、send_message、get_replies 用于已有会话之间互发消息（收件人优先使用限定 id <agent>:<sessionId>，也可用 reply_to 回复；可用 idempotency_key 防止重试重复发送，用 get_replies 的 cursor 持久读取回复）；run_task、get_task、cancel_task 用于按需启动、轮询或取消 codex/zcode headless 子进程任务（不要求对方会话在线）。",
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": Tools()}, nil
	case "tools/call":
		return handleToolCall(req.Params, opts, httpClient)
	case "resources/list":
		return map[string]any{"resources": []any{}}, nil
	case "prompts/list":
		return map[string]any{"prompts": []any{}}, nil
	case "logging/setLevel":
		return map[string]any{}, nil
	default:
		return nil, &rpcError{Code: -32601, Message: "Method not found: " + req.Method}
	}
}

func handleToolCall(rawParams json.RawMessage, opts Options, httpClient *http.Client) (any, *rpcError) {
	var params struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
		Meta      map[string]any `json:"_meta"`
		MetaAlt   map[string]any `json:"meta"`
	}
	if err := json.Unmarshal(rawParams, &params); err != nil {
		return nil, &rpcError{Code: -32602, Message: "Invalid params"}
	}
	if params.Arguments == nil {
		params.Arguments = map[string]any{}
	}
	known := false
	for _, tool := range Tools() {
		if tool["name"] == params.Name {
			known = true
			break
		}
	}
	if !known {
		return nil, &rpcError{Code: -32602, Message: "Unknown tool: " + params.Name}
	}
	meta := params.Meta
	if len(meta) == 0 {
		meta = params.MetaAlt
	}
	caller := buildCaller(opts.Client, meta)
	body, status, err := callDaemon(httpClient, params.Name, params.Arguments, caller)
	if err != nil {
		return toolResult("无法连接 Orbit 后台："+err.Error()+"。请确认 Orbit 正在运行。", true), nil
	}
	if status != http.StatusOK {
		return toolResult(errorMessageFromBody(body), true), nil
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		text = "{}"
	}
	return toolResult(text, false), nil
}

func toolResult(text string, isError bool) map[string]any {
	return map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
		"isError": isError,
	}
}

func chooseProtocolVersion(requested string) string {
	switch requested {
	case "2024-11-05", "2025-03-26", "2025-06-18", "2025-11-25":
		return requested
	}
	return "2025-06-18"
}

func versionOrDev(v string) string {
	if strings.TrimSpace(v) == "" {
		return "dev"
	}
	return v
}

func marshalResponse(id json.RawMessage, result any, rerr *rpcError) []byte {
	resp := map[string]any{"jsonrpc": "2.0", "id": id}
	if rerr != nil {
		resp["error"] = rerr
	} else {
		if result == nil {
			result = map[string]any{}
		}
		resp["result"] = result
	}
	data, err := json.Marshal(resp)
	if err != nil {
		return []byte(`{"jsonrpc":"2.0","id":null,"error":{"code":-32603,"message":"Internal error"}}`)
	}
	return data
}
