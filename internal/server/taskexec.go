package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const taskMaxCaptureBytes = 8 << 20

type processTaskRunner struct{}

// Run starts one headless Codex or ZCode process and parses its final reply.
func (processTaskRunner) Run(ctx context.Context, req taskRequest) (taskOutcome, error) {
	switch req.Agent {
	case "codex":
		path, err := resolveCodexTaskPath()
		if err != nil {
			return taskOutcome{}, err
		}
		args := []string{"exec"}
		if req.Summary {
			if req.Reasoning != "" {
				args = append(args, "-c", fmt.Sprintf("model_reasoning_effort=%q", req.Reasoning))
			}
			args = append(args, "--ephemeral", "-c", "project_doc_max_bytes=0", "-c", "web_search=\"disabled\"")
			for _, feature := range []string{"hooks", "memories", "shell_tool", "plugins", "apps", "multi_agent"} {
				args = append(args, "-c", "features."+feature+"=false")
			}
		}
		if req.Resume != "" {
			args = append(args, "resume", "--json", "--skip-git-repo-check")
			if req.Model != "" {
				args = append(args, "-m", req.Model)
			}
			args = append(args, req.Resume)
		} else {
			args = append(args, "--cd", req.CWD, "--sandbox", req.Mode, "--json", "--skip-git-repo-check")
			if req.Model != "" {
				args = append(args, "-m", req.Model)
			}
		}
		cmd, err := newTaskCmd(ctx, path, args)
		if err != nil {
			return taskOutcome{}, err
		}
		cmd.Dir = req.CWD
		cmd.Stdin = strings.NewReader(req.Prompt)
		cmd.Env = append(os.Environ(), "ORBIT_DATA_DIR="+isolatedTaskDataDir())
		outcome, runErr := runAndParseCodex(ctx, cmd)
		if outcome.SessionID == "" && req.Resume != "" {
			outcome.SessionID = req.Resume
		}
		return outcome, runErr
	case "zcode":
		paths, err := resolveZCodePaths()
		if err != nil {
			return taskOutcome{}, err
		}
		args := []string{paths.Script, "-p", req.Prompt, "--cwd", req.CWD, "--mode", req.Mode, "--json", "--no-color"}
		if req.Resume != "" {
			args = append(args, "--resume", req.Resume)
		}
		cmd, err := newTaskCmd(ctx, paths.Exe, args)
		if err != nil {
			return taskOutcome{}, err
		}
		cmd.Dir = req.CWD
		cmd.Env = append(os.Environ(),
			"ORBIT_DATA_DIR="+isolatedTaskDataDir(),
			"ELECTRON_RUN_AS_NODE=1",
			"ZCODE_BUILTIN_PROVIDER_CONFIG_FILE="+paths.BuiltinProvider,
			"ZCODE_PERSONAL_PROVIDER_CONFIG_FILE="+paths.PersonalProvider,
		)
		outcome, runErr := runAndParseZCode(ctx, cmd)
		if outcome.SessionID == "" && req.Resume != "" {
			outcome.SessionID = req.Resume
		}
		return outcome, runErr
	default:
		return taskOutcome{}, fmt.Errorf("不支持的 agent: %s", req.Agent)
	}
}

type zcodePaths struct {
	Exe              string
	Script           string
	BuiltinProvider  string
	PersonalProvider string
}

func resolveZCodePaths() (zcodePaths, error) {
	var p zcodePaths
	p.Exe = strings.TrimSpace(os.Getenv("ORBIT_ZCODE_EXE"))
	p.Script = strings.TrimSpace(os.Getenv("ORBIT_ZCODE_SCRIPT"))
	if p.Exe == "" {
		if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
			cand := filepath.Join(local, "Programs", "ZCode", "ZCode.exe")
			if info, err := os.Stat(cand); err == nil && !info.IsDir() {
				p.Exe = cand
			}
		}
	}
	if p.Exe == "" {
		return zcodePaths{}, errors.New("未找到 ZCode.exe；请确认已安装 ZCode，或设置 ORBIT_ZCODE_EXE")
	}
	if info, err := os.Stat(p.Exe); err != nil || info.IsDir() {
		return zcodePaths{}, fmt.Errorf("ZCode 可执行文件不存在: %s", p.Exe)
	}
	if p.Script == "" {
		cand := filepath.Join(filepath.Dir(p.Exe), "resources", "glm", "zcode.cjs")
		if info, err := os.Stat(cand); err != nil || info.IsDir() {
			return zcodePaths{}, fmt.Errorf("未找到 ZCode CLI 脚本 %s（可用 ORBIT_ZCODE_SCRIPT 指定）", cand)
		}
		p.Script = cand
	}
	if info, err := os.Stat(p.Script); err != nil || info.IsDir() {
		return zcodePaths{}, fmt.Errorf("ZCode CLI 脚本不存在: %s", p.Script)
	}
	p.BuiltinProvider = strings.TrimSpace(os.Getenv("ZCODE_BUILTIN_PROVIDER_CONFIG_FILE"))
	if p.BuiltinProvider == "" {
		p.BuiltinProvider = filepath.Join(filepath.Dir(p.Exe), "resources", "config", "provider", "zcode-builtin.json")
	}
	p.PersonalProvider = strings.TrimSpace(os.Getenv("ZCODE_PERSONAL_PROVIDER_CONFIG_FILE"))
	if p.PersonalProvider == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return zcodePaths{}, fmt.Errorf("无法确定用户目录以定位 ZCode provider_config.json: %w", err)
		}
		p.PersonalProvider = filepath.Join(home, ".zcode", "v2", "provider_config.json")
	}
	return p, nil
}

type taskProcessResult struct {
	stdout   []byte
	stderr   []byte
	exitCode *int
	err      error
}

// limitedBuffer keeps at most limit bytes of output but always reports a full
// write so the child's stdout/stderr pipe never fails with a short write.
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit > 0 && b.buf.Len() < b.limit {
		remain := b.limit - b.buf.Len()
		if len(p) > remain {
			b.buf.Write(p[:remain])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) Bytes() []byte { return b.buf.Bytes() }

func runAndParseCodex(ctx context.Context, cmd *exec.Cmd) (taskOutcome, error) {
	res := runTaskProcess(ctx, cmd)
	outcome, parseErr := parseCodexOutput(res.stdout)
	outcome.ExitCode = res.exitCode
	if ctx.Err() == context.DeadlineExceeded {
		return outcome, ctx.Err()
	}
	if res.err != nil {
		detail := taskProcessDetail(res.stderr, res.stdout, res.err)
		if detail != res.err.Error() {
			detail = res.err.Error() + " · " + detail
		}
		if parseErr != nil {
			return outcome, fmt.Errorf("%s；%s", parseErr.Error(), detail)
		}
		return outcome, fmt.Errorf("codex 执行失败：%s", detail)
	}
	if parseErr != nil {
		return outcome, parseErr
	}
	return outcome, nil
}

func runAndParseZCode(ctx context.Context, cmd *exec.Cmd) (taskOutcome, error) {
	res := runTaskProcess(ctx, cmd)
	outcome, parseErr := parseZCodeOutput(res.stdout)
	outcome.ExitCode = res.exitCode
	if ctx.Err() == context.DeadlineExceeded {
		return outcome, ctx.Err()
	}
	if res.err != nil {
		detail := taskProcessDetail(res.stderr, res.stdout, res.err)
		if parseErr != nil && len(bytes.TrimSpace(res.stdout)) > 0 {
			return outcome, fmt.Errorf("%s；%s", parseErr.Error(), detail)
		}
		return outcome, fmt.Errorf("zcode 执行失败：%s", detail)
	}
	if parseErr != nil {
		return outcome, parseErr
	}
	return outcome, nil
}

func taskProcessDetail(stderr, stdout []byte, err error) string {
	detail := strings.TrimSpace(string(stderr))
	if detail == "" {
		detail = strings.TrimSpace(string(stdout))
	}
	if detail == "" && err != nil {
		detail = err.Error()
	}
	detail = strings.ReplaceAll(detail, "\r", "")
	return truncateTaskText(detail, 600)
}

func taskJSONString(v any) string {
	s, _ := v.(string)
	return s
}

func parseCodexOutput(raw []byte) (taskOutcome, error) {
	outcome := taskOutcome{}
	var (
		lastMessage  string
		finalMessage string
		runErr       string
		sawEvent     bool
	)
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			continue
		}
		sawEvent = true
		switch taskJSONString(ev["type"]) {
		case "thread.started":
			if id := taskJSONString(ev["thread_id"]); id != "" {
				outcome.SessionID = id
			}
		case "item.completed":
			item, _ := ev["item"].(map[string]any)
			if item == nil {
				continue
			}
			switch taskJSONString(item["type"]) {
			case "agent_message":
				text := taskJSONString(item["text"])
				if text != "" {
					lastMessage = text
					if taskJSONString(item["phase"]) == "final_answer" {
						finalMessage = text
					}
				}
			case "error":
				if strings.ToLower(taskJSONString(item["severity"])) != "warning" {
					if msg := taskJSONString(item["message"]); msg != "" {
						runErr = msg
					}
				}
			}
		case "turn.failed":
			if e, ok := ev["error"].(map[string]any); ok {
				if msg := taskJSONString(e["message"]); msg != "" {
					runErr = msg
				}
			} else if msg := taskJSONString(ev["message"]); msg != "" {
				runErr = msg
			}
		case "error":
			if msg := taskJSONString(ev["message"]); msg != "" {
				runErr = msg
			}
		case "turn.completed":
			if usage, ok := ev["usage"].(map[string]any); ok {
				outcome.Usage = usage
			}
		}
	}
	switch {
	case finalMessage != "":
		outcome.Output = finalMessage
	case lastMessage != "":
		outcome.Output = lastMessage
	case !sawEvent:
		outcome.Output = strings.TrimSpace(string(raw))
	}
	if runErr != "" {
		return outcome, errors.New(runErr)
	}
	return outcome, nil
}

func parseZCodeOutput(raw []byte) (taskOutcome, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return taskOutcome{}, errors.New("zcode 没有返回输出")
	}
	var payload struct {
		SessionID string         `json:"sessionId"`
		Response  string         `json:"response"`
		Usage     map[string]any `json:"usage"`
		Error     any            `json:"error"`
	}
	data := []byte(text)
	if err := json.Unmarshal(data, &payload); err != nil {
		start := strings.IndexByte(text, '{')
		end := strings.LastIndexByte(text, '}')
		if start < 0 || end <= start {
			return taskOutcome{}, fmt.Errorf("无法解析 zcode 输出：%s", truncateTaskText(text, 400))
		}
		if err2 := json.Unmarshal([]byte(text[start:end+1]), &payload); err2 != nil {
			return taskOutcome{}, fmt.Errorf("无法解析 zcode 输出：%s", truncateTaskText(text, 400))
		}
	}
	outcome := taskOutcome{Output: payload.Response, SessionID: payload.SessionID, Usage: payload.Usage}
	if payload.Error != nil {
		if msg := taskErrorMessage(payload.Error); msg != "" {
			return outcome, errors.New(msg)
		}
	}
	return outcome, nil
}

func taskErrorMessage(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		if msg := taskJSONString(x["message"]); msg != "" {
			return msg
		}
		if b, err := json.Marshal(x); err == nil && len(b) > 0 {
			return string(b)
		}
	}
	return ""
}
