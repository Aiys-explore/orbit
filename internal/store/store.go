package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"orbit/internal/model"
	"orbit/internal/persist"
)

// Store is the in-memory state with JSON persistence and change notifications.
type Store struct {
	mu             sync.Mutex
	sessions       map[string]*model.Session
	approvals      map[string]*model.Approval
	waits          map[string]chan string
	messages       []*model.Message
	agentMsgs      []*model.AgentMessage
	turns          map[string][]*model.Turn
	timeline       map[string][]*model.TimelineEvent
	subs           map[chan struct{}]struct{}
	path           string
	now            func() time.Time
	timelineSeq    uint64
	turnsRev       uint64
	claimedUserMsg map[string]bool
	persistOK      bool
}

type persisted struct {
	SchemaVersion int                               `json:"schema_version"`
	Sessions      map[string]*model.Session         `json:"sessions"`
	Messages      []*model.Message                  `json:"messages"`
	AgentMessages []*model.AgentMessage             `json:"agentMessages,omitempty"`
	Turns         map[string][]*model.Turn          `json:"turns,omitempty"`
	TurnsRev      uint64                            `json:"turnsRev,omitempty"`
	Timeline      map[string][]*model.TimelineEvent `json:"timeline,omitempty"`
}

// New creates a store, loading persisted sessions/messages when present.
func New(path string) *Store {
	s := &Store{
		sessions:  map[string]*model.Session{},
		approvals: map[string]*model.Approval{},
		waits:     map[string]chan string{},
		turns:     map[string][]*model.Turn{},
		timeline:  map[string][]*model.TimelineEvent{},
		subs:      map[chan struct{}]struct{}{},
		path:      path,
		now:       time.Now,
		persistOK: path != "",
	}
	s.load()
	return s
}

func (s *Store) load() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var p persisted
	if json.Unmarshal(data, &p) != nil {
		if _, bakErr := persist.QuarantineCorrupt(s.path, s.now()); bakErr != nil {
			s.persistOK = false
		}
		return
	}
	changed := false
	for k, v := range p.Sessions {
		if v != nil {
			if v.Status == model.StatusWorking || v.Status == model.StatusWaitingApproval {
				v.Status = model.StatusIdle
				changed = true
			}
			if v.ExternalWait {
				v.ExternalWait = false
				changed = true
			}
			if v.CurrentTool != "" {
				v.CurrentTool = ""
				changed = true
			}
			if len(v.HookPIDs) > 0 {
				v.HookPIDs = nil
				changed = true
			}
			if v.IsInternalMarker() && !v.Internal {
				v.Internal = true
				changed = true
			}
			if model.IsRuntimeNoticeText(v.LastMessage) {
				v.LastMessage = ""
				changed = true
			}
			if model.IsRuntimeNoticeFragment(v.Title) {
				v.Title = ""
				changed = true
			}
			s.sessions[k] = v
		}
	}
	s.messages = p.Messages
	s.agentMsgs = p.AgentMessages
	// A queued Codex hand-off from the previous run is no longer in flight;
	// let its reply become readable through get_replies again.
	for _, m := range s.agentMsgs {
		if m == nil {
			continue
		}
		for i := range m.Replies {
			if m.Replies[i].AutoPending {
				m.Replies[i].AutoPending = false
				changed = true
			}
		}
	}
	// A message left in "delivering" when the previous process stopped has an
	// unknown outcome. Mark it failed instead of leaving it in flight forever;
	// never retry automatically because the agent may already have processed it.
	for _, m := range s.messages {
		if m == nil || m.Status != "delivering" {
			continue
		}
		m.Status = "failed"
		m.Error = "Orbit 重启，上次投递结果未确认"
		s.applyDeliveryLocked(m.ID, "failed", m.Error)
		changed = true
	}
	if s.failExpiredAgentMessagesLocked(s.now().UnixMilli()) > 0 {
		changed = true
	}
	if s.loadTimeline(p.Timeline) {
		changed = true
	}
	s.turnsRev = p.TurnsRev
	if s.loadTurns(p.Turns) {
		changed = true
	}
	if p.SchemaVersion != persist.CurrentSchemaVersion {
		changed = true
	}
	if changed {
		s.saveLocked()
	}
}

func (s *Store) saveLocked() {
	if s.path == "" || !s.persistOK {
		return
	}
	p := persisted{
		SchemaVersion: persist.CurrentSchemaVersion,
		Sessions:      s.sessions,
		Messages:      s.messages,
		AgentMessages: s.agentMsgs,
		Turns:         s.turns,
		TurnsRev:      s.turnsRev,
		Timeline:      s.timeline,
	}
	_ = persist.WriteCompactJSON(s.path, p)
}

func (s *Store) notifyLocked() {
	for ch := range s.subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (s *Store) changedLocked() {
	s.saveLocked()
	s.notifyLocked()
}

// Subscribe registers for change notifications.
func (s *Store) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.subs[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs, ch)
		s.mu.Unlock()
	}
}

func NewID(prefix string) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
	}
	return prefix + "-" + hex.EncodeToString(b)
}

func firstLine(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r", ""))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// ApplyHookEvent updates session state from a normalized hook payload.
// It returns the composite session key and, for PermissionRequest, an approval id.
func (s *Store) ApplyHookEvent(ev model.HookEvent) (string, string) {
	now := s.now().UnixMilli()
	sid := strings.TrimSpace(ev.SessionID)
	if sid == "" {
		sid = "unknown"
	}
	key := ev.Agent + ":" + sid

	s.mu.Lock()
	defer s.mu.Unlock()

	sess := s.sessions[key]
	if sess == nil {
		sess = &model.Session{
			Key:       key,
			Agent:     ev.Agent,
			SessionID: sid,
			Status:    model.StatusIdle,
			Source:    "hook",
		}
		s.sessions[key] = sess
	}
	if ev.CWD != "" {
		sess.CWD = ev.CWD
	}
	if ev.Model != "" {
		sess.Model = ev.Model
	}
	if ev.Name == "UserPromptSubmit" && model.IsCodexInternalPrompt(ev.Agent, ev.Prompt) {
		sess.Internal = true
	}
	if ev.Agent == "codex" && (ev.Name == "UserPromptSubmit" || ev.TurnID != "") {
		sess.CodexTurnID = ev.TurnID
	}
	sess.LastEvent = ev.Name
	sess.LastEventAt = now
	sess.UpdatedAt = now
	if len(ev.ProcessChain) > 0 {
		sess.HookPIDs = append([]int(nil), ev.ProcessChain...)
	}

	var approvalID string

	clearExternal := func() {
		for id, a := range s.approvals {
			if a.SessionKey == key && a.Status == "pending" && !a.Resolvable {
				a.Status = "cancelled"
				a.ResolvedAt = now
				delete(s.approvals, id)
			}
		}
		sess.ExternalWait = false
	}
	cancelPending := func() {
		for id, a := range s.approvals {
			if a.SessionKey == key && a.Status == "pending" && a.Resolvable {
				a.Status = "cancelled"
				a.ResolvedAt = now
				if ch := s.waits[id]; ch != nil {
					select {
					case ch <- "deny":
					default:
					}
				}
				delete(s.approvals, id)
			}
		}
	}

	switch ev.Name {
	case "SessionStart":
		sess.Status = model.StatusIdle
		sess.CurrentTool = ""
		clearExternal()
	case "UserPromptSubmit":
		cancelPending()
		clearExternal()
		sess.Status = model.StatusWorking
		sess.CurrentTool = ""
		if !model.IsRuntimeNoticePrompt(ev.Prompt) {
			if text := model.Truncate(ev.Prompt, 500); text != "" {
				sess.LastMessage = text
				if sess.Title == "" {
					sess.Title = model.Truncate(firstLine(ev.Prompt), 64)
				}
			}
		}
	case "PreToolUse":
		clearExternal()
		sess.Status = model.StatusWorking
		sess.CurrentTool = ev.ToolName
	case "PermissionRequest":
		clearExternal()
		sess.Status = model.StatusWaitingApproval
		sess.CurrentTool = ev.ToolName
		resolvable := ev.Agent != "minimax-code"
		a := &model.Approval{
			ID:          NewID("apr"),
			Agent:       ev.Agent,
			SessionKey:  key,
			SessionID:   sid,
			RequestID:   ev.ToolUseID,
			ToolName:    ev.ToolName,
			ToolInput:   ev.ToolInput,
			Description: "工具调用需要授权",
			Resolvable:  resolvable,
			Status:      "pending",
			CreatedAt:   now,
		}
		if resolvable {
			a.Options = []model.ApprovalOption{
				{ID: "allow_once", Name: "允许一次", Kind: "allow_once"},
				{ID: "allow_always", Name: "始终允许", Kind: "allow_always"},
				{ID: "deny", Name: "拒绝", Kind: "reject_once"},
			}
			s.waits[a.ID] = make(chan string, 1)
		} else {
			sess.ExternalWait = true
			a.Description = "等待 MiniMax Code 内审批"
		}
		s.approvals[a.ID] = a
		approvalID = a.ID
	case "PostToolUse":
		clearExternal()
		sess.Status = model.StatusWorking
		sess.CurrentTool = ""
	case "Stop", "SubagentStop":
		cancelPending()
		clearExternal()
		sess.Status = model.StatusDone
		sess.CurrentTool = ""
		if ev.LastMessage != "" {
			sess.LastMessage = model.Truncate(ev.LastMessage, 500)
		}
	case "SessionEnd":
		cancelPending()
		clearExternal()
		sess.Status = model.StatusIdle
		sess.CurrentTool = ""
	case "SubagentStart":
		clearExternal()
		if sess.Status == model.StatusIdle {
			sess.Status = model.StatusWorking
		}
	case "PreCompact", "PostCompact":
		sess.Status = model.StatusWorking
	default:
		clearExternal()
	}
	if !sess.IsInternal() {
		switch ev.Name {
		case "UserPromptSubmit":
			s.addTurnLocked(key, model.TurnRoleUser, ev.Prompt, "hook", now)
		case "Stop":
			s.addTurnLocked(key, model.TurnRoleAssistant, ev.LastMessage, "hook", now)
		}
	}
	s.appendHookTimelineLocked(sess, ev, approvalID, now)
	s.changedLocked()
	return key, approvalID
}
