package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"orbit/internal/acp"
	"orbit/internal/autostart"
	"orbit/internal/config"
	"orbit/internal/hookcmd"
	"orbit/internal/hooks"
	"orbit/internal/hud"
	"orbit/internal/instance"
	"orbit/internal/mcp"
	"orbit/internal/mcpconfig"
	"orbit/internal/model"
	"orbit/internal/server"
	"orbit/internal/store"
	"orbit/internal/tray"
	"orbit/internal/uninstall"
	"orbit/internal/update"
	"orbit/internal/version"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		return serve(nil)
	}
	switch args[0] {
	case "__codex-thread":
		return runThreadChild(args[1:])
	case "__panel":
		return runPanelChild()
	case "serve":
		return serve(args[1:])
	case "hook":
		return hookCommand(args[1:])
	case "mcp", "--mcp":
		return mcpCommand(args[1:])
	case "install":
		return installCommand(args[1:], false)
	case "uninstall":
		return uninstallCommand(args[1:])
	case "status":
		return statusCommand()
	case "autostart":
		return autostartCommand(args[1:])
	case "update":
		return updateCommand(args[1:])
	case "version", "--version", "-v":
		fmt.Println("orbit " + version.String())
		return 0
	case "help", "--help", "-h":
		usage()
		return 0
	default:
		fmt.Fprintf(os.Stderr, "未知命令: %s\n\n", args[0])
		usage()
		return 2
	}
}

func usage() {
	fmt.Println(`Orbit - 本地 Agent 会话、审批与回复面板（含悬浮灵动岛 HUD）

用法:
  orbit [serve] [--no-hud] [--no-tray] [--no-browser] [--port N]
  orbit hook --agent <claude|codex|zcode|minimax-code|deepseek|gemini|cursor|opencode|copilot|qwen>
  orbit mcp [--client=<agent>]
  orbit install [--agent <agent>]
  orbit uninstall [--agent <agent>] [--full] [--keep-data]
  orbit autostart [status|enable|disable]
  orbit status
  orbit update [--check] [--prerelease] [--force] [--no-restart]
  orbit version

uninstall --full 会停止运行中的 Orbit、移除全部 Agent 的 hooks 与 MCP 配置、
删除数据目录，并在退出后删除 orbit.exe 自身（加 --keep-data 可保留数据目录）。
autostart 管理当前用户登录后是否自动启动 Orbit（Windows HKCU Run）。`)
}

func mcpCommand(args []string) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	client := fs.String("client", "", "agent client id")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, "mcp 参数无效:", err)
		return 2
	}
	return mcp.Run(mcp.Options{Client: strings.TrimSpace(*client), Version: version.String()})
}

func hookCommand(args []string) int {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	agent := fs.String("agent", "", "agent id")
	if err := fs.Parse(args); err != nil {
		fmt.Print("{}")
		return 0
	}
	agentID := strings.TrimSpace(*agent)
	if agentID == "" {
		fmt.Print("{}")
		return 0
	}
	return hookcmd.Run(agentID)
}

func executablePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

func installCommand(args []string, uninstall bool) int {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	agent := fs.String("agent", "", "agent id")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	exe, err := executablePath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "无法获取程序路径:", err)
		return 1
	}
	var targets []string
	if v := strings.TrimSpace(*agent); v != "" {
		targets = []string{v}
	} else if uninstall {
		targets = hooks.ManagedAgents()
	} else {
		targets = hooks.SupportedAgents
	}
	failed := 0
	for _, a := range targets {
		name := hooks.DisplayName(a)
		agentOK := true
		if uninstall {
			path, err := hooks.Uninstall(a)
			if err != nil {
				fmt.Fprintf(os.Stderr, "✗ %s: %v\n", name, err)
				failed++
				agentOK = false
			} else {
				fmt.Printf("✓ %s: 已移除 hooks (%s)\n", name, path)
			}
			if mcpconfig.Supported(a) {
				mpath, removed, merr := mcpconfig.Uninstall(a, exe)
				if merr != nil {
					fmt.Fprintf(os.Stderr, "✗ %s MCP: %v\n", name, merr)
					failed++
					agentOK = false
				} else if removed {
					fmt.Printf("✓ %s: 已移除 MCP 配置 (%s)\n", name, mpath)
				} else {
					fmt.Printf("· %s: 未发现 Orbit MCP 配置 (%s)\n", name, mpath)
				}
			}
			if agentOK {
				if hint := hooks.UninstallHint(a); hint != "" {
					fmt.Printf("  提示：%s\n", hint)
				}
			}
			continue
		}
		path, err := hooks.Install(a, exe)
		if err != nil {
			fmt.Fprintf(os.Stderr, "✗ %s: %v\n", name, err)
			failed++
			agentOK = false
		} else {
			fmt.Printf("✓ %s: hooks 已安装 (%s)\n", name, path)
		}
		if mcpconfig.Supported(a) {
			mpath, merr := mcpconfig.Install(a, exe)
			if merr != nil {
				fmt.Fprintf(os.Stderr, "✗ %s MCP: %v\n", name, merr)
				failed++
				agentOK = false
			} else {
				fmt.Printf("✓ %s: 跨 Agent MCP 已安装 (%s)\n", name, mpath)
			}
		}
		if agentOK {
			if hint := hooks.InstallHint(a); hint != "" {
				fmt.Printf("  提示：%s\n", hint)
			}
		}
	}
	if failed > 0 {
		return 1
	}
	if uninstall && strings.TrimSpace(*agent) == "" {
		fmt.Println("提示：如需一并停止运行中的 Orbit、删除数据目录与 orbit.exe，请使用 orbit-uninstall.exe 或 orbit.exe uninstall --full。")
	}
	return 0
}

func uninstallCommand(args []string) int {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	agent := fs.String("agent", "", "agent id")
	full := fs.Bool("full", false, "停止服务并移除 Agent 接入、数据目录与程序自身")
	keepData := fs.Bool("keep-data", false, "与 --full 一起使用：保留本地数据目录")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !*full {
		if *keepData {
			fmt.Fprintln(os.Stderr, "--keep-data 只能与 --full 一起使用")
			return 2
		}
		return installCommand(args, true)
	}
	if strings.TrimSpace(*agent) != "" {
		fmt.Fprintln(os.Stderr, "--full 不能与 --agent 一起使用")
		return 2
	}
	exe, err := executablePath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "无法获取程序路径:", err)
		return 1
	}
	fmt.Println("正在卸载 Orbit…")
	res := uninstall.Run(uninstall.Options{
		ExePath:   exe,
		KeepData:  *keepData,
		DeleteExe: true,
		Log:       func(line string) { fmt.Println(line) },
	})
	if res.Failed > 0 {
		fmt.Printf("卸载未完成（%d 项失败），请查看上面的提示。\n", res.Failed)
		return 1
	}
	fmt.Println("卸载完成；请重启已接入的客户端使卸载生效。手动桥接示例需自行撤回。")
	return 0
}

func autostartCommand(args []string) int {
	action := "status"
	if len(args) > 0 {
		action = strings.ToLower(strings.TrimSpace(args[0]))
	}
	switch action {
	case "status", "":
		st, err := autostart.Get()
		if err != nil {
			fmt.Fprintln(os.Stderr, "读取开机自动启动失败:", err)
			return 1
		}
		data, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println(string(data))
		return 0
	case "enable", "on":
		exe, err := executablePath()
		if err != nil {
			fmt.Fprintln(os.Stderr, "无法获取程序路径:", err)
			return 1
		}
		if err := autostart.Enable(exe); err != nil {
			if errors.Is(err, autostart.ErrShortcut) {
				fmt.Println(err)
				return 0
			}
			fmt.Fprintln(os.Stderr, "启用开机自动启动失败:", err)
			return 1
		}
		fmt.Println("已启用开机自动启动")
		return 0
	case "disable", "off":
		if err := autostart.Disable(); err != nil {
			fmt.Fprintln(os.Stderr, "关闭开机自动启动失败:", err)
			return 1
		}
		fmt.Println("已关闭开机自动启动")
		return 0
	default:
		fmt.Fprintf(os.Stderr, "未知 autostart 操作: %s\n", action)
		fmt.Fprintln(os.Stderr, "用法: orbit autostart [status|enable|disable]")
		return 2
	}
}

func statusCommand() int {
	exe, _ := executablePath()
	list := hooks.AllStatus(exe)
	for i := range list {
		mcpconfig.ApplyStatus(&list[i], exe)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println(string(data))
	return 0
}

func daemonClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func probeExistingDaemon() *model.DaemonInfo {
	info, err := config.ReadDaemonInfo()
	if err != nil || info.Port < 1 || info.Port > 65535 || info.PID < 1 ||
		info.URL != fmt.Sprintf("http://127.0.0.1:%d", info.Port) {
		return nil
	}
	client := daemonClient(700 * time.Millisecond)
	resp, err := client.Get(info.URL + "/api/health")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var health struct {
		OK  bool `json:"ok"`
		PID int  `json:"pid"`
	}
	if json.NewDecoder(resp.Body).Decode(&health) != nil || !health.OK || health.PID != info.PID {
		return nil
	}
	return &info
}

func serve(args []string) int {
	hud.EnableDPIAwareness()
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	noHUD := fs.Bool("no-hud", false, "不显示悬浮灵动岛 HUD")
	noTray := fs.Bool("no-tray", false, "不显示托盘图标")
	noBrowser := fs.Bool("no-browser", false, "启动时不打开面板窗口")
	port := fs.Int("port", 0, "监听端口（默认随机）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if os.Getenv("ORBIT_NO_HUD") == "1" {
		*noHUD = true
	}
	if os.Getenv("ORBIT_NO_TRAY") == "1" {
		*noTray = true
	}
	if os.Getenv("ORBIT_NO_BROWSER") == "1" {
		*noBrowser = true
	}
	if _, err := config.EnsureDataDir(); err != nil {
		fmt.Fprintln(os.Stderr, "无法创建数据目录:", err)
		return 1
	}
	unlock, err := lockStartup()
	if err != nil {
		fmt.Fprintln(os.Stderr, "无法取得启动锁:", err)
		return 1
	}
	defer func() {
		if unlock != nil {
			unlock()
		}
	}()
	// Serialize with RC9 launchers until daemon.json has been published.
	// The named mutex also covers installed releases using the upstream lock.
	lock, lockErr := instance.AcquireDaemon()
	if errors.Is(lockErr, instance.ErrAlreadyRunning) {
		if existing := waitForExistingDaemon(5 * time.Second); existing != nil {
			return reuseExistingDaemon(existing, *noBrowser)
		}
		fmt.Fprintln(os.Stderr, "Orbit 已在运行，但本地服务尚未就绪")
		return 1
	}
	if lockErr != nil {
		fmt.Fprintln(os.Stderr, "无法获取单实例锁:", lockErr)
		return 1
	}
	defer lock.Release()
	if existing := probeExistingDaemon(); existing != nil {
		return reuseExistingDaemon(existing, *noBrowser)
	}
	// An older preview holds only daemon.lock. A failed health probe
	// must not allow a second writer while that process is still alive.
	release, err := lockDaemon()
	if err != nil {
		if existing := probeExistingDaemon(); existing != nil {
			return reuseExistingDaemon(existing, *noBrowser)
		}
		fmt.Fprintln(os.Stderr, "无法取得实例锁，请检查已有 Orbit 是否仍在运行:", err)
		return 1
	}
	defer release()
	exe, err := executablePath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "无法获取程序路径:", err)
		return 1
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		fmt.Fprintln(os.Stderr, "监听失败:", err)
		return 1
	}
	actualPort := listener.Addr().(*net.TCPAddr).Port
	token := config.Token()
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", actualPort)
	panelURL := baseURL + "/?token=" + token

	st := store.New(config.StateFile())
	if n := st.PruneInactiveSessions(time.Now().UnixMilli(), store.SessionRetentionMs); n > 0 {
		fmt.Printf("已清理 %d 个超过 30 天的非活跃会话\n", n)
	}
	acpMgr := acp.NewManager(st)
	acpMgr.SetMCPExe(exe)
	acpMgr.SetVersion(version.String())
	handler := server.New(st, token, exe, version.String(), acpMgr)
	if runtime.GOOS == "windows" {
		handler.OpenURL = func(uri string) error { return launchThreadChild(exe, uri) }
	}
	defer handler.Gateway.Close()
	handler.RestartArgs = append([]string{"serve"}, args...)
	panelHost = &panelSupervisor{exe: exe}
	handler.OpenPanel = func() { go openPanel(panelURL) }
	hudControl := hud.NewController()
	if !*noHUD {
		handler.Desktop = server.DesktopHandler(hudControl)
	}
	httpSrv := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second}

	info := model.DaemonInfo{
		PID:       os.Getpid(),
		Port:      actualPort,
		Token:     token,
		URL:       baseURL,
		StartedAt: time.Now().UnixMilli(),
	}
	if err := config.WriteDaemonInfo(info); err != nil {
		fmt.Fprintln(os.Stderr, "写入 daemon.json 失败:", err)
		_ = listener.Close()
		// The plugin has no stderr stream. Identify descriptor publication
		// failures without exposing the local path or descriptor contents.
		return 73
	}

	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()
	ctx, cancel := context.WithCancel(signalCtx)
	defer cancel()
	handler.Shutdown = cancel
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpSrv.Serve(listener) }()
	go handler.WatchCodexCompletions(ctx)
	go handler.WatchProjects(ctx)
	go handler.WatchJudgments(ctx)
	// Hooks, MCP and panel workers must never clear an in-progress update.
	// Only a successfully published daemon may clean an old sidecar.
	if cleanup, err := instance.AcquireUpdate(exe); err == nil {
		_ = update.CleanupOld(exe)
		cleanup.Release()
	}
	unlock()
	unlock = nil

	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				st.PruneInactiveSessions(time.Now().UnixMilli(), store.SessionRetentionMs)
			}
		}
	}()

	fmt.Printf("Orbit 面板: %s\n", panelURL)
	fmt.Printf("数据目录: %s\n", config.DataDir())

	hudDone := make(chan struct{})
	hudStarted := false
	if !*noHUD {
		hudStarted = true
		// Keep the agent-app title cache warm off the HUD thread; the HUD
		// snapshot callback only reads the cached maps.
		go func() {
			handler.RefreshTitles()
			ticker := time.NewTicker(server.TitleRefreshInterval)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					handler.RefreshTitles()
				}
			}
		}()
		updates, unsubscribe := st.Subscribe()
		hudOpts := hud.Options{
			Changes: updates,
			Usage:   handler.Glance.Read,
			Control: hudControl,
			Snapshot: func() model.Snapshot {
				return handler.HudSnapshot()
			},
			Resolve: func(id, decision string) error {
				_, err := st.ResolveApproval(id, decision, "")
				return err
			},
			OpenPanel: func() { go openPanel(panelURL) },
			OpenView:  handler.ShowView,
			OpenSession: func(key string) error {
				res, found := handler.OpenSession(key)
				if !found {
					return errors.New("会话不存在")
				}
				if res.OK {
					return nil
				}
				if res.Reason != "" {
					return errors.New(res.Reason)
				}
				return errors.New("无法跳转")
			},
			OpenAgent: func(agent string) error {
				if handler.FocusApp == nil {
					return errors.New("当前环境不支持窗口前置")
				}
				res := handler.FocusApp(agent)
				if res.OK {
					return nil
				}
				if res.Reason != "" {
					return errors.New(res.Reason)
				}
				return errors.New("未能前置应用窗口")
			},
			OnQuit:     cancel,
			ConfigPath: filepath.Join(config.DataDir(), "hud.json"),
		}
		go func() {
			defer close(hudDone)
			defer unsubscribe()
			if err := hud.Run(hudOpts); err != nil {
				fmt.Fprintln(os.Stderr, "悬浮 HUD 不可用，继续在后台运行:", err)
			}
		}()
	}

	trayDone := make(chan struct{})
	trayStarted := false
	if !*noTray {
		trayStarted = true
		go handler.WatchReminders(ctx, tray.Remind)
		go func() {
			defer close(trayDone)
			var restore func()
			if !*noHUD {
				restore = hudControl.Restore
			}
			runErr := tray.Run(tray.Options{
				Tooltip:   "Orbit · 点击打开面板",
				OnOpen:    func() { go openPanel(panelURL) },
				OnExit:    cancel,
				OnRestore: restore,
				RestoreLabel: func() string {
					dock := hud.LoadDock(filepath.Join(config.DataDir(), "hud.json"))
					switch {
					case dock.Hidden && dock.Through:
						return "显示胶囊并恢复点击"
					case dock.Hidden:
						return "显示胶囊"
					case dock.Through:
						return "恢复点击胶囊"
					}
					return ""
				},
			})
			if runErr != nil {
				fmt.Fprintln(os.Stderr, "托盘不可用，继续在后台运行:", runErr)
			}
		}()
	}
	if !*noBrowser {
		go openPanel(panelURL)
	}

	select {
	case <-ctx.Done():
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			fmt.Fprintln(os.Stderr, "服务异常退出:", err)
		}
		cancel()
	}

	if panelHost != nil {
		panelHost.Close()
	}
	if trayStarted {
		tray.Quit()
	}
	if hudStarted {
		hud.Quit()
	}
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer shutdownCancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	_ = httpSrv.Close()
	handler.StopTasks()
	acpMgr.Stop()
	if trayStarted {
		select {
		case <-trayDone:
		case <-time.After(500 * time.Millisecond):
		}
	}
	if hudStarted {
		select {
		case <-hudDone:
		case <-time.After(700 * time.Millisecond):
		}
	}
	config.RemoveDaemonInfo(actualPort)
	return 0
}

func reuseExistingDaemon(existing *model.DaemonInfo, noBrowser bool) int {
	panelURL := existing.URL + "/?token=" + existing.Token
	fmt.Printf("Orbit 已在运行: %s (PID %d)\n", existing.URL, existing.PID)
	if !noBrowser {
		if err := requestPanelOpen(existing); err != nil {
			// Older daemons have no panel endpoint; keep the previous
			// external-window fallback so this short-lived process does
			// not own the window.
			if err := startPanel(panelURL); err != nil {
				_ = startBrowser(panelURL)
			}
		}
	}
	return 0
}

func waitForExistingDaemon(timeout time.Duration) *model.DaemonInfo {
	deadline := time.Now().Add(timeout)
	for {
		if existing := probeExistingDaemon(); existing != nil {
			return existing
		}
		if time.Now().After(deadline) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
}

var panelHost *panelSupervisor

// requestPanelOpen asks the already-running daemon to show or focus its
// WebView2 panel window.
func requestPanelOpen(info *model.DaemonInfo) error {
	if info == nil || info.URL == "" {
		return errors.New("daemon 地址为空")
	}
	req, err := http.NewRequest(http.MethodPost, info.URL+"/api/panel/open", nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Orbit-Token", info.Token)
	client := daemonClient(2 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("打开面板失败: HTTP %d", resp.StatusCode)
	}
	return nil
}

// openPanel shows the web panel in the isolated WebView2 window; if the
// runtime or platform is unavailable it falls back to the Edge app window and
// then to the default browser.
func openPanel(rawURL string) {
	engine := strings.ToLower(strings.TrimSpace(os.Getenv("ORBIT_PANEL_ENGINE")))
	if (engine == "" || engine == "webview2") && panelHost != nil {
		if err := panelHost.Open(); err == nil {
			return
		}
	}
	if engine != "browser" {
		if err := startPanel(rawURL); err == nil {
			return
		}
	}
	if err := startBrowser(rawURL); err != nil {
		fmt.Fprintln(os.Stderr, "无法自动打开面板，请手动访问:", rawURL)
	}
}

func startDetached(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return cmd.Process.Release()
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func startBrowser(rawURL string) error {
	switch runtime.GOOS {
	case "windows":
		return startDetached(exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL))
	case "darwin":
		return startDetached(exec.Command("open", rawURL))
	default:
		return startDetached(exec.Command("xdg-open", rawURL))
	}
}
