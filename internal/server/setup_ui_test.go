package server

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestTaskListPanelAssets(t *testing.T) {
	e := newTestEnv(t)
	for _, tc := range []struct {
		path  string
		wants []string
	}{
		{
			"/",
			[]string{
				`data-view="tasks"`,
				`id="view-tasks"`,
				`id="tasks"`,
				`id="tasks-list"`,
				`id="count-tasks"`,
				"run_task 任务",
			},
		},
		{
			"/app.js",
			[]string{
				"function refreshTasks",
				"function createTaskCard",
				"function updateTaskCard",
				"function renderTasks",
				"/api/agent-tasks",
				"TASK_STATUS",
				"sessionId",
				"task-output",
				"name !== 'tasks'",
				"if (name === 'tasks') refreshTasks()",
				"#tasks",
			},
		},
		{
			"/style.css",
			[]string{".task-card", ".task-id", ".task-output", ".task-output-empty"},
		},
	} {
		req, _ := http.NewRequest(http.MethodGet, e.ts.URL+tc.path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", tc.path, resp.StatusCode)
		}
		body := string(data)
		for _, want := range tc.wants {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s missing %q", tc.path, want)
			}
		}
		if tc.path == "/" {
			workbench := strings.Index(body, `id="view-workbench"`)
			roadmap := strings.Index(body, `id="view-roadmap"`)
			if workbench < 0 || roadmap <= workbench || strings.Contains(body[workbench:roadmap], `id="tasks"`) {
				t.Fatal("run_task tasks section should not remain inside the workbench view")
			}
			tasksView := strings.Index(body, `id="view-tasks"`)
			setup := strings.Index(body, `id="view-setup"`)
			if tasksView < 0 || setup <= tasksView || !strings.Contains(body[tasksView:setup], `id="tasks-list"`) {
				t.Fatal("tasks view should be a standalone view containing the task list")
			}
		}
	}
}

func TestSetupPageUsesExpandableCards(t *testing.T) {
	e := newTestEnv(t)

	for _, tc := range []struct {
		path   string
		wants  []string
		avoids []string
	}{
		{
			"/",
			[]string{
				`id="agents-list" class="client-list"`,
				`id="acp-toggle"`,
				`aria-expanded="false"`,
				`aria-controls="acp-body"`,
				`id="acp-body"`,
				`class="client-body hidden"`,
				`class="client-chevron"`,
				"点击卡片展开详情",
			},
			[]string{`id="agents-list" class="grid"`},
		},
		{
			"/app.js",
			[]string{
				"function applyClientOpen",
				"function applyACPOpen",
				"function toggleACP",
				"aria-expanded",
				"client-body",
				"client-chevron",
				"c.mcpInstalled",
				"c.supportsMcp",
				"MCP 已配置",
				"MCP 未配置",
				"安装 hooks + MCP",
				"卸载 hooks + MCP",
			},
			nil,
		},
		{
			"/style.css",
			[]string{
				".client-list",
				".client-head",
				".client-chevron",
				".client-card.is-open .client-head",
				".acp-card.is-open .client-chevron",
				".client-body",
			},
			[]string{".grid { display: grid"},
		},
	} {
		req, _ := http.NewRequest(http.MethodGet, e.ts.URL+tc.path, nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", tc.path, resp.StatusCode)
		}
		body := string(data)
		for _, want := range tc.wants {
			if !strings.Contains(body, want) {
				t.Fatalf("GET %s missing %q", tc.path, want)
			}
		}
		for _, avoid := range tc.avoids {
			if strings.Contains(body, avoid) {
				t.Fatalf("GET %s still contains legacy %q", tc.path, avoid)
			}
		}
	}
}
