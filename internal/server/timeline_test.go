package server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"orbit/internal/model"
)

func TestRoadmapTimelineAPI(t *testing.T) {
	e := newTestEnv(t)

	code, raw := e.do(t, http.MethodGet, "/api/state", nil)
	if code != http.StatusOK || !strings.Contains(string(raw), `"timeline":[]`) {
		t.Fatalf("empty state timeline missing: %d %s", code, raw)
	}

	code, body := e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"UserPromptSubmit","session_id":"tr-1","prompt":"画路线图\n第二行"}`)
	if code != http.StatusOK {
		t.Fatalf("prompt hook = %d %s", code, body)
	}
	code, body = e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"PreToolUse","session_id":"tr-1","tool_name":"shell","tool_input":{"command":"go test ./..."}}`)
	if code != http.StatusOK {
		t.Fatalf("tool hook = %d %s", code, body)
	}

	type hookResult struct {
		status int
		body   string
		err    error
	}
	resultCh := make(chan hookResult, 1)
	go func() {
		req, err := http.NewRequest(http.MethodPost, e.ts.URL+"/api/hooks/codex", strings.NewReader(
			`{"hook_event_name":"PermissionRequest","session_id":"tr-1","tool_name":"shell","tool_input":{"command":"rm -rf build"},"tool_use_id":"call-tl"}`))
		if err != nil {
			resultCh <- hookResult{err: err}
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Orbit-Token", e.token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			resultCh <- hookResult{err: err}
			return
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		resultCh <- hookResult{status: resp.StatusCode, body: string(data)}
	}()

	var approval model.Approval
	waitFor(t, 3*time.Second, "pending approval", func() bool {
		snap := e.state(t)
		if len(snap.Approvals) == 1 {
			approval = snap.Approvals[0]
			return true
		}
		return false
	})
	code, body = e.do(t, http.MethodPost, "/api/approvals/"+approval.ID+"/resolve", map[string]any{
		"decision": "allow_once",
	})
	if code != http.StatusOK {
		t.Fatalf("resolve = %d %s", code, body)
	}
	select {
	case res := <-resultCh:
		if res.err != nil || res.status != http.StatusOK {
			t.Fatalf("permission hook = %d %s err=%v", res.status, res.body, res.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("permission hook did not return")
	}
	code, body = e.do(t, http.MethodPost, "/api/hooks/codex",
		`{"hook_event_name":"Stop","session_id":"tr-1","last_assistant_message":"已完成\n附注"}`)
	if code != http.StatusOK {
		t.Fatalf("stop hook = %d %s", code, body)
	}

	snap := e.state(t)
	if len(snap.Timeline) != 5 {
		t.Fatalf("timeline = %+v", snap.Timeline)
	}
	want := []struct{ kind, label, detail, status string }{
		{model.TimelinePrompt, "", "画路线图", ""},
		{model.TimelineTool, "shell", "go test ./...", ""},
		{model.TimelineApproval, "shell", "rm -rf build", ""},
		{model.TimelineApprovalDone, "shell", "", "allowed"},
		{model.TimelineStop, "", "已完成", ""},
	}
	for i, w := range want {
		ev := snap.Timeline[i]
		if ev.Kind != w.kind || ev.Label != w.label || ev.Detail != w.detail || ev.Status != w.status {
			t.Fatalf("timeline[%d] = %+v, want %+v", i, ev, w)
		}
		if ev.SessionKey != "codex:tr-1" || ev.ID == "" || ev.At <= 0 {
			t.Fatalf("timeline[%d] missing session/id/time: %+v", i, ev)
		}
		if i > 0 && ev.At < snap.Timeline[i-1].At {
			t.Fatalf("timeline not ordered at %d", i)
		}
	}
	if snap.Timeline[2].Ref != approval.ID || snap.Timeline[3].Ref != approval.ID {
		t.Fatalf("approval refs = %q / %q, want %q", snap.Timeline[2].Ref, snap.Timeline[3].Ref, approval.ID)
	}

	// The web panel ships the Harness workbench (two-state docked list /
	// 0px canvas with capsule + tabbed detail) and no longer embeds the old
	// chat view, swimlane, per-session timeline or flow cards.
	for _, tc := range []struct {
		path   string
		wants  []string
		avoids []string
	}{
		{
			"/",
			[]string{`data-view="workbench"`, `id="view-workbench"`, `id="wb-list"`, `id="wb-hide-btn"`, `id="detail-pane"`, `id="detail-body"`, "会话对话"},
			[]string{`data-view="chat"`, `id="view-chat"`, `id="chat-card"`, `data-view="roadmap"`, `id="view-roadmap"`, `id="roadmap-body"`, `id="messages"`, `id="flow-canvas"`, `data-rm-mode=`, `id="wb-stream"`, `id="wb-full"`},
		},
		{
			"/app.js",
			[]string{"function buildWorkbenchModel", "function buildThreads", "function renderDetail", "function renderMarkdown", "function renderFlowsPanel", "data-wb-state", "function buildDetailEntries", "看会话 ↗"},
			[]string{"renderRoadmap", "renderRmSwimlane", "buildSwimlaneBoard", "buildThreadCard", "data-rm-mode", "renderFlowCanvas", "createFlowItem", "function renderChat", "function buildChatModel", "scheduleChatRender", "data-chat-pair", "chat-bubble", "function createFlowCard", "function detailFlowNode", "data-wb-filter"},
		},
		{
			"/style.css",
			[]string{".srow", ".apbar", ".th-stream", ".th-bubble", ".th-msg"},
			[]string{".roadmap-card", ".rt-timeline", ".rm-thread", ".sl-board", ".flow-card", ".flow-list", ".swimlane", ".chat-card", ".chat-rail", ".chat-bubble"},
		},
	} {
		req, _ := http.NewRequest(http.MethodGet, e.ts.URL+tc.path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		for _, wantText := range tc.wants {
			if !strings.Contains(string(data), wantText) {
				t.Fatalf("GET %s missing %q", tc.path, wantText)
			}
		}
		for _, avoidText := range tc.avoids {
			if strings.Contains(string(data), avoidText) {
				t.Fatalf("GET %s still contains legacy %q", tc.path, avoidText)
			}
		}
	}

	var decoded map[string]json.RawMessage
	code, raw = e.do(t, http.MethodGet, "/api/state", nil)
	if code != http.StatusOK || json.Unmarshal(raw, &decoded) != nil {
		t.Fatalf("state decode = %d %s", code, raw)
	}
	if _, ok := decoded["timeline"]; !ok {
		t.Fatal("state JSON lacks timeline key")
	}
}
