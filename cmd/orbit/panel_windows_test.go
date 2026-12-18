//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestEdgeAppArgs(t *testing.T) {
	rawURL := "http://127.0.0.1:18765/?token=abc"
	profile := `C:\Users\tester\AppData\Local\Orbit\panel-edge`
	args := edgeAppArgs(rawURL, profile)
	want := map[string]bool{
		"--app=" + rawURL:                                      true,
		"--user-data-dir=" + profile:                           true,
		"--no-first-run":                                       true,
		"--no-default-browser-check":                           true,
		"--window-size=" + panelWindowSize:                     true,
		"--disable-component-extensions-with-background-pages": true,
		"--disable-background-networking":                      true,
		"--disable-component-update":                           true,
		"--disable-sync":                                       true,
		"--disable-default-apps":                               true,
		"--disable-extensions":                                 true,
		"--no-service-autorun":                                 true,
		"--disable-gpu":                                        true,
	}
	if len(args) != len(want) {
		t.Fatalf("args = %v", args)
	}
	for _, arg := range args {
		if !want[arg] {
			t.Fatalf("unexpected arg %q in %v", arg, args)
		}
	}
}

func TestFindEdgeReturnsExistingExecutable(t *testing.T) {
	exe := findEdge()
	if exe == "" {
		t.Skip("Microsoft Edge not installed")
	}
	if !strings.HasSuffix(strings.ToLower(exe), `\msedge.exe`) {
		t.Fatalf("findEdge = %q", exe)
	}
}

func TestPanelTitleState(t *testing.T) {
	cases := []struct {
		title string
		live  bool
		stale bool
	}{
		{"Orbit", true, false},
		{"Orbit ", true, false},
		{"Orbit · 连接中", true, false},
		{"Orbit · 未连接", false, true},
		{"Orbit Island", false, false},
		{"Orbit · 其他", true, false},
		{"Chrome", false, false},
		{"", false, false},
	}
	for _, tc := range cases {
		live, stale := panelTitleState(tc.title)
		if live != tc.live || stale != tc.stale {
			t.Fatalf("panelTitleState(%q) = (%v, %v), want (%v, %v)", tc.title, live, stale, tc.live, tc.stale)
		}
	}
}

func TestPanelLaunchGuardSingleFlight(t *testing.T) {
	var g panelLaunchGuard
	if !g.begin() {
		t.Fatal("first launch should be admitted")
	}
	if g.begin() {
		t.Fatal("second launch while the first is active must be ignored")
	}
	g.end()
	if !g.begin() {
		t.Fatal("guard should admit a launch after the active one ends")
	}
	g.end()
}

func TestPanelLaunchSlotExclusive(t *testing.T) {
	name := fmt.Sprintf(`Local\OrbitPanelSlotTest-%d`, os.Getpid())
	first, ok := acquirePanelSlot(name)
	if !ok {
		t.Fatal("first launch slot acquire failed")
	}
	if second, ok := acquirePanelSlot(name); ok {
		second.release()
		first.release()
		t.Fatal("second launch slot acquire must be refused while the first is held")
	}
	first.release()
	again, ok := acquirePanelSlot(name)
	if !ok {
		t.Fatal("launch slot should be acquirable after release")
	}
	again.release()
}
