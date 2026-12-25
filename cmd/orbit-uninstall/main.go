// Command orbit-uninstall is the one-click uninstaller for Orbit. Double-click
// it to confirm in a dialog, or run with --yes / --keep-data for unattended
// use.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"orbit/internal/config"
	"orbit/internal/uninstall"
	"orbit/internal/version"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("orbit-uninstall", flag.ContinueOnError)
	fs.SetOutput(os.Stdout)
	yes := fs.Bool("yes", false, "不弹出确认对话框，直接执行完整卸载")
	keepData := fs.Bool("keep-data", false, "保留本地数据目录（仅移除 Agent 接入、程序与卸载工具）")
	showVersion := fs.Bool("version", false, "显示版本")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Println("orbit-uninstall " + version.String())
		return 0
	}

	self, err := executablePath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "无法获取程序路径:", err)
		return 1
	}
	target := ""
	sibling := filepath.Join(filepath.Dir(self), "orbit.exe")
	if st, statErr := os.Stat(sibling); statErr == nil && !st.IsDir() {
		target = sibling
	}

	interactive := !*yes && !*keepData
	if interactive {
		choice := messageBox("卸载 Orbit", confirmText(config.DataDir()), mbYesNoCancel|mbIconWarning|mbDefaultButton3|mbSetForeground)
		switch choice {
		case idYes:
			*keepData = false
		case idNo:
			*keepData = true
		default:
			return 0
		}
	}

	var lines []string
	log := func(line string) {
		fmt.Println(line)
		lines = append(lines, line)
	}
	fmt.Println("正在卸载 Orbit…")
	if target == "" {
		log("· 同目录未找到 orbit.exe，仅移除 Agent 接入、本地数据与卸载工具")
	}
	res := uninstall.Run(uninstall.Options{
		ExePath:   target,
		SelfPath:  self,
		KeepData:  *keepData,
		DeleteExe: true,
		Log:       log,
	})
	summary := resultText(res, lines)
	if interactive {
		flags := uintptr(mbOK | mbIconInformation | mbSetForeground)
		if res.Failed > 0 {
			flags = mbOK | mbIconWarning | mbSetForeground
		}
		messageBox("卸载 Orbit", summary, flags)
	} else {
		fmt.Println()
		fmt.Println(summary)
	}
	if res.Failed > 0 {
		return 1
	}
	return 0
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

func confirmText(dataDir string) string {
	return "确定要卸载 Orbit 吗？\n\n" +
		"将执行：\n" +
		"• 停止正在运行的 Orbit（状态胶囊、托盘、面板与服务）\n" +
		"• 移除 Claude Code / Codex / ZCode / MiniMax Code / DeepSeek Harness 的 hooks 与 MCP 配置\n" +
		"• 删除数据目录：" + dataDir + "\n" +
		"• 删除同目录的 orbit.exe（如存在）与本卸载工具\n\n" +
		"「是」：全部卸载（包含本地数据）\n" +
		"「否」：保留本地数据，仅移除程序与 Agent 接入\n" +
		"「取消」：不卸载"
}

func resultText(res uninstall.Result, lines []string) string {
	var b strings.Builder
	if res.Failed == 0 {
		b.WriteString("Orbit 卸载完成。\n\n")
	} else {
		fmt.Fprintf(&b, "Orbit 卸载未全部完成（%d 项失败），请查看下面的提示：\n\n", res.Failed)
	}
	b.WriteString(strings.Join(lines, "\n"))
	b.WriteString("\n\n请重启 Claude Code / Codex / ZCode / MiniMax Code / DeepSeek Harness 使卸载生效。")
	if len(res.DeleteScheduled) > 0 {
		b.WriteString("\n程序文件将在本窗口关闭后自动删除。")
	}
	return b.String()
}
