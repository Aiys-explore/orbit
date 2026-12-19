//go:build windows

package openapp

import (
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestFindAppWindowMatchesProcessName(t *testing.T) {
	for _, agent := range []string{"codex", "zcode", "minimax-code"} {
		agent := agent
		t.Run(agent, func(t *testing.T) {
			hwnd := findAppWindow(agent)
			if hwnd == 0 {
				t.Skip(agent + " window is not open")
			}
			var pid uint32
			procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
			name := processBaseName(pid)
			ok := false
			for _, want := range ProcessNames(agent) {
				if strings.EqualFold(name, want) {
					ok = true
					break
				}
			}
			if !ok {
				t.Fatalf("%s window pid %d has process %q", agent, pid, name)
			}
			t.Logf("%s window pid=%d process=%s", agent, pid, name)
		})
	}
	if findAppWindow("claude") != 0 {
		t.Fatal("unsupported agent returned a window")
	}
}

func TestSupportsSummon(t *testing.T) {
	for _, agent := range []string{"zcode", "minimax-code"} {
		if !supportsSummon(agent) {
			t.Fatalf("supportsSummon(%q) = false, want true", agent)
		}
	}
	for _, agent := range []string{"codex", "claude", "deepseek", ""} {
		if supportsSummon(agent) {
			t.Fatalf("supportsSummon(%q) = true, want false", agent)
		}
	}
}

func TestSummonAppWindowRelaunchesRunningApp(t *testing.T) {
	var launched string
	polls := 0
	hwnd, attempted := summonAppWindow("zcode",
		func(agent string) string {
			if agent != "zcode" {
				t.Fatalf("runningExe(%q), want zcode", agent)
			}
			return `C:\Apps\ZCode\ZCode.exe`
		},
		func(exe string) error {
			launched = exe
			return nil
		},
		func(string) uintptr {
			polls++
			if polls < 3 {
				return 0
			}
			return 0x1234
		},
		200*time.Millisecond, time.Millisecond,
	)
	if hwnd != 0x1234 || !attempted || launched != `C:\Apps\ZCode\ZCode.exe` || polls != 3 {
		t.Fatalf("summon = hwnd=%v attempted=%v launched=%q polls=%d", hwnd, attempted, launched, polls)
	}
}

func TestSummonAppWindowSkipsWhenNotRunning(t *testing.T) {
	launched := false
	hwnd, attempted := summonAppWindow("zcode",
		func(string) string { return "" },
		func(string) error { launched = true; return nil },
		func(string) uintptr { t.Fatal("findWindow should not be called when the app is not running"); return 0 },
		time.Second, time.Millisecond,
	)
	if hwnd != 0 || attempted || launched {
		t.Fatalf("summon = hwnd=%v attempted=%v launched=%v", hwnd, attempted, launched)
	}
}

func TestSummonAppWindowTimesOutWhenWindowNeverAppears(t *testing.T) {
	polls := 0
	hwnd, attempted := summonAppWindow("minimax-code",
		func(string) string { return `C:\Apps\MiniMax\MiniMax Code.exe` },
		func(string) error { return nil },
		func(string) uintptr { polls++; return 0 },
		12*time.Millisecond, 2*time.Millisecond,
	)
	if hwnd != 0 || !attempted || polls < 2 {
		t.Fatalf("summon = hwnd=%v attempted=%v polls=%d", hwnd, attempted, polls)
	}
}

func TestFindRunningExeForRunningApps(t *testing.T) {
	for agent, want := range map[string]string{"zcode": "ZCode.exe", "minimax-code": "MiniMax Code.exe"} {
		path := findRunningExe(agent)
		if path == "" {
			t.Logf("%s is not running; skipping path check", agent)
			continue
		}
		if !strings.EqualFold(path[strings.LastIndexAny(path, `\/`)+1:], want) {
			t.Fatalf("findRunningExe(%q) = %q, want %s", agent, path, want)
		}
		t.Logf("%s exe = %s", agent, path)
	}
}
