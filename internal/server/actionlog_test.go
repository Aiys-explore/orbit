package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"orbit/internal/openapp"
)

func readActionLog(t *testing.T, e *testEnv) []map[string]any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(e.dir, "data", "actions.log"))
	if err != nil {
		t.Fatalf("read actions.log: %v", err)
	}
	var rows []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatalf("decode action log %q: %v", line, err)
		}
		rows = append(rows, row)
	}
	return rows
}

func TestOpenSessionWritesActionLog(t *testing.T) {
	e := newTestEnv(t)
	seedSession(e, "zcode", "sess_z")
	e.srv.OpenURL = func(string) error {
		t.Fatal("OpenURL should not be called")
		return nil
	}
	e.srv.FocusApp = func(string) openapp.FocusResult {
		return openapp.FocusResult{OK: true}
	}
	code, out := postOpenSession(t, e, "zcode:sess_z")
	if code != 200 || out["ok"] != true {
		t.Fatalf("open zcode = %d %+v", code, out)
	}

	e.srv.FocusApp = func(string) openapp.FocusResult {
		return openapp.FocusResult{Reason: "Windows 未允许自动切换前台窗口"}
	}
	code, out = postOpenSession(t, e, "zcode:sess_z")
	if code != 200 || out["ok"] != false {
		t.Fatalf("open zcode failure = %d %+v", code, out)
	}

	rows := readActionLog(t, e)
	if len(rows) != 2 {
		t.Fatalf("log rows = %d: %+v", len(rows), rows)
	}
	first := rows[0]
	if first["op"] != "open-session" || first["key"] != "zcode:sess_z" || first["agent"] != "zcode" ||
		first["sessionId"] != "sess_z" || first["action"] != "foreground" || first["ok"] != true {
		t.Fatalf("first log row = %+v", first)
	}
	if ts, _ := first["ts"].(string); ts == "" {
		t.Fatalf("missing ts: %+v", first)
	} else if _, err := time.Parse(time.RFC3339, ts); err != nil {
		t.Fatalf("ts %q: %v", ts, err)
	}
	if _, hasReason := first["reason"]; hasReason {
		t.Fatalf("success row should not have reason: %+v", first)
	}
	second := rows[1]
	if second["ok"] != false || second["reason"] != "Windows 未允许自动切换前台窗口" {
		t.Fatalf("second log row = %+v", second)
	}
}
