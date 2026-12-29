package server

import (
	"net/http/httptest"
	"orbit/internal/model"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNativeArchiveSync(t *testing.T) {
	requireSQLite(t)
	s, dir, _ := workFixture(t)
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	t.Setenv("MINIMAX_DATA_DIR", home)
	p := workResult(t, s).Projects[0]
	h := &s.history
	entries := map[string]historyEntry{}
	h.profiles = map[string]historyProfile{p.ID: {Scope: judgeScope(p), Enabled: true, Entries: entries}}
	db := filepath.Join(home, "state_5.sqlite")
	mini := minimaxStateDBPath()
	cwd := strings.ReplaceAll(dir, "'", "''")
	createSQLiteDB(t, db, "create table threads(id,cwd,title,name,updated_at_ms,updated_at,source,archived); insert into threads values ('archive-c','"+cwd+"','test','',16,0,'cli',0);")
	createSQLiteDB(t, mini, "create table local_runtime_projects(project_id,display_name);create table local_runtime_sessions(session_id,workspace_dir,title,updated_at_ms,project_id,archived,visibility,session_kind);insert into local_runtime_sessions values('archive-m','"+cwd+"','test',16,1,0,'visible','conversation');")
	for _, agent := range []string{"codex", "minimax-code"} {
		k, _ := s.Store.ApplyHookEvent(model.HookEvent{Agent: agent, SessionID: "archive-" + agent[:1], Name: "UserPromptSubmit", Prompt: "test", CWD: dir})
		entries[k] = historyEntry{Title: "delivery", Status: "done", Goal: "delivery", Group: "shared", At: 16}
	}
	syncNow := func() {
		r := httptest.NewRequest("POST", "/api/session-sync", nil)
		r.Header.Set("X-Orbit-Token", s.Token)
		w := httptest.NewRecorder()
		s.syncSessions(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
	}
	check := func(want int) {
		syncNow()
		snap := workResult(t, s)
		if len(snap.Archived) != want || len(snap.Projects[0].History) != 2 {
			t.Fatal("retention", len(snap.Archived), len(snap.Projects[0].History))
		}
		for _, row := range snap.Projects[0].History {
			if row.Status != "done" {
				t.Fatal(row.Status)
			}
		}
		live := model.Snapshot{Sessions: s.Store.Sessions()}
		s.filterArchived(&live)
		if len(live.Sessions) != 2-want || len(s.Store.Sessions()) != 2 {
			t.Fatal("hook fallback")
		}
		rows, _ := s.nativeRows(snap.Projects)
		if len(rows) != 2-want {
			t.Fatal("library", len(rows))
		}
	}
	check(0)
	createSQLiteDB(t, db, "update threads set archived=1;")
	check(1)
	createSQLiteDB(t, mini, "update local_runtime_sessions set archived=1;")
	check(2)
	h.retained = nil
	check(2)
	if err := os.Rename(mini, mini+".offline"); err != nil {
		t.Fatal(err)
	}
	check(2)
	if err := os.Rename(mini+".offline", mini); err != nil {
		t.Fatal(err)
	}
	createSQLiteDB(t, db, "update threads set archived=0;")
	createSQLiteDB(t, mini, "update local_runtime_sessions set archived=0;")
	check(0)
}
