package main

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"orbit/internal/config"
	"orbit/internal/model"
)

func TestDaemonLockSurvivesStartup(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	unlock, err := lockStartup()
	if err != nil {
		t.Fatal(err)
	}
	release, err := lockDaemon()
	unlock()
	if err != nil {
		t.Fatal(err)
	}
	if duplicate, err := lockFile("daemon.lock", 0); err == nil {
		duplicate()
		release()
		t.Fatal("acquired live daemon's lock")
	}
	release()
	next, err := lockFile("daemon.lock", 0)
	if err != nil {
		t.Fatal(err)
	}
	next()
}

func TestDaemonDiscovery(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/panel/open" {
			http.Redirect(w, r, "/redirect", http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path != "/api/health" {
			t.Error("unexpected redirect")
		}
		fmt.Fprint(w, `{"ok":true,"pid":17}`)
	}))
	defer s.Close()
	info := model.DaemonInfo{URL: s.URL, Port: s.Listener.Addr().(*net.TCPAddr).Port, PID: 17}
	for _, tc := range []struct {
		pid  int
		url  string
		want bool
	}{{17, s.URL, true}, {18, s.URL, false}, {17, s.URL + "/extra", false}} {
		info.PID, info.URL = tc.pid, tc.url
		if err := config.WriteDaemonInfo(info); err != nil {
			t.Fatal(err)
		}
		if (probeExistingDaemon() != nil) != tc.want {
			t.Fatalf("unexpected discovery for PID %d URL %s", tc.pid, tc.url)
		}
	}
	info.URL = s.URL
	if err := requestPanelOpen(&info); err == nil {
		t.Fatal("redirect accepted")
	}
}
