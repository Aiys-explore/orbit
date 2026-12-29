package acp

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/store"
	"orbit/internal/version"
)

const (
	protocolVersion          = 1
	acpQueuedFailedError     = "ACP 进程已结束，消息未发送"
	acpDeliveringFailedError = "ACP 进程已结束，投递结果未确认"
	acpNotSentError          = "ACP 请求未写入，消息未发送"
)

type promptItem struct {
	msgID string
	text  string
}

type acpSession struct {
	mcpAlias string
	id       string
	key      string
	queue    chan promptItem
	proc     *process
	mu       sync.Mutex
	text     string
}

type process struct {
	cmd          *exec.Cmd
	conn         *Conn
	ctx          context.Context
	cancel       context.CancelFunc
	done         chan struct{}
	exited       chan struct{}
	expectedStop atomic.Bool
	closeOnce    sync.Once
}

func (p *process) finish(err error) {
	p.closeOnce.Do(func() {
		p.cancel()
		p.conn.Close(err)
		close(p.done)
	})
}

// Manager owns one MiniMax Code ACP process and its sessions.
type Manager struct {
	store      *store.Store
	startMu    sync.Mutex
	mu         sync.Mutex
	proc       *process
	sessions   map[string]*acpSession
	command    string
	mcpExe     string
	summaryDir string
	appVer     string
	lastErr    string
	stderr     *ringBuffer
}

// NewManager creates an ACP manager bound to the store.
func NewManager(st *store.Store) *Manager {
	return &Manager{
		store:    st,
		sessions: map[string]*acpSession{},
		stderr:   newRingBuffer(4096),
	}
}

// IsolateSummary is set before starting a private, one-shot manager.
func (m *Manager) IsolateSummary(dir string) { m.summaryDir = dir }

// SetMCPExe sets the Orbit executable that ACP sessions receive as their
// cross-agent MCP server (mcp --client=minimax-code). An empty exe disables
// MCP injection.
func (m *Manager) SetMCPExe(exe string) {
	m.mu.Lock()
	m.mcpExe = strings.TrimSpace(exe)
	m.mu.Unlock()
}

// SetVersion sets the Orbit version reported to the ACP agent.
func (m *Manager) SetVersion(v string) {
	m.mu.Lock()
	m.appVer = strings.TrimSpace(v)
	m.mu.Unlock()
}

func (m *Manager) clientVersion() string {
	m.mu.Lock()
	v := m.appVer
	m.mu.Unlock()
	if v == "" {
		return version.String()
	}
	return v
}

// Status reports whether the ACP bridge can run.
func (m *Manager) Status(configured []string) model.ACPStatus {
	fields := CommandFields(configured)
	st := model.ACPStatus{Command: commandString(fields)}
	if _, err := exec.LookPath(fields[0]); err == nil {
		st.Available = true
	}
	m.mu.Lock()
	p := m.proc
	st.Running = p != nil
	if p != nil && m.command != "" {
		st.Command = m.command
		st.Available = true
	}
	st.Sessions = len(m.sessions)
	st.Error = m.lastErr
	m.mu.Unlock()
	if !st.Available {
		st.Hint = "未找到 mcode。请安装 @minimax-ai/code-acp，或把 ACP 命令设为可用的启动命令（例如 npx -y @minimax-ai/code-acp acp）"
	}
	return st
}

// ensureProcessLocked resolves cwd, launches the ACP process when needed and
// runs the initialize handshake for a fresh process. Callers must hold m.startMu.
func (m *Manager) ensureProcessLocked(cwd string, configured []string) (*process, string, error) {
	if strings.TrimSpace(cwd) == "" {
		if h, err := os.UserHomeDir(); err == nil {
			cwd = h
		} else {
			cwd = "."
		}
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return nil, "", err
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		return nil, "", fmt.Errorf("工作目录不存在: %s", abs)
	}
	cwd = abs
	fields := CommandFields(configured)
	if len(fields) == 0 {
		return nil, "", errors.New("ACP 命令为空")
	}

	m.mu.Lock()
	p := m.proc
	if p != nil {
		select {
		case <-p.conn.Done():
			m.proc = nil
			p = nil
		default:
		}
	}
	m.command = commandString(fields)
	m.mu.Unlock()

	spawned := false
	if p == nil {
		p, err = m.spawn(fields, cwd)
		if err != nil {
			m.setErr(err)
			return nil, "", err
		}
		spawned = true
		m.mu.Lock()
		m.proc = p
		m.command = commandString(fields)
		m.lastErr = ""
		m.mu.Unlock()
	}

	if spawned {
		initCtx, cancel := context.WithTimeout(p.ctx, 90*time.Second)
		initParams := map[string]any{
			"protocolVersion":    protocolVersion,
			"clientCapabilities": map[string]any{},
			"clientInfo":         map[string]any{"name": "orbit", "version": m.clientVersion()},
		}
		_, initErr := p.conn.Request(initCtx, "initialize", initParams)
		cancel()
		if initErr != nil {
			m.setErr(initErr)
			m.dropProcess(p)
			return nil, "", fmt.Errorf("ACP initialize 失败: %w", initErr)
		}
	}
	return p, cwd, nil
}

// mcpServerConfig returns the Orbit MCP server entry passed to ACP
// session/new or session/resume. Before session/new returns an ID, give
// the MCP subprocess a unique alias and bind it only after a successful reply.
func (m *Manager) mcpServerConfig(sessionID string) []any {
	m.mu.Lock()
	mcpExe := m.mcpExe
	m.mu.Unlock()
	mcpServers := []any{}
	if mcpExe != "" {
		env := []any{}
		if id := strings.TrimSpace(sessionID); id != "" {
			env = append(env, map[string]any{
				"name":  "ORBIT_MCP_SESSION_ID",
				"value": id,
			})
		}
		mcpServers = append(mcpServers, map[string]any{
			"name":    "orbit",
			"command": mcpExe,
			"args":    []string{"mcp", "--client=minimax-code"},
			"env":     env,
		})
	}
	return mcpServers
}

// ResolveAlias never falls back to the latest or only active session.
func (m *Manager) ResolveAlias(alias string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if alias == "" || m.proc == nil || m.proc.ctx.Err() != nil {
		return "", false
	}
	for _, session := range m.sessions {
		if session != nil && session.mcpAlias == alias && session.proc == m.proc {
			return session.key, true
		}
	}
	return "", false
}

func (m *Manager) attachSession(p *process, sessionID, cwd, alias string) string {
	m.mu.Lock()
	if m.proc == p {
		m.lastErr = ""
	}
	m.mu.Unlock()
	key := m.store.EnsureSession("minimax-code", sessionID, "MiniMax ACP · "+filepath.Base(cwd), true)
	m.store.UpdateSession(key, func(s *model.Session) {
		s.Status = model.StatusIdle
		s.CWD = cwd
	})
	s := &acpSession{mcpAlias: alias, id: sessionID, key: key, queue: make(chan promptItem, 32), proc: p}
	m.mu.Lock()
	m.sessions[sessionID] = s
	m.mu.Unlock()
	go m.worker(p, s)
	return key
}

// Start launches the ACP process if needed and creates a new session in cwd.
func (m *Manager) Start(cwd string, configured []string) (string, error) {
	m.startMu.Lock()
	defer m.startMu.Unlock()

	p, cwd, err := m.ensureProcessLocked(cwd, configured)
	if err != nil {
		return "", err
	}
	alias := "orbit-acp:" + rand.Text()
	newCtx, cancelNew := context.WithTimeout(p.ctx, 90*time.Second)
	raw, err := p.conn.Request(newCtx, "session/new", map[string]any{
		"cwd":        cwd,
		"mcpServers": m.mcpServerConfig(alias),
	})
	cancelNew()
	if err != nil {
		m.setErr(err)
		select {
		case <-p.conn.Done():
			m.dropProcess(p)
		default:
		}
		return "", fmt.Errorf("ACP session/new 失败: %w", err)
	}
	var result struct {
		SessionID string `json:"sessionId"`
	}
	if err := json.Unmarshal(raw, &result); err != nil || result.SessionID == "" {
		return "", fmt.Errorf("ACP session/new 返回无效: %s", string(raw))
	}
	key := m.attachSession(p, result.SessionID, cwd, alias)
	m.store.UpdateSession(key, func(s *model.Session) {
		s.LastMessage = "ACP 会话已建立"
	})
	return key, nil
}

// Resume attaches an existing MiniMax Code session to a fresh or already
// running ACP process without creating a new session id. The existing state
// entry and its message history are kept.
func (m *Manager) Resume(sessionID, cwd string, configured []string) (string, error) {
	m.startMu.Lock()
	defer m.startMu.Unlock()

	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return "", errors.New("ACP sessionId 为空")
	}
	p, cwd, err := m.ensureProcessLocked(cwd, configured)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	existing := m.sessions[sessionID]
	m.mu.Unlock()
	if existing != nil {
		return existing.key, nil
	}
	// Drop a process chain left over from a previous ACP runtime before
	// asking the new one to resume. Any hook fired while session/resume is in
	// flight can still record the new chain and must not be cleared again in
	// attachSession.
	m.store.ClearHookPIDs("minimax-code:" + sessionID)
	resumeCtx, cancelResume := context.WithTimeout(p.ctx, 90*time.Second)
	_, err = p.conn.Request(resumeCtx, "session/resume", map[string]any{
		"sessionId":  sessionID,
		"cwd":        cwd,
		"mcpServers": m.mcpServerConfig(sessionID),
	})
	cancelResume()
	if err != nil {
		m.setErr(err)
		select {
		case <-p.conn.Done():
			m.dropProcess(p)
		default:
		}
		return "", fmt.Errorf("ACP session/resume 失败: %w", err)
	}
	return m.attachSession(p, sessionID, cwd, ""), nil
}

func (m *Manager) dropProcess(p *process) {
	m.mu.Lock()
	if m.proc == p {
		m.proc = nil
	}
	m.mu.Unlock()
	m.stopIfOwned(p, true)
}

func (m *Manager) spawn(fields []string, cwd string) (*process, error) {
	cmd, err := buildExec(fields, cwd)
	if err != nil {
		return nil, err
	}
	if m.summaryDir != "" {
		cmd.Env = append(cmd.Environ(), "ORBIT_DATA_DIR="+m.summaryDir)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 ACP 失败: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &process{cmd: cmd, ctx: ctx, cancel: cancel, done: make(chan struct{}), exited: make(chan struct{})}
	p.conn = NewConn(stdin, func(method string, params json.RawMessage) (any, *RPCError) {
		return m.handleRequest(p, method, params)
	}, func(method string, params json.RawMessage) {
		m.handleNotification(p, method, params)
	})
	p.conn.SetOnClose(func(err error) {
		if err != nil && !errors.Is(err, io.EOF) && !p.expectedStop.Load() {
			m.mu.Lock()
			if m.proc == p && m.lastErr == "" {
				m.lastErr = "ACP 连接关闭: " + err.Error()
			}
			m.mu.Unlock()
		}
	})
	p.conn.Start(stdout)
	if m.summaryDir != "" {
		go io.Copy(io.Discard, stderr)
	} else {
		go m.readStderr(stderr)
	}
	go func() {
		waitErr := cmd.Wait()
		if waitErr != nil && !p.expectedStop.Load() {
			m.mu.Lock()
			m.lastErr = "ACP 进程退出: " + waitErr.Error()
			m.mu.Unlock()
		}
		p.finish(waitErr)
		m.onExit(p, waitErr)
	}()
	return p, nil
}

func (m *Manager) readStderr(r io.Reader) {
	buf := make([]byte, 4096)
	_ = os.MkdirAll(config.DataDir(), 0o700)
	logPath := filepath.Join(config.DataDir(), "acp.log")
	f, _ := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if f != nil {
		defer f.Close()
	}
	for {
		n, err := r.Read(buf)
		if n > 0 {
			chunk := string(buf[:n])
			m.stderr.Write(chunk)
			if f != nil {
				_, _ = f.WriteString(chunk)
			}
		}
		if err != nil {
			return
		}
	}
}

func (m *Manager) onExit(p *process, err error) {
	m.mu.Lock()
	if m.proc == p {
		m.proc = nil
	}
	var active []*acpSession
	for id, s := range m.sessions {
		if s.proc == p {
			active = append(active, s)
			delete(m.sessions, id)
		}
	}
	m.mu.Unlock()
	expected := p.expectedStop.Load()
	for _, s := range active {
		m.store.CancelApprovalsForSession(s.key, "cancelled")
		m.store.FailPendingMessages(s.key, "acp:prompt", acpQueuedFailedError, acpDeliveringFailedError)
		m.store.UpdateSession(s.key, func(sess *model.Session) {
			sess.Status = model.StatusIdle
			sess.CurrentTool = ""
			sess.HookPIDs = nil
			if expected {
				sess.LastMessage = "ACP 会话已停止"
			} else {
				sess.LastMessage = "ACP 进程已结束"
			}
		})
		m.store.AppendTimeline(s.key, model.TimelineEvent{Kind: model.TimelineSessionEnd})
	}
	_ = err
	close(p.exited)
}

func (m *Manager) setErr(err error) {
	if err == nil {
		return
	}
	m.mu.Lock()
	detail := err.Error()
	if tail := strings.TrimSpace(m.stderr.String()); tail != "" {
		lines := strings.Split(tail, "\n")
		if len(lines) > 3 {
			lines = lines[len(lines)-3:]
		}
		detail += " | " + strings.Join(lines, " ")
	}
	m.lastErr = detail
	m.mu.Unlock()
}

func (m *Manager) stopIfOwned(p *process, expected bool) {
	if expected {
		p.expectedStop.Store(true)
	}
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	p.finish(errors.New("ACP stopped"))
}

// Stop ends the ACP process.
func (m *Manager) Stop() {
	m.mu.Lock()
	p := m.proc
	m.mu.Unlock()
	if p == nil {
		return
	}
	m.stopIfOwned(p, true)
	select {
	case <-p.exited:
	case <-time.After(2 * time.Second):
	}
}

func (m *Manager) worker(p *process, s *acpSession) {
	for {
		select {
		case <-p.ctx.Done():
			return
		case item := <-s.queue:
			if p.ctx.Err() != nil {
				m.store.FailQueuedMessage(item.msgID, "acp:prompt", acpQueuedFailedError)
				return
			}
			if !m.store.BeginDelivery(item.msgID, "acp:prompt") {
				// The queued delivery was already read and cancelled by
				// get_replies. Do not send it a second time.
				continue
			}
			m.store.AppendTimeline(s.key, model.TimelineEvent{
				Kind:   model.TimelinePrompt,
				Detail: model.Truncate(strings.Join(strings.Fields(item.text), " "), 80),
			})
			s.mu.Lock()
			s.text = ""
			s.mu.Unlock()
			_, written, err := p.conn.RequestWithWriteStatus(p.ctx, "session/prompt", map[string]any{
				"sessionId": s.id,
				"prompt":    []map[string]any{{"type": "text", "text": item.text}},
			})
			if err != nil {
				var rpcErr *RPCError
				switch {
				case errors.As(err, &rpcErr) && p.ctx.Err() == nil:
					m.store.MarkMessage(item.msgID, "failed", "acp:prompt", err.Error())
					m.store.UpdateSession(s.key, func(sess *model.Session) {
						sess.Status = model.StatusError
						sess.LastMessage = "ACP 发送失败: " + err.Error()
						sess.CurrentTool = ""
					})
					m.store.AppendTimeline(s.key, model.TimelineEvent{
						Kind:   model.TimelineStop,
						Status: "error",
						Detail: model.Truncate(err.Error(), 80),
					})
					continue
				case !written:
					// The prompt never reached ACP stdin, so it was not sent.
					m.store.MarkMessage(item.msgID, "failed", "acp:prompt", acpNotSentError)
					return
				default:
					// The connection closed (for example the ACP process exited
					// mid-prompt) rather than the agent rejecting the prompt, so
					// we cannot know whether it was processed.
					m.store.MarkMessage(item.msgID, "failed", "acp:prompt", acpDeliveringFailedError)
					return
				}
			}
			m.store.MarkMessage(item.msgID, "delivered", "acp:prompt", "")
			s.mu.Lock()
			replyText := strings.TrimSpace(s.text)
			s.text = ""
			s.mu.Unlock()
			if replyText != "" {
				m.store.AddTurn(s.key, model.TurnRoleAssistant, replyText, "acp")
			}
			pending := m.store.HasPendingApproval(s.key)
			m.store.UpdateSession(s.key, func(sess *model.Session) {
				if pending {
					sess.Status = model.StatusWaitingApproval
				} else {
					sess.Status = model.StatusIdle
				}
				sess.CurrentTool = ""
			})
			m.store.AppendTimeline(s.key, model.TimelineEvent{Kind: model.TimelineStop})
		}
	}
}

// HasSession reports whether sessionKey is attached to the current ACP process.
func (m *Manager) HasSession(sessionKey string) bool {
	if m == nil || sessionKey == "" {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.proc == nil || m.proc.ctx.Err() != nil {
		return false
	}
	for _, s := range m.sessions {
		if s != nil && s.proc == m.proc && s.key == sessionKey {
			return true
		}
	}
	return false
}

// SendPrompt queues a user message for an ACP-managed session.
func (m *Manager) SendPrompt(sessionKey, msgID, text string) error {
	m.mu.Lock()
	var target *acpSession
	for _, s := range m.sessions {
		if s.key == sessionKey {
			target = s
			break
		}
	}
	if target == nil {
		m.mu.Unlock()
		err := errors.New("该会话不在当前 ACP 进程中，请新建 ACP 会话")
		m.store.FailQueuedMessage(msgID, "acp:prompt", err.Error())
		return err
	}
	// Keep m.mu held across the non-blocking send so onExit cannot remove the
	// session and run FailPendingMessages between admission and queueing.
	select {
	case target.queue <- promptItem{msgID: msgID, text: text}:
		m.mu.Unlock()
		return nil
	default:
		m.mu.Unlock()
		err := errors.New("ACP 消息队列已满")
		m.store.FailQueuedMessage(msgID, "acp:prompt", err.Error())
		return err
	}
}
