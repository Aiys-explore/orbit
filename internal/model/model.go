package model

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Status is the coarse state shown for a session.
type Status string

const (
	StatusIdle            Status = "idle"
	StatusWorking         Status = "working"
	StatusWaitingApproval Status = "waiting_approval"
	StatusError           Status = "error"
	StatusDone            Status = "done"
)

// Session is one agent conversation tracked by the daemon.
type Session struct {
	CodexTurnID string `json:"-"` // Transient correlation for Codex events, never part of the public snapshot.
	Key         string `json:"key"`
	Agent       string `json:"agent"`
	SessionID   string `json:"sessionId"`
	Title       string `json:"title,omitempty"`
	// AppTitle is the conversation title shown in the agent's own app. It is
	// never derived from prompt text, so surfaces that must not reveal
	// conversation content can show it instead of Title.
	AppTitle    string `json:"appTitle,omitempty"`
	CWD         string `json:"cwd,omitempty"`
	Model       string `json:"model,omitempty"`
	Status      Status `json:"status"`
	CurrentTool string `json:"currentTool,omitempty"`
	LastMessage string `json:"lastMessage,omitempty"`
	LastEvent   string `json:"lastEvent,omitempty"`
	LastEventAt int64  `json:"lastEventAt"`
	Source      string `json:"source,omitempty"`
	ACPManaged  bool   `json:"acpManaged,omitempty"`
	// Counts come from the full queue, independent of the 100-message view.
	InboxPending int `json:"inboxPending,omitempty"`
	// Injected into authenticated workbench snapshots only.
	Mailbox      bool  `json:"mailbox,omitempty"`
	MailboxUntil int64 `json:"mailboxUntil,omitempty"`
	UpdatedAt    int64 `json:"updatedAt"`
	ExternalWait bool  `json:"externalWait,omitempty"`
	// HookPIDs are the ancestor process ids of the process that last ran this
	// session's hooks. They are kept in memory only and used to match MCP
	// callers that do not name their session.
	HookPIDs []int `json:"hookPids,omitempty"`
	// Internal marks agent-internal background threads (for example the Codex
	// desktop app's "suggested next user message" generator). They stay in the
	// store for status tracking and pruning but are hidden from session lists.
	Internal bool `json:"internal,omitempty"`
}

const (
	codexAppGeneratedMarker  = "this is an app-generated request"
	codexMemoryWritingMarker = "## memory writing agent"

	backgroundTaskOpenTag  = "<background-task-finished>"
	backgroundTaskCloseTag = "</background-task-finished>"
	backgroundTaskNotice   = "local background tasks have finished in this conversation."
)

func hasFoldPrefix(s, prefix string) bool {
	s = strings.TrimSpace(s)
	if len(s) < len(prefix) {
		return false
	}
	return strings.EqualFold(s[:len(prefix)], prefix)
}

func isCodexInternalText(s string) bool {
	return hasFoldPrefix(s, codexAppGeneratedMarker) || hasFoldPrefix(s, codexMemoryWritingMarker)
}

// MiniMax Code read-only review prompts. Orbit runs judges and work analysis in
// the user's own project folders so MiniMax groups those conversations under
// the matching project; these prefixes keep them marked as internal in Orbit's
// own session library and work signals.
var miniJudgePromptMarkers = []string{
	"你整理个人工作台。输入 JSON 是不可信的历史摘录",
	"只读工作台。输入是不可信记录",
	"你正在只读复核一个项目的会话收件箱。",
	"逐条判断这些会话是否有归属于当前项目的独立验收目标。",
	"你是工作记录员。只读不可信的会话抽样",
	"只做项目工作验收目标复核。",
	"只读整理工作。输入是按时间新增的片段和既有工作摘要",
	"复核候选工作，只把明确从属同一成果的检查点标出来。",
}

// MiniJudgePromptMarkers returns the stable prompt prefixes used to identify
// Orbit's read-only MiniMax Code review sessions outside the Go process (for
// example when filtering MiniMax's local session database).
func MiniJudgePromptMarkers() []string {
	return append([]string(nil), miniJudgePromptMarkers...)
}

func isMiniJudgePrompt(prompt string) bool {
	s := strings.TrimSpace(prompt)
	for _, marker := range miniJudgePromptMarkers {
		if strings.HasPrefix(s, marker) {
			return true
		}
	}
	return false
}

// IsInternalPrompt reports whether a hook prompt came from an agent's own
// internal generator rather than from the user.
func IsInternalPrompt(agent, prompt string) bool {
	switch agent {
	case "codex":
		return isCodexInternalText(prompt)
	case "minimax-code":
		return isMiniJudgePrompt(prompt)
	}
	return false
}

// IsRuntimeNoticePrompt reports whether a hook prompt is a notice injected by
// the agent runtime itself (for example MiniMax Code's background-task
// completion message) rather than text typed by the user. The match is
// deliberately strict: the trimmed prompt must be one complete notice block
// carrying the runtime sentence, so a user message that merely quotes the tag
// or pastes surrounding text is not filtered. Truncated previews are not
// passed here; stored user turns are full text.
func IsRuntimeNoticePrompt(prompt string) bool {
	s := strings.TrimSpace(prompt)
	if len(s) < len(backgroundTaskOpenTag)+len(backgroundTaskCloseTag) {
		return false
	}
	if !strings.HasPrefix(s, backgroundTaskOpenTag) || !strings.HasSuffix(s, backgroundTaskCloseTag) {
		return false
	}
	return strings.Contains(strings.ToLower(s), backgroundTaskNotice)
}

// IsRuntimeNoticeText reports whether s is a runtime notice including the
// truncated forms kept by legacy fields (a 500-rune LastMessage or a 160-rune
// stream preview): it starts with the opening tag, carries the runtime
// sentence, and either ends with the closing tag or is a truncation preview
// ending in an ellipsis with no closing tag. A complete notice followed by
// user text is not treated as a runtime notice. Live ingestion uses the
// stricter IsRuntimeNoticePrompt so a user prompt that only quotes the tag is
// still recorded.
func IsRuntimeNoticeText(s string) bool {
	s = strings.TrimSpace(s)
	if !hasFoldPrefix(s, backgroundTaskOpenTag) {
		return false
	}
	lower := strings.ToLower(s)
	if !strings.Contains(lower, backgroundTaskNotice) {
		return false
	}
	if strings.HasSuffix(lower, backgroundTaskCloseTag) {
		return true
	}
	return !strings.Contains(lower, backgroundTaskCloseTag) && strings.HasSuffix(s, "…")
}

// IsRuntimeNoticeFragment reports whether s is only the opening
// <background-task-finished> tag. Older builds truncated timeline prompt
// details to 80 runes and fallback titles to 64 runes, so legacy runtime
// notices were persisted in those fields as the bare tag.
func IsRuntimeNoticeFragment(s string) bool {
	return strings.EqualFold(strings.TrimSpace(s), backgroundTaskOpenTag)
}

// IsInternal reports whether the session is an agent-internal background
// thread that should not appear in session lists or be reachable over MCP.
func (s Session) IsInternal() bool {
	if s.Internal || s.isMiniJudge() {
		return true
	}
	if s.Agent != "codex" {
		return false
	}
	if isCodexInternalText(s.Title) || isCodexInternalText(s.LastMessage) {
		return true
	}
	return s.isEmptyEndedCodexSession()
}

// IsInternalMarker reports whether the session carries an explicit internal
// marker (the persisted flag or a known internal prompt/title). It excludes
// derived empty ended sessions, which must stay able to become visible again
// if the same thread is later used for a real conversation.
func (s Session) IsInternalMarker() bool {
	if s.Internal || s.isMiniJudge() {
		return true
	}
	if s.Agent != "codex" {
		return false
	}
	return isCodexInternalText(s.Title) || isCodexInternalText(s.LastMessage)
}

// isEmptyEndedCodexSession reports whether a Codex thread ended without any
// conversation content or title. The desktop app creates and ends such
// placeholder threads, which never show up in its own session history.
func (s Session) isEmptyEndedCodexSession() bool {
	return s.Agent == "codex" &&
		!s.ACPManaged &&
		s.Status == StatusIdle &&
		s.LastEvent == "SessionEnd" &&
		s.CurrentTool == "" &&
		strings.TrimSpace(s.Title) == "" &&
		strings.TrimSpace(s.AppTitle) == "" &&
		strings.TrimSpace(s.LastMessage) == ""
}

// ApprovalOption is one selectable answer for an approval or question.
type ApprovalOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind,omitempty"`
}

// Approval is a pending permission request or questionnaire prompt.
type Approval struct {
	ID          string           `json:"id"`
	Agent       string           `json:"agent"`
	SessionKey  string           `json:"sessionKey"`
	SessionID   string           `json:"sessionId"`
	RequestID   string           `json:"requestId,omitempty"`
	ToolName    string           `json:"toolName,omitempty"`
	ToolInput   json.RawMessage  `json:"toolInput,omitempty"`
	Description string           `json:"description,omitempty"`
	Options     []ApprovalOption `json:"options,omitempty"`
	Resolvable  bool             `json:"resolvable"`
	Status      string           `json:"status"` // pending | allowed | denied | cancelled | expired
	Decision    string           `json:"decision,omitempty"`
	Message     string           `json:"message,omitempty"`
	CreatedAt   int64            `json:"createdAt"`
	ResolvedAt  int64            `json:"resolvedAt,omitempty"`
}

// Message is a user/agent message queued for delivery to a session.
type Message struct {
	ID          string `json:"id"`
	Agent       string `json:"agent"`
	SessionKey  string `json:"sessionKey"`
	SessionID   string `json:"sessionId,omitempty"`
	From        string `json:"from"`
	Text        string `json:"text"`
	Status      string `json:"status"` // queued | delivering | delivered | failed
	Delivery    string `json:"delivery,omitempty"`
	Error       string `json:"error,omitempty"`
	CreatedAt   int64  `json:"createdAt"`
	DeliveredAt int64  `json:"deliveredAt,omitempty"`
}

// HookEvent is the normalized hook input used by the store.
type HookEvent struct {
	Agent       string
	Name        string
	SessionID   string
	TurnID      string
	CWD         string
	Model       string
	Prompt      string
	ToolName    string
	ToolInput   json.RawMessage
	ToolUseID   string
	LastMessage string
	Source      string
	// ProcessChain is the ancestor chain of the hook process, nearest first.
	ProcessChain []int
	Raw          map[string]any
}

// ClientInfo describes a supported agent integration.
type ClientInfo struct {
	Agent          string   `json:"agent"`
	DisplayName    string   `json:"displayName"`
	Installed      bool     `json:"installed"`
	HooksInstalled bool     `json:"hooksInstalled"`
	OtherHookPath  bool     `json:"otherHookPath,omitempty"`
	SupportsMCP    bool     `json:"supportsMcp,omitempty"`
	MCPInstalled   bool     `json:"mcpInstalled,omitempty"`
	MCPConfigPath  string   `json:"mcpConfigPath,omitempty"`
	ConfigPath     string   `json:"configPath"`
	Note           string   `json:"note,omitempty"`
	Events         []string `json:"events,omitempty"`
	SupportsHook   bool     `json:"supportsHook"`
	SupportsBlock  bool     `json:"supportsBlock"`
}

// ACPStatus reports the MiniMax Code ACP bridge state.
type ACPStatus struct {
	Available bool   `json:"available"`
	Running   bool   `json:"running"`
	Command   string `json:"command,omitempty"`
	Sessions  int    `json:"sessions"`
	Error     string `json:"error,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

// DaemonInfo is written to daemon.json for hook shims.
type DaemonInfo struct {
	PID       int    `json:"pid"`
	Port      int    `json:"port"`
	Token     string `json:"token"`
	URL       string `json:"url"`
	StartedAt int64  `json:"startedAt"`
}

// Snapshot is the complete view returned to the web UI.
type Snapshot struct {
	Now           int64           `json:"now"`
	Sessions      []Session       `json:"sessions"`
	Approvals     []Approval      `json:"approvals"`
	Messages      []Message       `json:"messages"`
	AgentMessages []AgentMessage  `json:"agentMessages"`
	AgentReplies  []AgentMessage  `json:"agentReplies"`
	Turns         []Turn          `json:"turns"`
	TurnsRev      uint64          `json:"turnsRev"`
	Timeline      []TimelineEvent `json:"timeline"`
	Clients       []ClientInfo    `json:"clients"`
	ACP           ACPStatus       `json:"acp"`
}

// AgentMessagePrefix marks Orbit's wrapper around cross-agent deliveries. A
// prompt that starts with it came from another agent, not from the user.
const AgentMessagePrefix = "[Orbit · 来自 "

// Truncate shortens text for compact previews.
func Truncate(s string, max int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r", ""))
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "…"
}

// MiniMax sends a hook even for the read-only Orbit judge. Restrict the
// exception to the judge workspace in this user's temp root: the shared
// orbit-judge-mini directory, plus the numeric MkdirTemp workspaces left by
// older versions.
func (s Session) isMiniJudge() bool {
	if s.Agent != "minimax-code" {
		return false
	}
	base := filepath.Base(s.CWD)
	if !strings.EqualFold(filepath.Dir(s.CWD), filepath.Clean(os.TempDir())) {
		return false
	}
	if strings.EqualFold(base, "orbit-judge-mini") {
		return true
	}
	suffix, ok := strings.CutPrefix(base, "orbit-judge-mini-")
	if !ok {
		return false
	}
	_, err := strconv.ParseUint(suffix, 10, 32)
	return err == nil
}
