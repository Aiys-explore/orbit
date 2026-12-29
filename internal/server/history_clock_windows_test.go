package server

import "testing"

func TestHistoryClockBySessionAndTurn(t *testing.T) {
	requireSQLite(t)
	t.Setenv("MINIMAX_DATA_DIR", t.TempDir())
	createSQLiteDB(t, minimaxStateDBPath(), `create table local_runtime_message_rows(session_id,turn_id,role,created_at_ms);
 insert into local_runtime_message_rows values ('sample01','turn1','assistant',104),('sample01','turn1','assistant',106),
 ('sample02','turn1','assistant',12),('sample01','turn2','assistant',35);`)
	h := historyRow{Agent: "minimax-code", Key: "minimax-code:sample01", historyEntry: historyEntry{At: 999, Status: "decision"}, Parts: []segmentPart{
		{Status: "decision", Points: []segmentPoint{{At: 106, Role: "assistant"}, {At: 999, Role: "assistant"}}},
		{Status: "done", Points: []segmentPoint{{At: 200, Role: "assistant"}}}}}
	other := h
	other.Key = "minimax-code:sample02"
	codex := h
	codex.Agent = "codex"
	ps := []workProject{{History: []historyRow{h, other, codex, {}}}}
	attachHistoryClocks(ps)
	a := ps[0].History
	if a[0].Clock == nil || a[0].Clock.Start != 104 || a[0].Clock.At != 106 || a[0].At != 999 || a[1].Clock.Start != 0 || a[2].Clock.Start != 0 || a[3].Clock != nil {
		t.Fatal(a)
	}
}
