package server

import (
	"os/exec"

	"orbit/internal/hooks"
	"orbit/internal/model"
)

func (s *Server) codexCLIAvailable() bool {
	_, err := exec.LookPath("codex")
	return err == nil
}

// agentReachability reports whether Orbit can hand a message to sess now.
// true: can deliver (now or when the current turn ends); false: cannot
// deliver, with reason; nil: only at the end of the session's next turn,
// with reason.
func (s *Server) agentReachability(sess model.Session) (any, string) {
	if sess.ACPManaged {
		return true, "ACP 会话会立即收到"
	}
	if sess.Agent == "minimax-code" {
		return false, "MiniMax Code 的 hooks-only 会话不接收跨 Agent 消息；请使用 ACP 会话"
	}
	installed := hooks.Status(sess.Agent, s.Exe).HooksInstalled
	active := sess.Status == model.StatusWorking || sess.Status == model.StatusWaitingApproval
	if sess.Agent == "codex" {
		if active && installed {
			return true, "Codex 当前回合结束时通过 Stop hook 注入"
		}
		if s.codexCLIAvailable() {
			return true, "通过 codex queue 投递（空闲时启动新回合）"
		}
		return false, "未找到 codex 命令，当前状态无法投递到 Codex 会话"
	}
	if !installed {
		return false, "该 Agent 未安装 Orbit hooks，无法注入消息"
	}
	if active {
		return true, hooks.DisplayName(sess.Agent) + " 当前回合结束时通过 Stop hook 注入"
	}
	return nil, hooks.DisplayName(sess.Agent) + " 当前空闲，只有下一回合结束时才会注入"
}

// deliverSessionMessage hands an already queued message to sess using the
// same paths as the web panel: ACP prompt, Codex Stop hook / codex queue, or
// the target agent's Stop hook.
func (s *Server) deliverSessionMessage(sess model.Session, msg model.Message) (string, string) {
	if sess.ACPManaged && s.ACP != nil {
		if !s.Store.BeginDelivery(msg.ID, "acp:prompt") {
			return "queued", "消息已被 get_replies 读取，不再重复投递"
		}
		if err := s.ACP.SendPrompt(sess.Key, msg.ID, msg.Text); err != nil {
			s.Store.MarkMessage(msg.ID, "failed", "acp:prompt", err.Error())
			return "failed", err.Error()
		}
		return "queued", "已交给 ACP 会话，将立即投递"
	}
	if sess.Agent == "codex" {
		installed := hooks.Status("codex", s.Exe).HooksInstalled
		active := sess.Status == model.StatusWorking || sess.Status == model.StatusWaitingApproval
		if active && installed {
			return "queued", "Codex 当前回合结束时通过 Stop hook 注入"
		}
		if !s.codexCLIAvailable() {
			s.Store.MarkMessage(msg.ID, "failed", "codex-queue", "未找到 codex 命令")
			return "failed", "未找到 codex 命令"
		}
		if !s.Store.BeginDelivery(msg.ID, "codex-queue") {
			return "queued", "消息已被 get_replies 读取，不再重复投递"
		}
		go s.deliverCodexQueue(msg)
		if active {
			return "queued", "未安装 Codex hooks，正在通过 codex queue 投递"
		}
		return "queued", "Codex 会话空闲，正在通过 codex queue 启动新回合"
	}
	installed := hooks.Status(sess.Agent, s.Exe).HooksInstalled
	active := sess.Status == model.StatusWorking || sess.Status == model.StatusWaitingApproval
	if sess.Agent == "minimax-code" {
		return "failed", "MiniMax Code 的 hooks-only 会话不接收跨 Agent 消息；请使用 ACP 会话"
	}
	if !installed {
		return "queued", "未安装 hooks，消息会留在队列里，暂时无法注入"
	}
	if active {
		return "queued", hooks.DisplayName(sess.Agent) + " 当前回合结束时通过 Stop hook 注入"
	}
	return "queued", hooks.DisplayName(sess.Agent) + " 当前空闲，要等下一回合结束时才会注入"
}
