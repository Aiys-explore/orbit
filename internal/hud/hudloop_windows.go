//go:build windows

package hud

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"orbit/internal/model"
)

func (h *hudWindow) rebuildLayout() {
	h.renderDirty = true
	if h.te == nil {
		return
	}
	h.lay = computeLayout(h.te, h.view, h.dock, h.work)
	h.haveLayout = true
}

func viewFromSnapshot(snap model.Snapshot) hudView {
	return hudView{
		marks:     AggregateAgents(snap.Sessions),
		sum:       Summarize(snap),
		approvals: snap.Approvals,
		sessions:  snap.Sessions,
	}
}

// hudFlight is a recent cross-agent message hop drawn in the capsule.
type hudFlight struct {
	from, to string
	at       time.Time
}

func (h *hudWindow) applySnapshot(now time.Time, snap model.Snapshot) {
	h.haveSnap = true
	if h.talkUntil == nil {
		h.talkUntil = make(map[string]time.Time)
	}
	cue := h.tracker.ingest(snap)
	flightAgents := make(map[string]bool, len(cue.flights)*2)
	for _, f := range cue.flights {
		// Cross-agent messages play the message hand-off animation on both
		// icons, so skip the generic talking bubble that would cover it.
		flightAgents[f.from] = true
		flightAgents[f.to] = true
		h.flights = append(h.flights, hudFlight{from: f.from, to: f.to, at: now})
	}
	for _, agent := range cue.agents {
		if flightAgents[agent] {
			continue
		}
		h.talkUntil[agent] = now.Add(1700 * time.Millisecond)
	}
	if len(h.flights) > 12 {
		h.flights = h.flights[len(h.flights)-12:]
	}
	if len(cue.agents) > 0 || len(cue.flights) > 0 {
		h.renderDirty = true
	}
	if h.demoMode {
		return
	}
	nv := viewFromSnapshot(snap)
	if !reflect.DeepEqual(h.view, nv) {
		h.view = nv
		h.clampQuickIndex()
		h.viewGen++
		h.rebuildLayout()
	} else if !h.haveLayout {
		h.rebuildLayout()
	}
}

func (h *hudWindow) pollSnapshot(now time.Time) {
	if h.opts.Snapshot != nil {
		snap := h.opts.Snapshot()
		h.applySnapshot(now, snap)
	} else if !h.haveLayout {
		h.rebuildLayout()
	}
}

func (h *hudWindow) applyDemoPhase(phase int, now time.Time) {
	h.demoPhase = phase
	h.view = demoViewForPhase(phase, now)
	h.clampQuickIndex()
	h.viewGen++
	h.rebuildLayout()
	if h.talkUntil == nil {
		h.talkUntil = make(map[string]time.Time)
	}
	// Give each phase a small talking cue so the demo feels alive.
	agent := ""
	switch phase {
	case 1:
		agent = "codex"
	case 2:
		agent = "claude"
	case 3:
		agent = "zcode"
	case 4:
		agent = "deepseek"
	}
	if agent != "" {
		h.talkUntil[agent] = now.Add(1200 * time.Millisecond)
	}
	// Play one cross-agent message hand-off per loop in the working phase so
	// demo mode also shows the new animation.
	if phase == 1 {
		h.flights = append(h.flights, hudFlight{from: "codex", to: "minimax-code", at: now})
	}
}

func (h *hudWindow) updateDemo(now time.Time) {
	if !h.demoMode {
		return
	}
	phase := demoPhaseAt(now.Sub(h.demoStart))
	if phase != h.demoPhase {
		h.applyDemoPhase(phase, now)
	}
}

func (h *hudWindow) setDemoMode(on bool, now time.Time) {
	if on {
		h.demoMode = true
		h.demoStart = now
		h.demoPhase = -1
		h.applyDemoPhase(0, now)
		h.setFlash("已开启演示模式", false, now)
		return
	}
	h.demoMode = false
	h.demoPhase = -1
	if h.opts.Snapshot != nil {
		h.pollSnapshot(now)
	} else {
		h.view = hudView{}
		h.rebuildLayout()
	}
	h.setFlash("已退出演示模式", false, now)
}

// startReaction plays the capsule click wave (red outline, happy eyes, hop).
// It never replaces the capsule status text or shows a canned reply.
func (h *hudWindow) startReaction(now time.Time) {
	h.pokeAt = now
	h.renderDirty = true
}

// pruneFlights drops expired cross-agent hops.
func (h *hudWindow) pruneFlights(now time.Time) {
	if len(h.flights) == 0 {
		return
	}
	kept := h.flights[:0]
	for _, f := range h.flights {
		d := now.Sub(f.at)
		if d < 0 || d >= flightDur {
			continue
		}
		kept = append(kept, f)
	}
	h.flights = kept
}

// activeFlights returns the hops currently animating with their progress.
func (h *hudWindow) activeFlights(now time.Time) []sceneFlight {
	if len(h.flights) == 0 {
		return nil
	}
	out := make([]sceneFlight, 0, len(h.flights))
	for _, f := range h.flights {
		d := now.Sub(f.at)
		if d < 0 || d >= flightDur {
			continue
		}
		out = append(out, sceneFlight{from: f.from, to: f.to, p: d.Seconds() / flightDur.Seconds()})
	}
	return out
}

func (h *hudWindow) refreshWork() {
	w := queryWorkArea()
	if w != h.work {
		h.work = w
		h.rebuildLayout()
	}
}

func (h *hudWindow) talkingNow(now time.Time) map[string]bool {
	var out map[string]bool
	for agent, until := range h.talkUntil {
		if now.Before(until) {
			if out == nil {
				out = make(map[string]bool, len(h.talkUntil))
			}
			out[agent] = true
		}
	}
	return out
}

func (h *hudWindow) tick(now time.Time) {
	if !h.haveLayout {
		h.rebuildLayout()
	}
	if h.lastSnapTick.IsZero() || now.Sub(h.lastSnapTick) >= snapEvery {
		h.lastSnapTick = now
		h.refreshWork()
		h.pollSnapshot(now)
	}
	h.updateDemo(now)
	h.pruneFlights(now)

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	h.mouseX, h.mouseY = pt.X, pt.Y

	px := float64(pt.X) - h.lay.originX
	py := float64(pt.Y) - h.lay.originY
	overCap := h.lay.capsule.contains(px, py)
	overPanel := h.open > 0.15 && h.lay.panel.contains(px, py)
	overQuick := h.quickOn && h.lay.quick.contains(px, py)

	if h.lmbDown && h.lmbDownOnCapsule {
		if !h.dragging {
			dx := float64(pt.X - h.downX)
			dy := float64(pt.Y - h.downY)
			if dx*dx+dy*dy > 16 {
				h.dragging = true
				h.hoverKey = ""
			}
		}
		if h.dragging {
			h.dock = h.dock.repositioned(DockFromPoint(float64(pt.X), float64(pt.Y), h.work))
			h.rebuildLayout()
			px = float64(pt.X) - h.lay.originX
			py = float64(pt.Y) - h.lay.originY
			overCap = h.lay.capsule.contains(px, py)
			overPanel = false
		}
	}
	h.overCapsule, h.overPanel = overCap, overPanel
	h.setWheelCapture(overCap && !h.dragging && !h.inMenu, now)
	inside := overCap || overPanel || overQuick

	if h.suppress && !inside && !h.lmbDown {
		h.suppress = false
	}
	if inside && !h.suppress && !h.dragging && !h.quickOn {
		if h.hoverStart.IsZero() {
			h.hoverStart = now
		}
		h.lastInside = now
	} else if !inside {
		h.hoverStart = time.Time{}
	}

	if h.quickOn {
		if overCap || overQuick || h.lmbDown || h.dragging {
			h.quickInside = now
		} else if !h.quickInside.IsZero() && now.Sub(h.quickInside) >= closeDelay {
			h.quickOn = false
			h.hoverStart = time.Time{}
		}
	}
	// The quick panel and hover panel open/close instantly; there is no
	// timed easing, so an idle HUD has nothing to redraw.
	if h.quickOn {
		h.quickVis = 1
	} else {
		h.quickVis = 0
	}

	wantOpen := false
	switch {
	case h.inMenu || h.dragging || h.quickOn:
		wantOpen = false
	case h.pinned:
		wantOpen = true
	case h.suppress:
		wantOpen = false
	case inside && h.open >= panelActiveAt:
		wantOpen = true
	case inside && !h.hoverStart.IsZero() && now.Sub(h.hoverStart) >= hoverDelay:
		wantOpen = true
	case h.open >= panelActiveAt && !inside && now.Sub(h.lastInside) < closeDelay:
		wantOpen = true
	}
	if wantOpen {
		h.open = 1
	} else {
		h.open = 0
	}

	h.hoverKey = ""
	h.pressKey = ""
	if !h.dragging && h.quickOn && h.quickVis >= panelActiveAt {
		if hit, ok := h.lay.quickHitAt(px, py); ok {
			h.hoverKey = hit.key()
		}
	} else if !h.dragging && h.open >= panelActiveAt {
		if hit, ok := h.lay.hitAt(px, py, true); ok {
			h.hoverKey = hit.key()
		}
	}
	if h.hoverKey == "" && !h.dragging {
		if z, ok := h.lay.capsuleHitAt(px, py); ok {
			h.hoverKey = z.key()
		}
	}
	if h.hasPressHit && h.lmbDown {
		if hit, ok := h.lay.quickHitAt(px, py); ok && h.quickOn && hit.key() == h.pressHit.key() {
			h.pressKey = hit.key()
		} else if hit, ok := h.lay.hitAt(px, py, true); ok && hit.key() == h.pressHit.key() {
			h.pressKey = hit.key()
		}
	}
	h.refreshTheme(now)
	key := h.sceneKey(now)
	if key != h.lastKey || h.renderDirty {
		h.render(now, px, py)
		h.lastKey = key
		h.renderDirty = false
	}
}

// talkKey summarizes which agents currently show the talking bubble so an
// expiration triggers exactly one repaint.
func (h *hudWindow) talkKey(now time.Time) string {
	if len(h.talkUntil) == 0 {
		return ""
	}
	names := make([]string, 0, len(h.talkUntil))
	for agent, until := range h.talkUntil {
		if now.Before(until) {
			names = append(names, agent)
		}
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

func (h *hudWindow) pokeActive(now time.Time) bool {
	if h.pokeAt.IsZero() {
		return false
	}
	d := now.Sub(h.pokeAt).Seconds()
	return d >= 0 && d <= pokeDurSecs
}

// Animation frame pacing: idle icons float and blink at a low frame rate,
// active states (working, waiting, talking, open panel, cross-agent hop)
// step faster, and the staggered click wave runs fastest for its short life.
const (
	idleAnimStep   = 150 * time.Millisecond
	activeAnimStep = 100 * time.Millisecond
	pokeAnimStep   = 50 * time.Millisecond
)

func (h *hudWindow) pokeWaveActive(now time.Time) bool {
	if h.pokeAt.IsZero() {
		return false
	}
	d := now.Sub(h.pokeAt).Seconds()
	return d >= 0 && d < pokeWaveDur(len(AgentOrder))
}

func (h *hudWindow) animStep(now time.Time) time.Duration {
	if h.pokeWaveActive(now) {
		return pokeAnimStep
	}
	if h.open > 0.01 || h.quickVis > 0.01 || h.demoMode || len(h.flights) > 0 {
		return activeAnimStep
	}
	for _, until := range h.talkUntil {
		if now.Before(until) {
			return activeAnimStep
		}
	}
	for _, m := range h.view.marks {
		if m.Status == model.StatusWorking || m.Status == model.StatusWaitingApproval {
			return activeAnimStep
		}
	}
	if len(h.view.approvals) > 0 {
		return activeAnimStep
	}
	return idleAnimStep
}

// animKey quantizes the animation clock to the current frame pacing so every
// frame boundary marks the scene dirty while idle time stays smooth.
func (h *hudWindow) animKey(now time.Time) string {
	step := h.animStep(now)
	frame := int64(0)
	if !h.start.IsZero() {
		if e := now.Sub(h.start); e > 0 {
			frame = int64(e / step)
		}
	}
	return fmt.Sprintf("%d@%d", frame, int64(step/time.Millisecond))
}

// flightKey lists the active cross-agent hops so adding or expiring a hop
// triggers a repaint.
func (h *hudWindow) flightKey() string {
	if len(h.flights) == 0 {
		return ""
	}
	var b strings.Builder
	for _, f := range h.flights {
		fmt.Fprintf(&b, "%s>%s@%d;", f.from, f.to, f.at.UnixMilli())
	}
	return b.String()
}

// sceneKey is the visual signature of the HUD. When it matches the last
// painted frame nothing changed, so the layered window is left alone.
func (h *hudWindow) sceneKey(now time.Time) string {
	flash := ""
	if h.flash != "" && now.Before(h.flashUntil) {
		flash = h.flash
		if h.flashBad {
			flash = "!" + flash
		}
	}
	poke := ""
	if h.pokeActive(now) {
		poke = "1"
	}
	open, quick := 0, 0
	if h.open > 0.01 {
		open = 1
	}
	if h.quickVis > 0.01 {
		quick = 1
	}
	return fmt.Sprintf("%s|%s|%d|%d|%d|%d|%v|%v|%v|%s|%s|%s|%s|%s|%s|%s",
		h.themeKey, normalizeTheme(h.dock.Theme), h.viewGen, h.quickIdx, open, quick,
		h.pinned, h.dragging, h.quickOn, h.hoverKey, h.pressKey, flash, h.talkKey(now), poke,
		h.animKey(now), h.flightKey())
}

// refreshTheme resolves the configured appearance to a concrete palette.
// In "system" mode the Windows light/dark setting is re-read at most once a
// second so the HUD follows theme changes live.
func (h *hudWindow) refreshTheme(now time.Time) {
	choice := normalizeTheme(h.dock.Theme)
	if choice != ThemeSystem {
		h.themeKey = choice
		return
	}
	if h.themeCheck.IsZero() || now.Sub(h.themeCheck) >= time.Second {
		h.themeCheck = now
		h.systemLight = systemPrefersLight()
	}
	h.themeKey = resolveTheme(choice, h.systemLight)
}

// setThemeChoice persists a new appearance from the right-click menu and
// applies it immediately.
func (h *hudWindow) setThemeChoice(key string, now time.Time) {
	key = normalizeTheme(key)
	h.dock.Theme = key
	_ = SaveDock(h.opts.ConfigPath, h.dock)
	h.themeCheck = time.Time{}
	h.refreshTheme(now)
	h.setFlash("已切换外观："+themeLabel(key), false, now)
}

func (h *hudWindow) render(now time.Time, px, py float64) {
	sc := scene{
		view:         h.view,
		lay:          &h.lay,
		theme:        h.themeKey,
		themeChoice:  normalizeTheme(h.dock.Theme),
		quick:        h.quickVis,
		quickIdx:     h.quickIdx,
		pokeStart:    h.pokeAt,
		open:         h.open,
		pinned:       h.pinned,
		now:          now,
		start:        h.start,
		talking:      h.talkingNow(now),
		flights:      h.activeFlights(now),
		hoverKey:     h.hoverKey,
		pressKey:     h.pressKey,
		flash:        h.flash,
		flashBad:     h.flashBad,
		flashUntil:   h.flashUntil,
		dragging:     h.dragging,
		pointerValid: true,
		pointerX:     px,
		pointerY:     py,
	}
	drawScene(h.cv, h.te, &sc)
	h.present()
}

func (h *hudWindow) present() {
	if h.hwnd == 0 || h.memDC == 0 {
		return
	}
	dst := point{X: int32(math.Round(h.lay.originX)), Y: int32(math.Round(h.lay.originY))}
	sz := size{SX: CanvasW, SY: CanvasH}
	src := point{X: 0, Y: 0}
	blend := blendFunction{BlendOp: 0, BlendFlags: 0, SourceConstantAlpha: 255, AlphaFormat: acSrcAlpha}
	procGdiFlush.Call()
	procUpdateLayeredWindow.Call(
		h.hwnd,
		0,
		uintptr(unsafe.Pointer(&dst)),
		uintptr(unsafe.Pointer(&sz)),
		h.memDC,
		uintptr(unsafe.Pointer(&src)),
		0,
		uintptr(unsafe.Pointer(&blend)),
		ulwAlpha,
	)
}

func (h *hudWindow) canvasPoint() (float64, float64, point) {
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return float64(pt.X) - h.lay.originX, float64(pt.Y) - h.lay.originY, pt
}

func (h *hudWindow) onRButtonUp() {
	if h.inMenu {
		return
	}
	h.inMenu = true
	defer func() {
		h.inMenu = false
		h.hoverStart = time.Time{}
	}()
	menu, _, _ := procCreatePopupMenu.Call()
	if menu == 0 {
		return
	}
	openText, _ := syscall.UTF16PtrFromString("打开面板")
	resetText, _ := syscall.UTF16PtrFromString("重置位置")
	resetScaleText, _ := syscall.UTF16PtrFromString(fmt.Sprintf("重置大小（当前 %d%%）",
		int(math.Round(h.dock.Scale*100))))
	quitText, _ := syscall.UTF16PtrFromString("退出 HUD")
	procAppendMenuW.Call(menu, 0x0000, cmdOpen, uintptr(unsafe.Pointer(openText)))
	procAppendMenuW.Call(menu, 0x0000, cmdReset, uintptr(unsafe.Pointer(resetText)))
	procAppendMenuW.Call(menu, 0x0000, cmdResetScale, uintptr(unsafe.Pointer(resetScaleText)))
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	if sub, _, _ := procCreatePopupMenu.Call(); sub != 0 {
		appearanceText, _ := syscall.UTF16PtrFromString("外观")
		current := normalizeTheme(h.dock.Theme)
		for _, opt := range themeChoices() {
			flags := uintptr(0)
			if opt.Key == current {
				flags = mfChecked
			}
			label, _ := syscall.UTF16PtrFromString(opt.Label)
			procAppendMenuW.Call(sub, flags, themeCommand(opt.Key), uintptr(unsafe.Pointer(label)))
		}
		procAppendMenuW.Call(menu, mfPopup, sub, uintptr(unsafe.Pointer(appearanceText)))
	}
	demoText, _ := syscall.UTF16PtrFromString("演示模式")
	demoFlags := uintptr(0)
	if h.demoMode {
		demoFlags = mfChecked
	}
	procAppendMenuW.Call(menu, demoFlags, cmdDemo, uintptr(unsafe.Pointer(demoText)))
	procAppendMenuW.Call(menu, mfSeparator, 0, 0)
	procAppendMenuW.Call(menu, 0x0000, cmdQuit, uintptr(unsafe.Pointer(quitText)))
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(h.hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(menu, 0x0100|0x0002, uintptr(pt.X), uintptr(pt.Y), 0, h.hwnd, 0)
	procPostMessageW.Call(h.hwnd, wmNull, 0, 0)
	procDestroyMenu.Call(menu)
	now := time.Now()
	switch cmd {
	case cmdOpen:
		if h.opts.OpenPanel != nil {
			h.opts.OpenPanel()
		}
	case cmdReset:
		h.dock = h.dock.repositioned(Dock{Edge: "top", Offset: 0.5})
		_ = SaveDock(h.opts.ConfigPath, h.dock)
		h.rebuildLayout()
		h.setFlash("已重置到顶部居中", false, now)
	case cmdResetScale:
		h.dock.Scale = DefaultScale
		_ = SaveDock(h.opts.ConfigPath, h.dock)
		h.rebuildLayout()
		h.setFlash("已恢复默认大小", false, now)
	case cmdQuit:
		if h.opts.OnQuit != nil {
			h.opts.OnQuit()
		}
		procPostMessageW.Call(h.hwnd, wmClose, 0, 0)
	case cmdDemo:
		h.setDemoMode(!h.demoMode, now)
	default:
		if key, ok := themeKeyForCommand(cmd); ok {
			h.setThemeChoice(key, now)
		}
	}
}
