package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orbit/internal/model"
)

func TestCodexTitlesFromSessionIndex(t *testing.T) {
	e := newTestEnv(t)
	codexDir := filepath.Join(e.dir, "codex")
	if err := os.MkdirAll(codexDir, 0o755); err != nil {
		t.Fatal(err)
	}
	index := strings.Join([]string{
		`{"id":"01a26304-53ed-7e92-a1e7-51dfd348d5f8","thread_name":"核对 Prehnite Cash Report 账户记录"}`,
		`{"id":"thread-rename","thread_name":"第一次标题"}`,
		`{"id":"thread-rename","thread_name":"MapleHarbor"}`,
		`{"id":"","thread_name":"空 id 忽略"}`,
		`{"id":"empty-name","thread_name":"   "}`,
		`not json`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(codexDir, "session_index.jsonl"), []byte(index), 0o600); err != nil {
		t.Fatal(err)
	}

	seedSession(e, "codex", "01a26304-53ed-7e92-a1e7-51dfd348d5f8")
	seedSession(e, "codex", "thread-rename")
	e.st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "keep-title", Prompt: "原始标题\n第二行"})
	e.st.ApplyHookEvent(model.HookEvent{Agent: "codex", Name: "UserPromptSubmit", SessionID: "empty-name", Prompt: "回退标题"})
	seedSession(e, "zcode", "01a26304-53ed-7e92-a1e7-51dfd348d5f8")

	snap := e.state(t)
	titles := map[string]string{}
	appTitles := map[string]string{}
	for _, s := range snap.Sessions {
		titles[s.Key] = s.Title
		appTitles[s.Key] = s.AppTitle
	}
	if got := titles["codex:01a26304-53ed-7e92-a1e7-51dfd348d5f8"]; got != "核对 Prehnite Cash Report 账户记录" {
		t.Fatalf("indexed codex title = %q", got)
	}
	if got := appTitles["codex:01a26304-53ed-7e92-a1e7-51dfd348d5f8"]; got != "核对 Prehnite Cash Report 账户记录" {
		t.Fatalf("indexed codex appTitle = %q", got)
	}
	if got := titles["codex:thread-rename"]; got != "MapleHarbor" {
		t.Fatalf("renamed codex title = %q", got)
	}
	if got := appTitles["codex:thread-rename"]; got != "MapleHarbor" {
		t.Fatalf("renamed codex appTitle = %q", got)
	}
	if got := titles["codex:keep-title"]; got != "原始标题" {
		t.Fatalf("fallback title = %q", got)
	}
	if got := appTitles["codex:keep-title"]; got != "" {
		t.Fatalf("prompt fallback should not set appTitle: %q", got)
	}
	if got := titles["codex:empty-name"]; got != "回退标题" {
		t.Fatalf("blank index name fallback = %q", got)
	}
	if got := appTitles["codex:empty-name"]; got != "" {
		t.Fatalf("blank index name should not set appTitle: %q", got)
	}
	if got := titles["zcode:01a26304-53ed-7e92-a1e7-51dfd348d5f8"]; got != "" {
		t.Fatalf("zcode title should not use codex index: %q", got)
	}
}
