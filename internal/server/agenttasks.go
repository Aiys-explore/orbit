package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"orbit/internal/persist"
	"orbit/internal/store"
)

const (
	agentTaskMaxPromptRunes    = 20000
	agentTaskDefaultTimeoutSec = 600
	agentTaskMaxTimeoutSec     = 3600
	agentTaskDefaultWaitSec    = 20
	agentTaskMaxWaitSec        = 20
	agentTaskMaxOutputRunes    = 50000
	agentTaskMaxErrorRunes     = 2000
	agentTaskRetention         = 100
	agentTaskMaxConcurrent     = 2
)

const (
	taskStateQueued    = "queued"
	taskStateRunning   = "running"
	taskStateSucceeded = "succeeded"
	taskStateFailed    = "failed"
	taskStateTimeout   = "timeout"
)

func isTerminalTaskState(state string) bool {
	return state == taskStateSucceeded || state == taskStateFailed || state == taskStateTimeout
}

type taskRequest struct {
	Agent      string
	Prompt     string
	CWD        string
	Model      string
	Mode       string
	Resume     string
	TimeoutSec int
}

type taskOutcome struct {
	Output    string
	SessionID string
	ExitCode  *int
	Usage     map[string]any
}

// taskRunner runs one headless agent task. The processTaskRunner is the
// production implementation; tests may replace it on taskManager.runner.
type taskRunner interface {
	Run(ctx context.Context, req taskRequest) (taskOutcome, error)
}

// agentTask is one run_task invocation. It is persisted in tasks.json so a
// later get_task can still read finished results after a restart.
type agentTask struct {
	ID           string         `json:"id"`
	Agent        string         `json:"agent"`
	Prompt       string         `json:"prompt,omitempty"`
	CWD          string         `json:"cwd"`
	Model        string         `json:"model,omitempty"`
	Mode         string         `json:"mode,omitempty"`
	Resume       string         `json:"resume,omitempty"`
	State        string         `json:"state"`
	Output       string         `json:"output,omitempty"`
	Error        string         `json:"error,omitempty"`
	SessionID    string         `json:"sessionId,omitempty"`
	ExitCode     *int           `json:"exitCode,omitempty"`
	Usage        map[string]any `json:"usage,omitempty"`
	TimeoutSec   int            `json:"timeoutSec"`
	CreatedAtMs  int64          `json:"createdAtMs"`
	StartedAtMs  int64          `json:"startedAtMs,omitempty"`
	FinishedAtMs int64          `json:"finishedAtMs,omitempty"`
	DurationMs   int64          `json:"durationMs,omitempty"`
}

type persistedTasks struct {
	SchemaVersion int          `json:"schema_version"`
	Tasks         []*agentTask `json:"tasks"`
}

type taskManager struct {
	mu        sync.Mutex
	path      string
	tasks     map[string]*agentTask
	order     []string
	done      map[string]chan struct{}
	runner    taskRunner
	now       func() time.Time
	sem       chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	stopped   bool
	persistOK bool
}

func newTaskManager(path string, maxConcurrent int) *taskManager {
	if maxConcurrent <= 0 {
		maxConcurrent = agentTaskMaxConcurrent
	}
	ctx, cancel := context.WithCancel(context.Background())
	m := &taskManager{
		path:      path,
		tasks:     map[string]*agentTask{},
		done:      map[string]chan struct{}{},
		runner:    processTaskRunner{},
		now:       time.Now,
		sem:       make(chan struct{}, maxConcurrent),
		ctx:       ctx,
		cancel:    cancel,
		persistOK: path != "",
	}
	m.load()
	return m
}

func (m *taskManager) load() {
	if m.path == "" {
		return
	}
	data, err := os.ReadFile(m.path)
	if err != nil {
		return
	}
	var p persistedTasks
	if json.Unmarshal(data, &p) != nil {
		if _, bakErr := persist.QuarantineCorrupt(m.path, m.now()); bakErr != nil {
			m.persistOK = false
		}
		return
	}
	now := m.now().UnixMilli()
	changed := false
	for _, t := range p.Tasks {
		if t == nil || strings.TrimSpace(t.ID) == "" {
			continue
		}
		if _, dup := m.tasks[t.ID]; dup {
			continue
		}
		if t.State == taskStateQueued || t.State == taskStateRunning {
			t.State = taskStateFailed
			t.Error = "Orbit 重启，任务已中断（结果未确认）"
			t.FinishedAtMs = now
			if t.StartedAtMs > 0 {
				t.DurationMs = now - t.StartedAtMs
			}
			changed = true
		}
		m.tasks[t.ID] = t
		m.order = append(m.order, t.ID)
	}
	if m.pruneLocked() {
		changed = true
	}
	if p.SchemaVersion != persist.CurrentSchemaVersion {
		changed = true
	}
	if changed {
		m.saveLocked()
	}
}

func (m *taskManager) saveLocked() {
	if m.path == "" || !m.persistOK {
		return
	}
	p := persistedTasks{
		SchemaVersion: persist.CurrentSchemaVersion,
		Tasks:         make([]*agentTask, 0, len(m.order)),
	}
	for _, id := range m.order {
		if t := m.tasks[id]; t != nil {
			p.Tasks = append(p.Tasks, t)
		}
	}
	_ = persist.WriteJSON(m.path, p)
}

// pruneLocked drops the oldest finished tasks once the retention limit is
// exceeded. Queued or running tasks are never dropped.
func (m *taskManager) pruneLocked() bool {
	changed := false
	for len(m.order) > agentTaskRetention {
		removed := false
		for i, id := range m.order {
			t := m.tasks[id]
			if t != nil && !isTerminalTaskState(t.State) {
				continue
			}
			delete(m.tasks, id)
			delete(m.done, id)
			m.order = append(m.order[:i], m.order[i+1:]...)
			removed = true
			changed = true
			break
		}
		if !removed {
			break
		}
	}
	return changed
}

func (m *taskManager) Start(req taskRequest) (agentTask, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return agentTask{}, errors.New("Orbit 正在停止，无法启动新任务")
	}
	id := store.NewID("task")
	now := m.now().UnixMilli()
	t := &agentTask{
		ID:          id,
		Agent:       req.Agent,
		Prompt:      truncateTaskText(req.Prompt, agentTaskMaxPromptRunes),
		CWD:         req.CWD,
		Model:       req.Model,
		Mode:        req.Mode,
		Resume:      req.Resume,
		State:       taskStateQueued,
		TimeoutSec:  req.TimeoutSec,
		CreatedAtMs: now,
	}
	m.tasks[id] = t
	m.order = append(m.order, id)
	m.done[id] = make(chan struct{})
	m.pruneLocked()
	cp := *t
	m.saveLocked()
	go m.run(id, req)
	return cp, nil
}

func (m *taskManager) run(id string, req taskRequest) {
	select {
	case m.sem <- struct{}{}:
	case <-m.ctx.Done():
		m.finish(id, taskStateFailed, "Orbit 已停止，任务未执行", taskOutcome{})
		return
	}
	defer func() { <-m.sem }()

	m.mu.Lock()
	t := m.tasks[id]
	if t == nil {
		m.mu.Unlock()
		return
	}
	if m.ctx.Err() != nil {
		m.mu.Unlock()
		m.finish(id, taskStateFailed, "Orbit 已停止，任务未执行", taskOutcome{})
		return
	}
	t.State = taskStateRunning
	t.StartedAtMs = m.now().UnixMilli()
	m.saveLocked()
	runner := m.runner
	m.mu.Unlock()

	ctx, cancel := context.WithTimeout(m.ctx, time.Duration(req.TimeoutSec)*time.Second)
	defer cancel()
	outcome, err := runner.Run(ctx, req)
	state := taskStateSucceeded
	errMsg := ""
	if err != nil {
		switch {
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			state = taskStateTimeout
			errMsg = fmt.Sprintf("任务超时（%d 秒）", req.TimeoutSec)
		case errors.Is(ctx.Err(), context.Canceled):
			state = taskStateFailed
			errMsg = "Orbit 已停止，任务已取消"
		default:
			state = taskStateFailed
			errMsg = err.Error()
		}
	}
	m.finish(id, state, errMsg, outcome)
}

func (m *taskManager) finish(id, state, errMsg string, outcome taskOutcome) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.finishLocked(id, state, errMsg, outcome)
}

func (m *taskManager) finishLocked(id, state, errMsg string, outcome taskOutcome) {
	t := m.tasks[id]
	if t == nil || isTerminalTaskState(t.State) {
		return
	}
	now := m.now().UnixMilli()
	t.State = state
	t.Output = truncateTaskText(outcome.Output, agentTaskMaxOutputRunes)
	t.Error = truncateTaskText(errMsg, agentTaskMaxErrorRunes)
	t.SessionID = outcome.SessionID
	t.ExitCode = outcome.ExitCode
	t.Usage = outcome.Usage
	t.FinishedAtMs = now
	if t.StartedAtMs > 0 {
		t.DurationMs = now - t.StartedAtMs
	}
	if ch, ok := m.done[id]; ok {
		close(ch)
	}
	m.saveLocked()
}

func (m *taskManager) Get(id string) (agentTask, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.tasks[id]
	if t == nil {
		return agentTask{}, false
	}
	return *t, true
}

// List returns task snapshots newest first. Results include persisted tasks
// loaded from tasks.json so the panel shows finished tasks after a restart.
func (m *taskManager) List() []agentTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]agentTask, 0, len(m.order))
	for i := len(m.order) - 1; i >= 0; i-- {
		t := m.tasks[m.order[i]]
		if t == nil {
			continue
		}
		cp := *t
		if t.Usage != nil {
			cp.Usage = make(map[string]any, len(t.Usage))
			for k, v := range t.Usage {
				cp.Usage[k] = v
			}
		}
		out = append(out, cp)
	}
	return out
}

// Wait blocks until the task reaches a terminal state, wait elapses, or ctx
// is canceled. It always returns the task's current snapshot when found.
func (m *taskManager) Wait(ctx context.Context, id string, wait time.Duration) (agentTask, bool) {
	t, ok := m.Get(id)
	if !ok {
		return agentTask{}, false
	}
	if isTerminalTaskState(t.State) || wait <= 0 {
		return t, true
	}
	m.mu.Lock()
	ch := m.done[id]
	if ch == nil {
		if cur := m.tasks[id]; cur != nil {
			t = *cur
		}
		m.mu.Unlock()
		return t, true
	}
	m.mu.Unlock()

	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
	case <-ctx.Done():
	}
	t, ok = m.Get(id)
	return t, ok
}

// StopTasks cancels queued and running tasks during daemon shutdown.
func (s *Server) StopTasks() {
	if s.tasks != nil {
		s.tasks.StopAll()
	}
}

// StopAll cancels queued and running tasks. It is used by shutdown and tests.
func (m *taskManager) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopped {
		return
	}
	m.stopped = true
	m.cancel()
	for id, t := range m.tasks {
		if t != nil && t.State == taskStateQueued {
			m.finishLocked(id, taskStateFailed, "Orbit 已停止，任务未执行", taskOutcome{})
		}
	}
}

// isolatedTaskDataDir returns a data directory path that has no daemon.json.
// Task children inherit this ORBIT_DATA_DIR so their Orbit hooks and MCP
// server cannot report the headless task session back into the real Orbit
// state or recursively call Orbit tools.
func isolatedTaskDataDir() string {
	return filepath.Join(os.TempDir(), store.NewID("orbit-task-env"))
}

// taskIntArg parses a JSON integer argument strictly, rejecting zero,
// booleans, strings and non-integral numbers.
func taskIntArg(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		if x != float64(int(x)) {
			return 0, false
		}
		return int(x), true
	case int:
		return x, true
	case json.Number:
		n, err := x.Int64()
		if err != nil {
			return 0, false
		}
		return int(n), true
	}
	return 0, false
}

func truncateTaskText(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
}

func utf16Length(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func (s *Server) agentRunTask(r *http.Request, args map[string]any) (any, string) {
	agent := strings.ToLower(strings.TrimSpace(stringArg(args, "agent")))
	if agent != "codex" && agent != "zcode" {
		return nil, "agent 只支持 codex 或 zcode"
	}
	prompt := stringArg(args, "prompt")
	if strings.TrimSpace(prompt) == "" {
		return nil, "prompt 不能为空"
	}
	if len([]rune(prompt)) > agentTaskMaxPromptRunes {
		return nil, fmt.Sprintf("prompt 过长（最多 %d 个字符）", agentTaskMaxPromptRunes)
	}
	if agent == "zcode" && utf16Length(prompt) > 30000 {
		return nil, "prompt 过长（ZCode 命令行参数最多 30000 个 UTF-16 字符）"
	}
	cwd := strings.TrimSpace(stringArg(args, "cwd"))
	if cwd == "" {
		return nil, "cwd 必填（必须是已存在的工作目录）"
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return nil, "cwd 无效: " + err.Error()
	}
	if info, statErr := os.Stat(abs); statErr != nil || !info.IsDir() {
		return nil, "工作目录不存在: " + abs
	}

	modelName := strings.TrimSpace(stringArg(args, "model"))
	if agent == "zcode" && modelName != "" {
		return nil, "ZCode CLI 不支持按次指定 model（使用 ZCode 当前选中的模型），请省略 model"
	}
	if modelName != "" {
		if len([]rune(modelName)) > 200 || strings.ContainsAny(modelName, " \t\r\n") || strings.HasPrefix(modelName, "-") {
			return nil, "model 无效"
		}
	}
	resume := strings.TrimSpace(stringArg(args, "resume"))
	if resume != "" {
		if len([]rune(resume)) > 200 || strings.ContainsAny(resume, " \t\r\n") || strings.HasPrefix(resume, "-") {
			return nil, "resume 无效"
		}
	}
	mode := strings.ToLower(strings.TrimSpace(stringArg(args, "mode")))
	if agent == "codex" {
		if resume != "" && mode != "" {
			return nil, "codex 续聊（resume）沿用原会话沙箱策略，请省略 mode"
		}
		if mode == "" {
			mode = "read-only"
		}
		if mode != "read-only" && mode != "workspace-write" {
			return nil, "不支持的 codex mode：" + mode + "（可选 read-only、workspace-write）"
		}
	} else {
		if mode == "" {
			mode = "plan"
		}
		switch mode {
		case "plan", "build", "edit", "yolo", "guarded":
		default:
			return nil, "不支持的 zcode mode：" + mode + "（可选 plan、build、edit、yolo、guarded）"
		}
	}

	timeoutSec := agentTaskDefaultTimeoutSec
	if raw, present := args["timeoutSec"]; present && raw != nil {
		n, ok := taskIntArg(raw)
		if !ok || n < 1 || n > agentTaskMaxTimeoutSec {
			return nil, fmt.Sprintf("timeoutSec 必须在 1 到 %d 之间（整数秒）", agentTaskMaxTimeoutSec)
		}
		timeoutSec = n
	}
	wait := agentTaskDefaultWaitSec
	if _, ok := args["wait"]; ok {
		wait = intArg(args, "wait")
	}
	if wait < 0 {
		wait = 0
	}
	if wait > agentTaskMaxWaitSec {
		wait = agentTaskMaxWaitSec
	}
	t, err := s.tasks.Start(taskRequest{
		Agent:      agent,
		Prompt:     prompt,
		CWD:        abs,
		Model:      modelName,
		Mode:       mode,
		Resume:     resume,
		TimeoutSec: timeoutSec,
	})
	if err != nil {
		return nil, err.Error()
	}
	if wait > 0 {
		t, _ = s.tasks.Wait(r.Context(), t.ID, time.Duration(wait)*time.Second)
	}
	return t, ""
}

func (s *Server) agentGetTask(r *http.Request, args map[string]any) (any, string) {
	id := strings.TrimSpace(stringArg(args, "id"))
	if id == "" {
		return nil, "id 必填（run_task 返回的任务 id）"
	}
	wait := agentTaskDefaultWaitSec
	if _, ok := args["wait"]; ok {
		wait = intArg(args, "wait")
	}
	if wait < 0 {
		wait = 0
	}
	if wait > agentTaskMaxWaitSec {
		wait = agentTaskMaxWaitSec
	}
	t, ok := s.tasks.Wait(r.Context(), id, time.Duration(wait)*time.Second)
	if !ok {
		return nil, "没有找到任务 id 为 " + id + " 的任务"
	}
	return t, ""
}

func (s *Server) handleAgentTasksList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tasks": s.tasks.List()})
}

// handleAgentTaskCreate starts a task from the panel. It reuses the same
// validation as the run_task tool but always returns immediately instead of
// waiting for the task to finish.
func (s *Server) handleAgentTaskCreate(w http.ResponseWriter, r *http.Request) {
	var args map[string]any
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&args); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if args == nil {
		args = map[string]any{}
	}
	args["wait"] = 0
	result, errText := s.agentRunTask(r, args)
	if errText != "" {
		writeError(w, http.StatusBadRequest, errText)
		return
	}
	writeJSON(w, http.StatusOK, result)
}
