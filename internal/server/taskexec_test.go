package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveZCodePaths(t *testing.T) {
	root := t.TempDir()
	exe := filepath.Join(root, "ZCode.exe")
	if err := os.WriteFile(exe, []byte("fake"), 0o755); err != nil {
		t.Fatal(err)
	}
	scriptDir := filepath.Join(root, "resources", "glm")
	if err := os.MkdirAll(scriptDir, 0o700); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(scriptDir, "zcode.cjs")
	if err := os.WriteFile(script, []byte("// fake"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORBIT_ZCODE_EXE", exe)
	t.Setenv("ORBIT_ZCODE_SCRIPT", "")
	t.Setenv("ZCODE_BUILTIN_PROVIDER_CONFIG_FILE", "")
	t.Setenv("ZCODE_PERSONAL_PROVIDER_CONFIG_FILE", "")

	paths, err := resolveZCodePaths()
	if err != nil {
		t.Fatalf("resolveZCodePaths: %v", err)
	}
	if paths.Exe != exe || paths.Script != script {
		t.Fatalf("paths = %+v, want exe=%q script=%q", paths, exe, script)
	}
	wantBuiltin := filepath.Join(root, "resources", "config", "provider", "zcode-builtin.json")
	if paths.BuiltinProvider != wantBuiltin {
		t.Fatalf("builtin provider = %q, want %q", paths.BuiltinProvider, wantBuiltin)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	wantPersonal := filepath.Join(home, ".zcode", "v2", "provider_config.json")
	if paths.PersonalProvider != wantPersonal {
		t.Fatalf("personal provider = %q, want %q", paths.PersonalProvider, wantPersonal)
	}

	// Explicit script and provider overrides win.
	custom := filepath.Join(root, "custom.cjs")
	if err := os.WriteFile(custom, []byte("// custom"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ORBIT_ZCODE_SCRIPT", custom)
	t.Setenv("ZCODE_BUILTIN_PROVIDER_CONFIG_FILE", filepath.Join(root, "builtin.json"))
	t.Setenv("ZCODE_PERSONAL_PROVIDER_CONFIG_FILE", filepath.Join(root, "personal.json"))
	paths, err = resolveZCodePaths()
	if err != nil {
		t.Fatal(err)
	}
	if paths.Script != custom ||
		paths.BuiltinProvider != filepath.Join(root, "builtin.json") ||
		paths.PersonalProvider != filepath.Join(root, "personal.json") {
		t.Fatalf("override paths = %+v", paths)
	}

	// Missing executable / script produce clear errors instead of starting a process.
	if err := os.Remove(custom); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveZCodePaths(); err == nil || !strings.Contains(err.Error(), "脚本不存在") {
		t.Fatalf("missing script error = %v", err)
	}
	t.Setenv("ORBIT_ZCODE_EXE", filepath.Join(root, "missing.exe"))
	t.Setenv("ORBIT_ZCODE_SCRIPT", "")
	if _, err := resolveZCodePaths(); err == nil || !strings.Contains(err.Error(), "不存在") {
		t.Fatalf("missing exe error = %v", err)
	}
}

func TestParseCodexOutput(t *testing.T) {
	raw := strings.Join([]string{
		`{"type":"thread.started","thread_id":"th-1"}`,
		`{"type":"item.completed","item":{"id":"i1","type":"error","message":"warning only","severity":"warning"}}`,
		`{"type":"turn.started"}`,
		`{"type":"item.completed","item":{"id":"i2","type":"agent_message","text":"先说的","phase":"commentary"}}`,
		`{"type":"item.completed","item":{"id":"i3","type":"agent_message","text":"最终结果","phase":"final_answer"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":12,"output_tokens":3}}`,
	}, "\n")
	out, err := parseCodexOutput([]byte(raw))
	if err != nil {
		t.Fatalf("parseCodexOutput: %v", err)
	}
	if out.Output != "最终结果" {
		t.Fatalf("output = %q", out.Output)
	}
	if out.SessionID != "th-1" {
		t.Fatalf("session = %q", out.SessionID)
	}
	if out.Usage == nil || out.Usage["input_tokens"] != float64(12) || out.Usage["output_tokens"] != float64(3) {
		t.Fatalf("usage = %+v", out.Usage)
	}

	out, err = parseCodexOutput([]byte("plain answer\n"))
	if err != nil || out.Output != "plain answer" {
		t.Fatalf("plain fallback = %+v err=%v", out, err)
	}

	out, err = parseCodexOutput([]byte(`{"type":"thread.started","thread_id":"th-2"}` + "\n" +
		`{"type":"turn.failed","error":{"message":"rate limited"}}`))
	if err == nil || !strings.Contains(err.Error(), "rate limited") {
		t.Fatalf("turn.failed error = %v", err)
	}
	if out.SessionID != "th-2" {
		t.Fatalf("session on failed turn = %q", out.SessionID)
	}
}

func TestParseZCodeOutput(t *testing.T) {
	out, err := parseZCodeOutput([]byte(`{"sessionId":"sess_1","response":"可以","usage":{"inputTokens":5}}`))
	if err != nil {
		t.Fatalf("parseZCodeOutput: %v", err)
	}
	if out.SessionID != "sess_1" || out.Output != "可以" || out.Usage["inputTokens"] != float64(5) {
		t.Fatalf("outcome = %+v", out)
	}

	raw := "some log line\n{\n  \"sessionId\": \"sess_2\",\n  \"response\": \"带日志\"\n}\n"
	out, err = parseZCodeOutput([]byte(raw))
	if err != nil || out.SessionID != "sess_2" || out.Output != "带日志" {
		t.Fatalf("log-prefixed outcome = %+v err=%v", out, err)
	}

	out, err = parseZCodeOutput([]byte(`{"error":{"message":"model unavailable"},"sessionId":"sess_3"}`))
	if err == nil || !strings.Contains(err.Error(), "model unavailable") || out.SessionID != "sess_3" {
		t.Fatalf("error payload = %+v err=%v", out, err)
	}

	if _, err := parseZCodeOutput([]byte("not json")); err == nil || !strings.Contains(err.Error(), "无法解析") {
		t.Fatalf("invalid output error = %v", err)
	}
	if _, err := parseZCodeOutput(nil); err == nil || !strings.Contains(err.Error(), "没有返回输出") {
		t.Fatalf("empty output error = %v", err)
	}
}

func TestLimitedBufferCapsWithoutShortWrite(t *testing.T) {
	b := &limitedBuffer{limit: 4}
	n, err := b.Write([]byte("abcdef"))
	if err != nil || n != 6 {
		t.Fatalf("Write = %d, %v; want full length 6", n, err)
	}
	if string(b.Bytes()) != "abcd" {
		t.Fatalf("buffer = %q, want abcd", b.Bytes())
	}
}
