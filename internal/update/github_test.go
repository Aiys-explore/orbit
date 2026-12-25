package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckSelectsStableAndPrerelease(t *testing.T) {
	releases := []Release{
		{Tag: "v0.2.0-rc.1", Prerelease: true, Assets: []Asset{{Name: "orbit.exe", DownloadURL: "http://example/orbit.exe"}}},
		{Tag: "v0.1.4", Assets: []Asset{{Name: "orbit.exe", DownloadURL: "http://example/orbit.exe"}}},
		{Tag: "v0.1.3", Assets: []Asset{{Name: "orbit.exe", DownloadURL: "http://example/orbit.exe"}}},
		{Tag: "v0.3.0", Draft: true},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/Aiys-explore/orbit/releases" {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(releases)
	}))
	t.Cleanup(srv.Close)

	c := &Client{HTTP: srv.Client(), APIBase: srv.URL, Repo: DefaultRepo}
	stable, err := c.Check(context.Background(), "0.1.3", false)
	if err != nil {
		t.Fatal(err)
	}
	if stable.Latest != "0.1.4" || !stable.UpdateAvailable {
		t.Fatalf("stable check = %+v", stable)
	}
	pre, err := c.Check(context.Background(), "0.1.3", true)
	if err != nil {
		t.Fatal(err)
	}
	if pre.Latest != "0.2.0-rc.1" || !pre.Prerelease {
		t.Fatalf("prerelease check = %+v", pre)
	}
}

func TestCheckNetworkFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusBadGateway)
	}))
	t.Cleanup(srv.Close)
	c := &Client{HTTP: srv.Client(), APIBase: srv.URL}
	if _, err := c.Check(context.Background(), "0.1.3", false); err == nil {
		t.Fatal("expected network/HTTP error")
	}

	c = &Client{HTTP: &http.Client{}, APIBase: "http://127.0.0.1:1"}
	if _, err := c.Check(context.Background(), "0.1.3", false); err == nil {
		t.Fatal("expected connection error")
	}
}

func TestDownloadAsset(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("new-binary"))
	}))
	t.Cleanup(srv.Close)
	dest := filepath.Join(t.TempDir(), "orbit.exe.new")
	c := &Client{HTTP: srv.Client()}
	if err := c.DownloadAsset(context.Background(), Asset{Name: "orbit.exe", DownloadURL: srv.URL}, dest); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "new-binary" {
		t.Fatalf("downloaded %q", data)
	}
}
