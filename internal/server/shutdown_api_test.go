package server

import (
	"net/http"
	"testing"
	"time"
)

func TestShutdownEndpointRequiresTokenAndCallsShutdown(t *testing.T) {
	e := newTestEnv(t)
	called := make(chan struct{}, 1)
	e.srv.Shutdown = func() { called <- struct{}{} }

	resp, err := http.Post(e.ts.URL+"/api/shutdown", "application/json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", resp.StatusCode)
	}
	select {
	case <-called:
		t.Fatal("Shutdown was called without a token")
	default:
	}

	code, raw := e.do(t, http.MethodPost, "/api/shutdown", nil)
	if code != http.StatusOK {
		t.Fatalf("POST /api/shutdown = %d %s", code, raw)
	}
	select {
	case <-called:
	case <-time.After(2 * time.Second):
		t.Fatal("Shutdown callback was not called")
	}
}
