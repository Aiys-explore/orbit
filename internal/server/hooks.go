package server

import (
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"orbit/internal/hooks"
	"orbit/internal/model"
)

const maxHookBody = 8 << 20

func (s *Server) handleHook(w http.ResponseWriter, r *http.Request) {
	agent := r.PathValue("agent")
	if !slices.Contains(hooks.SupportedAgents, agent) && !hooks.IsExtended(agent) {
		writeError(w, http.StatusBadRequest, "unsupported agent")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxHookBody+1))
	if err != nil || len(body) > maxHookBody {
		writeError(w, http.StatusBadRequest, "cannot read hook body")
		return
	}
	ev, err := hooks.ParseInput(agent, body)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if hooks.IsExtended(agent) {
		// This channel never resolves permissions, injects messages or accepts
		// content. Keep the status-only contract even if a parser changes.
		switch ev.Name {
		case "SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "Stop", "SessionEnd":
			if ev.SessionID != "" {
				s.Store.ApplyHookEvent(model.HookEvent{Agent: agent, Name: ev.Name, SessionID: ev.SessionID})
				if ev.Name == "SessionEnd" {
					s.closeMailboxes(agent+":"+ev.SessionID, agentCallerPayload{})
				}
			}
		}
		writeRawJSON(w, hooks.EmptyResponse())
		return
	}
	ev.ProcessChain = parsePIDList(r.Header.Get("X-Orbit-Process-Chain"))
	// ACP-managed MiniMax Code sessions receive their events over ACP; the same
	// runtime also fires user hooks, so ignore those duplicates here. Keep the
	// hook process chain so MCP calls made from the same runtime (the ACP
	// session's Orbit MCP server) can be attributed to this session.
	if agent == "minimax-code" && ev.SessionID != "" && s.Store.IsACPManaged(agent, ev.SessionID) {
		if len(ev.ProcessChain) > 0 {
			s.Store.UpdateSession(agent+":"+ev.SessionID, func(sess *model.Session) {
				sess.HookPIDs = append([]int(nil), ev.ProcessChain...)
			})
		}
		writeRawJSON(w, hooks.EmptyResponse())
		return
	}
	sessionKey, approvalID := s.Store.ApplyHookEvent(ev)
	if sessionKey != "" && (ev.Name == "UserPromptSubmit" || ev.Name == "Stop") {
		if session, ok := s.Store.GetSession(sessionKey); ok {
			s.recordWorkSignal(session)
		}
	}

	switch ev.Name {
	case "SessionStart":
		// Only new interactive sessions. Orbit's own headless tasks have a
		// separate ORBIT_DATA_DIR and already include their reviewed brief.
		if agent == "codex" && ev.Source == "startup" && ev.SessionID != "" && ev.CWD != "" && ev.Raw["agent_type"] == nil && ev.Raw["parent_thread_id"] == nil {
			if b, e := s.deskBriefFor("", sessionKey, true); e == nil && b.Text != "" {
				writeJSON(w, 200, map[string]any{"hookSpecificOutput": map[string]string{"hookEventName": "SessionStart", "additionalContext": b.Text}})
				return
			}
		}
		writeRawJSON(w, hooks.EmptyResponse())
	case "PermissionRequest":
		if approvalID != "" {
			if approval, ok := s.Store.GetApproval(approvalID); ok && approval.Resolvable {
				decision, resolved := s.Store.WaitApproval(r.Context(), approvalID, 30*time.Minute)
				if !resolved {
					writeRawJSON(w, hooks.EmptyResponse())
					return
				}
				writeRawJSON(w, hooks.PermissionResponse(agent, decision, ""))
				return
			}
		}
		// MiniMax Code hooks have a 1-10 second limit; human approval stays in MCode.
		writeRawJSON(w, hooks.EmptyResponse())
	case "Stop", "SubagentStop":
		if msg, ok := s.Store.ClaimMessage(agent, sessionKey); ok {
			s.Store.MarkMessage(msg.ID, "delivered", "hook:stop", "")
			s.Store.UpdateSession(sessionKey, func(sess *model.Session) {
				sess.Status = model.StatusWorking
				sess.LastMessage = "已注入消息: " + msg.Text
			})
			writeRawJSON(w, hooks.StopContinuationResponse(msg.Text))
			return
		}
		writeRawJSON(w, hooks.EmptyResponse())
	default:
		writeRawJSON(w, hooks.EmptyResponse())
	}
}

func writeRawJSON(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func parsePIDList(raw string) []int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		pid, err := strconv.Atoi(strings.TrimSpace(p))
		if err == nil && pid > 0 {
			out = append(out, pid)
		}
	}
	return out
}
