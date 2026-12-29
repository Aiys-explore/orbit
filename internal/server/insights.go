package server

import (
	"encoding/json"
	"net/http"
	"orbit/internal/config"
	"orbit/internal/hooks"
	"orbit/internal/insights"
	"strings"
	"sync"
	"time"
)

// This cache outlives a closed WebView but never goes to disk. Only the
// workbench opts in. Manual refresh and full address requests read through.
type usageReading struct {
	insights.Report
	MeasuredAt int64
	expiry     *time.Timer
}
type recentReports struct {
	mu         sync.Mutex
	generation uint64
	items      map[string]*usageReading
	source     insights.Source
}

func (c *recentReports) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, item := range c.items {
		item.expiry.Stop()
	}
	c.items = nil
	c.generation++
}
func (c *recentReports) lookup(src insights.Source, period string, now time.Time) (*usageReading, uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if src.Reveal || src != c.source {
		return nil, c.generation
	}
	item := c.items[period]
	if item != nil {
		at := time.UnixMilli(item.MeasuredAt).In(now.Location())
		if now.Before(at) || now.Sub(at) >= 30*time.Second || now.YearDay() != at.YearDay() {
			item = nil
		}
	}
	return item, c.generation
}
func (c *recentReports) store(src insights.Source, period string, generation uint64, item *usageReading) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if generation != c.generation || src.Reveal {
		return
	}
	if src != c.source {
		for _, old := range c.items {
			old.expiry.Stop()
		}
		c.items = nil
		c.source = src
	}
	if prev := c.items[period]; prev != nil {
		prev.expiry.Stop()
		delete(c.items, period)
	}
	if item.Gateway != "online" || !item.Usage || !item.Quota || !item.Complete || item.Total == nil {
		return
	}
	if c.items == nil {
		c.items = make(map[string]*usageReading)
	}
	c.items[period] = item
	item.expiry = time.AfterFunc(30*time.Second, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.items[period] == item {
			delete(c.items, period)
		}
	})
}

func (s *Server) handleInsights(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	period := r.URL.Query().Get("period")
	if period != "today" && period != "7d" && period != "30d" {
		writeError(w, 400, "无效的统计周期")
		return
	}
	source := s.Gateway.Source()
	source.Reveal = r.Header.Get("X-Orbit-Show-Emails") == "1"
	prev, gen := s.usageCache.lookup(source, period, time.Now())
	if prev != nil && r.URL.Query().Get("recent") == "1" {
		writeJSON(w, 200, prev)
		return
	}
	if !s.insightsBusy.CompareAndSwap(false, true) {
		writeError(w, 429, "正在读取用量，请稍后刷新")
		return
	}
	defer s.insightsBusy.Store(false)
	if s.readerGeneration != gen {
		s.usageReader = insights.UsageReader{}
		s.readerGeneration = gen
	}
	report := s.usageReader.Read(r.Context(), source, period)
	item := &usageReading{Report: report, MeasuredAt: time.Now().UnixMilli()}
	s.usageCache.store(source, period, gen, item)
	writeJSON(w, 200, item)
}

func (s *Server) handleExtension(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	req := insights.Request{Action: "status", Agent: r.URL.Query().Get("agent")}
	if r.Method == "POST" {
		if r.Header.Get("X-Orbit-Token") == "" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req) != nil {
			writeError(w, 400, "无效的扩展请求")
			return
		}
	}
	agents := map[string]string{}
	for _, c := range hooks.AllStatus(s.Exe) {
		if c.Installed && insights.Routable(c.Agent) {
			agents[c.Agent] = c.DisplayName
		}
	}
	if req.Action == "status" && agents[req.Agent] == "" {
		req.Agent = ""
		for id := range agents {
			if req.Agent == "" || id < req.Agent {
				req.Agent = id
			}
		}
	}
	if (req.Action == "apply" || req.Action == "disconnect") && agents[req.Agent] == "" {
		writeError(w, 400, "请选择已安装的 Agent")
		return
	}
	e, err := s.Gateway.Manage(r.Context(), config.DataDir(), req)
	if req.Action != "status" {
		s.usageCache.clear()
	}
	if err != nil {
		writeError(w, 400, err.Error())
		return
	}
	writeJSON(w, 200, struct {
		insights.Extension
		Agents map[string]string
	}{e, agents})
}

type panelTarget struct {
	view  string
	until time.Time
}

func (s *Server) ShowView(view string) {
	s.pendingView.Store(&panelTarget{view, time.Now().Add(15 * time.Second)})
	if s.Store != nil {
		s.Store.NotifyViews()
	}
	if s.OpenPanel != nil {
		s.OpenPanel()
	}
}
func (s *Server) panelTarget(w http.ResponseWriter, r *http.Request) {
	v := ""
	if target := s.pendingView.Swap(nil); target != nil && time.Now().Before(target.until) {
		v = target.view
	}
	writeJSON(w, 200, map[string]string{"view": v})
}
