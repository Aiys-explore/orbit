package acp

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestDesktopFallback(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("PATH", dir)
	t.Setenv("ORBIT_MCODE_ACP_CMD", "")
	write := func(p, data string) string {
		t.Helper()
		p = filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	node := write("node.exe", "test")
	pkg := ".minimax-code/acp-releases/minimax-ai__code@0.8.9-abi137/"
	cli := write(pkg+"node_modules/@minimax-ai/code/cli.js", "test")
	if CommandFields(nil)[0] != "mcode" {
		t.Fatal("detected partial package")
	}
	write(pkg+"ready.json", `{"package":"@minimax-ai/code","version":"0.8.9","nodeAbi":"137","createdAt":1}`)
	if !slices.Equal(CommandFields(nil), []string{node, cli, "acp", "--no-ptc"}) {
		t.Fatal("failed desktop detection")
	}
	write("mcode.cmd", "test")
	if CommandFields(nil)[0] != "mcode" {
		t.Fatal("PATH must win")
	}
	t.Setenv("ORBIT_MCODE_ACP_CMD", "custom acp")
	if CommandFields(nil)[0] != "custom" || CommandFields([]string{"override"})[0] != "override" {
		t.Fatal("configuration precedence")
	}
}
