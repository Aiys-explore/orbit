package server

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCodexNativeFallback(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("x64 npm layout")
	}
	first, second := t.TempDir(), t.TempDir()
	t.Setenv("PATH", first+";"+second)
	shim := filepath.Join(first, "codex.cmd")
	native := filepath.Join(second, "codex.exe")
	write := func(p, s string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		got, err := resolveCodexTaskPath()
		if err != nil || got != want {
			t.Fatalf("got %q %v want %q", got, err, want)
		}
	}
	write(shim, "@echo custom")
	write(native, "fixture")
	check(shim)
	write(shim, `"%dp0%\node_modules\@openai\codex\bin\codex.js" %*`)
	check(native)
	write(filepath.Join(first, "node_modules/@openai/codex/node_modules/@openai/codex-win32-x64/vendor/x86_64-pc-windows-msvc/bin/codex.exe"), "fixture")
	check(shim)
}
