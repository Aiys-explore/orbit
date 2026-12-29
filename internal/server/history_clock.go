package server

import (
	"strconv"
	"strings"
)

// At is the provider's session index clock. Never use it as a reply time
// or change it in place: import and review fingerprints depend on it.
type historyClock struct {
	At    int64
	Role  string
	Start int64 `json:",omitempty"`
}

func evidenceClock(h historyRow) *historyClock {
	var latest, same segmentPoint
	for _, part := range h.Parts {
		for _, p := range part.Points {
			// Older segment records substituted the session timestamp for missing dates.
			if p.At <= 0 || p.At == h.At || (p.Role != "user" && p.Role != "assistant") {
				continue
			}
			if p.At > latest.At {
				latest = p
			}
			if h.Status != "" && h.Status != "unknown" && part.Status == h.Status && p.At > same.At {
				same = p
			}
		}
	}
	if same.At > 0 {
		latest = same
	}
	if latest.At == 0 {
		return nil
	}
	return &historyClock{At: latest.At, Role: latest.Role}
}

// Resolve only the selected evidence timestamps, without fetching message bodies.
// Each lookup is scoped by session as turn IDs need not be globally unique.
func attachHistoryClocks(ps []workProject) {
	var rows []*historyClock
	var values []string
	flush := func() {
		if len(rows) == 0 {
			return
		}
		defer func() { rows = nil; values = nil }()
		q := `WITH wanted(n,sid,ts) AS (VALUES ` + strings.Join(values, ",") + `),
    matched AS (
     SELECT w.n,w.sid,w.ts,min(m.turn_id) AS tid
     FROM wanted w JOIN local_runtime_message_rows m ON m.session_id=w.sid AND m.created_at_ms=w.ts
     WHERE m.role='assistant' AND m.turn_id<>''
     GROUP BY w.n,w.sid,w.ts HAVING count(distinct m.turn_id)=1
    )
    SELECT x.n,min(a.created_at_ms) FROM matched x JOIN local_runtime_message_rows a
    ON a.session_id=x.sid AND a.turn_id=x.tid
    WHERE a.role='assistant' AND a.created_at_ms>0 AND a.created_at_ms<=x.ts GROUP BY x.n`
		data, err := sqliteRows(minimaxStateDBPath(), q, 2)
		if err != nil {
			return
		}
		for _, r := range data {
			i, e := strconv.Atoi(r[0])
			at, err := strconv.ParseInt(r[1], 10, 64)
			if e == nil && err == nil && i >= 0 && i < len(rows) && at > 0 && at < rows[i].At {
				rows[i].Start = at
			}
		}
	}
	for _, p := range ps {
		for i := range p.History {
			h := &p.History[i]
			if h.Clock == nil {
				h.Clock = evidenceClock(*h)
			}
			if h.Clock == nil || h.Clock.Role != "assistant" || h.Agent != "minimax-code" {
				continue
			}
			id, ok := strings.CutPrefix(h.Key, "minimax-code:")
			if !ok || !historyID.MatchString(id) {
				continue
			}
			values = append(values, "("+strconv.Itoa(len(rows))+","+sqlQuote(id)+","+strconv.FormatInt(h.Clock.At, 10)+")")
			rows = append(rows, h.Clock)
			if len(rows) == 100 {
				flush()
			}
		}
	}
	flush()
}
