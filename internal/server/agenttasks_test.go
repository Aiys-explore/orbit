package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type funcTaskRunner func(ctx context.Context, req taskRequest) (taskOutcome, error)

func (f funcTaskRunner) Run(ctx context.Context, req taskRequest) (taskOutcome, error) {
	return f(ctx, req)
}

func TestRunTaskValidationAndUnknownTask(t *testing.T) {
	e := newTestEnv(t)
	cwd := t.TempDir()
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"missing agent", map[string]any{"prompt": "hi", "cwd": cwd}, "agent 只支持"},
		{"unsupported agent", map[string]any{"agent": "claude", "prompt": "hi", "cwd": cwd}, "agent 只支持"},
		{"empty prompt", map[string]any{"agent": "codex", "prompt": "   ", "cwd": cwd}, "prompt 不能为空"},
		{"missing cwd", map[string]any{"agent": "codex", "prompt": "hi"}, "cwd 必填"},
		{"missing dir", map[string]any{"agent": "codex", "prompt": "hi", "cwd": filepath.Join(cwd, "missing")}, "工作目录不存在"},
		{"zcode model", map[string]any{"agent": "zcode", "prompt": "hi", "cwd": cwd, "model": "GLM-5.3"}, "不支持按次指定 model"},
		{"zcode mode", map[string]any{"agent": "zcode", "prompt": "hi", "cwd": cwd, "mode": "root"}, "不支持的 zcode mode"},
		{"codex mode", map[string]any{"agent": "codex", "prompt": "hi", "cwd": cwd, "mode": "danger-full-access"}, "不支持的 codex mode"},
		{"codex resume mode", map[string]any{"agent": "codex", "prompt": "hi", "cwd": cwd, "resume": "thread-1", "mode": "workspace-write"}, "请省略 mode"},
		{"timeout too large", map[string]any{"agent": "codex", "prompt": "hi", "cwd": cwd, "timeoutSec": 4000}, "timeoutSec 必须在"},
		{"timeout zero", map[string]any{"agent": "codex", "prompt": "hi", "cwd": cwd, "timeoutSec": 0}, "timeoutSec 必须在"},
		{"timeout fractional", map[string]any{"agent": "codex", "prompt": "hi", "cwd": cwd, "timeoutSec": 1.5}, "timeoutSec 必须在"},
		{"timeout string", map[string]any{"agent": "codex", "prompt": "hi", "cwd": cwd, "timeoutSec": "60"}, "timeoutSec 必须在"},
		{"bad model", map[string]any{"agent": "codex", "prompt": "hi", "cwd": cwd, "model": "-bad"}, "model 无效"},
		{"bad resume", map[string]any{"agent": "zcode", "prompt": "hi", "cwd": cwd, "resume": "-bad"}, "resume 无效"},
		{"prompt too long", map[string]any{"agent": "codex", "prompt": strings.Repeat("字", agentTaskMaxPromptRunes+1), "cwd": cwd}, "prompt 过长"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out := callAgentTool(t, e, "run_task", nil, tc.args)
			if code != http.StatusBadRequest {
				t.Fatalf("code = %d, want 400, out=%+v", code, out)
			}
			msg, _ := out["error"].(string)
			if !strings.Contains(msg, tc.want) {
				t.Fatalf("error = %q, want substring %q", msg, tc.want)
			}
		})
	}
	e.srv.tasks.mu.Lock()
	n := len(e.srv.tasks.tasks)
	e.srv.tasks.mu.Unlock()
	if n != 0 {
		t.Fatalf("validation started %d tasks", n)
	}

	code, out := callAgentTool(t, e, "get_task", nil, map[string]any{})
	if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "id 必填") {
		t.Fatalf("get_task missing id = %d %+v", code, out)
	}
	code, out = callAgentTool(t, e, "get_task", nil, map[string]any{"id": "task-missing"})
	if code != http.StatusBadRequest || !strings.Contains(out["error"].(string), "没有找到任务") {
		t.Fatalf("get_task unknown id = %d %+v", code, out)
	}
}

func TestRunTaskAsyncGetTaskAndPersistence(t *testing.T) {
	e := newTestEnv(t)
	cwd := t.TempDir()
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int32
	e.srv.tasks.mu.Lock()
	e.srv.tasks.runner = funcTaskRunner(func(ctx context.Context, req taskRequest) (taskOutcome, error) {
		calls.Add(1)
		if req.Agent != "codex" || req.Mode != "workspace-write" || req.Model != "gpt-test" || req.CWD != cwd {
			return taskOutcome{}, fmt.Errorf("unexpected request: %+v", req)
		}
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return taskOutcome{}, ctx.Err()
		}
		code := 0
		return taskOutcome{
			Output:    "完成：42",
			SessionID: "thread-xyz",
			ExitCode:  &code,
			Usage:     map[string]any{"input_tokens": 12},
		}, nil
	})
	e.srv.tasks.mu.Unlock()

	code, out := callAgentTool(t, e, "run_task", nil, map[string]any{
		"agent":  "codex",
		"prompt": "算一下",
		"cwd":    cwd,
		"model":  "gpt-test",
		"mode":   "workspace-write",
		"wait":   0,
	})
	if code != http.StatusOK {
		t.Fatalf("run_task = %d %+v", code, out)
	}
	id, _ := out["id"].(string)
	if id == "" {
		t.Fatalf("run_task missing id: %+v", out)
	}
	if state := out["state"]; state != taskStateQueued && state != taskStateRunning {
		t.Fatalf("initial state = %v, want queued/running", state)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("runner did not start")
	}

	_, running := callAgentTool(t, e, "get_task", nil, map[string]any{"id": id, "wait": 0})
	if running["state"] != taskStateRunning {
		t.Fatalf("get_task while running = %+v", running)
	}

	waitCh := make(chan agentTask, 1)
	go func() {
		got, _ := e.srv.tasks.Wait(context.Background(), id, 5*time.Second)
		waitCh <- got
	}()
	time.Sleep(30 * time.Millisecond)
	close(release)
	select {
	case got := <-waitCh:
		if got.State != taskStateSucceeded {
			t.Fatalf("Wait returned %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("get_task Wait did not wake up")
	}

	code, done := callAgentTool(t, e, "get_task", nil, map[string]any{"id": id, "wait": 0})
	if code != http.StatusOK {
		t.Fatalf("get_task = %d %+v", code, done)
	}
	if done["state"] != taskStateSucceeded || done["output"] != "完成：42" || done["sessionId"] != "thread-xyz" {
		t.Fatalf("finished task = %+v", done)
	}
	if done["exitCode"] != float64(0) {
		t.Fatalf("exitCode = %v, want 0", done["exitCode"])
	}
	if done["cwd"] != cwd || done["mode"] != "workspace-write" || done["model"] != "gpt-test" {
		t.Fatalf("task metadata = %+v", done)
	}
	if done["prompt"] != "算一下" {
		t.Fatalf("task prompt = %v, want 算一下", done["prompt"])
	}

	raw, err := os.ReadFile(e.srv.tasks.path)
	if err != nil {
		t.Fatalf("read tasks.json: %v", err)
	}
	var persisted persistedTasks
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatalf("decode tasks.json: %v", err)
	}
	if len(persisted.Tasks) != 1 || persisted.Tasks[0].ID != id || persisted.Tasks[0].Output != "完成：42" || persisted.Tasks[0].Prompt != "算一下" {
		t.Fatalf("persisted tasks = %+v", persisted.Tasks)
	}
	if calls.Load() != 1 {
		t.Fatalf("runner calls = %d, want 1", calls.Load())
	}
}

func TestAgentTasksListAPI(t *testing.T) {
	e := newTestEnv(t)
	cwd := t.TempDir()

	// No token must not expose task output.
	resp, err := http.Get(e.ts.URL + "/api/agent-tasks")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-token list status = %d, want 401", resp.StatusCode)
	}

	code, body := e.do(t, http.MethodGet, "/api/agent-tasks", nil)
	if code != http.StatusOK || !strings.Contains(string(body), `"tasks":[]`) {
		t.Fatalf("empty list = %d %s", code, body)
	}

	e.srv.tasks.mu.Lock()
	e.srv.tasks.runner = funcTaskRunner(func(ctx context.Context, req taskRequest) (taskOutcome, error) {
		exit := 0
		if req.Prompt == "fail" {
			exit = 2
			return taskOutcome{
				Output:    "部分输出",
				SessionID: "sess-fail",
				ExitCode:  &exit,
			}, fmt.Errorf("模拟失败")
		}
		return taskOutcome{
			Output:    "答复：" + req.Prompt,
			SessionID: "sess-" + req.Prompt,
			ExitCode:  &exit,
			Usage:     map[string]any{"input_tokens": 7},
		}, nil
	})
	e.srv.tasks.mu.Unlock()

	type wantTask struct {
		agent, prompt, state, output, sessionID, errSub string
	}
	runs := []wantTask{
		{"codex", "first", taskStateSucceeded, "答复：first", "sess-first", ""},
		{"zcode", "fail", taskStateFailed, "部分输出", "sess-fail", "模拟失败"},
		{"codex", "third", taskStateSucceeded, "答复：third", "sess-third", ""},
	}
	ids := make([]string, 0, len(runs))
	for _, want := range runs {
		code, out := callAgentTool(t, e, "run_task", nil, map[string]any{
			"agent": want.agent, "prompt": want.prompt, "cwd": cwd, "wait": 5,
		})
		if code != http.StatusOK {
			t.Fatalf("run_task %s = %d %+v", want.prompt, code, out)
		}
		id, _ := out["id"].(string)
		if id == "" || out["state"] != want.state || out["output"] != want.output || out["sessionId"] != want.sessionID {
			t.Fatalf("run_task %s = %+v", want.prompt, out)
		}
		ids = append(ids, id)
	}

	code, body = e.do(t, http.MethodGet, "/api/agent-tasks", nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d %s", code, body)
	}
	var listed struct {
		Tasks []agentTask `json:"tasks"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatalf("decode list: %v (%s)", err, body)
	}
	if len(listed.Tasks) != len(runs) {
		t.Fatalf("listed %d tasks, want %d: %s", len(listed.Tasks), len(runs), body)
	}
	// Newest first, including a failed task with partial output.
	for i := range runs {
		want := runs[len(runs)-1-i]
		got := listed.Tasks[i]
		if got.ID != ids[len(ids)-1-i] || got.Agent != want.agent || got.State != want.state ||
			got.Output != want.output || got.SessionID != want.sessionID {
			t.Fatalf("task[%d] = %+v, want %+v", i, got, want)
		}
		if !strings.Contains(got.Error, want.errSub) {
			t.Fatalf("task[%d] error = %q, want substring %q", i, got.Error, want.errSub)
		}
	}
	if listed.Tasks[1].ExitCode == nil || *listed.Tasks[1].ExitCode != 2 {
		t.Fatalf("failed task exitCode = %v", listed.Tasks[1].ExitCode)
	}
	if listed.Tasks[0].Usage["input_tokens"] != float64(7) {
		t.Fatalf("task usage = %+v", listed.Tasks[0].Usage)
	}

	// List must return snapshots rather than pointers into manager state.
	if got := e.srv.tasks.List(); len(got) > 0 {
		got[0].Output = "mutated"
	}
	code, body = e.do(t, http.MethodGet, "/api/agent-tasks", nil)
	if code != http.StatusOK || strings.Contains(string(body), "mutated") {
		t.Fatalf("list result aliases manager state: %d %s", code, body)
	}
}

func TestAgentTaskCreateAPI(t *testing.T) {
	e := newTestEnv(t)
	cwd := t.TempDir()

	// The create endpoint is authenticated like every panel API.
	resp, err := http.Post(e.ts.URL+"/api/agent-tasks", "application/json",
		strings.NewReader(`{"agent":"codex","prompt":"hi","cwd":"`+strings.ReplaceAll(cwd, `\`, `\\`)+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-token create status = %d, want 401", resp.StatusCode)
	}

	code, body := e.do(t, http.MethodPost, "/api/agent-tasks", map[string]any{
		"agent": "codex", "prompt": "   ", "cwd": cwd,
	})
	if code != http.StatusBadRequest || !strings.Contains(string(body), "prompt 不能为空") {
		t.Fatalf("invalid create = %d %s", code, body)
	}

	started := make(chan struct{})
	release := make(chan struct{})
	e.srv.tasks.mu.Lock()
	e.srv.tasks.runner = funcTaskRunner(func(ctx context.Context, req taskRequest) (taskOutcome, error) {
		close(started)
		select {
		case <-release:
		case <-ctx.Done():
			return taskOutcome{}, ctx.Err()
		}
		exit := 0
		return taskOutcome{Output: "异步结果", SessionID: "sess-async", ExitCode: &exit}, nil
	})
	e.srv.tasks.mu.Unlock()

	// wait=10 must be ignored by the panel endpoint so the HTTP call returns
	// immediately with the queued/running snapshot.
	callStart := time.Now()
	code, body = e.do(t, http.MethodPost, "/api/agent-tasks", map[string]any{
		"agent": "codex", "prompt": "整理交接文档", "cwd": cwd, "mode": "read-only", "wait": 10,
	})
	if code != http.StatusOK {
		t.Fatalf("create = %d %s", code, body)
	}
	if time.Since(callStart) > 2*time.Second {
		t.Fatalf("create waited for the task instead of returning immediately")
	}
	var created agentTask
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("decode create: %v (%s)", err, body)
	}
	if created.ID == "" || created.Prompt != "整理交接文档" || created.Agent != "codex" ||
		(created.State != taskStateQueued && created.State != taskStateRunning) {
		t.Fatalf("created task = %+v", created)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("runner did not start for created task")
	}

	// The list includes the persisted intent so the panel can show it.
	code, body = e.do(t, http.MethodGet, "/api/agent-tasks", nil)
	if code != http.StatusOK {
		t.Fatalf("list = %d %s", code, body)
	}
	var listed struct {
		Tasks []agentTask `json:"tasks"`
	}
	if err := json.Unmarshal(body, &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed.Tasks) != 1 || listed.Tasks[0].ID != created.ID || listed.Tasks[0].Prompt != "整理交接文档" {
		t.Fatalf("listed tasks = %+v", listed.Tasks)
	}

	close(release)
	done, ok := e.srv.tasks.Wait(context.Background(), created.ID, 3*time.Second)
	if !ok || done.State != taskStateSucceeded || done.Output != "异步结果" || done.Prompt != "整理交接文档" {
		t.Fatalf("finished task = %+v ok=%v", done, ok)
	}
}

func TestRunTaskTimeoutState(t *testing.T) {
	e := newTestEnv(t)
	cwd := t.TempDir()
	e.srv.tasks.runner = funcTaskRunner(func(ctx context.Context, req taskRequest) (taskOutcome, error) {
		<-ctx.Done()
		return taskOutcome{}, ctx.Err()
	})
	start := time.Now()
	code, out := callAgentTool(t, e, "run_task", nil, map[string]any{
		"agent": "zcode", "prompt": "慢任务", "cwd": cwd, "timeoutSec": 1, "wait": 0,
	})
	if code != http.StatusOK {
		t.Fatalf("run_task = %d %+v", code, out)
	}
	id := out["id"].(string)
	_, got := callAgentTool(t, e, "get_task", nil, map[string]any{"id": id, "wait": 5})
	if got["state"] != taskStateTimeout {
		t.Fatalf("timeout task = %+v", got)
	}
	if msg, _ := got["error"].(string); !strings.Contains(msg, "超时") {
		t.Fatalf("timeout error = %q", msg)
	}
	elapsed := time.Since(start)
	if elapsed < 700*time.Millisecond || elapsed > 4*time.Second {
		t.Fatalf("timeout elapsed = %v", elapsed)
	}
}

func TestTaskManagerRestartNormalization(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	code := 0
	seed := persistedTasks{Tasks: []*agentTask{
		{ID: "task-run", Agent: "codex", CWD: "x", State: taskStateRunning, StartedAtMs: 1000, TimeoutSec: 60, CreatedAtMs: 1000},
		{ID: "task-queued", Agent: "zcode", CWD: "x", State: taskStateQueued, TimeoutSec: 60, CreatedAtMs: 2000},
		{ID: "task-done", Agent: "codex", CWD: "x", State: taskStateSucceeded, Output: "保留", ExitCode: &code,
			StartedAtMs: 500, FinishedAtMs: 600, TimeoutSec: 60, CreatedAtMs: 500},
	}}
	data, err := json.MarshalIndent(seed, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	m := newTaskManager(path, 1)
	defer m.StopAll()

	run, ok := m.Get("task-run")
	if !ok || run.State != taskStateFailed || !strings.Contains(run.Error, "重启") || run.FinishedAtMs == 0 {
		t.Fatalf("running task after load = %+v ok=%v", run, ok)
	}
	queued, ok := m.Get("task-queued")
	if !ok || queued.State != taskStateFailed || !strings.Contains(queued.Error, "重启") {
		t.Fatalf("queued task after load = %+v ok=%v", queued, ok)
	}
	done, ok := m.Get("task-done")
	if !ok || done.State != taskStateSucceeded || done.Output != "保留" || done.ExitCode == nil || *done.ExitCode != 0 {
		t.Fatalf("finished task after load = %+v ok=%v", done, ok)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"state": "running"`) || strings.Contains(string(raw), `"state": "queued"`) {
		t.Fatalf("normalized tasks were not written back: %s", raw)
	}
}

func TestTaskManagerQueuesBeyondConcurrency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tasks.json")
	m := newTaskManager(path, 1)
	defer m.StopAll()
	startedFirst := make(chan struct{})
	releaseFirst := make(chan struct{})
	var running, maxRunning atomic.Int32
	m.runner = funcTaskRunner(func(ctx context.Context, req taskRequest) (taskOutcome, error) {
		cur := running.Add(1)
		for {
			prev := maxRunning.Load()
			if cur <= prev || maxRunning.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer running.Add(-1)
		if req.Prompt == "first" {
			close(startedFirst)
			select {
			case <-releaseFirst:
			case <-ctx.Done():
				return taskOutcome{}, ctx.Err()
			}
		}
		return taskOutcome{Output: req.Prompt + " done"}, nil
	})
	first, err := m.Start(taskRequest{Agent: "codex", Prompt: "first", CWD: "x", Mode: "read-only", TimeoutSec: 10})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-startedFirst:
	case <-time.After(2 * time.Second):
		t.Fatal("first task did not start")
	}
	second, err := m.Start(taskRequest{Agent: "codex", Prompt: "second", CWD: "x", Mode: "read-only", TimeoutSec: 10})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if got, _ := m.Get(second.ID); got.State != taskStateQueued {
		t.Fatalf("second task state = %q, want queued", got.State)
	}
	close(releaseFirst)
	deadline := time.Now().Add(2 * time.Second)
	for {
		a, _ := m.Get(first.ID)
		b, _ := m.Get(second.ID)
		if a.State == taskStateSucceeded && b.State == taskStateSucceeded {
			if b.Output != "second done" {
				t.Fatalf("second output = %q", b.Output)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("tasks did not finish: first=%+v second=%+v", a, b)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if maxRunning.Load() != 1 {
		t.Fatalf("max concurrent = %d, want 1", maxRunning.Load())
	}
}
