package server

import (
	"orbit/internal/openapp"
	"os"
	"path/filepath"
	"testing"
)

func TestMiniMaxLiveJump(t *testing.T) {
	id := os.Getenv("ORBIT_TEST_MINIMAX_TARGET")
	if id == "" {
		t.Skip("manual, switches desktop conversation")
	}
	title := uniqueMiniTitle(id, minimaxSessionTitles())
	if title == "" {
		t.Fatal("missing or ambiguous title")
	}
	t.Setenv("ORBIT_DATA_DIR", filepath.Join(t.TempDir(), "data"))
	s := &Server{MiniJump: func(target miniJumpTarget) bool {
		code := runMiniJump(target, miniJumpScript)
		t.Logf("UI Automation exit code = %d", code)
		return code == 0
	}, FocusApp: openapp.FocusAgent}
	res := s.OpenSessionByID("minimax-code", id)
	if !res.OK || res.Action != "sidebar" {
		t.Fatalf("not verified, action=%s %s", res.Action, res.Reason)
	}
}

func TestMiniJumpResolvesProjectAndGuardsAmbiguity(t *testing.T) {
	requireSQLite(t)
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	t.Setenv("MINIMAX_DATA_DIR", t.TempDir())
	createSQLiteDB(t, minimaxStateDBPath(), `
CREATE TABLE local_runtime_projects(project_id,display_name);
CREATE TABLE local_runtime_sessions(session_id,title,workspace_dir,project_id,archived,visibility,session_kind);
INSERT INTO local_runtime_projects VALUES (1,'测试组'),(2,'另一组');
INSERT INTO local_runtime_sessions VALUES
 ('a','模拟历史 A [5] $','C:\demo',1,0,'visible','conversation'),
 ('b','相同 Title','C:\demo',1,0,'visible','conversation'),
 ('c',' 相同 title ','D:\other',2,0,'visible','conversation'),
 ('d','已归档','C:\demo',1,1,'visible','conversation'),
 ('e','隐藏','C:\demo',1,0,'hidden','conversation'),
 ('f','子任务','C:\demo',1,0,'visible','child');
`)
	calls := 0
	confirm := false
	s := &Server{FocusApp: func(string) openapp.FocusResult { return openapp.FocusResult{OK: true} }, MiniJump: func(got miniJumpTarget) bool {
		calls++
		if got.Title != "模拟历史 A [5] $" || got.Directory != "C:\\demo" || got.Project != "测试组" {
			t.Fatalf("target: %+v", got)
		}
		return confirm
	}}
	for _, id := range []string{"b", "c", "d", "e", "f", "missing"} {
		if res := s.OpenSessionByID("minimax-code", id); res.Action != "foreground" || res.Reason == "" || calls != 0 {
			t.Fatalf("unsafe jump: %s", id)
		}
	}
	if res := s.OpenSessionByID("minimax-code", "a"); res.Action != "foreground" || res.Reason == "" || calls != 1 {
		t.Fatal("unconfirmed jump reported as verified")
	}
	confirm = true
	if res := s.OpenSessionByID("minimax-code", "a"); res.Action != "sidebar" || res.Reason != "" || calls != 2 {
		t.Fatal("expected verified jump")
	}
}

func TestMiniJumpLegacyTitles(t *testing.T) {
	requireSQLite(t)
	t.Setenv("MINIMAX_DATA_DIR", t.TempDir())
	createSQLiteDB(t, minimaxStateDBPath(), "CREATE TABLE local_runtime_sessions(session_id,title); INSERT INTO local_runtime_sessions VALUES ('a','旧版会话');")
	if got := miniTarget("a"); got != (miniJumpTarget{Title: "旧版会话"}) {
		t.Fatalf("unexpected legacy target %+v", got)
	}
}
