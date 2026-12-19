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
	if _, err := os.Stat(`C:\Program Files\nodejs\npx.cmd`); err != nil {
		t.Skip("npx.cmd with spaces is not installed at the standard path")
	}
	cmd, err := buildExec([]string{"npx", "--version"}, t.TempDir())
	if err != nil {
		t.Fatalf("buildExec(npx): %v", err)
	}
	if cmd.SysProcAttr == nil || !strings.Contains(cmd.SysProcAttr.CmdLine, `"C:\Program Files\nodejs\npx.cmd"`) {
		t.Fatalf("raw cmdline = %+v", cmd.SysProcAttr)
	}
}
