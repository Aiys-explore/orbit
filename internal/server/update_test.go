package server

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"orbit/internal/instance"
	"orbit/internal/model"
	"orbit/internal/update"
)

func TestUpdateCheckRequiresTokenAndReportsActivity(t *testing.T) {
	e := newTestEnv(t)
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode([]update.Release{{
			Tag: "v0.1.4",
			Assets: []update.Asset{
				{Name: "orbit.exe", DownloadURL: "http://example/orbit.exe"},
				{Name: "SHA256SUMS.txt", DownloadURL: "http://example/SHA256SUMS.txt"},
			},
		}})
	}))
	t.Cleanup(gh.Close)
	e.srv.UpdateClient = &update.Client{HTTP: gh.Client(), APIBase: gh.URL, Repo: update.DefaultRepo}
	e.srv.Version = "0.1.3"

	resp, err := http.Get(e.ts.URL + "/api/update")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized status = %d", resp.StatusCode)
	}

	code, raw := e.do(t, http.MethodGet, "/api/update", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/update = %d %s", code, raw)
	}
	var payload struct {
		Current         string `json:"current"`
		Latest          string `json:"latest"`
		UpdateAvailable bool   `json:"updateAvailable"`
		Blocked         bool   `json:"blocked"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Current != "0.1.3" || payload.Latest != "0.1.4" || !payload.UpdateAvailable {
		t.Fatalf("payload = %+v", payload)
	}
	if payload.Blocked {
		t.Fatal("idle daemon should not be blocked")
	}
}

func TestUpdateApplyDoesNotOverlapOrReplacePlugin(t *testing.T) {
	e := newTestEnv(t)
	t.Setenv("ORBIT_LAUNCHER", "magpie")
	code, _ := e.do(t, http.MethodPost, "/api/update", map[string]any{"force": true})
	if code != http.StatusConflict {
		t.Fatalf("plugin status %d", code)
	}
	t.Setenv("ORBIT_LAUNCHER", "")
	lock, err := instance.AcquireUpdate(e.srv.Exe)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	code, _ = e.do(t, http.MethodPost, "/api/update", map[string]any{"force": true})
	if code != http.StatusConflict {
		t.Fatalf("concurrent status %d", code)
	}
}

func TestUpdateApplyRechecksAfterDownload(t *testing.T) {
	e := newTestEnv(t)
	dir := t.TempDir()
	e.srv.Exe = filepath.Join(dir, "orbit.exe")
	e.srv.Version = "0.1.3"
	if err := os.WriteFile(e.srv.Exe, []byte("unchanged"), 0600); err != nil {
		t.Fatal(err)
	}
	bin := []byte("test fixture")
	gh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/orbit.exe":
			e.st.AddApproval(model.Approval{Agent: "codex", SessionKey: "codex:s1", SessionID: "s1", Resolvable: true, Status: "pending"})
			_, _ = w.Write(bin)
		case "/SHA256SUMS.txt":
			fmt.Fprintf(w, "%x  orbit.exe\n", sha256.Sum256(bin))
		default:
			_ = json.NewEncoder(w).Encode([]update.Release{{Tag: "v0.2.0", Assets: []update.Asset{
				{Name: "orbit.exe", DownloadURL: "http://" + r.Host + "/orbit.exe"},
				{Name: "SHA256SUMS.txt", DownloadURL: "http://" + r.Host + "/SHA256SUMS.txt"},
			}}})
		}
	}))
	defer gh.Close()
	e.srv.UpdateClient = &update.Client{HTTP: gh.Client(), APIBase: gh.URL}
	code, raw := e.do(t, http.MethodPost, "/api/update", map[string]any{})
	if code != http.StatusConflict || e.srv.updateActivity().PendingApprovals != 1 {
		t.Fatalf("expected pending approval after download: %d %s", code, raw)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 {
		t.Fatalf("unexpected leftovers: %v %v", files, err)
	}
	if data, err := os.ReadFile(e.srv.Exe); err != nil || string(data) != "unchanged" {
		t.Fatal("old binary changed")
	}
}

func TestUpdateApplyBlockedByPendingApproval(t *testing.T) {
	e := newTestEnv(t)
	e.st.AddApproval(model.Approval{
		Agent:      "codex",
		SessionKey: "codex:s1",
		SessionID:  "s1",
		Resolvable: true,
		Status:     "pending",
	})
	code, raw := e.do(t, http.MethodPost, "/api/update", map[string]any{})
	if code != http.StatusConflict {
		t.Fatalf("POST /api/update = %d %s", code, raw)
	}
}
