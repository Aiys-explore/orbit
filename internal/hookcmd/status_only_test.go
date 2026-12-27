package hookcmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"orbit/internal/config"
	"orbit/internal/model"
	"strconv"
	"testing"
)

func TestMetadataOnly(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	received := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Orbit-Process-Chain") != "" || r.URL.Path != "/api/hooks/cursor" {
			t.Error("unexpected metadata")
		}
		data, _ := io.ReadAll(r.Body)
		received <- string(data)
		_, _ = io.WriteString(w, "unexpected decision")
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	port, _ := strconv.Atoi(u.Port())
	if err := config.WriteDaemonInfo(model.DaemonInfo{PID: 1, Port: port, Token: "fixture", URL: srv.URL}); err != nil {
		t.Fatal(err)
	}
	for _, event := range []string{"PermissionRequest", "postToolUse"} {
		code, out := captureStdout(t, `{"conversation_id":"cx-0","hook_event_name":"`+event+`","cwd":"private","tool_input":{"cmd":"private"}}`, func() int { return Run("cursor") })
		if code != 0 || out != "{}" {
			t.Fatal(code, out)
		}
	}
	if len(received) != 1 || <-received != `{"hook_event_name":"PostToolUse","session_id":"cx-0"}` {
		t.Fatal("unexpected status callback")
	}
}
