package server

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Simulate the Windows launcher holding its working directory through a child.
func TestMiniJudgeWorkspace(t *testing.T) {
	if mode := os.Getenv("ORBIT_TEST_MINI_CHILD"); mode != "" {
		if mode == "leaf" {
			os.WriteFile("ready", nil, 0600)
			time.Sleep(15 * time.Second)
			return
		}
		child := exec.Command(os.Args[0], "-test.run=^TestMiniJudgeWorkspace$")
		child.Env = append(os.Environ(), "ORBIT_TEST_MINI_CHILD=leaf")
		if child.Start() != nil {
			os.Exit(2)
		}
		if os.Getenv("CODEX_THREAD_ID") != "" || os.Getenv("ORBIT_MCP_SESSION_ID") != "" {
			os.Exit(3)
		}
		for i := 0; i < 500; i++ {
			if _, err := os.Stat("ready"); err == nil {
				os.WriteFile(mode, []byte(os.Getenv("ORBIT_DATA_DIR")), 0600)
				os.Exit(0)
			}
			time.Sleep(10 * time.Millisecond)
		}
		os.Exit(4)
	}
	root := t.TempDir()
	marker := filepath.Join(root, "dir.txt")
	t.Setenv("ORBIT_TEST_MINI_CHILD", marker)
	t.Setenv("ORBIT_DATA_DIR", root)
	t.Setenv("ORBIT_MCP_SESSION_ID", "fake")
	t.Setenv("CODEX_THREAD_ID", "fake")
	t.Setenv("TEMP", root)
	t.Setenv("TMP", root)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string][]string{"acpCommand": {exe, "-test.run=^TestMiniJudgeWorkspace$"}})
	if err = os.WriteFile(filepath.Join(root, "settings.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if _, err = runMiniJudge(ctx, "", []judgeLine{{N: 1, Text: "synthetic"}}); err == nil || ctx.Err() != nil {
		t.Fatal("expected early ACP exit", err)
	}
	path, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal("missing isolated child", err)
	}
	dir := filepath.Join(root, "orbit-judge-mini")
	if string(path) != dir {
		t.Fatalf("judge dir = %q, want %q", path, dir)
	}
	if _, err = os.Stat(dir); err != nil {
		t.Fatalf("shared judge dir removed: %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "orbit-judge-mini-") {
			t.Fatalf("per-run judge dir created: %s", entry.Name())
		}
	}
}
