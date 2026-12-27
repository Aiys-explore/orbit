package hud

import "slices"

var idleOptions = [...]string{actionDefault, actionAlt, actionCalm}

var actionNames = map[string][2]string{
	"claude":       {"星芒舒展", "歪头眨眼"},
	"codex":        {"扫视点头", "左右摇摆"},
	"zcode":        {"侧身眯眼", "弹簧伸缩"},
	"minimax-code": {"双拍轻跳", "波浪接力"},
	"deepseek":     {"浮出水面", "摆尾下潜"},
	"gemini":       {"星芒抬头", "轻跳眨眼"},
	"cursor":       {"侧身探看", "探头眨眼"},
	"opencode":     {"左右扫描", "缩屏弹起"},
	"copilot":      {"护镜点拍", "侧耳听音"},
	"qwen":         {"旋结舒展", "微风摇摆"},
}

func (h *hudWindow) idleActionMenu(menu uintptr) {
	title := "角色待机动作"
	if h.dock.Still || h.dock.QuietIdle {
		title += "（已暂停）"
	}
	sub := subMenu(menu, title)
	if sub == 0 {
		return
	}
	for _, id := range h.installedOrder() {
		names, ok := actionNames[id]
		if !ok {
			continue
		}
		labels := [...]string{names[0] + "（默认）", names[1], "仅基础待机"}
		current := h.dock.IdleActions.choice(id)
		m := subMenu(sub, AgentName(id)+" · "+labels[slices.Index(idleOptions[:], current)])
		if m == 0 {
			continue
		}
		// Command IDs use the stable agent index even if the visible list changes.
		base := cmdIdleAction + slices.Index(catalogOrder, id)*len(idleOptions)
		for i, option := range idleOptions {
			menuItem(m, uintptr(base+i), labels[i], current == option)
		}
	}
	menuItem(sub, cmdIdleReset, "恢复全部默认动作", false)
}
