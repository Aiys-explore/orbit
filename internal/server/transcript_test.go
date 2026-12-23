package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestCleanTranscriptTextAndNormalize(t *testing.T) {
	if got := cleanTranscriptText("<system-reminder>\nsecret ctx\n</system-reminder>\n\n 真实提问\r\n第二行 "); got != "真实提问\n第二行" {
		t.Fatalf("clean system-reminder = %q", got)
	}
	notice := "<background-task-finished>\nLocal background tasks have finished in this conversation.\n  <task task_id=\"bg_1\" status=\"succeeded\" description=\"x\" ended_at_ms=\"1\"/>\nUse task_output with each task_id to read the results, then report the relevant results to the user as a normal assistant reply in this conversation.\nDo not mention this internal notice unless it is necessary to explain the results.\n</background-task-finished>"
	if got := cleanTranscriptText(notice); got != "" {
		t.Fatalf("clean runtime notice = %q", got)
	}
	if got := cleanTranscriptText("<background-task-finished>"); got != "" {
		t.Fatalf("clean runtime fragment = %q", got)
	}
	if got := cleanTranscriptText("   \n\t "); got != "" {
		t.Fatalf("clean blank = %q", got)
	}

	raw := []transcriptItem{
		{Role: "user", Text: "第一问", At: 1786000000000},
		{Role: "assistant", Text: "答一", At: 1786000001000},
		{Role: "assistant", Text: "答二", At: 1786000002000},
		{Role: "system", Text: "跳过"},
		{Role: "user", Text: "<system-reminder>x</system-reminder>", At: 1},
		{Role: "user", Text: "第二问", At: 1786000003}, // seconds -> ms
		{Role: "assistant", Text: "答三", At: 1786000004000},
	}
	got := normalizeTranscript(raw)
	if len(got) != 4 {
		t.Fatalf("normalized len = %d: %+v", len(got), got)
	}
	if got[0].Role != "user" || got[0].Text != "第一问" || got[0].At != 1786000000000 {
		t.Fatalf("item 0 = %+v", got[0])
	}
	if got[1].Role != "assistant" || got[1].Text != "答一\n\n答二" || got[1].At != 1786000001000 {
		t.Fatalf("item 1 = %+v", got[1])
	}
	if got[2].Role != "user" || got[2].Text != "第二问" || got[2].At != 1786000003000 {
		t.Fatalf("item 2 = %+v", got[2])
	}
	if got[3].Role != "assistant" || got[3].Text != "答三" {
		t.Fatalf("item 3 = %+v", got[3])
	}
}

func TestSliceTranscript(t *testing.T) {
	items := make([]transcriptItem, 5)
	for i := range items {
		items[i] = transcriptItem{Role: "user", Text: "m", At: int64(i + 1)}
	}
	batch, start, total, next, more := sliceTranscript(items, 0, 2)
	if total != 5 || start != 3 || len(batch) != 2 || batch[0].At != 4 || batch[1].At != 5 || next != 2 || !more {
		t.Fatalf("page 0 = start %d total %d next %d more %v batch %+v", start, total, next, more, batch)
	}
	batch, start, _, next, more = sliceTranscript(items, 2, 2)
	if start != 1 || len(batch) != 2 || batch[0].At != 2 || batch[1].At != 3 || next != 4 || !more {
		t.Fatalf("page 1 = start %d next %d more %v batch %+v", start, next, more, batch)
	}
	batch, start, _, next, more = sliceTranscript(items, 4, 2)
	if start != 0 || len(batch) != 1 || batch[0].At != 1 || next != 5 || more {
		t.Fatalf("page 2 = start %d next %d more %v batch %+v", start, next, more, batch)
	}
	batch, _, _, _, more = sliceTranscript(items, 99, 2)
	if len(batch) != 0 || more {
		t.Fatalf("offset past end = %+v more %v", batch, more)
	}
	batch, _, _, _, _ = sliceTranscript(items, -3, 0)
	if len(batch) != 5 {
		t.Fatalf("defaults = %+v", batch)
	}
}

func TestZCodeRowToItem(t *testing.T) {
	userMsg := `{"role":"user","time":{"created":1786066986271}}`
	part := `{"type":"text","text":"真实提问  ","time":{"created":1786066986271}}`
	it, ok := zcodeRowToItem("1786066986271", userMsg, part)
	if !ok || it.Role != "user" || it.Text != "真实提问" || it.At != 1786066986271 {
		t.Fatalf("zcode user = %+v ok=%v", it, ok)
	}
	if _, ok := zcodeRowToItem("1786066986272", `{"role":"user","synthetic":true}`, part); ok {
		t.Fatal("synthetic message should be skipped")
	}
	if _, ok := zcodeRowToItem("1786066986272", userMsg, `{"type":"text","text":"x","synthetic":true}`); ok {
		t.Fatal("synthetic part should be skipped")
	}
	if _, ok := zcodeRowToItem("1786066986272", userMsg, `{"type":"reasoning","text":"想"}`); ok {
		t.Fatal("reasoning part should be skipped")
	}
	if _, ok := zcodeRowToItem("1786066986272", userMsg, `{"type":"text","text":"  <system-reminder>x</system-reminder> "}`); ok {
		t.Fatal("empty cleaned part should be skipped")
	}
	if _, ok := zcodeRowToItem("bad", userMsg, `{bad`); ok {
		t.Fatal("invalid json should be skipped")
	}
	if it, ok := zcodeRowToItem("1786066986", `{"role":"assistant"}`, `{"type":"text","text":"答"}`); !ok || it.At != 1786066986000 {
		t.Fatalf("seconds timestamp = %+v ok=%v", it, ok)
	}
}

func TestParseMiniMaxLine(t *testing.T) {
	userLine := []byte(`{"message_id":"m1","message":{"role":"user","timestamp":1797915792804,"content":[{"type":"text","text":"<system-reminder>\nctx\n</system-reminder>\n\n真实提问"}]}}`)
	it, ok := parseMiniMaxLine(userLine)
	if !ok || it.Role != "user" || it.Text != "真实提问" || it.At != 1797915792804 {
		t.Fatalf("minimax user = %+v ok=%v", it, ok)
	}
	asstLine := []byte(`{"message":{"role":"assistant","timestamp":1797915792838,"content":[{"type":"thinking","text":"想"},{"type":"text","text":"第一段"},{"type":"text","text":"第二段"},{"type":"toolCall","text":""}]}}`)
	it, ok = parseMiniMaxLine(asstLine)
	if !ok || it.Role != "assistant" || it.Text != "第一段\n\n第二段" || it.At != 1797915792838 {
		t.Fatalf("minimax assistant = %+v ok=%v", it, ok)
	}
	if _, ok := parseMiniMaxLine([]byte(`{"message":{"role":"toolResult","content":[{"type":"text","text":"out"}]}}`)); ok {
		t.Fatal("toolResult should be skipped")
	}
	if _, ok := parseMiniMaxLine([]byte(`{"message":{"role":"assistant","content":[{"type":"thinking","text":"想"},{"type":"toolCall","text":""}]}}`)); ok {
		t.Fatal("thinking-only should be skipped")
	}
	if _, ok := parseMiniMaxLine([]byte(`not json`)); ok {
		t.Fatal("invalid line should be skipped")
	}
}

func TestCodexRowToItem(t *testing.T) {
	userJSON := `{"content":[{"type":"text","text":" 真实提问 "}]}`
	it, ok := codexRowToItem("1797492102551", "userMessage", userJSON)
	if !ok || it.Role != "user" || it.Text != "真实提问" || it.At != 1797492102551 {
		t.Fatalf("codex user = %+v ok=%v", it, ok)
	}
	for _, injected := range []string{
		`{"content":[{"type":"text","text":"# Response annotations:\nEach item..."}]}`,
		`{"content":[{"type":"text","text":"\n# Selected text:\n\n## Selection 1"}]}`,
		`{"content":[{"type":"text","text":"<environment_context>\n<cwd>x</cwd>\n</environment_context>"}]}`,
	} {
		if _, ok := codexRowToItem("1", "userMessage", injected); ok {
			t.Fatalf("injected user message should be skipped: %s", injected)
		}
	}
	agentJSON := `{"text":"回答正文","phase":"final_answer"}`
	it, ok = codexRowToItem("1797491918014", "agentMessage", agentJSON)
	if !ok || it.Role != "assistant" || it.Text != "回答正文" || it.At != 1797491918014 {
		t.Fatalf("codex agent = %+v ok=%v", it, ok)
	}
	if _, ok := codexRowToItem("1", "commandExecution", `{"text":"x"}`); ok {
		t.Fatal("other item type should be skipped")
	}
	if _, ok := codexRowToItem("1", "agentMessage", `{"text":"   "}`); ok {
		t.Fatal("blank agent message should be skipped")
	}
}

func TestTranscriptEndpointUnavailableAndErrors(t *testing.T) {
	e := newTestEnv(t)
	code, body := e.do(t, http.MethodPost, "/api/hooks/claude",
		`{"hook_event_name":"UserPromptSubmit","session_id":"c1","prompt":"你好"}`)
	if code != http.StatusOK {
		t.Fatalf("claude prompt hook = %d %s", code, body)
	}
	code, raw := e.do(t, http.MethodGet, "/api/sessions/transcript?sessionKey=claude:c1", nil)
	if code != http.StatusOK {
		t.Fatalf("transcript unavailable = %d %s", code, raw)
	}
	var out struct {
		SessionKey string           `json:"sessionKey"`
		Available  bool             `json:"available"`
		Source     string           `json:"source"`
		Reason     string           `json:"reason"`
		Total      int              `json:"total"`
		Items      []transcriptItem `json:"items"`
		HasMore    bool             `json:"hasMore"`
		NextOffset int              `json:"nextOffset"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode unavailable: %v (%s)", err, raw)
	}
	if out.SessionKey != "claude:c1" || out.Available || !strings.Contains(out.Reason, "Claude Code 暂不支持读取本地完整对话") || out.Total != 0 || out.Items == nil || len(out.Items) != 0 || out.HasMore || out.NextOffset != 0 {
		t.Fatalf("unavailable out = %+v (%s)", out, raw)
	}

	if code, _ := e.do(t, http.MethodGet, "/api/sessions/transcript", nil); code != http.StatusBadRequest {
		t.Fatalf("missing sessionKey = %d, want 400", code)
	}
	if code, _ := e.do(t, http.MethodGet, "/api/sessions/transcript?sessionKey=codex:nope", nil); code != http.StatusNotFound {
		t.Fatalf("unknown session = %d, want 404", code)
	}
	req, _ := http.NewRequest(http.MethodGet, e.ts.URL+"/api/sessions/transcript?sessionKey=claude:c1", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-token transcript = %d, want 401", resp.StatusCode)
	}
}
