//go:build windows

package server

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"unsafe"

	"orbit/internal/model"
)

func requireSQLite(t *testing.T) {
	t.Helper()
	if err := sqlite3DLL.Load(); err != nil {
		t.Skipf("winsqlite3.dll unavailable: %v", err)
	}
}

func createSQLiteDB(t *testing.T, dbPath, sqlText string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	pathPtr, err := syscall.BytePtrFromString(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	var db uintptr
	rc, _, _ := sqlite3OpenV2.Call(
		uintptr(unsafe.Pointer(pathPtr)),
		uintptr(unsafe.Pointer(&db)),
		0x00000002|0x00000004|sqliteOpenNoMutex,
		0,
	)
	if int(rc) != 0 {
		t.Fatalf("open test sqlite: %s", sqliteErrorText(db, int(rc)))
	}
	defer func() { _, _, _ = sqlite3Close.Call(db) }()
	sqlPtr, err := syscall.BytePtrFromString(sqlText)
	if err != nil {
		t.Fatal(err)
	}
	execProc := sqlite3DLL.NewProc("sqlite3_exec")
	rc, _, _ = execProc.Call(db, uintptr(unsafe.Pointer(sqlPtr)), 0, 0, 0)
	if int(rc) != 0 {
		t.Fatalf("exec test sqlite: %s", sqliteErrorText(db, int(rc)))
	}
}

func TestAppTitlesFromZCodeAndMiniMaxDB(t *testing.T) {
	requireSQLite(t)
	e := newTestEnv(t)

	zcodeDB := filepath.Join(e.dir, "v2", "tasks-index.sqlite")
	if zcodeDB != zcodeTasksDBPath() {
		t.Fatalf("zcode db path = %q, want %q", zcodeTasksDBPath(), zcodeDB)
	}
	createSQLiteDB(t, zcodeDB, `
CREATE TABLE tasks (
  workspace_key TEXT,
  task_id TEXT,
  title TEXT,
  cli_title TEXT,
  title_overridden INTEGER
);
INSERT INTO tasks VALUES ('w1','sess_override','用户改名后的标题','自动生成的 cli 标题',1);
INSERT INTO tasks VALUES ('w1','sess_cli','task title 字段','CLI 显示标题',0);
INSERT INTO tasks VALUES ('w1','sess_empty','','',0);
INSERT INTO tasks VALUES ('w1','sess_override_blank','   ',NULL,1);
`)

	minimaxDB := filepath.Join(e.dir, "minimax", "v2", "sqlite", "runtime-state.sqlite")
	if minimaxDB != minimaxStateDBPath() {
		t.Fatalf("minimax db path = %q, want %q", minimaxStateDBPath(), minimaxDB)
	}
	createSQLiteDB(t, minimaxDB, `
CREATE TABLE local_runtime_sessions (session_id TEXT, title TEXT);
INSERT INTO local_runtime_sessions VALUES ('mvs_one','MiniMax 应用标题');
INSERT INTO local_runtime_sessions VALUES ('mvs_blank','   ');
`)

	seeds := []struct{ agent, sid, prompt string }{
		{"zcode", "sess_override", "hook 覆盖"},
		{"zcode", "sess_cli", "hook CLI"},
		{"zcode", "sess_empty", "hook 空标题"},
		{"zcode", "sess_override_blank", "hook 空白标题"},
		{"zcode", "sess_absent", "hook 不在库中"},
		{"minimax-code", "mvs_one", "hook MiniMax"},
		{"minimax-code", "mvs_blank", "hook 空白"},
		{"minimax-code", "mvs_absent", "hook MiniMax 缺失"},
	}
	for _, s := range seeds {
		seedSession(e, s.agent, s.sid)
		e.st.ApplyHookEvent(model.HookEvent{
			Agent: s.agent, Name: "UserPromptSubmit", SessionID: s.sid, Prompt: s.prompt,
		})
	}

	titles := map[string]string{}
	appTitles := map[string]string{}
	for _, sess := range e.state(t).Sessions {
		titles[sess.Key] = sess.Title
		appTitles[sess.Key] = sess.AppTitle
	}
	want := map[string]string{
		"zcode:sess_override":       "用户改名后的标题",
		"zcode:sess_cli":            "CLI 显示标题",
		"zcode:sess_empty":          "hook 空标题",
		"zcode:sess_override_blank": "hook 空白标题",
		"zcode:sess_absent":         "hook 不在库中",
		"minimax-code:mvs_one":      "MiniMax 应用标题",
		"minimax-code:mvs_blank":    "hook 空白",
		"minimax-code:mvs_absent":   "hook MiniMax 缺失",
	}
	for key, name := range want {
		if got := titles[key]; got != name {
			t.Errorf("%s title = %q, want %q", key, got, name)
		}
	}
	for key, name := range map[string]string{
		"zcode:sess_override":  "用户改名后的标题",
		"zcode:sess_cli":       "CLI 显示标题",
		"minimax-code:mvs_one": "MiniMax 应用标题",
	} {
		if got := appTitles[key]; got != name {
			t.Errorf("%s appTitle = %q, want %q", key, got, name)
		}
	}
	for _, key := range []string{"zcode:sess_empty", "zcode:sess_absent", "minimax-code:mvs_blank", "minimax-code:mvs_absent"} {
		if got := appTitles[key]; got != "" {
			t.Errorf("%s appTitle = %q, want empty for prompt-derived title", key, got)
		}
	}

	listed := map[string]string{}
	res := e.srv.agentListSessions(agentCallerPayload{})
	rows, _ := res["sessions"].([]map[string]any)
	for _, row := range rows {
		client, _ := row["client"].(string)
		id, _ := row["sessionId"].(string)
		if id == "" {
			id, _ = row["id"].(string)
		}
		title, _ := row["title"].(string)
		listed[client+":"+id] = title
	}
	if got := listed["zcode:sess_override"]; got != "用户改名后的标题" {
		t.Errorf("list_sessions zcode title = %q", got)
	}
	if got := listed["minimax-code:mvs_one"]; got != "MiniMax 应用标题" {
		t.Errorf("list_sessions minimax title = %q", got)
	}
}
