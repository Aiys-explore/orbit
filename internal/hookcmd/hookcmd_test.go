package hookcmd

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"orbit/internal/config"
	"orbit/internal/model"
)

func captureStdout(t *testing.T, input string, fn func() int) (int, string) {
	t.Helper()
	oldIn, oldOut := os.Stdin, os.Stdout
	inR, inW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdin, os.Stdout = inR, outW
	doneIn := make(chan struct{})
	go func() {
		_, _ = io.WriteString(inW, input)
		_ = inW.Close()
		close(doneIn)
	}()
	code := fn()
	_ = outW.Close()
	os.Stdin, os.Stdout = oldIn, oldOut
	<-doneIn
	data, _ := io.ReadAll(outR)
	_ = inR.Close()
	_ = outR.Close()
	return code, string(data)
}

func TestRunPostsHookToDaemon(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	var gotPath, gotToken, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotToken = r.Header.Get("X-Orbit-Token")
		data, _ := io.ReadAll(r.Body)
		gotBody = string(data)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"hookSpecificOutput":{"ok":true}}`)
	}))
	defer srv.Close()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(u.Port())
	if err := config.WriteDaemonInfo(model.DaemonInfo{
		PID: 1, Port: port, Token: "shim-token", URL: srv.URL,
	}); err != nil {
		t.Fatal(err)
	}
	code, out := captureStdout(t, `{"hook_event_name":"Stop","session_id":"s1"}`, func() int {
		return Run("codex")
	})
	if code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if gotPath != "/api/hooks/codex" || gotToken != "shim-token" {
		t.Fatalf("request = %q token=%q", gotPath, gotToken)
	}
	if !strings.Contains(gotBody, "Stop") {
		t.Fatalf("body = %q", gotBody)
	}
	if out != `{"hookSpecificOutput":{"ok":true}}` {
		t.Fatalf("stdout = %q", out)
	}
}

func TestRunWithoutDaemonPrintsEmptyJSON(t *testing.T) {
	t.Setenv("ORBIT_DATA_DIR", t.TempDir())
	code, out := captureStdout(t, `{}`, func() int {
		return Run("zcode")
	})
	if code != 0 || out != "{}" {
		t.Fatalf("code=%d out=%q", code, out)
	}
}
