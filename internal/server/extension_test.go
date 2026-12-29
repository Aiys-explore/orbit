package server

import (
	"strings"
	"testing"
	"time"
)

func TestPanelNavigationAndExtensionGuard(t *testing.T) {
	e := newTestEnv(t)
	t.Setenv("ProgramFiles", t.TempDir())
	t.Setenv("MAGPIE_ADDR", "offline")
	opened := 0
	e.srv.OpenPanel = func() { opened++ }
	e.srv.ShowView("extension")
	if opened != 1 {
		t.Fatal("panel not opened")
	}
	for _, want := range []string{"extension", ""} {
		code, b := e.do(t, "POST", "/api/panel/target", nil)
		if code != 200 || !strings.Contains(string(b), `"view":"`+want+`"`) {
			t.Fatal(code, string(b))
		}
	}
	e.srv.pendingView.Store(&panelTarget{"usage", time.Now().Add(-time.Second)})
	_, b := e.do(t, "POST", "/api/panel/target", nil)
	if strings.Contains(string(b), "usage") {
		t.Fatal("stale target")
	}
	code, b := e.do(t, "GET", "/api/extension", nil)
	if code != 200 || !strings.Contains(string(b), `"Kind":"missing"`) {
		t.Fatal(code, string(b))
	}
	for _, r := range []string{`{"action":"stop"}`, `{"action":"apply","agent":"unknown"}`, `{"action":"unknown"}`} {
		if code, _ := e.do(t, "POST", "/api/extension", r); code != 400 {
			t.Fatal(code)
		}
	}
	e.token = ""
	for _, path := range []string{"/api/extension", "/api/panel/target"} {
		if code, _ := e.do(t, "POST", path, nil); code != 401 {
			t.Fatal(path, code)
		}
	}
}
