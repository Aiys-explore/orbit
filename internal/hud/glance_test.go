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

func TestGlanceUnitSwitch(t *testing.T) {
	now := time.Now()
	in, out, cost := int64(1234500000), int64(500000), 12500.0
	var store GlanceStore
	if !store.Publish(GlanceSample{TodayAt: now.UnixMilli(), Input: &in, Output: &out, Cost: &cost}, now) {
		t.Fatal("rejected sample")
	}
	for _, tc := range []struct{ mode, want string }{{"cn", "今日 12.35亿 Token · 约 $1.25万"}, {"intl", "今日 1.24B Token · 约 $12.5K"}, {"plain", "今日 1235000000 Token · 约 $12500.00"}} {
		store.SetUnit(tc.mode)
		if g := store.Read(now); g.Primary != tc.want {
			t.Fatal(tc.mode, g.Primary)
		}
	}
	if formatCount(999999, "intl") != "1M" || formatCount(9999, "cn") != "9999" || formatCount(99999999, "cn") != "1亿" {
		t.Fatal("threshold")
	}
}
