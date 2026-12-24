//go:build windows

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Win32 helpers used to find the real MessageBox windows created by
// orbit-uninstall.exe and click their buttons by standard control id, so the
// tests exercise the same path as a user pressing the buttons.
var (
	procEnumWindows              = user32.NewProc("EnumWindows")
	procEnumChildWindows         = user32.NewProc("EnumChildWindows")
	procGetWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
	procGetClassNameW            = user32.NewProc("GetClassNameW")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procGetDlgItem               = user32.NewProc("GetDlgItem")
	procGetDlgCtrlID             = user32.NewProc("GetDlgCtrlID")
	procPostMessageW             = user32.NewProc("PostMessageW")
	procSendMessageW             = user32.NewProc("SendMessageW")
	procIsWindow                 = user32.NewProc("IsWindow")
)

const (
	wmGetText          = 0x000D
	wmCommand          = 0x0111
	bmClick            = 0x00F5
	testCreateNoWindow = 0x08000000
)

type dialogKind int

const (
	dialogNone dialogKind = iota
	dialogConfirm
	dialogResult
)

var (
	enumPid         uint32
	enumFound       []uintptr
	enumStaticTexts []string
	enumButtons     []uintptr
)

var (
	enumTopLevelCB = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		var pid uint32
		procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == enumPid {
			enumFound = append(enumFound, hwnd)
		}
		return 1
	})
	enumChildCB = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if hwnd == 0 {
			return 1
		}
		if strings.EqualFold(windowClassName(hwnd), "Static") {
			if text := windowText(hwnd); text != "" {
				enumStaticTexts = append(enumStaticTexts, text)
			}
		}
		return 1
	})
	enumButtonCB = syscall.NewCallback(func(hwnd, _ uintptr) uintptr {
		if hwnd != 0 && strings.EqualFold(windowClassName(hwnd), "Button") {
			enumButtons = append(enumButtons, hwnd)
		}
		return 1
	})
)

func dumpProcessWindows(pid uint32) string {
	var b strings.Builder
	for _, hwnd := range processTopLevelWindows(pid) {
		var title [512]uint16
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
		titleText := ""
		if n > 0 {
			titleText = syscall.UTF16ToString(title[:int(n)])
		}
		fmt.Fprintf(&b, "  top-level hwnd=%#x class=%q title=%q\n", hwnd, windowClassName(hwnd), titleText)
		for id := 0; id <= 10; id++ {
			if h := dlgItem(hwnd, id); h != 0 {
				fmt.Fprintf(&b, "    control id=%d text=%q\n", id, windowText(h))
			}
		}
	}
	return b.String()
}

func windowClassName(hwnd uintptr) string {
	var buf [256]uint16
	n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:int(n)])
}

// windowText reads a control's text. WM_GETTEXT is used instead of
// GetWindowTextW because the control lives in another process.
func windowText(hwnd uintptr) string {
	buf := make([]uint16, 16384)
	n, _, _ := procSendMessageW.Call(hwnd, wmGetText, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:int(n)])
}

func dlgItem(hwnd uintptr, id int) uintptr {
	h, _, _ := procGetDlgItem.Call(hwnd, uintptr(id))
	return h
}

func controlID(hwnd uintptr) int {
	id, _, _ := procGetDlgCtrlID.Call(hwnd)
	return int(id)
}

func dialogButtons(hwnd uintptr) []uintptr {
	enumButtons = nil
	procEnumChildWindows.Call(hwnd, enumButtonCB, 0)
	// EnumChildWindows visits descendants; keep only direct dialog buttons.
	out := make([]uintptr, 0, len(enumButtons))
	for _, b := range enumButtons {
		out = append(out, b)
	}
	return out
}

func dialogKindOf(hwnd uintptr) dialogKind {
	if !strings.EqualFold(windowClassName(hwnd), "#32770") {
		return dialogNone
	}
	buttons := dialogButtons(hwnd)
	if len(buttons) == 0 {
		return dialogNone
	}
	// The confirmation box has Yes (6), No (7) and Cancel (2) buttons.
	hasYes, hasNo := false, false
	for _, b := range buttons {
		switch controlID(b) {
		case idYes:
			hasYes = true
		case idNo:
			hasNo = true
		}
	}
	if hasYes && hasNo {
		return dialogConfirm
	}
	// The result box has a single dismiss button (Windows uses control id 2
	// with the localized "确定"/"OK" label for MB_OK) and the message static.
	// Requiring non-empty message text skips the half-created window.
	if len(buttons) == 1 {
		if static := dlgItem(hwnd, 0xFFFF); static != 0 && windowText(static) != "" {
			return dialogResult
		}
	}
	return dialogNone
}

func dialogMessageText(hwnd uintptr) string {
	enumStaticTexts = nil
	procEnumChildWindows.Call(hwnd, enumChildCB, 0)
	return strings.Join(enumStaticTexts, "\n")
}

func processTopLevelWindows(pid uint32) []uintptr {
	enumPid = pid
	enumFound = nil
	procEnumWindows.Call(enumTopLevelCB, 0)
	return append([]uintptr(nil), enumFound...)
}

func findDialog(pid uint32, want dialogKind) uintptr {
	for _, hwnd := range processTopLevelWindows(pid) {
		if dialogKindOf(hwnd) == want {
			return hwnd
		}
	}
	return 0
}

func waitForDialog(pid uint32, want dialogKind, timeout time.Duration) (uintptr, string, bool) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if hwnd := findDialog(pid, want); hwnd != 0 {
			// Read the text twice so a dialog that is still being populated
			// during creation is not captured half way.
			text := dialogMessageText(hwnd)
			if text != "" {
				time.Sleep(40 * time.Millisecond)
				if again := dialogMessageText(hwnd); again == text {
					return hwnd, text, true
				}
				continue
			}
		}
		time.Sleep(40 * time.Millisecond)
	}
	return 0, "", false
}

// dismissDialog clicks a dialog button. When buttonID is non-zero it picks the
// button with that standard control id (Yes=6, No=7, Cancel=2); when zero it
// clicks the dialog's only button (the result box). It posts BM_CLICK to the
// button first (the same notification a real mouse click produces) and falls
// back to posting the button's WM_COMMAND notification to the dialog if the
// box is still open.
func dismissDialog(hwnd uintptr, want dialogKind, buttonID int) {
	deadline := time.Now().Add(6 * time.Second)
	for attempt := 0; time.Now().Before(deadline); attempt++ {
		if alive, _, _ := procIsWindow.Call(hwnd); alive == 0 {
			return
		}
		if dialogKindOf(hwnd) != want {
			return
		}
		var btn uintptr
		if buttonID != 0 {
			for _, b := range dialogButtons(hwnd) {
				if controlID(b) == buttonID {
					btn = b
					break
				}
			}
		} else {
			if buttons := dialogButtons(hwnd); len(buttons) == 1 {
				btn = buttons[0]
			}
		}
		if btn == 0 {
			return
		}
		if attempt%2 == 0 {
			procPostMessageW.Call(btn, bmClick, 0, 0)
		} else {
			procPostMessageW.Call(hwnd, wmCommand, uintptr(controlID(btn)), btn)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

type dialogCase struct {
	name        string
	button      int
	keepData    bool
	resultTexts []string
}

func TestInteractiveDialogButtons(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping real MessageBox integration test in -short mode")
	}
	binDir := t.TempDir()
	uninstSrc := filepath.Join(binDir, "orbit-uninstall.exe")
	orbitSrc := filepath.Join(binDir, "orbit.exe")
	buildTestBinary(t, uninstSrc, ".")
	buildTestBinary(t, orbitSrc, "orbit/cmd/orbit")

	cases := []dialogCase{
		{
			name:     "cancel_leaves_everything",
			button:   idCancel,
			keepData: true,
		},
		{
			name:        "no_keeps_data_removes_program",
			button:      idNo,
			keepData:    true,
			resultTexts: []string{"Orbit 卸载完成", "保留数据目录", "退出后将自动删除"},
		},
		{
			name:        "yes_removes_everything",
			button:      idYes,
			keepData:    false,
			resultTexts: []string{"Orbit 卸载完成", "已删除数据目录", "退出后将自动删除"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { runDialogCase(t, tc, uninstSrc, orbitSrc) })
	}
}

func runDialogCase(t *testing.T, tc dialogCase, uninstSrc, orbitSrc string) {
	t.Helper()
	base := t.TempDir()
	appDir := filepath.Join(base, "app")
	dataDir := filepath.Join(base, "data")
	cfgDir := filepath.Join(base, "cfg")
	for _, dir := range []string{appDir, dataDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	sentinel := filepath.Join(dataDir, "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("keep-me"), 0o644); err != nil {
		t.Fatalf("write sentinel: %v", err)
	}

	envMap := map[string]string{
		"ORBIT_DATA_DIR":    dataDir,
		"CLAUDE_CONFIG_DIR": filepath.Join(cfgDir, "claude"),
		"CODEX_HOME":        filepath.Join(cfgDir, "codex"),
		"ZCODE_CONFIG_DIR":  filepath.Join(cfgDir, "zcode"),
		"MINIMAX_DATA_DIR":  filepath.Join(cfgDir, "minimax"),
		"DSH_HOME":          filepath.Join(cfgDir, "dsh"),
	}
	env := isolatedTestEnv(envMap)

	uninstExe := filepath.Join(appDir, "orbit-uninstall.exe")
	orbitExe := filepath.Join(appDir, "orbit.exe")
	copyTestFile(t, uninstSrc, uninstExe)
	copyTestFile(t, orbitSrc, orbitExe)

	for _, agent := range []string{"claude", "codex", "zcode", "minimax-code"} {
		runInstall(t, orbitExe, env, agent)
	}
	configPaths := []string{
		filepath.Join(envMap["CLAUDE_CONFIG_DIR"], "settings.json"),
		filepath.Join(envMap["CODEX_HOME"], "hooks.json"),
		filepath.Join(envMap["CODEX_HOME"], "config.toml"),
		filepath.Join(envMap["ZCODE_CONFIG_DIR"], "config.json"),
		filepath.Join(envMap["MINIMAX_DATA_DIR"], "hooks.json"),
		filepath.Join(envMap["MINIMAX_DATA_DIR"], "mcp.json"),
	}
	for _, p := range configPaths[:3] {
		if !fileContainsOrbit(p) {
			t.Fatalf("seed failed: %s has no orbit entry\n%s", p, readFileString(p))
		}
	}

	cmd := exec.Command(uninstExe)
	cmd.Dir = appDir
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: testCreateNoWindow}
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Start(); err != nil {
		t.Fatalf("start uninstaller: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	pid := uint32(cmd.Process.Pid)

	confirmHwnd, confirmText, ok := waitForDialog(pid, dialogConfirm, 20*time.Second)
	if !ok {
		_ = cmd.Process.Kill()
		t.Fatalf("confirmation dialog did not appear; output:\n%s", out.String())
	}
	for _, want := range []string{"确定要卸载 Orbit 吗", "全部卸载", "保留本地数据", "不卸载", dataDir} {
		if !strings.Contains(confirmText, want) {
			t.Errorf("confirmation dialog text missing %q\n------ dialog text ------\n%s\n------", want, confirmText)
		}
	}
	t.Logf("confirmation dialog text:\n%s", confirmText)
	t.Logf("clicking confirmation button id=%d", tc.button)
	dismissDialog(confirmHwnd, dialogConfirm, tc.button)

	if len(tc.resultTexts) == 0 {
		// Cancel: the process must exit without showing a result box or
		// changing anything.
		select {
		case err := <-waitCh:
			if err != nil {
				t.Fatalf("cancel exit: %v\noutput:\n%s", err, out.String())
			}
		case <-time.After(15 * time.Second):
			if findDialog(pid, dialogResult) != 0 {
				t.Fatalf("cancel unexpectedly opened the result dialog")
			}
			_ = cmd.Process.Kill()
			t.Fatalf("uninstaller did not exit after clicking cancel; output:\n%s", out.String())
		}
		if got := strings.TrimSpace(out.String()); got != "" {
			t.Errorf("cancel should not print anything, got:\n%s", got)
		}
		time.Sleep(300 * time.Millisecond)
		if !fileExists(sentinel) {
			t.Errorf("cancel removed the data directory")
		}
		if !fileExists(uninstExe) || !fileExists(orbitExe) {
			t.Errorf("cancel removed the executables")
		}
		for _, p := range configPaths {
			if !fileContainsOrbit(p) {
				t.Errorf("cancel modified agent config: %s", p)
			}
		}
		return
	}

	resultHwnd, resultText, ok := waitForDialog(pid, dialogResult, 25*time.Second)
	if !ok {
		extra := ""
		select {
		case err := <-waitCh:
			if err != nil {
				extra = "process exited early: " + err.Error()
			} else {
				extra = "process exited early with status 0"
			}
		default:
			extra = "process still running; windows:\n" + dumpProcessWindows(pid)
		}
		_ = cmd.Process.Kill()
		t.Fatalf("result dialog did not appear (%s); output:\n%s", extra, out.String())
	}
	for _, want := range tc.resultTexts {
		if !strings.Contains(resultText, want) {
			t.Errorf("result dialog text missing %q\n------ dialog text ------\n%s\n------", want, resultText)
		}
	}
	t.Logf("result dialog text:\n%s", resultText)
	dismissDialog(resultHwnd, dialogResult, 0)

	select {
	case err := <-waitCh:
		if err != nil {
			t.Fatalf("uninstaller exit: %v\noutput:\n%s", err, out.String())
		}
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("uninstaller did not exit after clicking OK; output:\n%s", out.String())
	}
	t.Logf("uninstaller output:\n%s", out.String())

	// The executables and their folder must disappear after exit.
	deadline := time.Now().Add(25 * time.Second)
	for {
		if !fileExists(uninstExe) && !fileExists(orbitExe) && !pathExists(appDir) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("self-delete did not finish: orbit.exe=%v orbit-uninstall.exe=%v appDir=%v",
				fileExists(orbitExe), fileExists(uninstExe), pathExists(appDir))
		}
		time.Sleep(200 * time.Millisecond)
	}
	time.Sleep(300 * time.Millisecond) // let the helper PowerShell exit

	if tc.keepData {
		if !fileExists(sentinel) {
			t.Errorf("No branch removed the data directory")
		}
	} else if pathExists(dataDir) {
		t.Errorf("Yes branch left the data directory behind: %s", dataDir)
	}
	for _, p := range configPaths {
		if fileContainsOrbit(p) {
			t.Errorf("agent config still contains orbit after uninstall: %s\n%s", p, readFileString(p))
		}
	}
}

func buildTestBinary(t *testing.T, out, pkg string) {
	t.Helper()
	cmd := exec.Command("go", "build", "-o", out, pkg)
	outBytes, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go build %s: %v\n%s", pkg, err, outBytes)
	}
}

func isolatedTestEnv(vars map[string]string) []string {
	keys := make(map[string]bool, len(vars))
	for k := range vars {
		keys[strings.ToUpper(k)] = true
	}
	var env []string
	for _, kv := range os.Environ() {
		name := kv
		if i := strings.IndexByte(kv, '='); i >= 0 {
			name = kv[:i]
		}
		if keys[strings.ToUpper(name)] {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range vars {
		env = append(env, k+"="+v)
	}
	return env
}

func runInstall(t *testing.T, orbitExe string, env []string, agent string) {
	t.Helper()
	cmd := exec.Command(orbitExe, "install", "--agent", agent)
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: testCreateNoWindow}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("orbit install --agent %s: %v\n%s", agent, err, out)
	}
}

func copyTestFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("read %s: %v", src, err)
	}
	if err := os.WriteFile(dst, data, 0o755); err != nil {
		t.Fatalf("write %s: %v", dst, err)
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func pathExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func readFileString(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "<" + err.Error() + ">"
	}
	return string(data)
}

func fileContainsOrbit(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(string(data)), "orbit")
}
