package server

import (
	"io"
	"net/http"
	"testing"
)

func TestAllowLocalRequest(t *testing.T) {
	cases := []struct {
		host, origin string
		want         bool
	}{
		{"127.0.0.1:18765", "", true},
		{"127.0.0.1", "", true},
		{"localhost:9", "", true},
		{"[::1]:18765", "", true},
		{"[::1]", "", true},
		{"127.0.0.1:18765", "http://127.0.0.1:18765", true},
		{"localhost:18765", "http://localhost:18765", true},
		{"127.0.0.1:18765", "http://[::1]:18765", true},
		{"evil.example:18765", "", false},
		{"127.0.0.1.evil.example", "", false},
		{"", "", false},
		{"127.0.0.1:18765", "http://evil.example", false},
		{"127.0.0.1:18765", "https://attacker.test", false},
		{"127.0.0.1:18765", "null", false},
		{"127.0.0.1:18765", "file://127.0.0.1", false},
		{"example.com", "http://127.0.0.1:18765", false},
	}
	for _, tc := range cases {
		if got := allowLocalRequest(tc.host, tc.origin); got != tc.want {
			t.Errorf("allowLocalRequest(%q, %q) = %v, want %v", tc.host, tc.origin, got, tc.want)
		}
	}
}

func TestHostAndOriginHTTPGuard(t *testing.T) {
	e := newTestEnv(t)

	req, err := http.NewRequest(http.MethodGet, e.ts.URL+"/api/state", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Orbit-Token", e.token)
	req.Host = "evil.example"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("rebound Host status = %d %s, want 403", resp.StatusCode, body)
	}

	req, err = http.NewRequest(http.MethodGet, e.ts.URL+"/api/state", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Orbit-Token", e.token)
	req.Header.Set("Origin", "http://evil.example")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign Origin status = %d %s, want 403", resp.StatusCode, body)
	}

	req, err = http.NewRequest(http.MethodGet, e.ts.URL+"/api/state", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Orbit-Token", e.token)
	req.Header.Set("Origin", e.ts.URL)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("loopback Origin status = %d, want 200", resp.StatusCode)
	}

	code, _ := e.do(t, http.MethodGet, "/api/health", nil)
	if code != http.StatusOK {
		t.Fatalf("health status = %d", code)
	}
}
