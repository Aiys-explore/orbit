// Package uninstall implements Orbit's full uninstall flow: stop a running
// daemon, remove Agent hook and MCP entries, delete the data directory and
// schedule removal of the Orbit executables after this process exits.
package uninstall

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"orbit/internal/autostart"
	"orbit/internal/config"
	"orbit/internal/hooks"
	"orbit/internal/mcpconfig"
	"orbit/internal/model"
)

var errShutdownUnsupported = errors.New("运行中的 Orbit 不支持远程退出")

// Unit tests replace process enumeration and deferred deletion.
var (
	scheduleSelfDelete = scheduleSelfDeleteImpl
	terminateLeftovers = terminatePathProcesses
)

// Options controls Run.
type Options struct {
	// ExePath is the Orbit executable whose Agent entries are removed and
	// whose leftover processes are ended before deletion. It may be empty
	// when the uninstaller is not next to orbit.exe; MCP entries whose
	// command is named orbit.exe are still matched by mcpconfig.
	ExePath string
	// SelfPath is scheduled for deletion together with ExePath when
	// DeleteExe is set (the standalone uninstaller's own path).
	SelfPath string
	// KeepData leaves the data directory untouched.
	KeepData bool
	// DeleteExe schedules ExePath and SelfPath for deletion after this
	// process exits.
	DeleteExe bool
	// Log receives human-readable progress lines.
	Log func(string)
	// WaitDelay bounds how long Run waits for a running daemon to exit after
	// the shutdown request. Defaults to 7 seconds.
	WaitDelay time.Duration
}

// Result summarizes what Run did.
type Result struct {
	Stopped         bool
	StopNote        string
	AgentsFailed    int
	DataDir         string
	DataRemoved     bool
	DataSkipped     bool
	DeleteScheduled []string
	Failed          int
}

// Run performs the full uninstall. It never panics; every step reports its
// outcome through Log and the returned Result.
func Run(opts Options) Result {
	log := opts.Log
	if log == nil {
		log = func(string) {}
	}
	waitDelay := opts.WaitDelay
	if waitDelay <= 0 {
		waitDelay = 7 * time.Second
	}
	res := Result{DataDir: config.DataDir()}

	stopped, note := stopDaemon(opts.ExePath, waitDelay, log)
	res.Stopped = stopped
	res.StopNote = note
	stopFailed := note == "stop-failed"
	if stopFailed {
		res.Failed++
	}

	if !stopFailed && opts.DeleteExe && opts.ExePath != "" {
		terminateLeftovers(opts.ExePath, log)
	}

	res.AgentsFailed = removeAgents(opts.ExePath, log)
	res.Failed += res.AgentsFailed
	if err := removeAutostart(opts.ExePath, autostart.RemoveFor, log); err != nil {
		res.Failed++
	}

	switch {
	case opts.KeepData:
		res.DataSkipped = true
		log("· 保留数据目录: " + res.DataDir)
	case stopFailed:
		log("✗ 未删除数据目录（Orbit 仍在运行）: " + res.DataDir)
		res.Failed++
	default:
		removed, ok := removeDataDir(res.DataDir, log)
		res.DataRemoved = removed
		if !ok {
			res.Failed++
		}
	}

	if opts.DeleteExe {
		if stopFailed {
			log("✗ 未删除程序文件（Orbit 仍在运行）")
			res.Failed++
		} else {
			res.DeleteScheduled = scheduleDeleteFiles(opts.ExePath, opts.SelfPath, log)
		}
	}
	return res
}

// stopDaemon asks the daemon recorded in daemon.json to exit, falling back to
// ending the process when the running build has no shutdown route.
func stopDaemon(exePath string, waitDelay time.Duration, log func(string)) (stopped bool, note string) {
	info, err := config.ReadDaemonInfo()
	if err != nil {
		if _, statErr := os.Stat(config.DaemonFile()); statErr == nil {
			_ = os.Remove(config.DaemonFile())
			log("· 未发现运行中的 Orbit（已清理残留 daemon.json）")
		} else {
			log("· 未发现运行中的 Orbit")
		}
		return false, "not-running"
	}
	pid, healthy := probeDaemon(info.URL)
	if !healthy {
		_ = os.Remove(config.DaemonFile())
		log("· Orbit 未在运行（已清理残留 daemon.json）")
		return false, "not-running"
	}
	if pid <= 0 {
		pid = info.PID
	}
	log(fmt.Sprintf("· 发现运行中的 Orbit (PID %d)，正在停止…", pid))

	shutErr := requestShutdown(info)
	if shutErr != nil {
		if errors.Is(shutErr, errShutdownUnsupported) {
			log("  · 运行中的 Orbit 版本不支持远程退出，改为结束进程")
		} else {
			log("  · 请求退出失败: " + shutErr.Error())
		}
	} else if waitProcessExit(pid, waitDelay) {
		config.RemoveDaemonInfo(info.Port)
		log("✓ 已停止运行中的 Orbit")
		return true, "stopped"
	} else {
		log("  · Orbit 未在限时内退出，改为结束进程")
	}

	image, ierr := processImagePath(pid)
	allowed := ierr == nil && isOrbitImage(image)
	if !allowed && ierr == nil && exePath != "" {
		allowed = samePath(image, exePath)
	}
	if allowed {
		if terr := terminatePID(pid); terr == nil {
			waitProcessExit(pid, 3*time.Second)
			config.RemoveDaemonInfo(info.Port)
			log("✓ 已停止运行中的 Orbit（结束进程）")
			return true, "killed"
		}
	}
	log("✗ 无法停止运行中的 Orbit，请先在托盘图标右键退出后重试")
	return false, "stop-failed"
}

func probeDaemon(baseURL string) (int, bool) {
	if strings.TrimSpace(baseURL) == "" {
		return 0, false
	}
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get(baseURL + "/api/health")
	if err != nil {
		return 0, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, false
	}
	var health struct {
		OK  bool `json:"ok"`
		PID int  `json:"pid"`
	}
	if json.NewDecoder(resp.Body).Decode(&health) != nil || !health.OK {
		return 0, false
	}
	return health.PID, true
}

func requestShutdown(info model.DaemonInfo) error {
	req, err := http.NewRequest(http.MethodPost, info.URL+"/api/shutdown", nil)
	if err != nil {
		return err
	}
	if info.Token != "" {
		req.Header.Set("X-Orbit-Token", info.Token)
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	switch resp.StatusCode {
	case http.StatusOK:
		return nil
	case http.StatusNotFound:
		return errShutdownUnsupported
	case http.StatusUnauthorized:
		return errors.New("访问令牌无效")
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
}

func waitProcessExit(pid int, timeout time.Duration) bool {
	if pid <= 0 {
		return true
	}
	deadline := time.Now().Add(timeout)
	for {
		if !processAlive(pid) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(120 * time.Millisecond)
	}
}

func isOrbitImage(path string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(path)))
	return base == "orbit.exe" || base == "orbit"
}

func samePath(a, b string) bool {
	ca, cb := strings.TrimSpace(a), strings.TrimSpace(b)
	if ca == "" || cb == "" {
		return false
	}
	if abs, err := filepath.Abs(ca); err == nil {
		ca = abs
	}
	if abs, err := filepath.Abs(cb); err == nil {
		cb = abs
	}
	return strings.EqualFold(filepath.Clean(ca), filepath.Clean(cb))
}

// Never substitute the uninstaller's executable for a missing target.
// The removal operation checks ownership on the same path it reports.
func removeAutostart(exe string, remove func(string) (autostart.Status, error), log func(string)) error {
	if strings.TrimSpace(exe) == "" {
		log("· 未指定 Orbit 程序路径，保留开机启动设置")
		return nil
	}
	if os.Getenv("ORBIT_DATA_DIR") != "" {
		log("· 使用独立数据目录，跳过系统开机启动设置")
		return nil
	}
	st, err := remove(exe)
	if err != nil {
		if errors.Is(err, autostart.ErrOtherRegistration) {
			log("· 已保留无法确认归属的 Run 启动项")
			return nil
		}
		log("✗ 清理本版本的 Run 启动项失败: " + err.Error())
		return err
	}
	if !st.Supported {
		return nil
	}
	switch {
	case st.Owned:
		log("✓ 已移除本版本的 Run 启动项")
	case st.Command != "":
		log("· 已保留其他版本或自定义的 Run 启动项")
	case !st.Shortcut:
		log("· 未发现开机启动项")
	}
	if st.Shortcut {
		log("· 已保留启动文件夹中的 Orbit.lnk，请自行核对快捷方式目标")
	}
	return nil
}

func removeAgents(exe string, log func(string)) int {
	failed := 0
	agents := append([]string(nil), hooks.SupportedAgents...)
	for _, id := range hooks.ExtendedAgents {
		if hooks.ConfigPath(id) != "" {
			agents = append(agents, id)
		}
	}
	for _, agent := range agents {
		name := hooks.DisplayName(agent)
		agentOK := true
		path, err := hooks.Uninstall(agent)
		if err != nil {
			log(fmt.Sprintf("✗ %s: 移除 hooks 失败: %v", name, err))
			failed++
			agentOK = false
		} else {
			log(fmt.Sprintf("✓ %s: 已移除 hooks (%s)", name, path))
		}
		if mcpconfig.Supported(agent) {
			mpath, removed, merr := mcpconfig.Uninstall(agent, exe)
			if merr != nil {
				log(fmt.Sprintf("✗ %s: 移除 MCP 配置失败: %v", name, merr))
				failed++
				agentOK = false
			} else if removed {
				log(fmt.Sprintf("✓ %s: 已移除 MCP 配置 (%s)", name, mpath))
			} else {
				log(fmt.Sprintf("· %s: 未发现 Orbit MCP 配置 (%s)", name, mpath))
			}
		}
		if agentOK {
			if hint := hooks.UninstallHint(agent); hint != "" {
				log("  提示：" + hint)
			}
		}
	}
	return failed
}

func removeDataDir(dir string, log func(string)) (removed bool, ok bool) {
	if st, err := os.Stat(dir); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			log("· 数据目录不存在: " + dir)
			return false, true
		}
		log("✗ 无法读取数据目录: " + dir + "（" + err.Error() + "）")
		return false, false
	} else if !st.IsDir() {
		log("✗ 数据目录路径不是文件夹: " + dir)
		return false, false
	}
	closeEdgePanels(dir, log)
	var lastErr error
	deadline := time.Now().Add(8 * time.Second)
	for {
		if err := os.RemoveAll(dir); err == nil {
			if _, statErr := os.Stat(dir); errors.Is(statErr, os.ErrNotExist) {
				log("✓ 已删除数据目录: " + dir)
				return true, true
			}
		} else {
			lastErr = err
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	detail := "文件仍被占用"
	if lastErr != nil {
		detail = lastErr.Error()
	}
	log("✗ 无法完整删除数据目录: " + dir + "（" + detail + "）；请关闭占用程序后手动删除")
	return false, false
}

// scheduleDeleteFiles schedules the existing executables for deletion after
// this process exits.
func scheduleDeleteFiles(exePath, selfPath string, log func(string)) []string {
	var files []string
	seen := map[string]bool{}
	for _, p := range []string{exePath, selfPath} {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			abs = p
		}
		abs = filepath.Clean(abs)
		key := strings.ToLower(abs)
		if seen[key] {
			continue
		}
		st, err := os.Stat(abs)
		if err != nil || st.IsDir() {
			continue
		}
		seen[key] = true
		files = append(files, abs)
	}
	if len(files) == 0 {
		log("· 未发现需要删除的程序文件")
		return nil
	}
	if err := scheduleSelfDelete(files); err != nil {
		log("✗ 无法安排删除程序文件: " + err.Error() + "；请手动删除: " + strings.Join(files, "、"))
		return nil
	}
	for _, f := range files {
		log("✓ 退出后将自动删除: " + f)
	}
	return files
}
