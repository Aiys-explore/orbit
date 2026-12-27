package hud

import (
	"strings"
	"testing"
	"time"
)

// Advance the data clock only. No sleeping or changes to the Windows clock.
func TestGlanceAcrossTwoMidnights(t *testing.T) {
	start := time.Date(2026, 12, 31, 23, 59, 45, 0, time.Local)
	var g GlanceStore
	used := 85.0
	calls := int64(5)
	sample := GlanceSample{TodayAt: start.UnixMilli(), Calls: &calls, ReadAt: start.UnixMilli(), Used: &used}
	for i := 0; i <= 2881; i++ {
		now := start.Add(time.Duration(i) * 30 * time.Second)
		if !g.Publish(sample, now) {
			t.Fatal(i)
		}
		current := g.Read(now)
		if (current.Level == 1) != (i < 2880) {
			t.Fatalf("quota at %d: %+v", i, current)
		}
		if strings.Contains(current.Primary, "今日") != (i == 0) {
			t.Fatalf("daily totals at %d: %+v", i, current)
		}
	}
	// A heartbeat cannot extend the lifetime of today's totals either.
	now := start.Add(25 * time.Hour)
	sample.TodayAt = now.UnixMilli()
	for i := 0; i < 5; i++ {
		at := now.Add(time.Duration(i) * 30 * time.Second)
		g.Publish(sample, at)
		if (g.Read(at).Primary != "") != (i < 3) {
			t.Fatal(i)
		}
	}
}
