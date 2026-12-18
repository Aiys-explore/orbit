package acp

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// CommandFields resolves the configured ACP command.
func CommandFields(configured []string) []string {
	if len(configured) > 0 {
		return configured
	}
	if env := strings.TrimSpace(os.Getenv("ORBIT_MCODE_ACP_CMD")); env != "" {
		return strings.Fields(env)
	}
	return []string{"mcode", "acp"}
}

func commandString(fields []string) string {
	return strings.Join(fields, " ")
}

func quoteCmdArg(s string) string {
	if s == "" {
		return `""`
	}
	if !strings.ContainsAny(s, " \t\"&|<>^()%!") {
		return s
	}
	return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"`
}

func buildExec(fields []string, dir string) (*exec.Cmd, error) {
	if len(fields) == 0 {
		return nil, errors.New("ACP 命令为空")
	}
	path, err := exec.LookPath(fields[0])
	if err != nil {
		return nil, fmt.Errorf("未找到 ACP 命令 %q: %w", fields[0], err)
	}
	lower := strings.ToLower(path)
	if runtime.GOOS == "windows" && (strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat")) {
		parts := []string{quoteCmdArg(path)}
		for _, a := range fields[1:] {
			parts = append(parts, quoteCmdArg(a))
		}
		cmd := exec.Command("cmd.exe", "/d", "/s", "/c", strings.Join(parts, " "))
		cmd.Dir = dir
		return cmd, nil
	}
	cmd := exec.Command(path, fields[1:]...)
	cmd.Dir = dir
	return cmd, nil
}
