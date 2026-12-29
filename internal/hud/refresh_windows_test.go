package hud

import (
	"fmt"
	"orbit/internal/model"
	"testing"
	"time"
)

func TestUnchangedSnapshotAndWake(t *testing.T) {
	changes := make(chan struct{}, 1)
	calls, glances := 0, 0
	h := hudWindow{opts: Options{Changes: changes, Snapshot: func() model.Snapshot { calls++; return model.Snapshot{} }, Usage: func(time.Time) Glance { glances++; return Glance{} }}}
	start := time.Now()
	h.pollSnapshot(start)
	h.pollSnapshot(start.Add(100 * time.Millisecond))
	if calls != 1 || glances != 2 {
		t.Fatal("unchanged snapshot rebuilt or usage frozen")
	}
	changes <- struct{}{}
	h.pollSnapshot(start.Add(200 * time.Millisecond))
	if calls != 2 {
		t.Fatal("ignored change")
	}
	h.pollSnapshot(start.Add(1200 * time.Millisecond))
	if calls != 3 {
		t.Fatal("external refresh missed")
	}
	h.opts.Changes = nil
	h.pollSnapshot(start.Add(1300 * time.Millisecond))
	if calls != 4 {
		t.Fatal("legacy callback")
	}
}

func BenchmarkStableDesktop(b *testing.B) {
	for _, changed := range []bool{false, true} {
		label := "poll"
		if changed {
			label = "notified"
		}
		b.Run(label, func(b *testing.B) {
			snap := model.Snapshot{Clients: []model.ClientInfo{{Agent: "codex", Installed: true}}}
			for i := 0; i < 90; i++ {
				snap.Sessions = append(snap.Sessions, model.Session{Agent: "codex", Key: fmt.Sprint(i), Status: model.StatusIdle})
			}
			h := hudWindow{opts: Options{Snapshot: func() model.Snapshot {
				out := snap
				out.Sessions = append([]model.Session{}, snap.Sessions...)
				return out
			}}}
			if changed {
				h.opts.Changes = make(chan struct{}, 1)
			}
			start := time.Now()
			h.pollSnapshot(start)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				h.pollSnapshot(start.Add(time.Duration(i+1) * 100 * time.Millisecond))
			}
		})
	}
}
