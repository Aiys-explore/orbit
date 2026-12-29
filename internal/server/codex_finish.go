package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"orbit/internal/model"
)

var codexUUID = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-7[a-f0-9]{3}-[a-f0-9]{4}-[a-f0-9]{12}$`)

type codexEnd struct {
	status model.Status
	at     int64
}
type codexFile struct {
	path                   string
	checked                time.Time
	size, modified, hookAt int64
	end                    codexEnd
}

// Codex names its per-session rollout using the UUIDv7 creation date.
// Restrict lookup to the known session and neighboring calendar days.
func codexRollout(home, id string) string {
	if home == "" || !codexUUID.MatchString(id) {
		return ""
	}
	ms, err := strconv.ParseInt(id[:8]+id[9:13], 16, 64)
	if err != nil {
		return ""
	}
	t := time.UnixMilli(ms)
	for _, delta := range []int{0, -1, 1} {
		dir := filepath.Join(home, "sessions", t.AddDate(0, 0, delta).Format("2006/01/02"))
		entries, _ := os.ReadDir(dir)
		for _, ent := range entries {
			if ent.Type().IsRegular() && strings.HasPrefix(ent.Name(), "rollout-") && strings.HasSuffix(ent.Name(), "-"+id+".jsonl") {
				return filepath.Join(dir, ent.Name())
			}
		}
	}
	return ""
}

const codexTailLimit = 512 << 10

// Only read metadata. A missing or partial record is never completion.
func codexTerminalTail(b []byte, sess model.Session) codexEnd {
	var end codexEnd
	if len(b) == 0 || b[len(b)-1] != '\n' {
		return end
	}
	for line := range bytes.Lines(b) {
		if !bytes.Contains(line, []byte(`"event_msg"`)) {
			continue
		}
		var msg struct {
			Type      string
			Timestamp time.Time
			Payload   struct {
				Type  string
				Turn  string `json:"turn_id"`
				Root  string `json:"root_turn_id"`
				Error json.RawMessage
			}
		}
		if json.Unmarshal(line, &msg) != nil {
			return codexEnd{}
		}
		p := msg.Payload
		if msg.Type != "event_msg" || p.Root != "" && p.Root != p.Turn {
			continue
		}
		switch p.Type {
		case "task_started", "user_message", "turn_started":
			end = codexEnd{}
		case "task_complete", "turn_aborted":
			end = codexEnd{}
			at := msg.Timestamp.UnixMilli()
			if p.Turn == "" || sess.CodexTurnID != "" && sess.CodexTurnID != p.Turn || at <= sess.LastEventAt {
				continue
			}
			end = codexEnd{at: at, status: model.StatusDone}
			if p.Type == "turn_aborted" {
				end.status = model.StatusIdle
			} else if len(p.Error) > 0 && string(p.Error) != "null" {
				end.status = model.StatusError
			}
		}
	}
	return end
}

func readCodexEnd(path string, size int64, sess model.Session) codexEnd {
	f, err := os.Open(path)
	if err != nil {
		return codexEnd{}
	}
	defer f.Close()
	first, err := bufio.NewReader(io.LimitReader(f, 256<<10)).ReadBytes('\n')
	var meta struct {
		Type    string
		Payload struct{ ID string }
	}
	if err != nil || json.Unmarshal(first, &meta) != nil || meta.Type != "session_meta" || meta.Payload.ID != sess.SessionID {
		return codexEnd{}
	}
	n := min(int64(codexTailLimit), size)
	buf := make([]byte, n)
	if _, err = f.ReadAt(buf, size-n); err != nil {
		return codexEnd{}
	}
	if n < size {
		_, buf, _ = bytes.Cut(buf, []byte{'\n'})
	}
	return codexTerminalTail(buf, sess)
}

// Checking the file off the rendering and HTTP threads keeps an inaccessible
// or busy rollout from blocking the capsule. Time alone cannot end a turn.
func (s *Server) WatchCodexCompletions(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	cache := map[string]codexFile{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			next := map[string]codexFile{}
			for _, x := range s.Store.Sessions() {
				if ctx.Err() != nil {
					return
				}
				if x.Agent != "codex" || x.Source != "hook" || x.Status != model.StatusWorking || x.LastEvent == "Stop" || x.ExternalWait || x.ACPManaged || x.LastEventAt == 0 {
					continue
				}
				entry := cache[x.Key]
				if entry.path == "" && now.Sub(entry.checked) > 20*time.Second {
					entry.path = codexRollout(codexHomeDir(), x.SessionID)
					entry.checked = now
				}
				if entry.path != "" {
					st, err := os.Lstat(entry.path)
					if err != nil || !st.Mode().IsRegular() {
						entry = codexFile{checked: now}
					} else if st.ModTime().Before(now.Add(-time.Second)) {
						if entry.size != st.Size() || entry.modified != st.ModTime().UnixNano() || entry.hookAt != x.LastEventAt {
							entry.size, entry.modified, entry.hookAt = st.Size(), st.ModTime().UnixNano(), x.LastEventAt
							entry.end = readCodexEnd(entry.path, entry.size, x)
						}
						if entry.end.at > 0 && entry.end.at <= now.Add(-2*time.Second).UnixMilli() {
							if latest, e := os.Lstat(entry.path); e == nil && os.SameFile(st, latest) && latest.Size() == entry.size && latest.ModTime().UnixNano() == entry.modified {
								if s.Store.FinishCodexTurn(x, entry.end.at, entry.end.status) {
									continue
								}
							}
						}
					}
				}
				next[x.Key] = entry
			}
			cache = next
		}
	}
}
