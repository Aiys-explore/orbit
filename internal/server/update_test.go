package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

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
