package insights

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Pin both the asset and its digest. Never accept a URL, executable path,
// shell command or arbitrary agent argument from the workbench.
const Version = "0.1.7841"
const releaseURL = "https://github.com/yetone/magpie/releases/download/v" + Version + "/magpie-cli-windows-amd64.exe"
const checksum = "bc4309e6f0e93a143055266a1d484685dbfcea49002f8634117b10deb673f8c0"
const maxBytes = 160 << 20

var modelID = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.:+/@-]{0,190}$`)
var routeAgents = map[string]string{"claude": "claude", "codex": "codex", "gemini": "gemini", "opencode": "opencode", "cursor": "cursor", "copilot": "copilot"}

func Routable(id string) bool { return routeAgents[id] != "" }

type Gateway struct {
	op     sync.Mutex // one change or discovery operation at a time
	mu     sync.Mutex // only guards the child, never a download
	closed bool
	child  *exec.Cmd
	port   int
}
type ModelInfo struct {
	Name             string
	Context, Output  int64
	Tools, Reasoning bool
}
type Extension struct {
	Agent, Current string
	Details        map[string]ModelInfo

	Kind, Version, Base, Message        string
	Models                              []string
	Online, Owned, CanInstall, CanApply bool
}
type Request struct{ Action, Agent, Model, Confirm, Base, Previous string }

func fileName(dir string) string {
	return filepath.Join(dir, "extensions", "magpie", Version, "magpie.exe")
}
func validFile(path string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Size() > maxBytes {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, io.LimitReader(f, maxBytes+1))
	return err == nil && hex.EncodeToString(h.Sum(nil)) == checksum
}
func acceptFile(path string, r io.Reader, want string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".download-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, maxBytes+1))
	closeErr := f.Close()
	if err != nil || closeErr != nil || n > maxBytes || hex.EncodeToString(h.Sum(nil)) != want {
		return errors.New("组件校验失败，未安装")
	}
	return os.Rename(f.Name(), path)
}
func download(ctx context.Context, path string) error {
	client := &http.Client{Timeout: 120 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 4 || r.URL.Scheme != "https" || r.URL.User != nil || !slices.Contains([]string{"github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com"}, r.URL.Hostname()) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, "GET", releaseURL, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("无法下载组件，请检查 GitHub 连接后重试")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength > maxBytes {
		return errors.New("组件下载未完成，请稍后重试")
	}
	if err = acceptFile(path, res.Body, checksum); err != nil {
		return errors.New("下载或校验未完成，请检查网络和磁盘空间后重试")
	}
	return nil
}

func (g *Gateway) Source() Source {
	g.mu.Lock()
	defer g.mu.Unlock()

	if g.child != nil {
		return Source{PortablePort: g.port}
	}
	return Detect()
}
func probe(ctx context.Context, src Source, e *Extension) {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	base := src.Base(ctx)
	if base == "" {
		return
	}
	get, closeClient := reader(ctx, base)
	defer closeClient()
	var hello struct{ Name string }
	if !get("/api/hello", &hello) || hello.Name != "magpie" {
		return
	}
	e.Online = true
	e.Base = strings.TrimSuffix(base, "magpie/")
	var catalog struct {
		Data []struct {
			ID        string
			Name      string `json:"display_name"`
			Context   int64  `json:"context_window"`
			Output    int64  `json:"max_output_tokens"`
			Tools     bool   `json:"tool_call"`
			Reasoning bool
		}
	}
	if !get("/v1/models", &catalog) {
		e.Message = "未能读取模型目录"
		return
	}
	e.Details = make(map[string]ModelInfo)
	for _, item := range catalog.Data {
		provider, model, ok := strings.Cut(item.ID, "/")
		if ok && model != "" && modelID.MatchString(item.ID) && !secretPattern.MatchString(provider) {
			e.Models = append(e.Models, item.ID)
			e.Details[item.ID] = ModelInfo{Name: label(item.Name, ""), Context: item.Context, Output: item.Output, Tools: item.Tools, Reasoning: item.Reasoning}
		}
	}
	sort.Strings(e.Models)
	e.Models = slices.Compact(e.Models)
}
func command(ctx context.Context, path, addr string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = filepath.Dir(path)
	cmd.Env = append(os.Environ(), "MAGPIE_ADDR="+addr)
	hideWindow(cmd)
	return cmd
}

// Only the CLI model field is requested. Reject diagnostics, paths, keys
// and extra lines instead of exposing command output to the workbench.
func modelField(out string, models []string) string {
	text := strings.TrimSpace(out)
	if strings.ContainsAny(text, "\r\n") {
		return ""
	}
	fields := strings.Fields(text)
	if len(fields) < 3 || !strings.EqualFold(fields[len(fields)-2], "model") {
		return ""
	}
	id := fields[len(fields)-1]
	if !modelID.MatchString(id) || strings.Contains(id, "@") || strings.Contains(id, ":/") || strings.Contains(id, "..") {
		return ""
	}
	if !slices.Contains(models, id) && slices.ContainsFunc(strings.Split(id, "/"), secretPattern.MatchString) {
		return ""
	}
	return id
}
func currentModel(ctx context.Context, path string, e Extension, agent string) string {
	if !e.CanApply || !Routable(agent) {
		return ""
	}
	u, err := url.Parse(e.Base)
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := command(ctx, path, u.Host, routeAgents[agent], "model").Output()
	if err != nil {
		return ""
	}
	return modelField(string(out), e.Models)
}
func (g *Gateway) launch(ctx context.Context, path string, port int) error {
	if port == 0 {
		port = 3425
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return errors.New("本机端口已占用，未启动第二个网关")
	}
	listener.Close()
	cmd := command(context.Background(), path, addr, "serve")
	g.mu.Lock()
	if g.closed || ctx.Err() != nil {
		g.mu.Unlock()
		return errors.New("已取消启动")
	}
	if err = cmd.Start(); err != nil {
		g.mu.Unlock()
		return errors.New("未能启动组件")
	}
	g.child = cmd
	g.port = port
	g.mu.Unlock()
	done := make(chan struct{})
	go func() {
		cmd.Wait()
		close(done)
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.child == cmd {
			g.child = nil
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for i := 0; i < 50; i++ {
		select {
		case <-done:
			return errors.New("组件已退出，请检查配置和端口")
		case <-ctx.Done():
			return errors.New("组件启动超时，请刷新连接状态")
		case <-time.After(180 * time.Millisecond):
		}
		var e Extension
		probe(ctx, Source{PortablePort: port}, &e)
		if e.Online {
			return nil
		}
	}
	return errors.New("组件尚未就绪，请刷新连接状态")
}
func (g *Gateway) Close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	if g.child != nil {
		_ = g.child.Process.Kill()
		g.child = nil
	}
}

func (g *Gateway) Manage(ctx context.Context, dir string, r Request) (Extension, error) {
	e := Extension{Version: Version}
	if !g.op.TryLock() {
		return e, errors.New("正在处理组件请求，请稍后刷新")
	}
	defer g.op.Unlock()
	g.mu.Lock()
	owned := g.child != nil
	closed := g.closed
	g.mu.Unlock()
	if closed {
		return e, errors.New("程序正在退出")
	}
	if r.Action == "stop" {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.child == nil {
			return e, errors.New("只能停止由 Orbit 启动的组件")
		}
		if err := g.child.Process.Kill(); err != nil {
			return e, errors.New("组件已经退出，请刷新")
		}
		g.child = nil
		return Extension{Message: "已停止组件"}, nil
	}
	src := g.Source()
	path := fileName(dir)
	installed := src.CLI == "" && validFile(path)
	probe(ctx, src, &e)
	if src.CLI != "" {
		e.Kind = "desktop"
		path = src.CLI
	} else if owned {
		e.Kind = "component"
		e.Owned = true
	} else if e.Online {
		e.Kind = "external"
	} else if installed {
		e.Kind = "component"
	} else {
		e.Kind = "missing"
		e.CanInstall = runtime.GOOS == "windows" && runtime.GOARCH == "amd64"
	}
	e.CanApply = e.Online && (src.CLI != "" || installed)
	switch r.Action {
	case "status":
		e.Agent = r.Agent
		e.Current = currentModel(ctx, path, e, r.Agent)
		return e, nil
	case "install", "start":
		if owned || src.CLI != "" || e.Online {
			return e, errors.New("已有网关或桌面版，请刷新并复用现有安装")
		}
		if r.Action == "install" && !e.CanInstall && !installed {
			return e, errors.New("当前平台不支持下载此组件")
		}
		if r.Action == "install" && e.CanInstall {
			if err := download(ctx, path); err != nil {
				return e, err
			}
		}
		if !installed && !validFile(path) {
			return e, errors.New("未检测到校验通过的组件")
		}
		if Detect().CLI != "" {
			return e, errors.New("已检测到桌面版，请重新检测")
		}
		if err := g.launch(ctx, path, src.PortablePort); err != nil {
			return e, err
		}
		return Extension{Message: "组件已启动"}, nil
	case "apply", "disconnect":
		if !e.CanApply || !Routable(r.Agent) || r.Confirm != r.Action+":"+r.Agent+":"+r.Model {
			return e, errors.New("请核对目标 Agent 和操作后重新确认")
		}
		if r.Base != e.Base || r.Previous != currentModel(ctx, path, e, r.Agent) {
			return e, errors.New("网关或当前模型已变化，请重新预览更改")
		}
		model := r.Model
		if r.Action == "disconnect" {
			model = "disconnect"
		} else if !slices.Contains(e.Models, model) {
			return e, errors.New("模型或路由组已不可用，请刷新目录")
		}
		u, _ := url.Parse(e.Base)
		ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		if err := command(ctx, path, u.Host, routeAgents[r.Agent], model).Run(); err != nil {
			return e, errors.New("Magpie 未确认更改，请检查 Agent 配置和模型兼容性")
		}
		current := currentModel(ctx, path, e, r.Agent)
		if r.Action == "apply" && current == r.Model {
			return Extension{Current: current, Message: "已核对模型设置。重新打开目标 Agent 后生效。"}, nil
		}
		if r.Action == "disconnect" && current != "" && current != r.Previous {
			return Extension{Current: current, Message: "已断开接管并重新读取模型设置。"}, nil
		}
		return Extension{Message: "命令已执行，未能确认切换结果，请在目标 Agent 中核对。"}, nil
	default:
		return e, errors.New("未知操作")
	}
}
