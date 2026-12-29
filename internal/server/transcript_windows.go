//go:build windows

package server

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"orbit/internal/hooks"
)

func readLocalTranscript(agent, sessionID string) transcriptResult {
	switch agent {
	case "zcode":
		return zcodeTranscript(sessionID)
	case "minimax-code":
		return minimaxTranscript(sessionID)
	case "codex":
		return codexTranscript(sessionID)
	}
	return transcriptUnavailable("该 Agent 暂不支持读取本地完整对话")
}

func transcriptReadFailure(label string, err error) transcriptResult {
	if errors.Is(err, os.ErrNotExist) {
		return transcriptUnavailable("找不到 " + label + " 的本地会话记录")
	}
	return transcriptUnavailable("读取 " + label + " 本地记录失败")
}

func finishTranscript(source string, raw []transcriptItem) transcriptResult {
	items := normalizeTranscript(raw)
	if len(items) == 0 {
		return transcriptUnavailable(transcriptAgentLabel(source) + " 本地记录里没有可显示的对话内容")
	}
	return transcriptResult{Available: true, Source: source, Items: items}
}

func fileModTime(path string) time.Time {
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

// zcodeTranscript reads ZCode's own SQLite database (read-only) and joins
// assistant/user text parts in conversation order.
func zcodeTranscript(sessionID string) transcriptResult {
	dbPath := filepath.Join(filepath.Dir(hooks.ZCodeConfigPath()), "db", "db.sqlite")
	query := "SELECT m.time_created, m.data, p.data" +
		" FROM message m JOIN part p ON p.message_id = m.id" +
		" WHERE m.session_id = " + sqlQuote(sessionID) +
		" AND (p.data LIKE '%\"type\":\"text\"%' OR p.data LIKE '%\"type\": \"text\"%')" +
		" ORDER BY m.time_created, m.sequence, p.sequence"
	rows, err := sqliteRows(dbPath, query, 3)
	if err != nil {
		return transcriptReadFailure("ZCode", err)
	}
	raw := make([]transcriptItem, 0, len(rows))
	for _, row := range rows {
		if len(row) < 3 {
			continue
		}
		if it, ok := zcodeRowToItem(row[0], row[1], row[2]); ok {
			raw = append(raw, it)
		}
	}
	return finishTranscript("zcode", raw)
}

// minimaxTranscript streams the session's messages.jsonl file under MiniMax
// Code's data directory.
func miniReviewPath(sessionID string) string {
	base := filepath.Join(filepath.Dir(hooks.MiniMaxConfigPath()), "v2", "sessions")
	enc := base64.RawURLEncoding.EncodeToString([]byte(sessionID))
	matches, err := filepath.Glob(filepath.Join(base, "*", "*", "*", "*session_"+enc, "messages.jsonl"))
	if err != nil || len(matches) == 0 {
		return ""
	}
	sort.Slice(matches, func(i, j int) bool {
		return fileModTime(matches[i]).After(fileModTime(matches[j]))
	})
	return matches[0]
}
func miniReviewGoal(id string) string {
	f, err := os.Open(miniReviewPath(id))
	if err != nil {
		return ""
	}
	defer f.Close()
	r := bufio.NewScanner(io.LimitReader(f, 1<<20))
	r.Buffer(make([]byte, 65536), 1<<20)
	for r.Scan() {
		if bytes.Contains(r.Bytes(), []byte("compactionSummary")) {
			return compactGoal(r.Bytes())
		}
	}
	return ""
}
func minimaxTranscript(sessionID string) transcriptResult {
	path := miniReviewPath(sessionID)
	if path == "" {
		return transcriptUnavailable("找不到 MiniMax Code 的本地会话记录")
	}
	f, err := os.Open(path)
	if err != nil {
		return transcriptReadFailure("MiniMax Code", err)
	}
	defer f.Close()
	reader := bufio.NewReaderSize(f, 256*1024)
	raw := make([]transcriptItem, 0, 128)
	for {
		line, readErr := reader.ReadBytes('\n')
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 {
			if it, ok := parseMiniMaxLine(trimmed); ok {
				raw = append(raw, it)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return transcriptReadFailure("MiniMax Code", readErr)
		}
	}
	return finishTranscript("minimax-code", raw)
}

// codexTranscript reads Codex's thread history database (read-only), picking
// the newest thread_history_*.sqlite file.
func codexTranscript(threadID string) transcriptResult {
	dir := filepath.Dir(hooks.CodexConfigPath())
	matches, err := filepath.Glob(filepath.Join(dir, "thread_history_*.sqlite"))
	if err != nil || len(matches) == 0 {
		return transcriptUnavailable("找不到 Codex 的本地会话记录")
	}
	sort.Slice(matches, func(i, j int) bool {
		return fileModTime(matches[i]).After(fileModTime(matches[j]))
	})
	query := "SELECT created_at_ms, item_type, item_json FROM thread_items" +
		" WHERE thread_id = " + sqlQuote(threadID) +
		" AND item_type IN ('userMessage', 'agentMessage')" +
		" ORDER BY rollout_ordinal"
	rows, err := sqliteRows(matches[0], query, 3)
	if err != nil {
		return transcriptReadFailure("Codex", err)
	}
	raw := make([]transcriptItem, 0, len(rows))
	for _, row := range rows {
		if len(row) < 3 {
			continue
		}
		if it, ok := codexRowToItem(row[0], row[1], row[2]); ok {
			raw = append(raw, it)
		}
	}
	return finishTranscript("codex", raw)
}
