package server

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/model"
)

const (
	transcriptDefaultLimit = 24
	transcriptMaxLimit     = 50
	transcriptMaxItems     = 20000
	transcriptCacheTTL     = 45 * time.Second
	transcriptMissingTTL   = 10 * time.Second
	transcriptCacheMax     = 64
)

// transcriptItem is one visible user or assistant message extracted from an
// agent's own on-disk conversation record.
type transcriptItem struct {
	I    int    `json:"i"`
	Role string `json:"role"`
	Text string `json:"text"`
	At   int64  `json:"at"`
}

// transcriptResult is the normalized, complete transcript of a session before
// pagination. Items is ordered oldest to newest.
type transcriptResult struct {
	Available bool
	Source    string
	Reason    string
	Items     []transcriptItem
}

type transcriptCacheEntry struct {
	at  time.Time
	res transcriptResult
}

// transcriptCache keeps normalized transcripts in memory so loading older
// pages does not re-read the agent's (potentially very large) local store.
type transcriptCache struct {
	mu      sync.Mutex
	entries map[string]transcriptCacheEntry
}

func (c *transcriptCache) get(key string) (transcriptResult, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, ok := c.entries[key]
	if !ok {
		return transcriptResult{}, false
	}
	ttl := transcriptMissingTTL
	if ent.res.Available {
		ttl = transcriptCacheTTL
	}
	if time.Since(ent.at) > ttl {
		delete(c.entries, key)
		return transcriptResult{}, false
	}
	return ent.res, true
}

func (c *transcriptCache) put(key string, res transcriptResult) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]transcriptCacheEntry)
	}
	if _, exists := c.entries[key]; !exists && len(c.entries) >= transcriptCacheMax {
		now := time.Now()
		for k, ent := range c.entries {
			ttl := transcriptMissingTTL
			if ent.res.Available {
				ttl = transcriptCacheTTL
			}
			if now.Sub(ent.at) > ttl {
				delete(c.entries, k)
			}
		}
		if len(c.entries) >= transcriptCacheMax {
			oldestKey := ""
			var oldest time.Time
			for k, ent := range c.entries {
				if oldestKey == "" || ent.at.Before(oldest) {
					oldestKey, oldest = k, ent.at
				}
			}
			if oldestKey != "" {
				delete(c.entries, oldestKey)
			}
		}
	}
	c.entries[key] = transcriptCacheEntry{at: time.Now(), res: res}
}

func transcriptUnavailable(reason string) transcriptResult {
	return transcriptResult{Available: false, Reason: reason, Items: []transcriptItem{}}
}

func transcriptAgentLabel(agent string) string {
	switch agent {
	case "zcode":
		return "ZCode"
	case "minimax-code":
		return "MiniMax Code"
	case "codex":
		return "Codex"
	case "claude":
		return "Claude Code"
	case "deepseek":
		return "DeepSeek Harness"
	}
	return "该 Agent"
}

func transcriptForSession(sess model.Session) transcriptResult {
	sid := strings.TrimSpace(sess.SessionID)
	if sid == "" {
		return transcriptUnavailable("缺少会话 ID，无法定位本地记录")
	}
	switch sess.Agent {
	case "zcode", "minimax-code", "codex":
		return readLocalTranscript(sess.Agent, sid)
	case "claude", "deepseek":
		return transcriptUnavailable(transcriptAgentLabel(sess.Agent) + " 暂不支持读取本地完整对话")
	default:
		return transcriptUnavailable("该 Agent 暂不支持读取本地完整对话")
	}
}

// handleSessionTranscript returns a page of the complete conversation read
// from the agent's own local records. offset counts items already loaded from
// the newest end, so offset=0 returns the most recent batch.
func (s *Server) handleSessionTranscript(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimSpace(r.URL.Query().Get("sessionKey"))
	if key == "" {
		key = strings.TrimSpace(r.URL.Query().Get("key"))
	}
	if key == "" {
		writeError(w, http.StatusBadRequest, "sessionKey 必填")
		return
	}
	sess, ok := s.Store.GetSession(key)
	if !ok || sess.IsInternal() {
		writeError(w, http.StatusNotFound, "找不到会话")
		return
	}
	offset := transcriptQueryInt(r, "offset", 0)
	if offset < 0 {
		offset = 0
	}
	limit := transcriptQueryInt(r, "limit", transcriptDefaultLimit)
	if limit < 1 {
		limit = transcriptDefaultLimit
	}
	if limit > transcriptMaxLimit {
		limit = transcriptMaxLimit
	}

	res, cached := s.transcripts.get(key)
	if !cached {
		res = transcriptForSession(sess)
		if res.Items == nil {
			res.Items = []transcriptItem{}
		}
		s.transcripts.put(key, res)
	}
	if !res.Available {
		writeJSON(w, http.StatusOK, map[string]any{
			"sessionKey": key,
			"available":  false,
			"source":     res.Source,
			"reason":     res.Reason,
			"total":      0,
			"items":      []transcriptItem{},
			"hasMore":    false,
			"nextOffset": 0,
		})
		return
	}
	batch, start, total, nextOffset, hasMore := sliceTranscript(res.Items, offset, limit)
	out := make([]transcriptItem, len(batch))
	for i, it := range batch {
		it.I = start + i
		out[i] = it
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionKey": key,
		"available":  true,
		"source":     res.Source,
		"reason":     "",
		"total":      total,
		"items":      out,
		"hasMore":    hasMore,
		"nextOffset": nextOffset,
	})
}

func transcriptQueryInt(r *http.Request, name string, def int) int {
	raw := strings.TrimSpace(r.URL.Query().Get(name))
	if raw == "" {
		return def
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return def
	}
	return n
}

var systemReminderBlock = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)

// cleanTranscriptText removes injected wrapper blocks and runtime notices so
// only text the user or assistant actually wrote remains.
func cleanTranscriptText(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = systemReminderBlock.ReplaceAllString(text, "")
	text = strings.TrimSpace(text)
	if text == "" {
		return ""
	}
	if model.IsRuntimeNoticeFragment(text) || model.IsRuntimeNoticeText(text) {
		return ""
	}
	return text
}

func normalizeTranscriptMillis(v int64) int64 {
	if v > 0 && v < 100000000000 {
		return v * 1000
	}
	return v
}

// normalizeTranscript cleans items, merges adjacent assistant messages (one
// assistant reply often spans several local records around tool calls), and
// keeps the list bounded.
func normalizeTranscript(raw []transcriptItem) []transcriptItem {
	out := make([]transcriptItem, 0, len(raw))
	for _, it := range raw {
		role := strings.ToLower(strings.TrimSpace(it.Role))
		if role != "user" && role != "assistant" {
			continue
		}
		text := cleanTranscriptText(it.Text)
		if text == "" {
			continue
		}
		at := normalizeTranscriptMillis(it.At)
		if role == "assistant" && len(out) > 0 && out[len(out)-1].Role == "assistant" {
			prev := &out[len(out)-1]
			if prev.Text != "" {
				prev.Text += "\n\n" + text
			} else {
				prev.Text = text
			}
			if prev.At == 0 && at > 0 {
				prev.At = at
			}
			continue
		}
		out = append(out, transcriptItem{Role: role, Text: text, At: at})
	}
	if len(out) > transcriptMaxItems {
		out = out[len(out)-transcriptMaxItems:]
	}
	return out
}

// sliceTranscript cuts a newest-first paginated batch out of an ascending
// transcript. offset is the number of newest items already loaded.
func sliceTranscript(items []transcriptItem, offset, limit int) (batch []transcriptItem, start, total, nextOffset int, hasMore bool) {
	total = len(items)
	if offset < 0 {
		offset = 0
	}
	if offset > total {
		offset = total
	}
	if limit < 1 {
		limit = transcriptDefaultLimit
	}
	end := total - offset
	start = end - limit
	if start < 0 {
		start = 0
	}
	batch = items[start:end]
	nextOffset = offset + (end - start)
	hasMore = start > 0
	return
}

func parseTranscriptTimestamp(raw json.RawMessage) int64 {
	s := strings.TrimSpace(string(raw))
	s = strings.Trim(s, `"`)
	if s == "" || s == "null" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil {
		return normalizeTranscriptMillis(n)
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return normalizeTranscriptMillis(int64(f))
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

type zcodeMessageData struct {
	Role      string `json:"role"`
	Synthetic bool   `json:"synthetic"`
}

type zcodePartData struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	Synthetic bool   `json:"synthetic"`
}

// zcodeRowToItem converts one joined message/part row from ZCode's own
// database into a transcript item. Only real user/assistant text parts pass.
func zcodeRowToItem(timeCreated, msgJSON, partJSON string) (transcriptItem, bool) {
	var msg zcodeMessageData
	if err := json.Unmarshal([]byte(msgJSON), &msg); err != nil {
		return transcriptItem{}, false
	}
	role := strings.ToLower(strings.TrimSpace(msg.Role))
	if (role != "user" && role != "assistant") || msg.Synthetic {
		return transcriptItem{}, false
	}
	var part zcodePartData
	if err := json.Unmarshal([]byte(partJSON), &part); err != nil {
		return transcriptItem{}, false
	}
	if part.Type != "text" || part.Synthetic {
		return transcriptItem{}, false
	}
	text := cleanTranscriptText(part.Text)
	if text == "" {
		return transcriptItem{}, false
	}
	at, _ := strconv.ParseInt(strings.TrimSpace(timeCreated), 10, 64)
	return transcriptItem{Role: role, Text: text, At: normalizeTranscriptMillis(at)}, true
}

type minimaxLineData struct {
	Message struct {
		Role      string          `json:"role"`
		Timestamp json.RawMessage `json:"timestamp"`
		Content   []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	} `json:"message"`
}

// parseMiniMaxLine converts one messages.jsonl line from MiniMax Code into a
// transcript item. Thinking, tool calls and tool results are skipped.
func parseMiniMaxLine(line []byte) (transcriptItem, bool) {
	var rec minimaxLineData
	if err := json.Unmarshal(line, &rec); err != nil {
		return transcriptItem{}, false
	}
	role := strings.ToLower(strings.TrimSpace(rec.Message.Role))
	if role != "user" && role != "assistant" {
		return transcriptItem{}, false
	}
	parts := make([]string, 0, len(rec.Message.Content))
	for _, c := range rec.Message.Content {
		if c.Type != "text" {
			continue
		}
		if t := strings.TrimSpace(c.Text); t != "" {
			parts = append(parts, t)
		}
	}
	if len(parts) == 0 {
		return transcriptItem{}, false
	}
	text := cleanTranscriptText(strings.Join(parts, "\n\n"))
	if text == "" {
		return transcriptItem{}, false
	}
	return transcriptItem{
		Role: role,
		Text: text,
		At:   parseTranscriptTimestamp(rec.Message.Timestamp),
	}, true
}

type codexUserItem struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
}

type codexAgentItem struct {
	Text string `json:"text"`
}

// isCodexInjectedUserText matches Codex-generated user items such as
// selection annotations that are not part of the conversation itself.
func isCodexInjectedUserText(text string) bool {
	s := strings.ToLower(strings.TrimSpace(text))
	if s == "" {
		return true
	}
	for _, prefix := range []string{
		"# response annotations:",
		"# selected text:",
		"# agents.md instructions",
		"<environment_context>",
		"<permissions instructions>",
		"<user_instructions>",
		"<turn_aborted>",
	} {
		if strings.HasPrefix(s, prefix) {
			return true
		}
	}
	return false
}

// codexRowToItem converts one thread_items row from Codex's thread history
// database into a transcript item.
func codexRowToItem(createdAtMs, itemType, itemJSON string) (transcriptItem, bool) {
	at, _ := strconv.ParseInt(strings.TrimSpace(createdAtMs), 10, 64)
	at = normalizeTranscriptMillis(at)
	switch strings.TrimSpace(itemType) {
	case "userMessage":
		var it codexUserItem
		if err := json.Unmarshal([]byte(itemJSON), &it); err != nil {
			return transcriptItem{}, false
		}
		parts := make([]string, 0, len(it.Content))
		for _, p := range it.Content {
			if p.Type != "text" {
				continue
			}
			if t := strings.TrimSpace(p.Text); t != "" {
				parts = append(parts, t)
			}
		}
		raw := strings.Join(parts, "\n")
		if isCodexInjectedUserText(raw) {
			return transcriptItem{}, false
		}
		text := cleanTranscriptText(raw)
		if text == "" {
			return transcriptItem{}, false
		}
		return transcriptItem{Role: "user", Text: text, At: at}, true
	case "agentMessage":
		var it codexAgentItem
		if err := json.Unmarshal([]byte(itemJSON), &it); err != nil {
			return transcriptItem{}, false
		}
		text := cleanTranscriptText(it.Text)
		if text == "" {
			return transcriptItem{}, false
		}
		return transcriptItem{Role: "assistant", Text: text, At: at}, true
	}
	return transcriptItem{}, false
}

func sqlQuote(s string) string {
	s = strings.ReplaceAll(s, "\x00", "")
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
