package mcp

import (
	"bufio"
	"bytes"
	"context"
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

// Each Run owns its transport and tool allowlist for the lifetime of stdin.
type stdioServer struct {
	opts       Options
	httpClient *http.Client
	tools      []map[string]any
	mailboxes  *mailboxSession
	pending    map[string]context.CancelFunc
	completed  chan waitResponse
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
	s := &stdioServer{opts: opts, httpClient: newHTTPClient(), tools: Tools()}
	defer s.httpClient.CloseIdleConnections()
	var lines <-chan inputLine
	switch client := strings.ToLower(strings.TrimSpace(opts.Client)); client {
	case "gemini", "cursor", "opencode", "copilot", "qwen":
		s.mailboxes = newMailboxSession(client)
		s.tools = mailboxTools(s.tools)
		// Never replay a private caller or inbox to a redirect target.
		s.httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		s.pending = make(map[string]context.CancelFunc)
		s.completed = make(chan waitResponse, maxMailboxWaits)
		stop := make(chan struct{})
		lines = readMailboxLines(reader, stop)
		defer s.mailboxes.close(s.httpClient)
		defer s.stopWaits()
		defer close(stop)
	}
	for {
		var line inputLine
		var resp []byte
		if lines == nil {
			line.data, line.err = reader.ReadBytes('\n')
		} else {
			select {
			case line = <-lines:
			case done := <-s.completed:
				resp = s.finishWait(done)
			}
		}
		if raw := bytes.TrimSpace(line.data); len(raw) > 0 {
			resp = s.handleMessage(raw)
		}
		if len(resp) > 0 {
			if _, err := out.Write(append(resp, '\n')); err != nil {
				return 1
			}
		}
		if line.err != nil {
			if line.err == io.EOF {
				return 0
			}
			return 1
		}
	}
}

func (s *stdioServer) handleMessage(raw []byte) []byte {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return marshalResponse(json.RawMessage("null"), nil, &rpcError{Code: -32700, Message: "Parse error"})
	}
	if len(req.ID) == 0 {
		if req.Method == "notifications/cancelled" && s.mailboxes != nil {
			s.cancelWait(req.Params)
		}
		return nil
	}
	if _, busy := s.pending[requestKey(req.ID)]; busy {
		return marshalResponse(req.ID, nil, &rpcError{Code: -32600, Message: "Request ID already in use"})
	}
	if req.Method == "" {
		return marshalResponse(req.ID, nil, &rpcError{Code: -32600, Message: "Invalid Request"})
	}
	result, rerr := s.dispatch(req)
	if result == nil && rerr == nil {
		return nil // A mailbox wait will answer via completed.
	}
	return marshalResponse(req.ID, result, rerr)
}

func (s *stdioServer) dispatch(req rpcRequest) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 {
			_ = json.Unmarshal(req.Params, &params)
		}
		instructions := "Orbit 跨 Agent 工具：list_sessions、send_message、get_replies 用于已有会话之间互发消息（收件人优先使用 address 或限定 id <agent>:<sessionId>，也可用 reply_to 回复；可用 idempotency_key 防止重试重复发送，用 get_replies 的 cursor 持久读取回复）；run_task、get_task、cancel_task 用于按需启动、轮询或取消 codex/zcode headless 子进程任务（不要求对方会话在线）。"
		if s.mailboxes != nil {
			instructions = mailboxInstructions
		}
		return map[string]any{
			"protocolVersion": chooseProtocolVersion(params.ProtocolVersion),
			"capabilities": map[string]any{
				"tools": map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "orbit",
				"version": versionOrDev(s.opts.Version),
			},
			"instructions": instructions,
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return map[string]any{"tools": s.tools}, nil
	case "tools/call":
		return s.handleToolCall(req.ID, req.Params)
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

func (s *stdioServer) handleToolCall(id, rawParams json.RawMessage) (any, *rpcError) {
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
	var schema map[string]any
	for _, tool := range s.tools {
		if tool["name"] == params.Name {
			schema = tool["inputSchema"].(map[string]any)
			break
		}
	}
	if schema == nil {
		return nil, &rpcError{Code: -32602, Message: "Unknown tool: " + params.Name}
	}
	var caller callerPayload
	if s.mailboxes != nil {
		caller = s.mailboxes.caller
		if caller.Client == "opencode" {
			id, ok := openCodeSessionID(rawParams)
			if !ok {
				return nil, &rpcError{Code: -32602, Message: "Invalid ai.opencode/sessionID"}
			}
			caller.HostSessionID = id
		}
		if err := s.mailboxes.validate(params.Name, params.Arguments, schema); err != nil {
			return nil, err
		}
		if wait, _ := params.Arguments["wait"].(float64); wait > 0 && (params.Name == "read_inbox" || params.Name == "get_replies") {
			return nil, s.startWait(id, params.Name, params.Arguments, caller)
		}
	} else {
		meta := params.Meta
		if len(meta) == 0 {
			meta = params.MetaAlt
		}
		caller = buildCaller(s.opts.Client, meta)
	}
	return s.forwardTool(context.Background(), params.Name, params.Arguments, caller), nil
}

func (s *stdioServer) forwardTool(ctx context.Context, name string, args map[string]any, caller callerPayload) any {
	body, status, err := callDaemon(ctx, s.httpClient, name, args, caller)
	var text string
	if err != nil {
		text = "无法连接 Orbit 后台：" + err.Error() + "。请确认 Orbit 正在运行。"
	} else if status != http.StatusOK && s.mailboxes != nil {
		// Never pass an unstructured failure body (possibly session data) through.
		text = daemonError(body)
		if text == "" {
			text = "Orbit 后台拒绝了收件箱请求。"
		}
	} else if status != http.StatusOK {
		text = errorMessageFromBody(body)
	} else {
		text = strings.TrimSpace(string(body))
		if text == "" {
			text = "{}"
		}
	}
	failed := err != nil || status != http.StatusOK
	if s.mailboxes != nil {
		if strings.Contains(text, caller.Connection) {
			return toolResult("Orbit 后台响应含私密连接信息，已拦截。", true)
		}
		if !failed && name == "request_pairing" && !s.mailboxes.remember(body) {
			return toolResult("Orbit 后台未返回有效的配对收件箱。", true)
		}
	}
	return toolResult(text, failed)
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
