package server

import (
	"orbit/internal/config"
	"orbit/internal/insights"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestUsageCacheBoundaries(t *testing.T) {
	var c recentReports
	defer c.clear()
	src := insights.Source{PortablePort: 3425}
	private := src
	private.Reveal = true
	now := time.Date(2026, 12, 31, 23, 59, 50, 0, time.Local)
	sample := func() *usageReading {
		return &usageReading{MeasuredAt: now.UnixMilli(), Report: insights.Report{Gateway: "online", Usage: true, Quota: true, Complete: true, Total: &insights.Totals{}}}
	}
	value := sample()
	c.store(src, "today", 0, value)
	c.store(private, "today", 0, sample())
	if item, _ := c.lookup(src, "today", now.Add(time.Second)); item != value {
		t.Fatal("recent masked response missing or replaced")
	}
	for _, tc := range []struct {
		source insights.Source
		period string
		offset time.Duration
	}{
		{src, "today", 10 * time.Second}, {src, "today", -time.Second}, {private, "today", 0},
		{src, "7d", 0}, {insights.Source{PortablePort: 3000}, "today", 0},
	} {
		if item, _ := c.lookup(tc.source, tc.period, now.Add(tc.offset)); item != nil {
			t.Fatalf("unexpected cache hit %+v", tc)
		}
	}
	now = now.Add(-time.Hour)
	c.store(src, "today", 0, sample())
	if hit, _ := c.lookup(src, "today", now.Add(30*time.Second)); hit != nil {
		t.Fatal("stale cached response")
	}
	incomplete := sample()
	incomplete.Quota = false
	c.store(src, "today", 0, incomplete)
	if item, _ := c.lookup(src, "today", now); item != nil {
		t.Fatal("incomplete data cached")
	}
	c.clear()
	c.store(src, "today", 0, sample())
	if item, _ := c.lookup(src, "today", now); item != nil {
		t.Fatal("obsolete gateway request replaced cache")
	}
}

func TestRefreshIndexWhenRenamed(t *testing.T) {
	env := newTestEnv(t)
	dir := filepath.Join(env.dir, "codex")
	path := filepath.Join(dir, "session_index.jsonl")
	save := func(title string) {
		if err := os.WriteFile(path, []byte(`{"id":"t","thread_name":"`+title+`"}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	save("old")
	cache := &env.srv.titles
	cache.reload(now)
	cache.reload(now.Add(5 * time.Second))
	if !cache.indexedAt.Equal(now) {
		t.Fatal("unchanged index reparsed")
	}
	save("renamed")
	m, _, _ := cache.reload(now.Add(10 * time.Second))
	if m["t"] != "renamed" {
		t.Fatal("rename missed")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m, _, _ = cache.reload(now.Add(15 * time.Second))
	if len(m) != 0 {
		t.Fatal("deleted index kept")
	}
}

func TestUsageUnitSetting(t *testing.T) {
	e := newTestEnv(t)
	for _, step := range []struct {
		input map[string]any
		want  int
	}{
		{map[string]any{"acpCwd": e.dir}, 200},
		{map[string]any{"usageUnit": "cn"}, 200},
		{map[string]any{"usageUnit": "unknown"}, 400},
		{map[string]any{"acpCommand": "demo acp"}, 200},
	} {
		if code, body := e.do(t, "POST", "/api/settings", step.input); code != step.want {
			t.Fatalf("%d %s", code, body)
		}
	}
	if got := config.LoadSettings(); got.UsageUnit != "cn" || got.ACPCwd != e.dir || len(got.ACPCommand) != 2 {
		t.Fatal(got)
	}
}
