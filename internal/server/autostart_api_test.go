package server

import (
	"encoding/json"
	"net/http"
	"runtime"
	"testing"
)

func TestAutostartAPIRequiresTokenAndReportsStatus(t *testing.T) {
	e := newTestEnv(t)

	req, err := http.NewRequest(http.MethodGet, e.ts.URL+"/api/autostart", nil)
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

	code, data := e.do(t, http.MethodGet, "/api/autostart", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/autostart = %d %s", code, data)
	}
	var st map[string]any
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if st["supported"] != false {
			t.Fatalf("status = %+v", st)
		}
		code, data = e.do(t, http.MethodPost, "/api/autostart", map[string]any{"enabled": true})
		if code != http.StatusBadRequest {
			t.Fatalf("enable on unsupported OS = %d %s", code, data)
		}
	}
}
