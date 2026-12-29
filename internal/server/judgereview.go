package server

import (
	"orbit/internal/model"
	"orbit/internal/store"
	"regexp"
	"slices"
	"strings"
)

// Expand only a short, filtered excerpt for automatic judging. Stable hashes,
// consent checks and UI references still use the original signal.
var reviewURL = regexp.MustCompile("(?i)(?:https?://|[a-z]:[/\\\\])[^ )]+")

func (s *Server) reviewContext(rows []workSignal, lines []judgeLine) {
	byKey := map[string][]model.Turn{}
	for i, l := range lines {
		if l.N <= 0 || l.N > len(rows) {
			continue
		}
		v := rows[l.N-1]
		if !strings.HasSuffix(v.Text, "…") || len([]rune(v.Text)) < store.TurnPreviewRunes {
			continue
		}
		if _, ok := byKey[v.Session]; !ok {
			byKey[v.Session] = s.Store.TurnsForSession(v.Session)
		}
		for _, t := range byKey[v.Session] {
			if t.At != v.At || t.Role != v.Kind || workPreview(t.Text) != v.Text {
				continue
			}
			text := reviewURL.ReplaceAllString(strings.Join(strings.Fields(t.Text), " "), "[链接]")
			if v.Kind == "user" {
				lines[i].Text = model.Truncate(text, 480)
				break
			}
			if len([]rune(text)) <= 480 {
				lines[i].Text = text
				break
			}
			// Keep the result and verification summary, avoiding long plans and examples.
			if strings.Contains(text, "已完成") || strings.Contains(text, "切换") || strings.Contains(text, "验证") || strings.Contains(text, "交付") {
				r := []rune(text)
				lines[i].Text = string(r[:290]) + " … " + string(r[len(r)-175:])
			}
			break
		}
	}
}

// A deliberate re-review replaces only an entirely evidenced, bounded
// model-generated set. Never clear older or excluded history on partial inputs.
func reviewBatch(p workProject, r judgeFile) []workSignal {
	var rows []workSignal
	refs := map[string]bool{}
	for _, sig := range p.Signals {
		if sig.Kind != "assistant" && sig.Kind != "user" {
			continue
		}
		h := judgeHash(sig)
		if !slices.Contains(r.Seen, h) {
			continue
		}
		rows = append(rows, sig)
		refs[h] = true
		if len(rows) == 24 {
			break
		}
	}
	for _, w := range r.Works {
		if len(w.Refs) == 0 {
			return nil
		}
		for _, ref := range w.Refs {
			if !refs[ref] {
				return nil
			}
		}
	}
	slices.Reverse(rows)
	return rows
}
