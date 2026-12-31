package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/instance"
	"orbit/internal/model"
	"orbit/internal/update"
	"orbit/internal/version"
)

func updateCommand(args []string) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	checkOnly := fs.Bool("check", false, "只检查是否有新版本")
	prerelease := fs.Bool("prerelease", false, "包含预发布版本")
	force := fs.Bool("force", false, "忽略待审批、进行中投递与运行中任务")
	noRestart := fs.Bool("no-restart", false, "升级后不重新启动 Orbit")
	restart := fs.Bool("restart", false, "内部：替换后重新启动 Orbit")
	finish := fs.Bool("finish", false, "内部：等待旧进程退出后完成替换")
	pid := fs.Int("pid", 0, "内部：等待退出的进程")
	staged := fs.String("staged", "", "内部：已校验的新程序路径")
	target := fs.String("target", "", "内部：要替换的 orbit.exe 路径")
	var restartArgs stringList
	fs.Var(&restartArgs, "restart-arg", "内部：重启参数")
	if err := fs.Parse(args); err != nil {
		fmt.Fprintln(os.Stderr, "update 参数无效:", err)
		return 2
	}
	if *finish {
		return finishUpdate(*pid, *target, *staged, *restart, restartArgs)
	}
	shouldRestart := !*noRestart

	exe, err := executablePath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "无法获取程序路径:", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	if *checkOnly {
		return printUpdateCheck(ctx, *prerelease)
	}
	return applyUpdate(ctx, exe, *prerelease, *force, shouldRestart)
}

func printUpdateCheck(ctx context.Context, prerelease bool) int {
	if info := probeExistingDaemon(); info != nil {
		res, err := daemonUpdateCheck(info, prerelease)
		if err == nil {
			printCheckResult(res)
			return 0
		}
	}
	client := &update.Client{UserAgent: "orbit/" + version.String()}
	res, err := client.Check(ctx, version.String(), prerelease)
	if err != nil {
		fmt.Fprintln(os.Stderr, "无法检查更新:", err)
		return 1
	}
	printCheckResult(checkView{
		Current:         res.Current,
		Latest:          res.Latest,
		UpdateAvailable: res.UpdateAvailable,
		Prerelease:      res.Prerelease,
		HTMLURL:         res.HTMLURL,
	})
	return 0
}

func applyUpdate(ctx context.Context, exe string, prerelease, force, restart bool) int {
	if os.Getenv("ORBIT_LAUNCHER") == "magpie" {
		fmt.Fprintln(os.Stderr, "请在 Magpie 中更新插件")
		return 1
	}
	lock, err := instance.AcquireUpdate(exe)
	if err != nil {
		fmt.Fprintln(os.Stderr, "无法获取更新锁:", err)
		return 1
	}
	defer lock.Release()
	info := probeExistingDaemon()
	act := currentActivity(info)
	if err := update.CheckSafe(act, force); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	client := &update.Client{UserAgent: "orbit/" + version.String()}
	prepared, err := update.Prepare(ctx, update.PrepareOptions{
		Current:    version.String(),
		ExePath:    exe,
		Force:      force,
		Prerelease: prerelease,
		Activity:   act,
		Client:     client,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "更新失败:", err)
		return 1
	}
	if prepared.Check == nil || !prepared.Check.UpdateAvailable {
		update.CleanupPrepared(prepared)
		fmt.Printf("已是最新版本: %s\n", version.String())
		return 0
	}
	// Work may have arrived during the download.
	now := probeExistingDaemon()
	if (now == nil) != (info == nil) || (now != nil && (now.PID != info.PID || now.Token != info.Token)) {
		update.CleanupPrepared(prepared)
		fmt.Fprintln(os.Stderr, "下载期间 Orbit 实例发生变化，请重试")
		return 1
	}
	if err := update.CheckSafe(currentActivity(info), force); err != nil {
		update.CleanupPrepared(prepared)
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("已下载并校验 %s，正在原地替换 %s\n", prepared.Check.Latest, exe)

	if info != nil {
		if err := requestDaemonShutdown(info); err != nil {
			update.CleanupPrepared(prepared)
			fmt.Fprintln(os.Stderr, "无法停止运行中的 Orbit:", err)
			return 1
		}
		if !update.WaitForPID(info.PID, 8*time.Second) {
			update.CleanupPrepared(prepared)
			fmt.Fprintln(os.Stderr, "Orbit 未在限时内退出，已取消替换")
			return 1
		}
	}

	backup, err := update.Commit(exe, prepared)
	if err != nil {
		update.CleanupPrepared(prepared)
		fmt.Fprintln(os.Stderr, "替换程序失败:", err)
		return 1
	}
	fmt.Printf("已将 orbit.exe 原地更新到 %s\n", prepared.Check.Latest)
	if restart {
		if err := update.Restart(exe, nil); err != nil {
			if rbErr := backup.Rollback(); rbErr != nil {
				fmt.Fprintf(os.Stderr, "重启失败: %v；回滚也失败: %v\n", err, rbErr)
				return 1
			}
			fmt.Fprintln(os.Stderr, "重启失败，已回滚到上一版本:", err)
			return 1
		}
		_ = update.CleanupOld(exe)
		fmt.Println("已重新启动 Orbit")
	}
	return 0
}

func finishUpdate(pid int, target, staged string, restart bool, restartArgs []string) int {
	if err := update.Finish(update.FinishOptions{
		PID:         pid,
		Target:      target,
		Staged:      staged,
		Restart:     restart,
		RestartArgs: restartArgs,
	}); err != nil {
		fmt.Fprintln(os.Stderr, "完成更新失败:", err)
		return 1
	}
	return 0
}

type checkView struct {
	Current         string   `json:"current"`
	Latest          string   `json:"latest"`
	UpdateAvailable bool     `json:"updateAvailable"`
	Prerelease      bool     `json:"prerelease"`
	HTMLURL         string   `json:"htmlUrl"`
	Blocked         bool     `json:"blocked"`
	Reasons         []string `json:"reasons"`
}

func printCheckResult(res checkView) {
	fmt.Printf("当前版本: %s\n", res.Current)
	if res.Latest != "" {
		fmt.Printf("最新版本: %s\n", res.Latest)
	}
	if res.UpdateAvailable {
		fmt.Println("发现可用更新")
	} else {
		fmt.Println("已是最新版本")
	}
	if res.HTMLURL != "" {
		fmt.Println(res.HTMLURL)
	}
	if res.Blocked {
		fmt.Printf("当前不能升级: %s\n", strings.Join(res.Reasons, "、"))
	}
}

func daemonUpdateCheck(info *model.DaemonInfo, prerelease bool) (checkView, error) {
	var view checkView
	url := info.URL + "/api/update"
	if prerelease {
		url += "?prerelease=1"
	}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return view, err
	}
	req.Header.Set("X-Orbit-Token", info.Token)
	client := daemonClient(20 * time.Second)
	resp, err := client.Do(req)
	if err != nil {
		return view, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return view, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&view); err != nil {
		return view, err
	}
	return view, nil
}

func currentActivity(info *model.DaemonInfo) update.Activity {
	if info != nil {
		if act, ok := daemonActivity(info); ok {
			return act
		}
	}
	return update.InspectDisk(config.StateFile(), config.TasksFile())
}

func daemonActivity(info *model.DaemonInfo) (update.Activity, bool) {
	var act update.Activity
	stateReq, err := http.NewRequest(http.MethodGet, info.URL+"/api/state", nil)
	if err != nil {
		return act, false
	}
	stateReq.Header.Set("X-Orbit-Token", info.Token)
	client := daemonClient(5 * time.Second)
	stateResp, err := client.Do(stateReq)
	if err != nil {
		return act, false
	}
	defer stateResp.Body.Close()
	if stateResp.StatusCode != http.StatusOK {
		return act, false
	}
	var snap model.Snapshot
	if json.NewDecoder(stateResp.Body).Decode(&snap) != nil {
		return act, false
	}
	act.PendingApprovals = len(snap.Approvals)
	for _, m := range snap.Messages {
		if m.Status == "queued" || m.Status == "delivering" {
			act.InFlightDeliveries++
		}
	}
	if disk := update.InspectDisk(config.StateFile(), ""); disk.InFlightDeliveries > act.InFlightDeliveries {
		act.InFlightDeliveries = disk.InFlightDeliveries
	}

	taskReq, err := http.NewRequest(http.MethodGet, info.URL+"/api/agent-tasks", nil)
	if err != nil {
		return act, true
	}
	taskReq.Header.Set("X-Orbit-Token", info.Token)
	taskResp, err := client.Do(taskReq)
	if err != nil {
		disk := update.InspectDisk("", config.TasksFile())
		act.ActiveTasks = disk.ActiveTasks
		return act, true
	}
	defer taskResp.Body.Close()
	if taskResp.StatusCode != http.StatusOK {
		disk := update.InspectDisk("", config.TasksFile())
		act.ActiveTasks = disk.ActiveTasks
		return act, true
	}
	var tasksPayload struct {
		Tasks []struct {
			State string `json:"state"`
		} `json:"tasks"`
	}
	if json.NewDecoder(taskResp.Body).Decode(&tasksPayload) != nil {
		disk := update.InspectDisk("", config.TasksFile())
		act.ActiveTasks = disk.ActiveTasks
		return act, true
	}
	for _, task := range tasksPayload.Tasks {
		if task.State == "queued" || task.State == "running" {
			act.ActiveTasks++
		}
	}
	return act, true
}

func requestDaemonShutdown(info *model.DaemonInfo) error {
	req, err := http.NewRequest(http.MethodPost, info.URL+"/api/shutdown", nil)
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
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, " ") }
func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}
