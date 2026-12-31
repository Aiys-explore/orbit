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

func TestPrepareDownloadsAndVerifiesWithoutTouchingExe(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "orbit.exe")
	if err := os.WriteFile(exe, []byte("current-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	newBin := []byte("release-bin")
	sum := sha256Hex(newBin)

	mux := http.NewServeMux()
	mux.HandleFunc("/repos/Aiys-explore/orbit/releases", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]Release{{
			Tag: "v0.1.4",
			Assets: []Asset{
				{Name: "orbit.exe", DownloadURL: "http://" + r.Host + "/orbit.exe"},
				{Name: "SHA256SUMS.txt", DownloadURL: "http://" + r.Host + "/SHA256SUMS.txt"},
			},
		}})
	})
	mux.HandleFunc("/orbit.exe", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(newBin)
	})
	mux.HandleFunc("/SHA256SUMS.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sum + "  orbit.exe\n"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	prepared, err := Prepare(context.Background(), PrepareOptions{
		Current: "0.1.3",
		ExePath: exe,
		Client:  &Client{HTTP: srv.Client(), APIBase: srv.URL, Repo: DefaultRepo},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { CleanupPrepared(prepared) })
	if prepared.Check == nil || !prepared.Check.UpdateAvailable {
		t.Fatalf("check = %+v", prepared.Check)
	}
	got, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "current-bin" {
		t.Fatalf("running binary was touched: %q", got)
	}
	staged, err := os.ReadFile(prepared.Staged)
	if err != nil {
		t.Fatal(err)
	}
	if string(staged) != "release-bin" {
		t.Fatalf("staged = %q", staged)
	}
	if _, err := Commit(exe, prepared); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "release-bin" {
		t.Fatalf("after commit exe = %q", got)
	}
}

func TestPrepareRejectsChecksumMismatch(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "orbit.exe")
	if err := os.WriteFile(exe, []byte("current-bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/Aiys-explore/orbit/releases", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]Release{{
			Tag: "v0.1.4",
			Assets: []Asset{
				{Name: "orbit.exe", DownloadURL: "http://" + r.Host + "/orbit.exe"},
				{Name: "SHA256SUMS.txt", DownloadURL: "http://" + r.Host + "/SHA256SUMS.txt"},
			},
		}})
	})
	mux.HandleFunc("/orbit.exe", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("tampered"))
	})
	mux.HandleFunc("/SHA256SUMS.txt", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(sha256Hex([]byte("release-bin")) + "  orbit.exe\n"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	_, err := Prepare(context.Background(), PrepareOptions{
		Current: "0.1.3",
		ExePath: exe,
		Client:  &Client{HTTP: srv.Client(), APIBase: srv.URL},
	})
	if err == nil {
		t.Fatal("expected checksum mismatch")
	}
	got, _ := os.ReadFile(exe)
	if string(got) != "current-bin" {
		t.Fatalf("exe changed after failed verify: %q", got)
	}
}

func TestPrepareHonorsSafetyGuards(t *testing.T) {
	_, err := Prepare(context.Background(), PrepareOptions{
		Current:  "0.1.3",
		ExePath:  filepath.Join(t.TempDir(), "orbit.exe"),
		Activity: Activity{PendingApprovals: 1},
	})
	if err == nil {
		t.Fatal("expected guard error")
	}
}

func sha256Hex(data []byte) string {
	dir, err := os.MkdirTemp("", "orbit-sum")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "f")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		panic(err)
	}
	sum, err := FileSHA256(path)
	if err != nil {
		panic(err)
	}
	return sum
}
