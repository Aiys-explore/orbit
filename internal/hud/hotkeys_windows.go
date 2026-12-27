//go:build windows

package hud

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

const (
	wmHotkey      = 0x0312
	modNoRepeat   = 0x4000
	hotkeyMods    = 0x0001 | 0x0002 | 0x0004 // Alt + Ctrl + Shift
	hotkeyBase    = 0x3200
	cmdHotkeys    = 300 // Three commands per action: off, letter, number.
	cmdHotkeysOff = 309
)

// No Win key, F12, bare keys, or arbitrary user-supplied key codes.
var hotkeyActions = [...]struct {
	title string
	keys  [2]byte
}{
	{"显示或隐藏灵动岛", [2]byte{'H', '7'}},
	{"打开工作台", [2]byte{'W', '8'}},
	{"开关快捷盘", [2]byte{'Q', '9'}},
}

func hotkeyLabel(key byte) string { return "Ctrl+Alt+Shift+" + string(key) }

type hotkeyConfig struct {
	Toggle    string `json:"toggle"`
	Workbench string `json:"workbench"`
	Quick     string `json:"quick"`
}

func (c *hotkeyConfig) fields() [3]*string { return [3]*string{&c.Toggle, &c.Workbench, &c.Quick} }

// Each preset has a stable, distinct ID. A queued message from a retired
// binding must never execute its replacement.
func (c hotkeyConfig) mask() (uint8, error) {
	var mask uint8
	for i, field := range c.fields() {
		if *field == "" {
			continue
		}
		found := false
		for j, key := range hotkeyActions[i].keys {
			if *field == hotkeyLabel(key) {
				mask |= 1 << (2*i + j)
				found = true
				break
			}
		}
		if !found {
			return 0, errors.New("快捷键配置无效")
		}
	}
	return mask, nil
}

func (h *hudWindow) hotkeyPath() string {
	if h.opts.ConfigPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(h.opts.ConfigPath), "hotkeys.json")
}

func readHotkeys(path string) (hotkeyConfig, error) {
	var cfg hotkeyConfig
	if path == "" {
		return cfg, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, errors.New("无法读取快捷键配置")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF {
		return hotkeyConfig{}, errors.New("快捷键配置无效")
	}
	return cfg, nil
}

func writeHotkeys(path string, cfg hotkeyConfig) error {
	if path == "" {
		return errors.New("缺少配置目录")
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".hotkeys-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

type hotkeyAPI interface {
	register(hwnd, id, mods, key uintptr) error
	unregister(hwnd, id uintptr) bool
}

type winHotkeys struct{}

var (
	procRegisterHotKey   = user32DLL.NewProc("RegisterHotKey")
	procUnregisterHotKey = user32DLL.NewProc("UnregisterHotKey")
)

func (winHotkeys) register(hwnd, id, mods, key uintptr) error {
	if ok, _, err := procRegisterHotKey.Call(hwnd, id, mods, key); ok == 0 {
		return err
	}
	return nil
}
func (winHotkeys) unregister(hwnd, id uintptr) bool {
	ok, _, err := procUnregisterHotKey.Call(hwnd, id)
	return ok != 0 || err == syscall.Errno(1419) // ERROR_HOTKEY_NOT_REGISTERED
}

type hotkeyState struct {
	api         hotkeyAPI
	active      hotkeyConfig
	owned       uint8
	issue       string
	peek        bool
	revealUntil time.Time
}

func (s *hotkeyState) release(hwnd uintptr, keep uint8) bool {
	for i := range 2 * len(hotkeyActions) {
		bit := uint8(1 << i)
		if s.owned&^keep&bit != 0 && s.api.unregister(hwnd, hotkeyBase+uintptr(i)) {
			s.owned &^= bit
		}
	}
	return s.owned&^keep == 0
}

// Reserve additions before releasing old bindings. A failed registration
// or atomic file replacement leaves the previous configuration usable.
func (h *hudWindow) applyHotkeys(cfg hotkeyConfig, persist bool) error {
	s := &h.hotkeys
	next, err := cfg.mask()
	if err != nil {
		return err
	}
	old, _ := s.active.mask()
	if next != 0 && (s.api == nil || h.hwnd == 0) {
		return errors.New("灵动岛窗口尚未就绪")
	}
	rollback := func(reason error) error {
		if !s.release(h.hwnd, old) {
			return errors.New("部分新增快捷键未释放，请重启")
		}
		return reason
	}
	for i := range 2 * len(hotkeyActions) {
		if next&^s.owned&(1<<i) == 0 {
			continue
		}
		key := hotkeyActions[i/2].keys[i%2]
		if err := s.api.register(h.hwnd, hotkeyBase+uintptr(i), hotkeyMods|modNoRepeat, uintptr(key)); err != nil {
			if errors.Is(err, syscall.Errno(1409)) {
				return rollback(fmt.Errorf("%s 已被占用", hotkeyLabel(key)))
			}
			return rollback(fmt.Errorf("%s 注册失败", hotkeyLabel(key)))
		}
		s.owned |= 1 << i
	}
	if persist && writeHotkeys(h.hotkeyPath(), cfg) != nil {
		return rollback(errors.New("无法保存快捷键，原设置保留"))
	}
	s.active = cfg
	if !s.release(h.hwnd, next) {
		return errors.New("部分旧快捷键未释放，请重启")
	}
	return nil
}

func (h *hudWindow) initHotkeys(api hotkeyAPI, now time.Time) {
	h.hotkeys.api = api
	cfg, err := readHotkeys(h.hotkeyPath())
	if err == nil {
		err = h.applyHotkeys(cfg, false)
	}
	if err != nil {
		// A failed startup must not strand a hidden HUD with no working toggle.
		// Keep the saved preferences for the next launch.
		if cfg.Toggle != "" && (h.dock.Hidden || h.dock.Through) {
			h.dock.Hidden, h.dock.Through = false, false
		}
		h.hotkeyFeedback(err, now)
	}
}

func (h *hudWindow) hotkeyFeedback(err error, now time.Time) {
	h.hotkeys.issue = ""
	if err != nil {
		h.hotkeys.issue = err.Error()
		h.setFlash(h.hotkeys.issue, true, now)
		return
	}
	h.setFlash("快捷键已更新", false, now)
}

func (h *hudWindow) hotkeyMenu(menu uintptr) {
	title := "全局快捷键"
	if h.hotkeys.issue != "" {
		title += " · " + h.hotkeys.issue
	}
	sub := subMenu(menu, title)
	if sub == 0 {
		return
	}
	for i, field := range h.hotkeys.active.fields() {
		a := hotkeyActions[i]
		name := a.title
		if *field != "" {
			name += " · " + *field
		}
		m := subMenu(sub, name)
		if m == 0 {
			continue
		}
		id := uintptr(cmdHotkeys + 3*i)
		menuItem(m, id, "关闭", *field == "")
		for j, key := range a.keys {
			label := hotkeyLabel(key)
			menuItem(m, id+1+uintptr(j), label, *field == label)
		}
	}
	menuItem(sub, cmdHotkeysOff, "全部关闭", false)
}

func (h *hudWindow) hotkeyCommand(cmd uintptr, now time.Time) bool {
	if cmd < cmdHotkeys || cmd > cmdHotkeysOff {
		return false
	}
	var next hotkeyConfig
	if cmd != cmdHotkeysOff {
		next = h.hotkeys.active
		i, j := (cmd-cmdHotkeys)/3, (cmd-cmdHotkeys)%3
		field := next.fields()[i]
		*field = ""
		if j != 0 {
			*field = hotkeyLabel(hotkeyActions[i].keys[j-1])
		}
	}
	err := h.applyHotkeys(next, true)
	h.hotkeyFeedback(err, now)
	if err != nil && !h.dock.Through {
		// The existing flash is drawn in the panel footer, not the closed capsule.
		h.open = 1
		h.lastInside = h.flashUntil
	}
	return true
}

func (h *hudWindow) endHotkeyPeek() {
	if h.hotkeys.peek {
		h.quickOn = false
		h.quickVis = 0
		h.hotkeys.peek = false
	}
	h.hotkeys.revealUntil = time.Time{}
}

func (h *hudWindow) handleHotkey(id, lp uintptr, now time.Time) bool {
	if id < hotkeyBase || id >= hotkeyBase+2*uintptr(len(hotkeyActions)) || h.inMenu || h.lmbDown || h.dragging {
		return false
	}
	index := id - hotkeyBase
	key := hotkeyActions[index/2].keys[index%2]
	active, _ := h.hotkeys.active.mask()
	if active&h.hotkeys.owned&(1<<index) == 0 || lp&^modNoRepeat != hotkeyMods|uintptr(key)<<16 {
		return false
	}
	switch index / 2 {
	case 0:
		// An explicit reveal also recovers input. Never turn temporary fullscreen
		// avoidance into a permanently hidden preference.
		show := h.dock.Hidden || h.invisible
		h.endHotkeyPeek()
		h.dock.Hidden = !show
		if show {
			h.dock.Through = false
			h.edgeUntil = now.Add(2 * time.Second)
			if h.fullscreen {
				h.hotkeys.revealUntil = now.Add(6 * time.Second)
			}
		}
		if err := SaveDock(h.opts.ConfigPath, h.dock); err != nil {
			h.setFlash("本次显示状态未能保存", true, now)
		}
	case 1:
		if h.opts.OpenPanel != nil {
			h.opts.OpenPanel()
		} else {
			h.setFlash("工作台未连接", true, now)
		}
	case 2:
		if h.quickOn {
			h.toggleQuick(now)
			h.endHotkeyPeek()
		} else {
			h.toggleQuick(now)
			h.hotkeys.peek = true
			// Let the pointer travel to the panel. Once it enters, normal hover
			// dismissal takes over. Never persist this temporary visibility.
			h.quickInside = now.Add(5*time.Second - closeDelay)
			if h.fullscreen {
				h.hotkeys.revealUntil = now.Add(6 * time.Second)
			}
		}
	}
	h.renderDirty = true
	return true
}
