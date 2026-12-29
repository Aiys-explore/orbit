package hud

import (
	"encoding/json"
	"math"
	"os"
	"sort"
	"strings"
	"time"

	"orbit/internal/model"
)

const (
	// CanvasW and CanvasH are the fixed size of the HUD layered window canvas.
	CanvasW = 640
	CanvasH = 520

	// MinScale, MaxScale and DefaultScale bound the capsule size multiplier.
	MinScale     = 0.7
	MaxScale     = 1.4
	DefaultScale = 1.0

	scaleStep  = 0.05
	wheelDelta = 120
)

// Options configures the floating HUD.
type Options struct {
	Usage       func(time.Time) Glance
	Control     *Controller
	Snapshot    func() model.Snapshot
	Changes     <-chan struct{} // optional, coalesced store notifications
	Resolve     func(id, decision string) error
	OpenPanel   func()
	OpenView    func(string)
	OpenSession func(key string) error
	OpenAgent   func(agent string) error
	CopyText    func(string) error
	OnQuit      func()
	ConfigPath  string
}

// Rect is a rectangle in physical screen pixels.
type Rect struct {
	X, Y, W, H float64
}

// Dock stores where the floating island rests on screen, how large its
// capsule is and which appearance it uses.
type Dock struct {
	Appearance
	Vertical  bool    `json:"vertical"`
	Placement string  `json:"placement"`
	FreeX     float64 `json:"freeX,omitempty"`
	FreeY     float64 `json:"freeY,omitempty"`
	Monitor   string  `json:"monitor,omitempty"`
	Edge      string  `json:"edge"`
	Offset    float64 `json:"offset"`
	Scale     float64 `json:"scale,omitempty"`
	Theme     string  `json:"theme,omitempty"`
}

var placements = [...]string{"", "free"}

// DefaultDock places the island at the top center of the work area and
// follows the Windows light/dark setting.
func DefaultDock() Dock {
	return Dock{Appearance: defaultAppearance(), Edge: "top", Offset: 0.5, Scale: DefaultScale, Theme: DefaultTheme}
}

func normalizeScale(s float64) float64 {
	if math.IsNaN(s) || s == 0 {
		return DefaultScale
	}
	if s < MinScale {
		return MinScale
	}
	if s > MaxScale {
		return MaxScale
	}
	return s
}

func normalizeDock(d Dock) Dock {
	switch d.Edge {
	case "top", "bottom", "left", "right":
	default:
		d.Edge = "top"
	}
	if d.Offset < 0.05 {
		d.Offset = 0.05
	}
	if d.Offset > 0.95 {
		d.Offset = 0.95
	}
	if d.Placement != "free" || d.Mode == "edge" {
		d.Placement = ""
	}
	if d.FreeX < 0 || d.FreeX > 1 || d.FreeY < 0 || d.FreeY > 1 || math.IsNaN(d.FreeX) || math.IsNaN(d.FreeY) {
		d.FreeX, d.FreeY = 0, 0
	}
	d.Appearance = d.Appearance.normalized()
	d.Scale = normalizeScale(d.Scale)
	d.Theme = normalizeTheme(d.Theme)
	return d
}

// repositioned applies a new edge/offset anchor while keeping the current
// capsule size and appearance.
func (d Dock) repositioned(p Dock) Dock {
	d.Edge, d.Offset = p.Edge, p.Offset
	return normalizeDock(d)
}

// scaleAfterWheel returns the capsule scale after one mouse wheel event.
// delta follows the Windows convention of 120 units per notch, positive to
// enlarge.
func scaleAfterWheel(cur float64, delta int) float64 {
	if delta == 0 {
		return normalizeScale(cur)
	}
	next := normalizeScale(cur) + float64(delta)/wheelDelta*scaleStep
	next = math.Round(next*10000) / 10000
	return normalizeScale(next)
}

// LoadDock reads the saved dock position, falling back to the default.
func LoadDock(path string) Dock {
	d := DefaultDock()
	if path == "" {
		return d
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return d
	}
	loaded := d
	if err := json.Unmarshal(data, &loaded); err != nil {
		return d
	}
	return normalizeDock(loaded)
}

// SaveDock persists the dock position.
func SaveDock(path string, d Dock) error {
	if path == "" {
		return nil
	}
	d = normalizeDock(d)
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// DockFromPoint snaps a screen point to the nearest work-area edge.
func DockFromPoint(px, py float64, work Rect) Dock {
	if work.W <= 0 || work.H <= 0 {
		return DefaultDock()
	}
	if px < work.X {
		px = work.X
	}
	if px > work.X+work.W {
		px = work.X + work.W
	}
	if py < work.Y {
		py = work.Y
	}
	if py > work.Y+work.H {
		py = work.Y + work.H
	}
	top := py - work.Y
	bottom := work.Y + work.H - py
	left := px - work.X
	right := work.X + work.W - px
	edge := "top"
	best := top
	if bottom < best {
		edge, best = "bottom", bottom
	}
	if left < best {
		edge, best = "left", left
	}
	if right < best {
		edge = "right"
	}
	var offset float64
	if edge == "top" || edge == "bottom" {
		offset = (px - work.X) / work.W
	} else {
		offset = (py - work.Y) / work.H
	}
	return normalizeDock(Dock{Edge: edge, Offset: offset})
}

// AgentOrder is the stable display order for Agent marks.
var AgentOrder = []string{"claude", "codex", "zcode", "minimax-code", "deepseek"}

var agentNames = map[string]string{
	"claude":       "Claude Code",
	"codex":        "Codex",
	"zcode":        "ZCode",
	"minimax-code": "MiniMax Code",
	"deepseek":     "DeepSeek Harness",
	"gemini":       "Gemini CLI",
	"cursor":       "Cursor",
	"opencode":     "OpenCode",
	"copilot":      "GitHub Copilot CLI",
	"qwen":         "Qwen Code",
}

// AgentName returns the display name for an agent id.
func AgentName(agent string) string {
	if name, ok := agentNames[agent]; ok {
		return name
	}
	if agent == "" {
		return "待命"
	}
	return agent
}

// AgentMark is the aggregated state of one agent's sessions.
type AgentMark struct {
	Agent  string
	Status model.Status
	Count  int
}

func statusRank(s model.Status) int {
	switch s {
	case model.StatusWaitingApproval:
		return 5
	case model.StatusError:
		return 4
	case model.StatusWorking:
		return 3
	case model.StatusDone:
		return 2
	default:
		return 1
	}
}

// AggregateAgents collapses sessions into one state per agent, in AgentOrder.
func AggregateAgents(sessions []model.Session) []AgentMark {
	counts := make(map[string]int)
	statuses := make(map[string]model.Status)
	for _, s := range sessions {
		counts[s.Agent]++
		if cur, ok := statuses[s.Agent]; !ok || statusRank(s.Status) > statusRank(cur) {
			statuses[s.Agent] = s.Status
		}
	}
	marks := make([]AgentMark, 0, len(catalogOrder))
	for _, agent := range catalogOrder {
		if counts[agent] > 0 {
			marks = append(marks, AgentMark{Agent: agent, Status: statuses[agent], Count: counts[agent]})
		}
	}
	return marks
}

// Summary is a compact activity count derived from a snapshot.
type Summary struct {
	Total   int
	Working int
	Waiting int
	Done    int
	Error   int
	Pending int
}

// Summarize counts sessions and pending approvals.
func Summarize(snap model.Snapshot) Summary {
	sum := Summary{Total: len(snap.Sessions), Pending: len(snap.Approvals)}
	for _, s := range snap.Sessions {
		switch s.Status {
		case model.StatusWorking:
			sum.Working++
		case model.StatusWaitingApproval:
			sum.Waiting++
		case model.StatusDone:
			sum.Done++
		case model.StatusError:
			sum.Error++
		}
	}
	return sum
}

// workingSessions returns the sessions currently marked as working, most
// recent activity first. Its length always matches Summary.Working because
// both read the same snapshot session list.
func workingSessions(sessions []model.Session) []model.Session {
	out := make([]model.Session, 0, len(sessions))
	for _, s := range sessions {
		if s.Status == model.StatusWorking {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return sessionActivity(out[i]) > sessionActivity(out[j])
	})
	return out
}

// jumpRank orders sessions when the HUD has to pick the one conversation an
// Agent icon click should open: pending approvals first, then active work,
// errors, finished work and idle sessions.
func jumpRank(s model.Status) int {
	switch s {
	case model.StatusWaitingApproval:
		return 5
	case model.StatusWorking:
		return 4
	case model.StatusError:
		return 3
	case model.StatusDone:
		return 2
	default:
		return 1
	}
}

func sessionActivity(s model.Session) int64 {
	if s.LastEventAt > s.UpdatedAt {
		return s.LastEventAt
	}
	return s.UpdatedAt
}

// preferredSession returns the most relevant session of an agent for the
// capsule icon click. Within the same status rank the most recently active
// session wins; the input order breaks exact ties.
func preferredSession(sessions []model.Session, agent string) (model.Session, bool) {
	var best model.Session
	bestRank, bestAt := -1, int64(-1)
	found := false
	for _, s := range sessions {
		if s.Agent != agent {
			continue
		}
		rank := jumpRank(s.Status)
		at := sessionActivity(s)
		if !found || rank > bestRank || (rank == bestRank && at > bestAt) {
			best, bestRank, bestAt, found = s, rank, at, true
		}
	}
	return best, found
}

// bestSessionForAgent returns the session key used when clicking an Agent
// icon. The list comes from the snapshot, which is ordered by recency.
func bestSessionKey(sessions []model.Session, agent string) (string, bool) {
	s, ok := preferredSession(sessions, agent)
	if !ok || strings.TrimSpace(s.Key) == "" {
		return "", false
	}
	return s.Key, true
}

// StatusLabel returns the Chinese label shown for a session status.
func StatusLabel(s model.Status) string {
	switch s {
	case model.StatusWorking:
		return "工作中"
	case model.StatusWaitingApproval:
		return "等待审批"
	case model.StatusError:
		return "出错"
	case model.StatusDone:
		return "已完成"
	default:
		return "空闲"
	}
}

// ApprovalDecisions picks the allow and deny option ids for an approval. It
// only reports ok when both choices map to real options, or when the approval
// carries no options (the built-in allow_once / deny pair is used then).
func ApprovalDecisions(a model.Approval) (allowID, denyID string, ok bool) {
	if !a.Resolvable {
		return "", "", false
	}
	if len(a.Options) == 0 {
		return "allow_once", "deny", true
	}
	for _, opt := range a.Options {
		kind := strings.ToLower(opt.Kind)
		id := strings.ToLower(opt.ID)
		allow := strings.HasPrefix(kind, "allow") || strings.HasPrefix(id, "allow")
		deny := strings.HasPrefix(kind, "reject") || strings.HasPrefix(kind, "deny") ||
			strings.HasPrefix(id, "reject") || strings.HasPrefix(id, "deny")
		if allow && allowID == "" {
			allowID = opt.ID
		}
		if deny && denyID == "" {
			denyID = opt.ID
		}
	}
	if allowID == "" || denyID == "" {
		return "", "", false
	}
	return allowID, denyID, true
}
