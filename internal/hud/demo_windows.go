//go:build windows

package hud

import (
	"encoding/json"
	"time"

	"orbit/internal/model"
)

const (
	demoPhaseCount = 5
	demoPhaseEvery = 3 * time.Second
)

var demoPhaseLabels = [demoPhaseCount]string{"待命", "工作中", "待审批", "完成", "出错"}

// demoPhaseAt maps demo elapsed time to the current demo phase, looping
// 待命 → 工作中 → 待审批 → 完成 → 出错.
func demoPhaseAt(elapsed time.Duration) int {
	if elapsed < 0 {
		return 0
	}
	return int(elapsed/demoPhaseEvery) % demoPhaseCount
}

func demoSession(agent, title string, status model.Status, nowMs int64) model.Session {
	return model.Session{
		Key:         agent + ":demo-" + agent,
		Agent:       agent,
		SessionID:   "demo-" + agent,
		Title:       title,
		AppTitle:    title,
		CWD:         `C:\Orbit\demo`,
		Model:       "demo",
		Status:      status,
		LastEvent:   "demo",
		LastEventAt: nowMs,
		UpdatedAt:   nowMs,
		Source:      "demo",
	}
}

func demoViewFrom(sessions []model.Session, approvals []model.Approval) hudView {
	return hudView{
		marks:     AggregateAgents(sessions),
		sum:       Summarize(model.Snapshot{Sessions: sessions, Approvals: approvals}),
		approvals: approvals,
		sessions:  sessions,
	}
}

func demoSessions(status model.Status, nowMs int64) []model.Session {
	return []model.Session{
		demoSession("claude", "演示 · 发布说明", status, nowMs),
		demoSession("codex", "演示 · 登录排障", status, nowMs),
		demoSession("zcode", "演示 · 巡检任务", status, nowMs),
		demoSession("minimax-code", "演示 · 界面重构", status, nowMs),
		demoSession("deepseek", "演示 · 桥接测试", status, nowMs),
	}
}

func demoApprovals(nowMs int64) []model.Approval {
	opts := []model.ApprovalOption{
		{ID: "allow_once", Name: "允许一次", Kind: "allow_once"},
		{ID: "deny", Name: "拒绝", Kind: "reject_once"},
	}
	return []model.Approval{
		{
			ID:          "demo-approval-bash",
			Agent:       "claude",
			SessionKey:  "claude:demo-claude",
			SessionID:   "demo-claude",
			ToolName:    "Bash",
			ToolInput:   json.RawMessage(`{"command":"go test ./..."}`),
			Description: "运行测试",
			Resolvable:  true,
			Status:      "pending",
			Options:     opts,
			CreatedAt:   nowMs,
		},
		{
			ID:          "demo-approval-patch",
			Agent:       "codex",
			SessionKey:  "codex:demo-codex",
			SessionID:   "demo-codex",
			ToolName:    "apply_patch",
			ToolInput:   json.RawMessage(`{"file_path":"internal/demo.go"}`),
			Description: "修改文件",
			Resolvable:  true,
			Status:      "pending",
			Options:     opts,
			CreatedAt:   nowMs + 1,
		},
	}
}

// demoViewForPhase builds the synthetic HUD view shown in demo mode.
func demoViewForPhase(phase int, now time.Time) hudView {
	nowMs := now.UnixMilli()
	switch phase {
	case 0: // 待命: show all agent marks idling while the capsule reads 待命.
		marks := make([]AgentMark, 0, len(AgentOrder))
		for _, agent := range AgentOrder {
			marks = append(marks, AgentMark{Agent: agent, Status: model.StatusIdle, Count: 1})
		}
		return hudView{marks: marks, sum: Summary{}}
	case 1: // 工作中
		return demoViewFrom(demoSessions(model.StatusWorking, nowMs), nil)
	case 2: // 待审批
		sessions := []model.Session{
			demoSession("claude", "演示 · 发布说明", model.StatusWaitingApproval, nowMs),
			demoSession("codex", "演示 · 登录排障", model.StatusWaitingApproval, nowMs),
			demoSession("zcode", "演示 · 巡检任务", model.StatusWorking, nowMs),
			demoSession("minimax-code", "演示 · 界面重构", model.StatusDone, nowMs),
			demoSession("deepseek", "演示 · 桥接测试", model.StatusIdle, nowMs),
		}
		return demoViewFrom(sessions, demoApprovals(nowMs))
	case 3: // 完成
		return demoViewFrom(demoSessions(model.StatusDone, nowMs), nil)
	case 4: // 出错
		return demoViewFrom(demoSessions(model.StatusError, nowMs), nil)
	default:
		return demoViewForPhase(0, now)
	}
}
