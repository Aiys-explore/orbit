//go:build windows

package acp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildExecCmdShimWithSpaces(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dir with spaces")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	shim := filepath.Join(dir, "echo args.cmd")
	script := "@echo off\r\necho first=%~1\r\necho second=%~2\r\n"
	if err := os.WriteFile(shim, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd, err := buildExec([]string{shim, "hello world", "plain"}, dir)
	if err != nil {
		t.Fatalf("buildExec: %v", err)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("run shim: %v", err)
	}
	got := string(out)
	if !strings.Contains(got, "first=hello world") || !strings.Contains(got, "second=plain") {
		t.Fatalf("shim output = %q", got)
	}
}

func TestBuildExecCmdShimResolvesNPX(t *testing.T) {
	root := t.TempDir()
	first := filepath.Join(root, "Program Files", "nodejs")
	second := filepath.Join(root, "toolcache")
	for _, dir := range []string{first, second} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		script := "@echo off\r\necho " + filepath.Base(dir) + " %~1\r\n"
		if err := os.WriteFile(filepath.Join(dir, "npx.cmd"), []byte(script), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, paths := range [][]string{{first, second}, {second, first}} {
		t.Setenv("PATH", strings.Join(append(paths, filepath.Join(os.Getenv("SystemRoot"), "System32")), ";"))
		t.Setenv("PATHEXT", ".EXE;.CMD")
		cmd, err := buildExec([]string{"npx", "--version"}, root)
		if err != nil {
			t.Fatalf("buildExec(npx): %v", err)
		}
		quoted := strings.ToLower("\"" + filepath.Join(first, "npx.cmd") + "\"")
		if paths[0] == first && (cmd.SysProcAttr == nil || !strings.Contains(strings.ToLower(cmd.SysProcAttr.CmdLine), quoted)) {
			t.Fatalf("raw cmdline = %+v", cmd.SysProcAttr)
		}
		out, err := cmd.Output()
		if err != nil || strings.TrimSpace(string(out)) != filepath.Base(paths[0])+" --version" {
			t.Fatalf("npx resolved with %q first: %q, err=%v", paths[0], out, err)
		}
	}
}
