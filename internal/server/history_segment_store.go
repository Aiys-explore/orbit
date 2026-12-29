package server

import (
	"orbit/internal/model"
	"slices"
	"sort"
	"strings"
)

type segmentPoint struct {
	At         int64
	Role, Text string
}
type segmentCheck struct {
	At                      int64
	Title, Progress, Status string
}
type segmentPart struct {
	ID                      string         `json:",omitempty"`
	Checks                  []segmentCheck `json:",omitempty"`
	Title, Status, Progress string
	Points                  []segmentPoint
}
type segmentRecord struct {
	Through int64    `json:",omitempty"`
	Scope   string   `json:",omitempty"`
	Seen    []string `json:",omitempty"`
	Stamp   string
	Parts   []segmentPart
}

func segmentStamp(scope string, x historyRow) string {
	return judgeHash([]any{scope, x.Key, x.At, x.Title})
}
func segmentEligible(x historyRow, b *boardData, m patterns) bool {
	if !b.allowed(x.Key) || x.Project == "" || x.Notice || x.Empty || b.Choices[x.Key] != "" || b.Links[x.Key].Project != "" || m.protected[x.Key] || x.Via != "" && x.Via != "Agent 复核" && x.Via != "Agent 二次复核" {
		return false
	}
	y := x.resolve(b)
	if y.Project == "" || y.Work == "" {
		return false
	}
	_, edited := b.Cards[y.Work]
	return !edited
}
func appendThread(q *segmentInput, x historyRow, lines []segmentLine) {
	n := 0
	for _, thread := range q.Threads {
		n += len(thread.Lines)
	}
	for i := range lines {
		lines[i].N = n + i + 1
	}
	q.Threads = append(q.Threads, segmentThread{Project: q.Project, Title: routeText(x.Title), Lines: lines})
}

// Only citations local to an allowed source may drive its card. Never
// propagate status across an unverified proposed join.
func segmentRecords(rows []historyRow, q segmentInput, result segmentOutput, scope string) map[string]segmentRecord {
	records := map[string]segmentRecord{}
	owner := map[int]int{}
	line := map[int]segmentLine{}
	for i, thread := range q.Threads {
		for _, l := range thread.Lines {
			owner[l.N] = i
			line[l.N] = l
		}
		x := rows[i]
		records[x.Key] = segmentRecord{Stamp: segmentStamp(scope, x)}
	}
	counts := map[int]int{}
	for _, w := range result.Works {
		for _, k := range w.Refs {
			counts[k]++
		}
	}
	for _, w := range result.Works {
		title, progress := routeText(w.Title), routeText(w.Progress)
		if title == "" || progress == "" || len(w.Refs) == 0 || len(w.Refs) > 64 || !slices.Contains([]string{"done", "blocked", "active", "decision", "unknown"}, w.Status) {
			continue
		}
		grouped := map[int][]segmentLine{}
		valid := true
		first := -1
		for _, k := range w.Refs {
			i, ok := owner[k]
			if !ok {
				valid = false
				break
			}
			if counts[k] != 1 {
				continue
			}
			if first < 0 {
				first = i
			}
			if i != first && !sameProduction(rows[i].Title, rows[first].Title, title) && (rows[i].Work == "" || rows[i].Work != rows[first].Work) {
				valid = false
				break
			}
			grouped[i] = append(grouped[i], line[k])
		}
		if !valid {
			continue
		}
		for i, lines := range grouped {
			x := rows[i]
			r := records[x.Key]
			sort.Slice(lines, func(i, j int) bool { return lines[i].N < lines[j].N })
			part := segmentPart{Title: title, Status: w.Status, Progress: progress}
			reply := false
			for _, l := range lines {
				if l.Role == "assistant" {
					reply = true
				}
				at := l.At
				if at <= 0 {
					at = x.At
				}
				part.Points = append(part.Points, segmentPoint{at, l.Role, model.Truncate(l.Text, 48)})
			}
			if part.Status == "done" && !reply {
				part.Status = "unknown"
			}
			if batch := nativeBatch(x.Title); batch != "" {
				part.Title = batch
			}
			if len(r.Parts) < 12 && !slices.ContainsFunc(r.Parts, func(p segmentPart) bool { return p.Title == title }) {
				r.Parts = append(r.Parts, part)
			}
			records[x.Key] = r
		}
	}
	for i, x := range rows {
		r := records[x.Key]
		sort.SliceStable(r.Parts, func(i, j int) bool { return r.Parts[i].Points[0].At < r.Parts[j].Points[0].At })
		// Reject splits inferred solely from one orphaned message or summary.
		if len(r.Parts) > 1 {
			r.Parts = slices.DeleteFunc(r.Parts, func(p segmentPart) bool {
				return len(p.Points) < 2 && !(p.Status == "decision" || p.Status == "blocked")
			})
		}
		if len(q.Threads[i].Lines) == 0 {
			r.Parts = nil
		}
		if len(r.Parts) == 0 && len(q.Threads[i].Lines) > 0 {
			if batch := nativeBatch(x.Title); batch != "" {
				l := q.Threads[i].Lines[0]
				r.Parts = []segmentPart{{Title: batch, Status: "unknown", Progress: "同系列分批，单批交付待核实", Points: []segmentPoint{{At: l.At, Role: l.Role, Text: model.Truncate(l.Text, 48)}}}}
			}
		}
		records[x.Key] = r
	}
	return records
}
func (s *Server) attachSegments(ps []workProject, b *boardData, raw map[string]historyRow) {
	v, _ := s.reviewSettings()
	if len(v.Segments) == 0 {
		return
	}
	m := learnPatterns(ps, raw, b)
	for i := range ps {
		p := &ps[i]
		scope := judgeScope(*p)
		if !p.HistoryEnabled || v.Scopes[p.ID] != scope {
			continue
		}
		for j, x := range p.History {
			r := v.Segments[x.Key]
			// A manual card suppresses segmentation suggestions, not evidence dates.
			if c, ok := b.Cards[x.Work]; ok && c.Project == p.ID && r.Stamp == segmentStamp(scope, x) && b.Links[x.Key].Project == "" && b.allowed(x.Key) {
				dated := x
				dated.Parts = r.Parts
				p.History[j].Clock = evidenceClock(dated)
			}
			if r.Stamp != segmentStamp(scope, x) && r.Scope != scope || !segmentEligible(x, b, m) || len(r.Parts) == 0 {
				continue
			}
			if len(r.Parts) > 1 && x.Group != "" && (strings.HasPrefix(x.Group, "batch:") || nativeBatch(x.Title) != "") {
				continue
			}
			p.History[j].Pending = r.Stamp != segmentStamp(scope, x)
			p.History[j].Parts = r.Parts
		}
	}
}
