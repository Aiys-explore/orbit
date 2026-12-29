package server

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

func retryDelay(n int) time.Duration {
	if n <= 0 {
		return judgeInterval
	}
	return judgeInterval << min(n, 2)
}
func failureLabel(err, invalid error, raw string) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "分析超时"
	case err != nil:
		return "Agent 调用失败"
	case strings.TrimSpace(raw) == "":
		return "Agent 未返回内容"
	case invalid != nil && !json.Valid([]byte(strings.TrimSpace(raw))):
		return "返回格式异常"
	case invalid != nil:
		return "工作字段、证据或依赖校验失败"
	default:
		return "未识别到工作"
	}
}

// Only look back at adjacent turns in the same visible conversation. An old
// confirmation must never close a newer request for a similar feature.
func receiptTitle(r judgeFile, request workSignal) (string, bool) {
	title := ""
	for _, w := range r.Works {
		if !slices.Contains(w.Refs, judgeHash(request)) {
			continue
		}
		if title != "" || w.Status == "done" || w.Refs[len(w.Refs)-1] != judgeHash(request) {
			return "", false
		}
		title = w.Title
	}
	return title, true
}
func missingReceipts(p workProject, r judgeFile) []workSignal {
	var rows []workSignal
	pending := map[string]workSignal{}
	for _, x := range p.Signals {
		if x.Session == "" || (x.Kind != "user" && x.Kind != "assistant") {
			continue
		}
		reply := pending[x.Session]
		delete(pending, x.Session)
		if !slices.Contains(r.Seen, judgeHash(x)) {
			continue
		}
		if x.Kind == "assistant" {
			if !slices.Contains(r.Receipts, judgeHash(x)) && !slices.ContainsFunc(r.Works, func(w savedWork) bool { return slices.Contains(w.Refs, judgeHash(x)) }) {
				pending[x.Session] = x
			}
			continue
		}
		if reply.At <= x.At || !strings.Contains(x.Text, "切换") || !strings.Contains(x.Text, "试用") || !strings.Contains(reply.Text, "已切换") || strings.Contains(reply.Text, "尚未切换") {
			continue
		}
		if _, ok := receiptTitle(r, x); !ok {
			continue
		}
		rows = append(rows, reply, x)
		if len(rows) >= 6 {
			break
		}
	}
	slices.Reverse(rows)
	return rows
}
func anchorReplies(lines []judgeLine, rows []workSignal, p workProject, r judgeFile) {
	for i, l := range lines {
		if l.N <= 0 || l.N > len(rows) {
			continue
		}
		reply := rows[l.N-1]
		if reply.Kind != "assistant" || reply.Session == "" {
			continue
		}
		for _, u := range p.Signals {
			if u.Session != reply.Session || u.At >= reply.At || u.Kind == "status" {
				continue
			}
			if u.Kind == "user" && slices.Contains(r.Seen, judgeHash(u)) {
				if title, ok := receiptTitle(r, u); ok && title != "" {
					lines[i].Text = "【同会话紧邻的上次请求对应工作「" + title + "」，若本条确认交付，请沿用原标题并引用本条。后续新请求单独判断。】" + l.Text
				}
			}
			break
		}
	}
}
func receiptLines(rows []workSignal, r judgeFile) []judgeLine {
	lines, _ := judgeLines(rows, rows)
	for i := 0; i < len(rows); i += 2 {
		title, _ := receiptTitle(r, rows[i])
		prefix := "同一会话相邻的请求与答复，逐对核对是否已切换试用。仅当本对请求明确完成才返回 done，未发布不影响试用交付。必须同时引用本对两个编号，不跨对合并。"
		if title != "" {
			prefix += "必须沿用工作标题「" + title + "」。"
		} else {
			prefix += "为这次交付单独命名，保留版本号。"
		}
		lines[i].Text = prefix + lines[i].Text
	}
	return lines
}
func acceptReceipts(rows []workSignal, r judgeFile, result judgeResult) judgeResult {
	var accepted judgeResult
	for i := 0; i < len(rows); i += 2 {
		title, ok := receiptTitle(r, rows[i])
		if !ok {
			continue
		}
		for _, w := range result.Works {
			if w.Status != "done" || len(w.Evidence) != 2 || !slices.Contains(w.Evidence, i+1) || !slices.Contains(w.Evidence, i+2) {
				continue
			}
			if title != "" && w.Title != title || title == "" && slices.ContainsFunc(r.Works, func(v savedWork) bool { return v.Title == w.Title }) {
				continue
			}
			accepted.Works = append(accepted.Works, w)
			break
		}
	}
	return accepted
}
