package server

import (
	"net/http"
	"sync/atomic"
	"testing"
)

func TestPanelOpenEndpoint(t *testing.T) {
	e := newTestEnv(t)
	var calls int32
	e.srv.OpenPanel = func() { atomic.AddInt32(&calls, 1) }

	req, err := http.NewRequest(http.MethodPost, e.ts.URL+"/api/panel/open", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no-token status = %d, want 401", resp.StatusCode)
	}
	if n := atomic.LoadInt32(&calls); n != 0 {
		t.Fatalf("callback called without token: %d", n)
	}

	code, body := e.do(t, http.MethodPost, "/api/panel/open", nil)
	if code != http.StatusOK {
		t.Fatalf("status = %d: %s", code, body)
	}
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Fatalf("callback calls = %d, want 1", n)
	}
}
