package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/hooks"
	"orbit/internal/mcpconfig"
	"orbit/internal/model"
)

func (s *Server) handleResolveApproval(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Decision string `json:"decision"`
		Message  string `json:"message"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	approval, err := s.Store.ResolveApproval(id, body.Decision, body.Message)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, approval)
}

func (s *Server) handleInstall(w http.ResponseWriter, r *http.Request) {
	agent := r.PathValue("agent")
	path, err := hooks.Install(agent, s.Exe)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	defer s.refreshConnectedClients()
	resp := map[string]any{
		"ok":         true,
		"agent":      agent,
		"configPath": path,
		"hint":       hooks.InstallHint(agent),
	}
	if mcpconfig.Supported(agent) {
		mpath, merr := mcpconfig.Install(agent, s.Exe)
		if merr != nil {
			writeError(w, http.StatusBadRequest, "hooks 已安装，但 MCP 配置失败: "+merr.Error())
			return
		}
		resp["mcpConfigPath"] = mpath
		resp["mcpInstalled"] = true
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleUninstall(w http.ResponseWriter, r *http.Request) {
	agent := r.PathValue("agent")
	path, err := hooks.Uninstall(agent)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	defer s.refreshConnectedClients()
	resp := map[string]any{
		"ok":         true,
		"agent":      agent,
		"configPath": path,
		"hint":       hooks.UninstallHint(agent),
	}
	if mcpconfig.Supported(agent) {
		mpath, removed, merr := mcpconfig.Uninstall(agent, s.Exe)
		if merr != nil {
			writeError(w, http.StatusBadRequest, "hooks 已卸载，但 MCP 配置移除失败: "+merr.Error())
			return
		}
		resp["mcpConfigPath"] = mpath
		resp["mcpRemoved"] = removed
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		BriefRevision    string
		First            bool
		DispatchRevision *int64 `json:"dispatchRevision"`
		SessionKey       string `json:"sessionKey"`
		Agent            string `json:"agent"`
		SessionID        string `json:"sessionId"`
		Text             string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	text := strings.TrimSpace(body.Text)
	if text == "" {
		writeError(w, http.StatusBadRequest, "消息不能为空")
		return
	}
	if len(text) > 20000 {
		if body.DispatchRevision != nil || body.BriefRevision != "" {
			writeError(w, 400, "交接材料超过 20000 字节，请精简后重新预览")
			return
		}
		text = text[:20000]
	}
	key := strings.TrimSpace(body.SessionKey)
	if key == "" && body.Agent != "" && body.SessionID != "" {
		key = body.Agent + ":" + body.SessionID
	}
	sess, ok := s.Store.GetSession(key)
	if !ok {
		writeError(w, http.StatusBadRequest, "找不到会话，请先选择会话")
		return
	}
	if body.BriefRevision != "" {
		var err error
		text, err = s.attachBrief(text, body.BriefRevision, "", key, body.First)
		if err != nil {
			writeError(w, 409, err.Error())
			return
		}
	}
	delivery := ""
	if hooks.IsExtended(sess.Agent) {
		if can, why := s.agentReachability(sess); can != true {
			writeError(w, http.StatusBadRequest, why)
			return
		}
		delivery = "mcp-inbox"
	}
	msg := model.Message{
		Agent:      sess.Agent,
		SessionKey: sess.Key,
		SessionID:  sess.SessionID,
		From:       "user",
		Delivery:   delivery,
		Text:       text,
	}
	if body.DispatchRevision != nil {
		if msg, ok = s.Store.DispatchMessage(msg, *body.DispatchRevision); !ok {
			writeError(w, http.StatusConflict, "会话状态已变化或仍有消息待处理，请重新检查接收人")
			return
		}
	} else {
		msg = s.Store.AddMessage(msg)
	}
	s.Store.AddTurn(sess.Key, model.TurnRoleUser, text, "panel")
	if sess.ACPManaged {
		if err := s.ACP.SendPrompt(sess.Key, msg.ID, text); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, msg)
		return
	}
	if sess.Agent == "codex" {
		// While a turn is active and our Stop hook is installed, the hook returns
		// the queued message as a continuation prompt. codex queue is the fallback
		// for idle/finished sessions or a missing hook installation.
		active := sess.Status == model.StatusWorking || sess.Status == model.StatusWaitingApproval
		if !active || !hooks.Status("codex", s.Exe).HooksInstalled {
			if s.Store.BeginDelivery(msg.ID, "codex-queue") {
				go s.deliverCodexQueue(msg)
			}
		}
	}
	writeJSON(w, http.StatusOK, msg)
}

const (
	defaultCodexQueueTimeout = 2 * time.Minute
	codexQueueWaitDelay      = 2 * time.Second
)

func (s *Server) deliverCodexQueue(msg model.Message) {
	s.deliverCodexQueueWithTimeout(msg, defaultCodexQueueTimeout)
}

func (s *Server) deliverCodexQueueWithTimeout(msg model.Message, timeout time.Duration) {
	path, err := resolveCodexTaskPath()
	if err != nil {
		s.Store.MarkMessage(msg.ID, "failed", "codex-queue", "未找到 codex 命令")
		return
	}
	ctx := context.Background()
	cancel := func() {}
	if timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()
	cmd := buildCodexCommand(ctx, path, msg)
	cmd.WaitDelay = codexQueueWaitDelay
	out, err := runCodexQueueCommand(ctx, cmd)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			s.Store.MarkMessage(msg.ID, "failed", "codex-queue",
				fmt.Sprintf("codex queue 超时（%s），投递结果未确认", timeout))
			return
		}
		detail := strings.TrimSpace(string(out))
		if detail != "" {
			detail = err.Error() + " · " + detail
		}
		if len(detail) > 400 {
			detail = detail[:400]
		}
		if detail == "" {
			detail = err.Error()
		}
		s.Store.MarkMessage(msg.ID, "failed", "codex-queue", detail)
		return
	}
	s.Store.MarkMessage(msg.ID, "delivered", "codex-queue", "")
}

func buildCodexCommand(ctx context.Context, path string, msg model.Message) *exec.Cmd {
	args := []string{"queue", "--thread", msg.SessionID, "--message", msg.Text, "--resume"}
	if runtime.GOOS == "windows" {
		lower := strings.ToLower(path)
		ps1 := path
		if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
			candidate := strings.TrimSuffix(path, filepath.Ext(path)) + ".ps1"
			if _, err := os.Stat(candidate); err == nil {
				ps1 = candidate
			}
		}
		if strings.HasSuffix(strings.ToLower(ps1), ".ps1") {
			full := append([]string{"-NoLogo", "-NoProfile", "-NonInteractive", "-File", ps1}, args...)
			return exec.CommandContext(ctx, "powershell.exe", full...)
		}
		if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
			return batchCommand(ctx, path, args)
		}
	}
	return exec.CommandContext(ctx, path, args...)
}

func splitCommandLine(s string) []string {
	var out []string
	var cur strings.Builder
	quote := rune(0)
	escaped := false
	for _, r := range s {
		if escaped {
			cur.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && quote != 0 {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			continue
		}
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
			continue
		}
		cur.WriteRune(r)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func (s *Server) handleACPStart(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Cwd             string `json:"cwd"`
		Command         string `json:"command"`
		ResumeSessionID string `json:"resumeSessionId"`
		Temporary       bool   `json:"temporary"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, 400, "无效的会话请求")
		return
	}
	if body.Temporary {
		info, err := os.Stat(body.Cwd)
		if body.Command != "" || body.ResumeSessionID != "" || !filepath.IsAbs(body.Cwd) || err != nil || !info.IsDir() {
			writeError(w, 400, "请填写已存在的完整工作目录")
			return
		}
	}
	s.settingsMu.Lock()
	settings := config.LoadSettings()
	if strings.TrimSpace(body.Command) != "" {
		settings.ACPCommand = splitCommandLine(body.Command)
	}
	if strings.TrimSpace(body.Cwd) != "" {
		settings.ACPCwd = strings.TrimSpace(body.Cwd)
	}
	var saveErr error
	if !body.Temporary {
		saveErr = config.SaveSettings(settings)
	}
	s.settingsMu.Unlock()
	if saveErr != nil {
		writeError(w, http.StatusInternalServerError, saveErr.Error())
		return
	}
	var (
		key string
		err error
	)
	if resumeID := strings.TrimSpace(body.ResumeSessionID); resumeID != "" {
		key, err = s.ACP.Resume(resumeID, settings.ACPCwd, settings.ACPCommand)
	} else {
		key, err = s.ACP.Start(settings.ACPCwd, settings.ACPCommand)
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	sess, _ := s.Store.GetSession(key)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sessionKey": key, "revision": sess.UpdatedAt})
}

func (s *Server) handleACPStop(w http.ResponseWriter, r *http.Request) {
	s.ACP.Stop()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, config.LoadSettings())
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UsageUnit  *string `json:"usageUnit"`
		ACPCommand string  `json:"acpCommand"`
		ACPCwd     string  `json:"acpCwd"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	settings := config.LoadSettings()
	if body.UsageUnit != nil {
		switch *body.UsageUnit {
		case "plain", "cn", "intl":
			settings.UsageUnit = *body.UsageUnit
		default:
			writeError(w, http.StatusBadRequest, "请选择完整数字、中式或西式")
			return
		}
	}
	if strings.TrimSpace(body.ACPCommand) != "" {
		settings.ACPCommand = splitCommandLine(body.ACPCommand)
	}
	if strings.TrimSpace(body.ACPCwd) != "" {
		settings.ACPCwd = strings.TrimSpace(body.ACPCwd)
	}
	if err := config.SaveSettings(settings); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.Glance.SetUnit(settings.UsageUnit)
	writeJSON(w, http.StatusOK, settings)
}

var errNoACP = errors.New("ACP manager is not configured")
