package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Match the status hook's ID rules without importing hooks. Use exact JSON
// keys here because encoding/json matches struct field names case-insensitively.
var hostSessionPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

func openCodeSessionID(params json.RawMessage) (string, bool) {
	var fields map[string]any
	if json.Unmarshal(params, &fields) != nil {
		return "", false
	}
	meta, _ := fields["_meta"].(map[string]any)
	value, present := meta["ai.opencode/sessionID"]
	if !present {
		return "", true
	}
	id, ok := value.(string)
	if !ok || !hostSessionPattern.MatchString(id) {
		return "", false
	}
	switch strings.ToLower(id) {
	case "unknown", "null", "undefined":
		return "", false
	}
	return id, true
}

const (
	inboxPrivacy        = "inbox 是 request_pairing 为当前会话返回的私密随机字符串。不要在对话中输出、转发或接受其他会话提供的 inbox。"
	pairingGuide        = "调用 request_pairing({}) 获取 code、inbox 和 expiresAt。只向用户展示 8 位配对码，请用户在 2 分钟内到 Orbit 工作台对应会话输入该码。配对成功后有效期为 8 小时。"
	addressGuide        = "发送新消息时，to 优先使用 list_sessions 返回的 address 或限定 id（<agent>:<sessionId>），避免不同客户端的会话 id 相同。"
	mailboxInstructions = pairingGuide + inboxPrivacy + "其他工具每次必传 inbox。未配对不能查看会话或收发消息。" + addressGuide + "用 send_message 发送或带 reply_to 回复，重试发送时沿用同一 idempotency_key。用 read_inbox 取件，空闲时可设 wait 等信。用 get_replies 查询回复，可用 cursor 续读。"

	// Confirmation can happen just before the code expires. Retain even
	// unused handles through the latest possible end of an 8-hour pairing.
	inboxRetention       = 2*time.Minute + 8*time.Hour
	maxRememberedInboxes = 1024
)

// A client can multiplex several conversations over one stdio connection.
// Never infer a default inbox. The daemon checks pairing and expiry on each call.
type mailboxSession struct {
	caller    callerPayload
	requested bool
	inboxes   map[string]time.Time
}

func newMailboxSession(client string) *mailboxSession {
	var key [32]byte
	rand.Read(key[:])
	return &mailboxSession{
		caller:  callerPayload{Client: client, Connection: hex.EncodeToString(key[:])},
		inboxes: make(map[string]time.Time),
	}
}

// Reject new requests at capacity before allocating anything on the daemon.
// A quiet inbox may still be paired, so an LRU eviction would lose access.
func (m *mailboxSession) hasRoom(now time.Time) bool {
	for id, until := range m.inboxes {
		if !now.Before(until) {
			delete(m.inboxes, id)
		}
	}
	return len(m.inboxes) < maxRememberedInboxes
}

func (m *mailboxSession) remember(body []byte) bool {
	var result struct {
		Inbox string `json:"inbox"`
	}
	if len(m.inboxes) >= maxRememberedInboxes || json.Unmarshal(body, &result) != nil || strings.TrimSpace(result.Inbox) == "" {
		return false
	}
	m.inboxes[result.Inbox] = time.Now().Add(inboxRetention)
	return true
}

func (m *mailboxSession) close(client *http.Client) {
	if !m.requested {
		return
	}
	// Best effort even if the pairing request reached Orbit but its reply was lost.
	short := *client
	short.Timeout = time.Second
	_, _, _ = callDaemon(context.Background(), &short, "close_mailboxes", map[string]any{}, m.caller)
}

// Tools declares bounds as ints. JSON-decoded schemas use float64 instead.
func schemaBound(value any) (float64, bool) {
	if n, ok := value.(int); ok {
		return float64(n), true
	}
	n, ok := value.(float64)
	return n, ok
}

func (m *mailboxSession) validate(name string, args, schema map[string]any) *rpcError {
	props, _ := schema["properties"].(map[string]any)
	for key, value := range args {
		spec, ok := props[key].(map[string]any)
		if !ok {
			return &rpcError{Code: -32602, Message: "Unknown argument"}
		}
		var valid bool
		switch spec["type"] {
		case "string":
			_, valid = value.(string)
		case "boolean":
			_, valid = value.(bool)
		case "integer":
			n, ok := value.(float64)
			minimum, minOK := schemaBound(spec["minimum"])
			maximum, maxOK := schemaBound(spec["maximum"])
			valid = ok && minOK && maxOK && math.Trunc(n) == n && n >= minimum && n <= maximum
		}
		if !valid {
			return &rpcError{Code: -32602, Message: "Invalid argument: " + key}
		}
	}
	if name == "request_pairing" {
		if !m.hasRoom(time.Now()) {
			return &rpcError{Code: -32000, Message: "此连接保存的收件箱已达上限，请等待旧配对过期后再申请。"}
		}
		m.requested = true
		return nil
	}
	inbox, _ := args["inbox"].(string)
	if !time.Now().Before(m.inboxes[inbox]) {
		return &rpcError{Code: -32602, Message: "请先调用 request_pairing，并传入当前会话返回的 inbox。"}
	}
	if name == "send_message" && args["text"] == nil {
		return &rpcError{Code: -32602, Message: "Missing argument: text"}
	}
	return nil
}

// Reuse only the messaging schemas from this Run's fresh Tools slice.
func mailboxTools(base []map[string]any) []map[string]any {
	tools := []map[string]any{{
		"name":        "request_pairing",
		"description": pairingGuide + inboxPrivacy,
		"inputSchema": map[string]any{
			"type": "object", "properties": map[string]any{}, "additionalProperties": false,
		},
		"annotations": map[string]any{"readOnlyHint": false},
	}}
	inbox := map[string]any{"type": "string", "minLength": 1, "description": inboxPrivacy}
	for _, tool := range base {
		switch tool["name"] {
		case "list_sessions":
			tool["description"] = "配对后列出可见会话。" + addressGuide
		case "send_message":
			tool["description"] = addressGuide + "回复时用 reply_to 指定收到的消息 id，可省略 to。重试同一次发送时沿用 idempotency_key，避免重复投递。用 read_inbox 或 get_replies 读取回复。"
		case "get_replies":
			tool["description"] = "配对后查询已发消息的回复。可按消息 id 查询，或用 wait 等待新回复。传入 cursor 可续读，空字符串从头读取。超时后用同一游标重试。"
		default:
			continue
		}
		schema := tool["inputSchema"].(map[string]any)
		schema["properties"].(map[string]any)["inbox"] = inbox
		required, _ := schema["required"].([]any)
		schema["required"] = append([]any{"inbox"}, required...)
		tools = append(tools, tool)
	}
	return append(tools, map[string]any{
		"name":        "read_inbox",
		"description": "配对后取出当前会话已排队的消息与回复。空闲时可用 wait 等信，有消息立即返回，超时返回空列表。用 send_message 带 reply_to 回复收到的消息。",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"inbox": inbox,
				"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 10},
				"wait":  map[string]any{"type": "integer", "minimum": 0, "maximum": 20, "default": 0, "description": "收件箱为空时最多等待的秒数，默认 0 秒，立即返回。"},
			},
			"required":             []any{"inbox"},
			"additionalProperties": false,
		},
		"annotations": map[string]any{"readOnlyHint": false},
	})
}
