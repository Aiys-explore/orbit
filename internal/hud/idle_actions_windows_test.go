package hud

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"orbit/internal/model"
)

// Inspect a real Win32 popup tree without displaying a window or moving the pointer.
func TestIdleActionMenu(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	path := filepath.Join(t.TempDir(), "hud.json")
	if err := os.WriteFile(path, []byte(`{"firstAgent":"deepseek","hiddenAgents":"codex","theme":"warm"}`), 0600); err != nil {
		t.Fatal(err)
	}
	h := hudWindow{dock: LoadDock(path), opts: Options{ConfigPath: path}}
	for _, id := range catalogOrder {
		h.view.marks = append(h.view.marks, AgentMark{Agent: id})
	}
	original := h.dock
	// Desktop commands are dispatched before appearance commands. Check
	// the ranges before dispatching anything to avoid touching real bindings.
	for cmd := uintptr(cmdIdleAction); cmd <= cmdIdleReset; cmd++ {
		if cmd >= cmdHotkeys && cmd <= cmdHotkeysOff || cmd >= cmdMonitor || h.desktopCommand(cmd, nil) {
			t.Fatalf("desktop command conflicts with idle motion: %d", cmd)
		}
	}
	if original.IdleActions != (IdleActions{}) || original.FirstAgent != "deepseek" {
		t.Fatal(original)
	}
	getSub := user32DLL.NewProc("GetSubMenu")
	getID := user32DLL.NewProc("GetMenuItemID")
	getState := user32DLL.NewProc("GetMenuState")
	now := time.Unix(1700000000, 0)
	for step := 0; step < 3; step++ {
		root, _, _ := procCreatePopupMenu.Call()
		if root == 0 {
			t.Fatal("no menu")
		}
		defer procDestroyMenu.Call(root)
		h.idleActionMenu(root)
		sub, _, _ := getSub.Call(root, 0)
		position := 0
		for _, id := range original.roleOrder() {
			if !slices.Contains(catalogOrder, id) {
				continue
			}
			i := position
			position++
			child, _, _ := getSub.Call(sub, uintptr(i))
			if child == 0 {
				t.Fatal(id, "missing submenu")
			}
			for j := range idleOptions {
				cmd, _, _ := getID.Call(child, uintptr(j))
				if cmd != uintptr(cmdIdleAction+len(idleOptions)*slices.Index(catalogOrder, id)+j) {
					t.Fatal(id, cmd)
				}
				state, _, _ := getState.Call(child, cmd, 0)
				if state == 0xffffffff || (state&mfChecked != 0) != (j == step) {
					t.Fatal(id, step, state)
				}
			}
			cmd, _, _ := getID.Call(child, uintptr((step+1)%3))
			before := h.dock
			*before.IdleActions.field(id) = idleOptions[(step+1)%3]
			if !h.appearanceCommand(cmd, now) || h.dock != before || LoadDock(path) != before {
				t.Fatal(id, h.dock)
			}
		}
	}
	if h.dock != original {
		t.Fatal("single role reset changed unrelated settings")
	}
	if h.appearanceCommand(cmdIdleAction+uintptr(len(catalogOrder)*len(idleOptions)), now) {
		t.Fatal("unknown command")
	}
	h.appearanceCommand(cmdIdleAction+1, now)
	h.appearanceCommand(cmdIdleAction+5, now)
	h.appearanceCommand(cmdIdleReset, now)
	if LoadDock(path) != original || h.dock != original {
		t.Fatal("reset did not restore defaults")
	}
}

func TestIdleActionStorage(t *testing.T) {
	d := DefaultDock()
	d.IdleActions = IdleActions{Claude: "stale", Codex: actionCalm, MiniMax: actionAlt}
	d = normalizeDock(d)
	if d.IdleActions != (IdleActions{Codex: actionCalm, MiniMax: actionAlt}) || d != normalizeDock(d) {
		t.Fatal(d)
	}
	off := true
	got, err := (Patch{Still: &off}).apply(d)
	if err != nil || got.IdleActions != d.IdleActions {
		t.Fatal(got, err)
	}
}

func TestIdleActionPriorities(t *testing.T) {
	for _, id := range catalogOrder {
		sec := 1 + 1.6*agentSeed(id) + 0.8
		frame := func(status model.Status, a botAnim, option string) *canvas {
			a.action = option
			c := newCanvas(64, 64)
			drawBot(c, id, status, 32, 32, botSize, sec, a)
			return c
		}
		for _, s := range []model.Status{model.StatusIdle, model.StatusWaitingApproval, model.StatusWorking, model.StatusError, model.StatusDone} {
			for _, a := range []botAnim{{}, {still: true}, {sleeping: true}, {talking: true}, {hovered: true}, {dragging: true}, {lookX: 0.35}, {pokeOn: true, pokeElapsed: 0.3}, {sendOn: true, sendP: flightPullEnd / 2}, {recvOn: true, recvP: 0.9}} {
				base := frame(s, a, actionCalm)
				for _, option := range []string{actionDefault, actionAlt} {
					match := pixelsEqual(base, frame(s, a, option))
					if match == (s == model.StatusIdle && a == (botAnim{})) {
						t.Fatalf("%s %s %s %+v equal=%v", id, s, option, a, match)
					}
				}
			}
		}
	}
}

func TestIdleActionBounds(t *testing.T) {
	c := newCanvas(80, 80)
	for _, id := range catalogOrder {
		for _, scale := range []float64{MinScale, 1, MaxScale} {
			for _, option := range []string{actionDefault, actionAlt} {
				limit := botSlot*scale/2 + 0.5
				for i := 0; i <= 48; i++ {
					c.clear()
					sec := 1 + 1.6*agentSeed(id) + float64(i)/20
					drawBot(c, id, model.StatusIdle, 40, 40, botSize*scale, sec, botAnim{action: option})
					for j, p := range c.pix {
						if p>>24 == 0 {
							continue
						}
						x, y := float64(j%c.w)-39.5, float64(j/c.w)-39.5
						if x < -limit || x > limit || y < -limit || y > limit {
							t.Fatalf("%s %s %.2f @%.2f pixel outside slot %v %v", id, option, scale, sec, x, y)
						}
					}
				}
			}
		}
	}
}

func TestIdleActionCadence(t *testing.T) {
	// Check both primary and alternate routines over a minute. No new
	// timer or frame history is required after an idle pause.
	for _, id := range catalogOrder {
		seed := agentSeed(id)
		for _, option := range idleOptions {
			var first idleGesture
			active := 0
			for i := 0; i < 1200; i++ {
				g := idleActionGesture(id, option, float64(i)*0.05, seed)
				if g != (idleGesture{}) {
					active++
				}
			}
			if active > 300 || (active == 0) != (option == actionCalm) {
				t.Fatalf("%s %q active %d/1200", id, option, active)
			}
			allocs := testing.AllocsPerRun(100, func() { first = idleActionGesture(id, option, 1.8+1.6*seed, seed) })
			if allocs != 0 || first != idleActionGesture(id, option, 1.8+1.6*seed, seed) {
				t.Fatalf("%s %q unstable sampler, allocations %v", id, option, allocs)
			}
		}
	}
}

func TestIdleActionScene(t *testing.T) {
	te, err := newTextEngine()
	if err != nil {
		t.Fatal(err)
	}
	defer te.close()
	start := time.Unix(1700000000, 0)
	for _, edge := range []string{"top", "bottom", "left", "right"} {
		for _, id := range catalogOrder {
			d := DefaultDock()
			d.Mode, d.Edge, d.FirstAgent = "float", edge, id
			v := hudView{marks: []AgentMark{{Agent: id, Status: model.StatusIdle}}}
			base := computeLayout(te, v, d, Rect{0, 0, 1920, 1080})
			render := func(option string, quiet, pending bool) *canvas {
				*d.IdleActions.field(id) = option
				l := computeLayout(te, v, d, base.work)
				if l.capsule != base.capsule || !slices.Equal(l.capHits, base.capHits) {
					t.Fatal("changed hit area", id)
				}
				sc := scene{view: v, lay: &l, theme: ThemeLight, start: start, now: start.Add(time.Duration((1.8 + 1.6*agentSeed(id)) * 1e9)), quiet: quiet}
				if pending {
					sc.view.approvals = []model.Approval{{Agent: "codex"}}
				}
				c := newCanvas(CanvasW, CanvasH)
				drawScene(c, te, &sc)
				return c
			}
			for _, flags := range [][2]bool{{false, false}, {true, false}, {false, true}} {
				calm := render(actionCalm, flags[0], flags[1])
				alt := render(actionAlt, flags[0], flags[1])
				if pixelsEqual(calm, alt) != (flags[0] || flags[1]) {
					t.Fatal(edge, id, flags)
				}
			}
		}
	}
}
