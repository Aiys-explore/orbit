package insights

import (
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyBeforeInstall(t *testing.T) {
	path := fileName(t.TempDir())
	want := fmt.Sprintf("%x", sha256.Sum256([]byte("verified")))
	if err := acceptFile(path, strings.NewReader("verified"), want); err != nil {
		t.Fatal(err)
	}
	if err := acceptFile(path, strings.NewReader("untrusted"), want); err == nil {
		t.Fatal("accepted bad digest")
	}
	b, err := os.ReadFile(path)
	files, _ := os.ReadDir(filepath.Dir(path))
	if err != nil || string(b) != "verified" || len(files) != 1 || validFile(path) {
		t.Fatal("published file changed or invalid file trusted")
	}
}
func TestReuseExternalAndRefuseChanges(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	t.Setenv("ProgramFiles", t.TempDir())
	m := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("mutating request")
		}
		switch r.URL.Path {
		case "/api/hello":
			fmt.Fprint(w, `{"name":"magpie"}`)
		case "/v1/models":
			fmt.Fprint(w, `{"data":[{"id":"group/my-group"},{"id":"a/good"},{"id":"group/my-group"},{"id":"--help"},{"id":"bad/ an argument"}]}`)
		default:
			t.Error("unexpected request")
		}
	}))
	defer m.Close()
	t.Setenv("MAGPIE_ADDR", m.Listener.Addr().String())
	dir := t.TempDir()
	g := new(Gateway)
	e, err := g.Manage(t.Context(), dir, Request{Action: "status"})
	if err != nil || !e.Online || e.CanInstall || e.CanApply || e.Owned || e.Kind != "external" || strings.Join(e.Models, ",") != "a/good,group/my-group" {
		t.Fatal(e, err)
	}
	for _, action := range []string{"install", "start", "stop", "disconnect", "apply"} {
		if _, err := g.Manage(t.Context(), dir, Request{Action: action, Agent: "codex", Model: "group/my-group"}); err == nil {
			t.Fatal(action)
		}
	}
	if _, err = os.Stat(fileName(dir)); !os.IsNotExist(err) {
		t.Fatal("downloaded for existing service")
	}
}
func TestOccupiedPortAndNoSecondProcess(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	g := new(Gateway)
	if err = g.launch(t.Context(), "never-run", ln.Addr().(*net.TCPAddr).Port); err == nil || !strings.Contains(err.Error(), "端口已占用") || g.child != nil {
		t.Fatal(err)
	}
}

func TestModelField(t *testing.T) {
	catalog := []string{"provider/long-model-name-with-more-than-25-letters"}
	for input, want := range map[string]string{
		"codex model test-existing\n":  "test-existing",
		"codex model group/work":       "group/work",
		"codex model " + catalog[0]:    catalog[0],
		"codex model test\nwarning":    "",
		"warning\ncodex model test":    "",
		"codex model foo@example.org":  "",
		"codex model C:/Users/test":    "",
		"codex model local/../file":    "",
		"codex model sk-test":          "",
		"codex model provider/sk-test": "",
		"codex model --help":           "",
		"codex model":                  "",
	} {
		if got := modelField(input, catalog); got != want {
			t.Errorf("modelField(%q) = %q, want %q", input, got, want)
		}
	}
}
