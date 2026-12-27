package hud

import (
	"fmt"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Interpolate the completed icon layer against the plate in premultiplied
// space. Fading each primitive separately would expose seams inside faces.
func iconLayer(c *canvas, r rectF, opacity int) func() {
	if opacity >= 100 {
		return func() {}
	}
	x0, y0, x1, y1 := c.bounds(r.x-24, r.y-24, r.x+r.w+24, r.y+r.h+24)
	if x1 <= x0 || y1 <= y0 {
		return func() {}
	}
	size := (x1 - x0) * (y1 - y0)
	if cap(c.iconBackdrop) < size {
		c.iconBackdrop = make([]uint32, size)
	}
	before := c.iconBackdrop[:0]
	for y := y0; y < y1; y++ {
		before = append(before, c.pix[y*c.w+x0:y*c.w+x1]...)
	}
	return func() {
		a := uint32(opacity)
		k := 0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				p := &c.pix[y*c.w+x]
				old := before[k]
				k++
				if *p == old {
					continue
				}
				var out uint32
				for shift := 0; shift < 32; shift += 8 {
					out |= ((((*p>>shift)&255)*a + ((old>>shift)&255)*(100-a) + 50) / 100) << shift
				}
				*p = out
			}
		}
	}
}

func menuItem(menu, id uintptr, label string, checked bool) {
	text, _ := syscall.UTF16PtrFromString(label)
	flags := uintptr(0)
	if checked {
		flags = mfChecked
	}
	procAppendMenuW.Call(menu, flags, id, uintptr(unsafe.Pointer(text)))
}
func subMenu(menu uintptr, title string) uintptr {
	sub, _, _ := procCreatePopupMenu.Call()
	if sub != 0 {
		p, _ := syscall.UTF16PtrFromString(title)
		procAppendMenuW.Call(menu, mfPopup, sub, uintptr(unsafe.Pointer(p)))
	}
	return sub
}

const (
	cmdStill      = 60
	cmdFull       = 61
	cmdThrough    = 62
	cmdHide       = 63
	cmdQuiet      = 64
	cmdFirst      = 80
	cmdMode       = 70
	cmdAlpha      = 100
	cmdResetRoles = 200
	cmdToggleRole = 210
	cmdRoleUp     = 230
	cmdRoleDown   = 250
	cmdIdleAction = 400 // Keep clear of desktop hotkeys (300+) and displays (500+).
	cmdIdleReset  = 439
	cmdMonitor    = 500
)

var alphaStops = []int{0, 10, 20, 24, 30, 35, 40, 50, 60, 70, 80, 90, 100}

func (a *Appearance) alphas() []*int { return []*int{&a.Opacity, &a.Outline, &a.Icons, &a.Text} }
func (h *hudWindow) appearanceMenu(menu uintptr) {
	if sub := subMenu(menu, "桌面形态"); sub != 0 {
		for i, name := range []string{"经典胶囊", "轻透胶囊", "悬浮角色", "迷你气泡", "贴边隐藏"} {
			menuItem(sub, cmdMode+uintptr(i), name, h.dock.Mode == modes[i])
		}
	}
	if sub := subMenu(menu, "不透明度"); sub != 0 {
		for i, label := range []string{"轻透底板", "轻透描边", "角色", "经典文字"} {
			value := *h.dock.alphas()[i]
			m := subMenu(sub, fmt.Sprintf("%s · %d%%", label, value))
			if m == 0 {
				continue
			}
			for j, v := range alphaStops {
				if i == 2 && v < 35 {
					continue
				}
				menuItem(m, cmdAlpha+uintptr(20*i+j), fmt.Sprintf("%d%%", v), value == v)
			}
		}
	}
	if sub := subMenu(menu, "首位角色"); sub != 0 {
		menuItem(sub, cmdFirst, "按角色排序", h.dock.FirstAgent == "")
		for _, agent := range h.installedOrder() {
			i := slices.Index(catalogOrder, agent)
			menuItem(sub, cmdFirst+1+uintptr(i), AgentName(agent), h.dock.FirstAgent == agent)
		}
	}
	if sub := subMenu(menu, "角色显示与排序"); sub != 0 {
		hidden := strings.Split(h.dock.HiddenAgents, ",")
		roles := h.installedOrder()
		for i, id := range roles {
			label := fmt.Sprintf("%d · %s", i+1, AgentName(id))
			visible := !slices.Contains(hidden, id)
			if !visible {
				label += "（仅提醒）"
			}
			m := subMenu(sub, label)
			if m == 0 {
				continue
			}
			menuItem(m, cmdToggleRole+uintptr(i), "显示角色（待审和错误始终显示）", visible)
			if i > 0 {
				menuItem(m, cmdRoleUp+uintptr(i), "上移", false)
			}
			if i+1 < len(roles) {
				menuItem(m, cmdRoleDown+uintptr(i), "下移", false)
			}
		}
		menuItem(sub, cmdResetRoles, "恢复默认角色与顺序", false)
	}
	h.idleActionMenu(menu)
	menuItem(menu, cmdQuiet, "安静待机（空闲时暂停）", h.dock.QuietIdle)
	menuItem(menu, cmdStill, "减少动态效果", h.dock.Still)
}
func (h *hudWindow) appearanceCommand(cmd uintptr, now time.Time) bool {
	switch {
	case cmd >= cmdMode && cmd < cmdMode+uintptr(len(modes)):
		h.dock.Mode = modes[cmd-cmdMode]
	case cmd == cmdStill:
		h.dock.Still = !h.dock.Still
	case cmd == cmdQuiet:
		h.dock.QuietIdle = !h.dock.QuietIdle
	case cmd == cmdIdleReset:
		h.dock.IdleActions = IdleActions{}
	case cmd >= cmdIdleAction && cmd < cmdIdleAction+uintptr(len(catalogOrder)*len(idleOptions)):
		index := int(cmd) - cmdIdleAction
		id := catalogOrder[index/len(idleOptions)]
		f := h.dock.IdleActions.field(id)
		if f == nil {
			return false
		}
		*f = idleOptions[index%len(idleOptions)]
	case cmd == cmdFirst:
		h.dock.FirstAgent = ""
	case cmd > cmdFirst && cmd <= cmdFirst+uintptr(len(catalogOrder)):
		h.dock.FirstAgent = catalogOrder[cmd-cmdFirst-1]
		if slices.Contains(strings.Split(h.dock.HiddenAgents, ","), h.dock.FirstAgent) {
			h.dock.toggleRole(h.dock.FirstAgent)
		}
	case cmd == cmdResetRoles:
		h.dock.FirstAgent, h.dock.AgentOrder, h.dock.HiddenAgents = "", "", ""
	case cmd >= cmdToggleRole && cmd < cmdToggleRole+uintptr(len(h.installedOrder())):
		h.dock.toggleRole(h.installedOrder()[cmd-cmdToggleRole])
	case cmd > cmdRoleUp && cmd < cmdRoleUp+uintptr(len(h.installedOrder())),
		cmd >= cmdRoleDown && cmd+1 < cmdRoleDown+uintptr(len(h.installedOrder())):
		order := h.dock.roleOrder()
		i := int(cmd) - cmdRoleUp - 1
		if cmd >= cmdRoleDown {
			i = int(cmd) - cmdRoleDown
		}
		visible := h.installedOrder()
		a, b := slices.Index(order, visible[i]), slices.Index(order, visible[i+1])
		order[a], order[b] = order[b], order[a]
		h.dock.AgentOrder, h.dock.FirstAgent = orderSetting(order), ""
	case cmd >= cmdAlpha && cmd < cmdAlpha+80:
		i, j := (cmd-cmdAlpha)/20, (cmd-cmdAlpha)%20
		if j >= uintptr(len(alphaStops)) {
			return false
		}
		*h.dock.alphas()[i] = alphaStops[j]
		if i < 2 && (h.dock.Mode == "classic" || h.dock.Mode == "float") {
			h.dock.Mode = "glass"
		}
	default:
		return false
	}
	h.dock = normalizeDock(h.dock)
	h.edgeUntil = now.Add(1200 * time.Millisecond)
	h.rebuildLayout()
	if err := SaveDock(h.opts.ConfigPath, h.dock); err != nil {
		h.setFlash("无法保存外观", true, now)
	}
	return true
}

// Include the gap between the revealed bubble and the screen edge so a
// stationary pointer at the edge cannot trigger a retract/reveal cycle.
func (h *hudWindow) capsuleHover(x, y float64) bool {
	if x < 0 || y < 0 || x >= CanvasW || y >= CanvasH {
		return false
	}
	c := h.lay.capsule
	if h.dock.Mode == "edge" && h.edgeOpen {
		switch h.dock.Edge {
		case "top":
			c.h += c.y
			c.y = 0
		case "bottom":
			c.h = CanvasH - c.y
		case "left":
			c.w += c.x
			c.x = 0
		case "right":
			c.w = CanvasW - c.x
		}
	}
	return c.contains(x, y)
}

func (h *hudWindow) updateEdge(now time.Time, inside bool) {
	if h.dock.Mode != "edge" {
		return
	}
	if inside || h.view.sum.Pending > 0 || h.inMenu || h.lmbDown || h.dragging || h.quickOn || h.pinned || h.open > 0 || len(h.flights) > 0 {
		h.edgeUntil = now.Add(1200 * time.Millisecond)
	}
	if (h.lay.dock.Mode == "edge") == now.Before(h.edgeUntil) {
		h.edgeOpen = now.Before(h.edgeUntil)
		h.rebuildLayout()
	}
}
