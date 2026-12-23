//go:build windows

package server

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTranscriptEndpointReadsMiniMaxFixture(t *testing.T) {
	e := newTestEnv(t)
	code, body := e.do(t, http.MethodPost, "/api/hooks/minimax-code",
		`{"hook_event_name":"UserPromptSubmit","session_id":"mm1","prompt":"第一问"}`)
	if code != http.StatusOK {
		t.Fatalf("minimax prompt hook = %d %s", code, body)
	}
	enc := base64.RawURLEncoding.EncodeToString([]byte("mm1"))
	dir := filepath.Join(e.dir, "minimax", "v2", "sessions", "2026", "12", "22", "05-00-00-session_"+enc)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	notice := `<background-task-finished>
Local background tasks have finished in this conversation.
  <task task_id="bg_1" status="succeeded" description="x" ended_at_ms="1"/>
Use task_output with each task_id to read the results, then report the relevant results to the user as a normal assistant reply in this conversation.
Do not mention this internal notice unless it is necessary to explain the results.
</background-task-finished>`
	lines := []string{
		`{"message":{"role":"user","timestamp":1797915792804,"content":[{"type":"text","text":"<system-reminder>\nctx\n</system-reminder>\n\n第一问"}]}}`,
		`{"message":{"role":"assistant","timestamp":1797915792838,"content":[{"type":"thinking","text":"想"},{"type":"text","text":"第一答"},{"type":"toolCall","text":""}]}}`,
		`{"message":{"role":"toolResult","timestamp":1797915798762,"content":[{"type":"text","text":"工具输出"}]}}`,
		`{"message":{"role":"assistant","timestamp":1797915799777,"content":[{"type":"thinking","text":"再想"}]}}`,
		`{"message":{"role":"assistant","timestamp":1797915800000,"content":[{"type":"text","text":"补充"}]}}`,
		`{"message":{"role":"user","timestamp":1797915800001,"content":[{"type":"text","text":` + mustJSONString(t, notice) + `}]}}`,
		`{"message":{"role":"user","timestamp":1797915800002,"content":[{"type":"text","text":"<system-reminder>only</system-reminder>"}]}}`,
		`{"message":{"role":"user","timestamp":1797915800003,"content":[{"type":"text","text":"第二问"}]}}`,
		`{"message":{"role":"assistant","timestamp":1797915800004,"content":[{"type":"text","text":"第二答"}]}}`,
	}
	if err := os.WriteFile(filepath.Join(dir, "messages.jsonl"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	type apiOut struct {
		SessionKey string           `json:"sessionKey"`
		Available  bool             `json:"available"`
		Source     string           `json:"source"`
		Reason     string           `json:"reason"`
		Total      int              `json:"total"`
		Items      []transcriptItem `json:"items"`
		HasMore    bool             `json:"hasMore"`
		NextOffset int              `json:"nextOffset"`
	}
	get := func(query string) apiOut {
		t.Helper()
		code, raw := e.do(t, http.MethodGet, "/api/sessions/transcript?sessionKey=minimax-code:mm1"+query, nil)
		if code != http.StatusOK {
			t.Fatalf("transcript %s = %d %s", query, code, raw)
		}
		var out apiOut
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode transcript: %v (%s)", err, raw)
		}
		return out
	}

	first := get("&offset=0&limit=2")
	if !first.Available || first.Source != "minimax-code" || first.Total != 4 || len(first.Items) != 2 || !first.HasMore || first.NextOffset != 2 {
		t.Fatalf("page 0 = %+v", first)
	}
	if first.Items[0].I != 2 || first.Items[0].Role != "user" || first.Items[0].Text != "第二问" || first.Items[1].I != 3 || first.Items[1].Role != "assistant" || first.Items[1].Text != "第二答" {
		t.Fatalf("page 0 items = %+v", first.Items)
	}
	second := get("&offset=2&limit=2")
	if !second.Available || second.Total != 4 || len(second.Items) != 2 || second.HasMore || second.NextOffset != 4 {
		t.Fatalf("page 1 = %+v", second)
	}
	if second.Items[0].I != 0 || second.Items[0].Role != "user" || second.Items[0].Text != "第一问" ||
		second.Items[1].I != 1 || second.Items[1].Role != "assistant" || second.Items[1].Text != "第一答\n\n补充" {
		t.Fatalf("page 1 items = %+v", second.Items)
	}
	all := get("")
	if all.Total != 4 || len(all.Items) != 4 || all.HasMore || all.NextOffset != 4 {
		t.Fatalf("default page = %+v", all)
	}
}

func mustJSONString(t *testing.T, s string) string {
	t.Helper()
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
