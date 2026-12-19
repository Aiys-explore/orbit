package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"orbit/internal/config"
	"orbit/internal/hooks"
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
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "agent": agent, "configPath": path})
}

func (s *Server) handleUninstall(w http.ResponseWriter, r *http.Request) {
	agent := r.PathValue("agent")
	path, err := hooks.Uninstall(agent)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "agent": agent, "configPath": path})
}

func (s *Server) handleMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		SessionKey string `json:"sessionKey"`
		Agent      string `json:"agent"`
		SessionID  string `json:"sessionId"`
		Text       string `json:"text"`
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
	msg := s.Store.AddMessage(model.Message{
		Agent:      sess.Agent,
		SessionKey: sess.Key,
		SessionID:  sess.SessionID,
		From:       "user",
		Text:       text,
	})
	if sess.ACPManaged {
		s.Store.BeginDelivery(msg.ID, "acp:prompt")
		if err := s.ACP.SendPrompt(sess.Key, msg.ID, text); err != nil {
			s.Store.MarkMessage(msg.ID, "failed", "acp:prompt", err.Error())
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

func (s *Server) deliverCodexQueue(msg model.Message) {
	path, err := exec.LookPath("codex")
	if err != nil {
		s.Store.MarkMessage(msg.ID, "failed", "codex-queue", "未找到 codex 命令")
		return
	}
	cmd := buildCodexCommand(path, msg)
	out, err := cmd.CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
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

func buildCodexCommand(path string, msg model.Message) *exec.Cmd {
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
			return exec.Command("powershell.exe", full...)
		}
		if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
			return batchCommand(path, args)
		}
	}
	return exec.Command(path, args...)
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
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		body = struct {
			Cwd             string `json:"cwd"`
			Command         string `json:"command"`
			ResumeSessionID string `json:"resumeSessionId"`
		}{}
	}
	settings := config.LoadSettings()
	if strings.TrimSpace(body.Command) != "" {
		settings.ACPCommand = splitCommandLine(body.Command)
	}
	if strings.TrimSpace(body.Cwd) != "" {
		settings.ACPCwd = strings.TrimSpace(body.Cwd)
	}
	if err := config.SaveSettings(settings); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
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
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "sessionKey": key})
}

func (s *Server) handleACPStop(w http.ResponseWriter, r *http.Request) {
	s.ACP.Stop()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, config.LoadSettings())
}

func (s *Server) handleSaveSettings(w http.ResponseWriter, r *http.Request) {
	settings := config.LoadSettings()
	var body struct {
		ACPCommand string `json:"acpCommand"`
		ACPCwd     string `json:"acpCwd"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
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
	writeJSON(w, http.StatusOK, settings)
}

var errNoACP = errors.New("ACP manager is not configured")
