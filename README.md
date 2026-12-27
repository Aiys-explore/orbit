<p align="center">
  <img src="docs/brand/orbit-icon.png" width="96" alt="Orbit">
</p>

<h1 align="center">Orbit</h1>

<p align="center"><strong>Windows 本地 Agent 小助手 · 置顶状态胶囊 + 一键审批 + 工作台 + 跨 Agent MCP</strong></p>

<p align="center">
  <a href="https://github.com/Aiys-explore/orbit/releases/latest"><img src="https://img.shields.io/github/v/release/Aiys-explore/orbit?label=release&color=3aa5f2" alt="GitHub Release"></a>
  <img src="https://img.shields.io/badge/Windows-10%20%2F%2011%20x64-0078D4?logo=windows&logoColor=white" alt="Windows 10 / 11 x64">
  <img src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.24+">
  <img src="https://img.shields.io/badge/listen-127.0.0.1-2ea44f" alt="仅监听 127.0.0.1">
</p>

<p align="center"><img src="docs/media/orbit-modes-0.2.0.gif" width="640" alt="Orbit 经典、轻透、悬浮角色、迷你和贴边演示"></p>

<p align="center">
  <a href="https://github.com/Aiys-explore/orbit/releases">下载发布版</a>
  &nbsp;·&nbsp;
  <a href="https://github.com/Aiys-explore/orbit/releases/download/v0.1.3/orbit-intro.mp4">▶ 观看 34 秒完整介绍片（1080×1920 · MP4）</a>
  &nbsp;·&nbsp;
  <a href="magpie/README.md">Magpie 插件安装指南</a>
</p>

[English guide](README.en.md) · [安装与回退](docs/distribution.md) · [版本说明](docs/release-0.2.1.md)

**让桌面上的几个小角色告诉你，谁在工作、谁在等你。** Orbit 把 Claude Code、Codex、ZCode、MiniMax Code 和 DeepSeek Harness 的会话放在一起。移近角色看进度，点角色回到会话，遇到审批可在原生面板处理。保留暗夜、日光和暖纸三套主题。

**Orbit 支持检测十种 Agent。** 桌面、工作台和 Magpie 只列出检测到的客户端，未开始会话也能显示。右键胶囊可隐藏、排序、切换每个角色的默认动作、备选动作或基础待机。靠近空闲角色并稍作停留，它会抬头眨眼，邻座也会回望。安静待机和减少动态效果会暂停招呼。

| 接入范围 | 客户端 | 能做什么 |
| --- | --- | --- |
| 会话与操作 | Claude Code、Codex、ZCode、MiniMax Code、DeepSeek Harness | 按各客户端能力处理会话、消息或审批，详见下文 |
| 状态 Hooks | Gemini CLI、Cursor、Qwen Code | 可在接入页按需配置，转发事件名和会话编号。Cursor 仅配置会话起止、工具完成和停止事件 |
| 手动状态桥接 | OpenCode v2、GitHub Copilot CLI | 按[示例](examples/status-bridges/README.md)自行接入，移动或卸载 Orbit 前撤回自己的配置 |

从「接入与设置 → 接入图解」打开[离线图解](docs/hooks-harness.html)。安装检测只检查已知命令或配置。单独的空 Hook 文件和默认 Copilot 配置不算可用的 CLI，自定义路径可能漏报。进程运行中检测使用启动时继承的 PATH，修改系统 PATH 后可重启 Orbit。识别客户端不会自动写入配置。批量 install 仍针对原五种。新增的三种配置器会先将已有配置备份到同目录的 `*.orbit-*.bak`，请妥善保管。五种新增接入默认只同步状态。需要互发消息时，在对应客户端卡片展开 MCP 配置示例，手动合并 Orbit 条目。请保留程序文件名 `orbit.exe`，移动程序或卸载时及时调整手动配置。已用合成事件和真实 Orbit 进程验证，仍需各客户端的实机会话验收。

**MiniMax 桌面版**　从工作台新建 ACP 会话时，手动命令和环境配置优先。命令留空且 PATH 中没有 mcode 时，Windows 版可通过 Node.js 调用当前用户目录下已就绪的桌面版 ACP 运行程序。需要版本匹配的 Node.js。每个新会话独立绑定，现有对话不会被自动接管。

**配对收件箱**　在目标对话调用 `request_pairing`，请助手只展示 8 位码。两分钟内在「接入与设置」选择同一客户端的目标会话，输入该码。收件箱标识 `inbox` 供工具调用，请勿展示或转发。每个会话同时只允许一个配对。配对最长 8 小时，工作台可随时解除。正常关闭 MCP、收到会话结束事件或重启 Orbit 后需重新配对。异常断线可手动解除。

用 `list_sessions` 取得目标 `address`，再用 `send_message` 发信。接收方用 `read_inbox` 取件，回复时传 `reply_to`。原发送方可用 `get_replies` 等待或读取回复。空闲时可传 `wait: 20` 等信，消息到达即返回，最多等 20 秒。默认立即检查。待取时胶囊显示金色信封，工作台显示条数，取件后播放跨角色动画。等信不会启动已关闭的客户端。收件箱没有审批和任务工具。消息和回复保存在本机，解除配对不清除历史。

不需要 Magpie 也能运行。需要同时看模型用量和套餐额度时，可安装 Magpie 插件。下载请以 [GitHub Releases](https://github.com/Aiys-explore/orbit/releases) 的版本为准。

## [Orbit 0.2.0 · 五种桌面形态](docs/release-0.2.0.md)

右键胶囊选择「桌面形态」。想只看角色，选 **悬浮角色**。希望保留一点轮廓，选 **轻透胶囊**。需要安静工作时，可切到 **贴边隐藏**，或直接隐藏灵动岛。工作台「接入与设置」也可调整外观并恢复显示。

**[安装 Magpie 第三方插件](magpie/README.md)** · 在侧栏查看会话摘要、调整外观、查看模型用量和套餐额度。插件与独立版共用一个本机实例。在 Magpie 的「插件 → 发现」搜索 `Orbit`，核对发布者 `aiys-explore` 与 [npm 包名](https://www.npmjs.com/package/orbit-desktop-companion) `orbit-desktop-companion`。Windows x64 也可从本地发布包安装，无需切换现有 Agent 接入方式。

### 两个常用设置

- 右键灵动岛，在「角色待机动作」里为每个角色选择默认、备选或基础待机。减少动效与空闲暂停优先。动作用角色 ID 保存，排序后仍然生效。
- 右键 → 全局快捷键，按需启用。按住 Ctrl + Alt + Shift，再按 H 或 7 显示或隐藏灵动岛，W 或 8 打开工作台，Q 或 9 临时开关快捷盘。每项可选其中一键，默认全部关闭。若发生按键冲突，可改用另一组。
- 在 Magpie 的「用量」里可单独开启「本机用量历史」。近 7 天和 30 天按每天最后观测值展示。当天可能未采到全天用量，未记录的日子保留空缺。
- 选「首位角色」固定常用 Agent，或上下移动角色自定义顺序。可以逐个隐藏，待审批和出错的角色会临时出现。工作台会话列表不受影响。
- 在 Magpie 的「用量」里开启「桌面用量速览」，悬停或打开快捷盘后点底栏，在今日 Token、估算费用、调用次数与最高有效套餐使用率之间切换。今日合计依赖可见的插件页，90 秒未更新即隐藏。
- 选「空闲时暂停动画」，工作、消息、待审批和鼠标悬停时仍有反馈。想进一步减少动画，可用「减少动态效果」。

![十个角色和 32 像素表情](docs/media/orbit-characters-rc7.png)

下排用于比较同一尺寸的表情。新增五个角色支持状态和可选的配对收件箱，审批表情供绘制测试使用。桌面只显示本机检测到且未隐藏的角色，待审批和出错时会临时显示已隐藏的角色。

[有信待取、收件与回复（模拟）](docs/media/orbit-mail-rc9.gif) · [Codex 和 Gemini 收信、回信动画（模拟）](docs/media/orbit-handoff-rc8.gif) · [OpenCode 工作状态与旧版动画](docs/media/orbit-messages.gif) · [Magpie 侧栏实录](docs/media/magpie-0.2.0.mp4) · [原生角色状态](docs/media/character-states.png) · [工作台外观设置](docs/media/workbench-appearance.png)

![Magpie 插件外观页，使用隔离测试环境](docs/media/magpie-appearance.png)

## 功能亮点

- **置顶状态胶囊（HUD）**：默认在主屏顶部置顶，支持跨屏拖动。经典横排右侧显示 `N 需要审批` / `N 工作中` / `⋯`；悬停约 140ms 展开圆角面板（最多 2 条待审批 + 4 条会话）；点击 Logo 打开面板、点击 Agent 图标直达会话、点击状态区展开快捷操作盘；支持四边拖动停靠、滚轮缩放 70%–140%、跟随系统 / 暗夜 / 日光 / 暖纸主题与演示模式。
- **一键审批**：Claude Code、Codex、ZCode 的 `PermissionRequest` 直接在胶囊面板或网页面板点「允许 / 拒绝」，不用切回 Agent 窗口；不能在 HUD 处理的会标注「Agent 内审批」。
- **网页面板 · 工作台**：左侧按 Agent 分组的会话列表（搜索、筛选、6 色标签、置顶、未读、详细 / 简明样式），右侧会话详情（对话 / 交互记录 / 审批）与回复框；支持只读展开本机 Codex / ZCode / MiniMax Code 的完整历史对话；三套主题即时切换；在原生 WebView2 窗口中打开，不可用时自动回退 Microsoft Edge 应用窗口或默认浏览器。
- **任务（run_task）**：「任务」页可新建一次性的 headless 任务（Codex / ZCode），查看阶段、输出与耗时，并跳回对应任务会话。
- **跨 Agent MCP**：内置 MCP stdio 服务，提供 `list_sessions` / `send_message` / `get_replies` / `run_task` / `get_task` / `cancel_task`，让一个 Agent 会话给另一个 Agent 发消息、拿回复或直接跑一次任务；HUD 会播放消息交接动画。
- **本地优先 · 单个 exe**：纯 Go、无第三方 Go 依赖；只监听 `127.0.0.1` 并校验访问令牌；数据保存在 `%LOCALAPPDATA%\Orbit`。

## 界面预览

| 待审批状态胶囊 | 悬停展开面板（一键允许 / 拒绝） |
| --- | --- |
| <img src="docs/media/hud-capsule.png" width="420" alt="待审批状态胶囊"> | <img src="docs/media/hud-panel.png" width="300" alt="悬停展开面板"> |

网页面板「工作台」三套主题（截图使用虚构演示数据，点击图片可查看大图）：

| 日光 | 暗夜 | 暖纸 |
| --- | --- | --- |
| <img src="docs/media/workbench-light.jpg" alt="工作台 · 日光"> | <img src="docs/media/workbench-dark.jpg" alt="工作台 · 暗夜"> | <img src="docs/media/workbench-warm.jpg" alt="工作台 · 暖纸"> |

## 下载与运行

### 方式一：下载发布版（推荐，无需安装 Go）

前往 [Releases](https://github.com/Aiys-explore/orbit/releases/latest) 下载 `orbit-windows-amd64.zip` 压缩包（一次下载包含主程序 `orbit.exe`、一键卸载工具 `orbit-uninstall.exe` 与使用说明 `README.txt`），解压到任意目录后双击 `orbit.exe` 运行（或命令行 `.\orbit.exe`）。也可以单独下载 `orbit.exe` 或 `orbit-uninstall.exe`；0.2.1 的发布材料还包含 `orbit-magpie-windows-amd64.zip` 与 `SHA256SUMS.txt` 校验文件。

- 系统要求：Windows 10 / 11 x64。
- `orbit.exe` 未做代码签名，首次运行若出现 SmartScreen 提示，选择「更多信息 → 仍要运行」。
- 首次运行会在 `%LOCALAPPDATA%\Orbit` 建立数据目录，并显示状态胶囊、托盘图标与网页面板。
- 接入 Agent：启动后在面板「接入与设置」点击安装，或运行 `orbit.exe install`（Codex 还需在 `/hooks` 中审核并信任 hooks）；详见下方「接入 Agent」。

### 方式二：从源码构建

需要 Go 1.24 或更高版本（详见下方「构建」）：

```powershell
go build -ldflags "-X orbit/internal/version.Version=0.2.1" -o .orbit-build-c/local/orbit.exe ./cmd/orbit
.\.orbit-build-c\local\orbit.exe
```

启动后的默认行为（两种方式相同）：启动本地服务、显示悬浮灵动岛 HUD 与托盘图标，并在独立子进程承载的原生 WebView2 窗口（Microsoft Edge WebView2 Runtime，使用独立数据目录 `panel-webview2` 与精简浏览器参数）中打开面板；WebView2 运行时不可用、平台不支持（仅 `windows/amd64`）或创建失败时，自动回退 Microsoft Edge 应用窗口（无地址栏与标签页，独立配置目录 `panel-edge`），二者都不可用时回退默认浏览器。再次运行会通过 Windows 命名互斥锁、文件锁和健康检查复用已经运行的实例，并将已打开的面板窗口带到前台。

```powershell
.\orbit.exe serve --no-hud --no-tray --no-browser --port 18765
.\orbit.exe status
.\orbit.exe version
.\orbit.exe update --check
.\orbit.exe update
.\orbit.exe help
```

- 数据目录：`%LOCALAPPDATA%\Orbit`（可用 `ORBIT_DATA_DIR` 覆盖），包含 `daemon.json`（PID、端口、访问令牌）、`state.json`、`tasks.json`、`settings.json`、`hud.json`（悬浮 HUD 停靠位置、胶囊大小与外观）、`actions.log`（点击会话动作的 JSONL 记录）、`panel-webview2`（WebView2 面板用户数据目录）、`WebView2Loader.dll`（从 `orbit.exe` 内嵌的官方 x64 loader 解出的文件），以及 `panel-edge`（Edge 回退窗口的独立配置目录）。`state.json` 与 `tasks.json` 带 `schema_version`（当前为 1；无该字段的旧文件仍可加载），写入采用临时文件 + 替换；无法解析时会先改名为 `.corrupt.<timestamp>.bak` 再以空状态启动，避免静默覆盖。
- 面板地址会带令牌参数打开；令牌也会在 `daemon.json` 中。静态页面本身不含数据，`/api/*` 与 `/api/events` 需要令牌（`X-Orbit-Token` 请求头、`Authorization: Bearer` 或 `?token=`）。本地 HTTP 还会校验 `Host` 仅为回环地址，并在请求带 `Origin` 时要求其为回环来源，以降低 DNS 重绑定与跨站请求风险。
- 开机自动启动：`.\orbit.exe autostart enable` 会在当前用户的 `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 写入 Orbit；登录后使用 `serve --no-browser` 只显示胶囊。`autostart disable` / `autostart status` 用于关闭与查询。如果启动文件夹中已有 `Orbit.lnk`，保留该快捷方式，不重复注册。卸载仅清理当前安装管理的 Run 项。隔离配置不修改系统自启。
- 托盘右键菜单可打开面板、显示灵动岛并关闭穿透，或退出 Orbit。
- 不需要悬浮 HUD 时可使用 `--no-hud` 或环境变量 `ORBIT_NO_HUD=1`。
- 面板引擎默认 WebView2；可用环境变量 `ORBIT_PANEL_ENGINE=edge` 强制回退 Edge 应用窗口，`ORBIT_PANEL_ENGINE=browser` 直接使用默认浏览器。

## 卸载

- **一键卸载（推荐）**：双击发布包里的 `orbit-uninstall.exe`。在确认对话框点「是」后会依次完成：停止正在运行的 Orbit（状态胶囊、托盘、面板与服务）→ 移除 Claude Code / Codex / ZCode / MiniMax Code / DeepSeek Harness 的 hooks 与 Orbit MCP 配置 → 删除数据目录 `%LOCALAPPDATA%\Orbit` → 删除同目录的 `orbit.exe` 与卸载工具本身。点「否」则保留本地数据，只移除程序与 Agent 接入；点「取消」退出。
- 与 `orbit.exe` 放在同一目录时，卸载工具会一并结束同路径残留的 Orbit 进程（例如各 Agent 启动的 `orbit.exe mcp`）再删除程序文件；即使 `orbit.exe` 已被手动删除，`orbit-uninstall.exe` 仍可单独运行，按 `orbit.exe` 文件名清理各 Agent 配置与数据目录。
- **命令行用法**：`.\orbit-uninstall.exe --yes`（不弹确认直接完整卸载）、`.\orbit-uninstall.exe --keep-data`（保留本地数据）。装有 `orbit.exe` 时也可直接运行 `.\orbit.exe uninstall --full`（或 `--full --keep-data`），退出后自动删除 `orbit.exe` 自身；只移除 Agent 接入而保留程序与数据时，仍使用 `.\orbit.exe uninstall`（可加 `--agent <agent>` 指定单个 Agent）。
- 卸载完成后请重启对应 Agent 使配置变更生效；DeepSeek Harness 的桥接插件 `@deepseek-ai/dsh-hooks-claude-code` 属于 DSH，不会被卸载工具删除。

## 品牌与图标

- 应用图标：透明底的 Orbit 气泡崽——蓝色聊天气泡（左下带气泡尾）+ 两只竖胶囊眼 + 右上角黄色新消息圆点，沿用面板 Agent 小人的平涂主色（`#3aa5f2`）+ 深蓝墨线描边（`#16294a`）画风，不含方形底板，可直接叠在任意亮暗背景上。SVG 源文件与透明 PNG 保存在 `docs/brand/orbit-icon.svg`、`docs/brand/orbit-icon.png`。
- `internal/brand` 是品牌资产与几何的单一来源：`mark.go` 用同一份 64×64 网格几何（气泡身 SVG 路径展平为多边形，胶囊眼与圆点用圆角矩形 / 圆 SDF）分层着色，`go:embed` 嵌入 `logo.png`（512×512 透明 PNG）与 `orbit.ico`（16/24/32/48/64/128/256 多尺寸），对外提供 `PNG()` 与 `ICO()`；`go run ./cmd/orbit-logo` 可从同一几何重新导出 PNG、ICO、SVG 与文档副本；`cmd/orbit/orbit.rc` + `rsrc_windows_amd64.syso` 把同一 ICO 嵌入 exe 文件资源。
- HUD 左侧 Logo 按当前主题调色板平涂绘制：蓝色气泡身 + 胶囊眼 + 黄色新消息点（气泡身随主题取夜空亮蓝 `#45b6ff`、日光 `#1e9be6`、暖纸 `#1b86c9`，描边与胶囊眼取主题墨色，黄点取主题黄 `#ffd35c` / `#ffcf3f`），不带方块底，不使用渐变与柔光；悬停面板与快捷操作盘头部使用同款。托盘图标由 `internal/tray` 从 `brand.ICO()` 按系统小图标尺寸加载。
- 网页面板页头使用同一几何的内联 SVG（`.logo-body` / `.logo-eye` / `.logo-dot`），气泡身由 `--logo-body` 控制、胶囊眼为 `--logo-eye`、圆点为 `--logo-dot`，描边随主题 `--ink`，放在带柔和偏移投影的圆形徽章框内；`/brand-icon.png` 与 `/favicon.ico` 提供透明 PNG/ICO。

## 悬浮灵动岛 HUD

第一次启动时，胶囊默认在主屏顶部居中。拖到另一块屏幕即可换屏，也可以右键选择显示器。断开所选屏幕后暂时回到主屏。默认在所在屏出现全屏窗口时自动隐藏。

- 经典形态保留状态文字。轻透默认底板不透明度 24%、描边 42%，悬浮形态只留下图标。迷你形态缩成蓝色气泡，贴边形态在指针离开约 1.2 秒后缩回，审批和消息可唤醒它。
- 角色不透明度可调至 35%–100%，其余图层为 0%–100%。文字适用于经典横排，底板和描边适用于轻透、迷你及贴边。可以关闭动态效果。
- 开启点击穿透后按住 Alt 临时操作。右键托盘图标选择「显示灵动岛并关闭穿透」可恢复。若未运行托盘，重新打开 `orbit.exe`，从工作台的「接入与设置」恢复。

- **外观**：圆润胶囊（平涂表面色 + 实心深蓝描边 + 柔和偏移投影，无渐变、发光、扫光或玻璃质感）；左侧是 Orbit 气泡崽 Logo（蓝色气泡 + 胶囊眼 + 黄色新消息点），中间是每个已检测到且可见的 Agent 的平涂色块角色（已卸载 Agent 的旧会话、待审批与图标不显示，`state.json` 原始记录保留、重新安装后恢复；把 logo 融合成纯色块、不画身体也不放白色脸盘：Claude 橙色星芒团、Codex 绿色六瓣团、ZCode 紫色圆角 Z、MiniMax 粉橙品牌渐变波浪块、DeepSeek 蓝色鲸鱼块、Gemini 四色星芒、Cursor 黑白切面、OpenCode 像素字母 O、Copilot 护目镜、Qwen 蓝紫交织带），色块上直接画一对参考图里 grokbot 风格的小眼（竖药丸眼、弯弧笑眼，出错时 `× ×`）。胶囊右侧只显示两种状态摘要：有待审批时显示琥珀色 `N 需要审批`，否则有工作中的会话时显示蓝色 `N 工作中`，两者都没有时显示灰色 `⋯` 占位（不显示已完成、出错、会话数或待命）；胶囊宽度按状态文字（或 `⋯` 占位）实际测量，为点击短语预留空间的旧逻辑已移除。竖排停靠且有待审批时，Logo 角上叠加黄底圆形数字徽标。
- **多套主题**：右键菜单「外观」可切换 **跟随系统 / 暗夜 / 日光 / 暖纸**；默认「跟随系统」，读取 Windows 应用亮暗设置（`AppsUseLightTheme`）并约每秒检查一次，系统切换亮暗时 HUD 实时跟随。暗夜为夜空蓝调（深蓝面板、亮蓝描边 `#5cb8f0`、亮蓝主色 `#45b6ff`、朱红点缀 `#ff6f65`、暖黄 `#ffd35c`），日光为蓝天纸白（浅蓝面板、白胶囊与卡片、深蓝描边 `#1b5a8f`、蓝 `#0f75b8`、朱红 `#cf3d35`），暖纸为泛黄旧纸（米黄纸面、米白胶囊、米白卡片、墨蓝描边 `#24577d`、朱红 `#bf3a2e`）；三套主题的文字配色按 WCAG 对比度校准（正文、次要、弱化文字与状态色相对胶囊/面板/卡片表面色的对比度均 ≥ 5:1，允许/拒绝按钮与胶囊「Agent 内审批」标签 ≥ 4.5:1）。选择写入 `hud.json` 的 `theme` 字段，重启后保持。
- **图标动画与消息提示**：Go 原生绘制表情和动作，复用角色底图与缩小缓存。新增五款底图和插件图标由 `scripts/draw_agent_roles.cjs` 从同一套路径生成。表情由眼睛承担：待命竖药丸眼偶尔眨眼；工作中斜眼专注 + 3 个前景圆点依次脉动，OpenCode 使用浅蓝汗珠和深色细边；等待审批瞪大竖眼 + 呼吸的琥珀色圆环 + `!` 徽标；完成弯弧笑眼 + 绿色 `✓`；出错 `× ×` 眼 + 红色 `!`；说话时图标上方弹出白色气泡、气泡里 3 个点依次弹跳。各状态还有轻微呼吸缩放与上下浮动，新消息或会话事件（如 `UserPromptSubmit`、`PermissionRequest`、`Stop`）触发约 1.7 秒的说话气泡。帧率自适应：仅有空闲状态时每 150ms 一帧（约 6.7fps），有工作中/等待审批/说话/面板/快捷盘/演示/跨 Agent 消息时每 100ms 一帧（10fps），点击反应波浪期间每 50ms 一帧（20fps）。气泡与点击反应是对活动与操作的视觉表现；真正的跨 Agent 互发消息（含回复）会播放约 1.5 秒的三段消息交接动画：先从发送方图标拉出一枚带圆尾的彩色消息气泡（气泡随进度放大，发送方图标上拉并留出一条渐隐的牵引线），再沿胶囊内侧的弧线飞向接收方（两枚渐隐拖尾点、气泡随切线轻微倾斜），最后缩小落进接收方图标（接收方图标上跳并扩散一圈 Agent 主色圆环）；动画期间这两端不叠加通用说话气泡，以免遮住消息气泡。
- **悬停展开**：鼠标在胶囊上停留约 140ms 后圆角纸面面板即刻展开（无淡入缩放；移开约 280ms 后收起）。面板为 22px 圆角纸面 + 2.4px 深蓝描边 + 柔和偏移投影，头部是 Orbit Logo + 蓝底「Orbit」胶囊标题与右侧摘要（同样只显示 `N 需要审批` / `N 工作中`）；审批卡片与会话行是圆角小卡片 + 偏移投影，按钮是绿色「允许」/ 浅红「拒绝」胶囊（带偏移投影、悬停压暗与描边）。面板只显示本机已安装 Agent 的最近 2 条待审批（不可在 HUD 解决的显示琥珀描边「Agent 内审批」胶囊）与最多 4 条会话（显示 Agent、标题与状态，原有五类会话可尝试跳转到对应对话，状态接入仅提示当前进度：Codex 线程用深链，其他 Agent 或深链不可用时前置对应应用窗口；标题优先显示各 Agent 应用内标题，不回退提示词或最近回复，取不到应用内标题时显示会话 ID / 未命名会话），超出部分显示「还有 N 条…」。没有待审批时不渲染审批区（布局自动收紧），没有待审批也没有会话时显示网点 + 蓝灰通用机器人 + 蓝色对话气泡的空状态；底部默认显示操作提示「点会话跳转 · 点图标直达 · 点 Logo 打开面板 · 拖动/滚轮/右键」，操作后改为结果提示（如「已允许」「已拒绝」或跳转失败原因）。
- **胶囊热区与点击**：胶囊按绘制几何无缝平铺成三段热区（悬停时对应区域有浅色高亮，只有按下与松开落在同一热区且未拖动才触发）：
  - 最左侧 Logo → 打开或聚焦网页面板（同时播放一次点击反应）；
  - 每个 Agent 图标 → 跳转到该 Agent 最相关的会话（待审批 > 工作中 > 出错 > 已完成 > 空闲，同级取最近活动），没有会话或跳转失败时回退为前置该 Agent 的窗口；图标同时播放说话气泡约 0.95 秒。窗口前置目前支持 Codex（`Codex.exe` / `ChatGPT.exe`）、ZCode 与 MiniMax Code，Claude Code 与 DeepSeek Harness 没有窗口映射，会提示「该 Agent 暂不支持窗口前置」；
  - 右侧状态区（竖排停靠时为底部区）→ 触发点击反应并切换停靠在胶囊内侧的速览盘（含待审批卡、「工作中 N」会话列表与快捷操作）。
  点击反应持续约 1.3 秒：胶囊描边变为朱红并加粗、所有 Agent 色块换弯弧笑眼并叠加黄色星点、图标在各自轮次起跳（逐槽错开约 45ms，首帧即全部笑眼且待命/工作/完成状态也会起跳）。点击任何热区都不再显示随机点击短语，也不会让全部图标进入说话状态。点击跳转或打开面板后收起悬停面板与快捷盘，直到指针离开胶囊再移入才重新触发悬停展开。
- **快捷操作盘**：约 340px 宽，圆角纸面 + 偏移投影 + 深蓝描边，头部为 Logo + 蓝底「快捷操作」胶囊标题。
  - 有等待审批的会话时，顶部显示当前一条待审批卡片（标题、摘要与「允许 / 拒绝」胶囊按钮，直接在 HUD 解决真实审批；不可在 HUD 解决的显示「Agent 内审批」）；多条待审批时可用右上角 `‹ ›` 浅蓝圆角按钮翻页（悬停/按下加深），底部提示操作结果（「已允许 / 已拒绝 / 需在 Agent 内审批」等）。
  - 「工作中 N」区：列出当前正在工作的会话（按最近活动倒序，最多 4 条，超出显示「还有 N 个工作中会话」；行内显示 Agent 色块角色、`Agent · 应用内标题`（沿用悬停面板的标题口径，不回退提示词或最近回复）与 `›`，点击任意一行直接跳转到该会话并收起快捷操作盘），行数始终与胶囊「N 工作中」一致；没有工作中会话时不渲染该区。
  - 下方三行快捷操作：「打开面板」打开/聚焦网页面板；「复制最近回复」把最近一条会话的回复写入 Windows 剪贴板并提示「已复制最近回复」；「切换外观」按 跟随系统 → 暗夜 → 日光 → 暖纸 循环切换并立即持久化。
  - 快捷操作盘打开时不展开悬停面板；再次点击状态区或鼠标移出胶囊与操作盘约 280ms 后自动收起，底部提示在存在工作中会话时为「点工作会话跳转 · 点状态区收起」，否则为「点状态区收起 · 悬停胶囊看详情」。演示模式下审批、面板与跳转只给演示提示，复制与外观切换可用。
- **拖动停靠**：按住胶囊拖动会实时吸附到最近的工作区边缘（上 / 下 / 左 / 右），松手后位置保存到 `hud.json`，下次启动自动恢复。
- **滚轮缩放**：鼠标停在胶囊上滚动滚轮可实时缩放胶囊（70%–140%，每格 5%）；只缩放胶囊，展开面板保持原大小与可读字号；胶囊状态文字使用微软雅黑 UI 常规字重（Regular 400），基准 15px、字号下限 14px，缩到 70% 时不再跟着缩小，保持清晰可读；大小随位置一起保存到 `hud.json`，拖动与「重置位置」不会改变大小。
- **字体清晰度**：GDI 文本统一使用微软雅黑 UI 的实际常规字重（Regular 400）与 ClearType 质量栅格化（在 DIB 中取 R/G/B 最大通道作为灰度覆盖率，不产生彩色边缘），不启用粗体也不使用中间字重，避免 Windows 合成伪粗体把笔画糊在一起；标题胶囊高 24px、文字 14px，展开面板与快捷操作盘的字号提升到 12–14px（审批标题 14px、会话标题 13px、状态与提示 12px），通过字号、颜色与留白区分层级。
- **演示模式**：右键菜单勾选「演示模式」后，HUD 每 3 秒循环展示 **待命 → 工作中 → 待审批 → 完成 → 出错** 五种状态（胶囊摘要、Agent 图标动画状态与气泡、展开面板里的会话与审批卡片同步变化）。演示期间仍可点击「允许 / 拒绝」与会话行，但只显示「演示模式：…」提示，不会写入真实数据；「工作中」阶段还会播放一次 Codex → MiniMax Code 的跨 Agent 消息交接动画；退出演示后立即恢复实时状态。
- **右键菜单**可打开面板、重置位置或大小、切换外观与桌面形态、调整不透明度、选择显示器、设置穿透或全屏避让、切换演示模式。「隐藏灵动岛」保留本地服务，「退出 Orbit」结束服务。
- **渲染与性能**　原生 HUD 使用 Go 光栅器、GDI 文本蒙版和 Win32 分层窗口。可见时每 50 毫秒检查交互，通常每 300 毫秒读取空闲快照，工作和面板交互时约每 100 毫秒读取。普通待机动画步长 150 毫秒，启动一分钟后远离指针的空闲角色降为 350 毫秒。隐藏或全屏避让时停止绘制，保留 200 毫秒的控制检查。贴边缩回后停止动画时钟驱动的重绘。角色与标志来源见 [Agent 素材说明](internal/agentlogo/NOTICE.md)。

## 网页面板

- 默认在 独立子进程承载的原生 WebView2 窗口中打开：`internal/webview2` 用纯 Go 手写最小 COM 绑定（`ICoreWebView2Environment` / `ICoreWebView2Controller` / `ICoreWebView2` 与创建回调），内嵌 Microsoft 的 x64 `WebView2Loader.dll`（首次使用解到数据目录，见 `internal/webview2/NOTICE.md`），创建 1200×820 的 Win32 窗口（窗口类 `OrbitPanelWindow`、标题 `Orbit`、Orbit 品牌图标，可缩放）。WebView2 使用独立数据目录 `panel-webview2` 并传入与 Edge 回退相同的精简浏览器参数（`--disable-component-extensions-with-background-pages`、`--disable-background-networking`、`--disable-component-update`、`--disable-sync`、`--disable-default-apps`、`--disable-extensions`、`--no-service-autorun`、`--disable-gpu`）；关闭面板窗口会关闭 WebView2 控制器并释放全部 `msedgewebview2.exe` 进程，daemon 继续运行，之后可再次打开。
- 启动、HUD 右键「打开面板」、点击会话、快捷操作盘「打开面板」、托盘「打开面板」与再次运行 `orbit.exe` 均复用同一个面板窗口并带到前台：再次运行产生的短命 CLI 进程通过受令牌保护的 `POST /api/panel/open` 通知运行中的 daemon 打开或聚焦窗口，自己不再持有窗口。WebView2 仅在 `windows/amd64` 上启用；WebView2 Runtime 缺失、平台不支持或环境/控制器创建失败时，自动回退 Microsoft Edge 应用窗口（`msedge.exe --app=... --user-data-dir=<数据目录>\panel-edge` 加同一组精简参数，拥有独立任务栏窗口、无地址栏与标签页；标题 `Orbit` / `Orbit · 连接中` / `Orbit · 未连接`，失效旧窗口由新窗口替换，启动单飞锁与跨进程命名信号量启动槽避免重复窗口），Edge 也失败时回退默认浏览器。设置 `ORBIT_PANEL_ENGINE=edge` 可直接跳过 WebView2 使用 Edge 窗口。
- 外观与性能：面板整份 `style.css` 为哆啦A梦式圆润漫画风——浅蓝纸面、白色大圆角卡片（18–24px）、深蓝 2px 描边、同色系柔和偏移投影（`box-shadow: 3–5px 3–5px 0`）、圆形徽标/圆点/网点（`radial-gradient` 点阵）与稿纸网格背景；章节标题为蓝底白字胶囊（不带装饰圆点），按钮、计数、标签与输入框均为胶囊形；空状态为蓝白星球 + 蓝色卫星 + 蓝色对话气泡 + 蓝色圆点提示条（不再用红色圆点）。保留静态网点与网格，不使用 `backdrop-filter`、`blur`、`drop-shadow`、发光、渐变文字与 `will-change`。样式表内没有任何 `@keyframes` 或过渡，并在全局守卫中禁用所有 `animation` 与 `transition`；背景只有一层静态 `.gridlines`（网格线 + 轻微网点），原先的环境光晕与暗角层已删除。WebView2 的 8 个精简启动参数（含 `--disable-gpu`）保持不变。字体栈以 `"Microsoft YaHei UI", "Microsoft YaHei", "Segoe UI"` 优先，正文基准 15px，其余字号整体上调 1–2px（并移除仅 macOS 生效的 `-webkit-font-smoothing: antialiased`），沿用 Windows ClearType 渲染。
- 分为「工作台」（左侧会话列表 + 右侧会话详情的画布式布局）、「任务」（run_task 任务新建与分组列表）与「接入与设置」（Agent 接入列表与 MiniMax Code ACP 托管会话：默认折叠为单行概览，点击卡片展开配置路径、hooks 与操作，再次点击收起）三个视图；原独立「对话」视图已合并进工作台。导航胶囊即时定位，切换视图不播放动画，支持 `#workbench` / `#tasks` / `#setup` 锚点与上次视图记忆（旧 `#chat`、`#roadmap` 锚点与旧会话存储里的 chat / roadmap 视图自动落到「工作台」）。
- **任务页面（run_task 任务）**：顶部导航的「任务」页面单独显示按需启动的 headless Agent 任务（`tasks.json` 中保留的记录），不再占用工作台和会话列表的空间。顶部「新建任务」表单可直接填写任务意图、Agent、模式、模型、超时与工作目录并提交到 `POST /api/agent-tasks`（服务端复用 `run_task` 校验与执行路径，强制异步并保留提示词）；空意图、空工作目录或不存在的工作目录会以错误提示（toast）反馈，表单保持展开并保留已填内容。任务按状态分组为「运行中」（排队中 / 运行中）、「需处理」（失败 / 超时）与「已完成」，默认展开前两组；每张卡片按「意图」（提示词）→「阶段」（排队 → 运行中 → 完成/失败，附状态符号与耗时）→「结果」（输出或错误，未完成时显示占位说明）三段展示，头部显示 Agent 角色、Agent 任务标题、状态胶囊与相对时间，任务 ID、工作目录、模式/模型、超时、退出码、创建/结束时间与完整提示词折叠在「详情」中。动作区按情况提供打开任务会话（已在 Orbit 跟踪的会话在工作台打开；未跟踪的 Codex 任务会话按 `sessionId` 通过 `codex://threads/<id>` 深链打开对应线程；ZCode / MiniMax Code 没有会话级深链，只前置其应用窗口，不会切换到任务会话，按钮文案相应显示为「前置 ZCode ↗ / 前置 MiniMax Code ↗」），以及复制 sessionId。前端接入后每 2 秒从受令牌保护的 `GET /api/agent-tasks` 刷新，切换到「任务」页面时会立即刷新一次；运行中任务完成后会自动更新输出与 sessionId，长输出在卡片内滚动显示。
- 主题：顶部菜单提供「跟随系统 / 暗夜 / 日光 / 暖纸」四种外观，选择写入浏览器本地 `localStorage`；「跟随系统」随 Windows 亮暗设置实时切换。暗夜为夜空蓝调的圆润夜页，日光为蓝天白云的元气原稿，暖纸为泛黄旧纸的怀旧连载；页头 Logo 为透明底内联 SVG 气泡崽，气泡身 / 胶囊眼 / 圆点与描边随主题变量切换（蓝色气泡 + 胶囊眼 + 黄色新消息点）。
- 每个 Agent 显示平涂品牌色 + 深蓝描边的角色（内联 SVG：Claude 星芒团、Codex 六瓣团、ZCode 圆角 Z、MiniMax 波浪块与通用机器人块为矢量；DeepSeek 引用 `/logo/deepseek` 并用同色圆补上眼部镂空；药丸/弯弧/`×` 眼睛按状态切换；状态由静态符号表达——工作中显示环绕轨道点、等待审批显示 `!` 徽标、完成显示 `✓`、出错显示 `×` 与红色徽标）；点击 HUD、工作台会话行、交互记录与详情等处的角色只切换静态笑眼与气泡（不会触发所在行的选择）；会话行与审批横条里的角色头像设为所在行/条的点击热区（`pointer-events:none`），点击等同点该行/条、不触发角色反应；SSE 更新采用增量渲染，不会打断输入焦点。
- 工作台是「左侧会话列表 + 右侧会话详情」的画布式布局：列表贴窗口最左、固定 360px（无左边框、左侧直角），右侧详情占满剩余宽度并贴窗口右边缘（无右边框、右侧直角），两栏之间以 12px 间距分隔；每个会话只占一行（行 = 一个 Session）。列表按 Agent 分组：置顶会话单独成「置顶」组排在最上（按置顶时间倒序），其余按 Agent 分组（组头显示角色头像、名称、会话数与折叠箭头，点击可折叠 / 展开，折叠状态存 `localStorage` 的 `orbit.groups.v1`；Agent 组按组内最近活动时间倒序，未置顶会话按最近活动时间（会话自身、最新轮次、往来、审批取最大）倒序）。行内显示头像（未读蓝点）、标题（应用内标题优先）、状态胶囊、最近活动时间、预览（该会话最新一条非用户消息，做轻量 Markdown 渲染：粗体、斜体、行内代码，标题 / 列表 / 引用降级为 ▍ / · / ｜ 前缀，围栏代码只留首行，固定 2 行截断）与 meta（标签、所属项目徽标——`cwd` 最后一段目录名（`app` / `src` 等通用名且父目录 ≤18 字符时显示 `父目录/目录名`，`cwd` 为空时不显示），悬停显示完整路径，置顶组的行额外显示 Agent 名，以及轮次数、往来数、置顶 / 审批标记）；Agent 组内的行不再重复 Agent 名；正在执行工具时预览前缀「正在执行 `<工具>`」。列表头有搜索框（匹配会话标题、Agent、模型、所属项目与 `cwd`、最近消息、轮次正文、审批工具与输入、往来正文与回复、标签文字）与「筛选 ▾」下拉：状态 6 项（最新 / 需要你决定 / 工作中 / 等回复 / 刚结束 / 有往来，计数为会话数，单选）、标签 6 项与 Agent 分布（均多选），三者取交集；无结果时显示空态与「清空筛选与搜索」。状态口径：需要你决定 = 该会话有 ≥1 条未处理审批（含外部只读审批）；工作中 / 刚结束按会话状态；等回复 = 该会话有已问未回且未失败 / 未取消的往来线程；有往来 = 参与过 ≥1 条往来线程。原独立的「全部 N 个会话」分组视图与 Agent chips 已移除，Agent 筛选并入「筛选」下拉。列表头「会话 N」右侧提供「详细 / 简明」样式分段按钮（`#wb-style-seg`，带 `aria-pressed` 与静态选中态）：默认「详细」显示回复预览，「简明」同时隐藏 `.pv` 回复预览与 `.srow-meta`（标签 / Agent / 项目 / 轮次 / 标记按钮），行内只保留头像（未读点）、标题、状态胶囊、时间与左缘色条，头像缩至 22px、内边距收紧为 7px、标题 13.5px（行高 ≤ 48px）；选择写入 `localStorage` 的 `orbit.liststyle.v1`（`detailed` / `concise`），重载保持，`orbit.ui.v1` 仍只存 `{ listCollapsed }`。
- 左侧列表只有两种状态：**展开停靠**（贴左 360px，无左边框、左侧直角；右侧详情贴右、无右边框、右侧直角）与**收起隐藏**（0px 全宽画布，详情左右侧边框和圆角一并去除、只留上下描边）。点列表头「⇤ 隐藏」后列表收为 0px，主区变成整块画布，详情头部左上角出现胶囊「☰ 会话 · N 个 · K 工作中」（有待审批时带数字，焦点移到胶囊）；点胶囊直接恢复左侧 360px 列表（焦点回到「⇤ 隐藏」按钮），没有浮层抽屉、遮罩或「固定到左侧」按钮。收起状态写入 `localStorage` 的 `orbit.ui.v1`（`{ listCollapsed }`），重载后保持；窄屏不记忆，窄屏（≤980px）列表与详情互斥的卡片布局仍保留完整 2px 描边与圆角。
- 会话行标记：6 色标签（红「待办」、蓝「在办」、绿「已归档」、紫「创作」、青「运维」、灰「参考」）+ 可改文字（≤6 字）+ 置顶；左缘 5px 色条与方形 ◆ 标签在形状上区别于状态胶囊，琥珀色保留给审批状态。入口是行内 hover 的「◆ 标记」按钮、右侧标题栏的「◆ 标记」按钮或右键行；面板含 6 个色块、文字输入、「清除标记」与「置顶」。选中行快捷键 1–6 上色、0 清除、P 置顶；再点同色或按 0 清除颜色与文字但保留置顶，换色沿用自定义文字，删空文字回到默认标签。标记存 `localStorage` 的 `orbit.marks.v1`（`{ [sessionKey]: { color, label, pinnedAt } }`），只在本机本浏览器可见。
- 未读与已读：头像右上角蓝点 + 标题加粗表示未读（用户自己的轮次不计未读，审批与往来参与判定），已读时间按会话保存在 `localStorage` 的 `orbit.wbRead`；首次打开将现有会话标为已读，选中会话自动标为已读，列表头显示「最新 · N 条未读」与「全部标为已读」。
- 会话详情：宽屏（>980px）选中会话后在右侧渲染标题栏（会话标题、标签与置顶提示、Agent、模型、状态胶囊、轮次与往来 / 审批徽标、正在执行的工具、「◆ 标记」与「进入 X 继续 ↗」跳转按钮）、分段页签「对话 / 交互记录 N / 审批 M」、信息条（文件夹、模型、会话 ID（仅标识，支持复制，当前版本不是可跳转链接）与「会话信息」展开最近活动 / 来源）和底部回复框（SSE 增量更新中保持焦点和草稿；回复框只保留输入框与「发送」按钮，按钮悬停提示「发送（Enter）」，不再显示固定的队列说明文案）。「对话」页按时间排序并按日期分隔，顶部预览最多 2 条待审批横条 +「还有 N 条，查看全部审批」：按 `turnsRev` 调用 `GET /api/sessions/turns` 拉取全文轮次（失败回退 `state.turns` 预览），用户气泡为纯文本（pre-wrap，不渲染 Markdown 与表格），Agent 气泡做完整 Markdown 渲染（1–4 级标题、段落、粗体、斜体、行内代码、带语言标签与复制的围栏代码块、有序 / 无序列表、引用、分隔线、GFM 管道表格、链接）；仅 `http` / `https` / `mailto` 链接生成 `target="_blank" rel="noopener noreferrer"`，其余按纯文本处理，图片不加载、只显示替代文字与「图片」标记，全程 DOM 拼装不启用原始 HTML；GFM 表格由表头行 + `:?-+:?` 对齐分隔行 + 数据行组成（表头与分隔行均含 `|` 且列数一致），支持左 / 中 / 右对齐、转义 `\|`、行内代码跨度中的竖线、单元格内行内 Markdown（粗斜体 / 行内码 / 白名单链接）、多余列忽略、缺列补空，表格放在 `.md-table-wrap` 横向滚动容器（`role="group"`、可聚焦、`overflow-x: auto`），不会撑破气泡或页面；超过 40 行的消息默认折叠为 28em 并带「展开全部（N 行）/ 收起」，被截断的轮次显示「…（已截断）」。运行时注入的通知（例如 `<background-task-finished>…</background-task-finished>` 后台任务完成消息）不记为用户轮次：采集层直接丢弃（不写轮次、不覆盖标题与最近消息、不写时间线），旧 `state.json` 启动加载时清理遗留轮次、最近消息、占位标题与时间线摘要，前端对旧快照兜底过滤；用户或回复正文中引用该标签的内容仍保留。该会话相关的 Agent 往来在对话页只留一行摘要（时间、方向、对方会话、状态与「查看」），点「查看」切到「交互记录」页签；未送达、已取消、排队、发送中、等待回复、等待审批等以系统分隔行呈现；没有轮次的会话用 `lastMessage` 或「正在执行 <工具>」生成兼容摘要。窄屏（≤980px）列表与详情互斥：初始只显示列表，点一行进入详情（详情头部显示「← 返回列表」），列表 / 交互记录 / 审批面板最高 58vh。没有任何会话时列表与详情都显示轻量空态（「还没有会话」），有会话但该会话没有记录时详情显示「这个会话还没有对话记录…」。
- 完整对话与气泡宽度：会话详情页签右侧新增「展开完整对话」按钮（仅「对话」页签显示；加载中显示「加载中…」并禁用，展开后变为「收起完整对话」），通过只读接口 `GET /api/sessions/transcript?sessionKey=<key>&offset=<已加载条数>&limit=<1–50，默认 24>` 读取该会话在本机 Agent 记录中的完整对话并从最新端分页展示（`offset` 为从最新端已加载条数；响应含 `available` / `source` / `reason` / `total` / `items`（含全量索引 `i`、`role`、`text`、`at`）/ `hasMore` / `nextOffset`，不可用时 `items` 为空数组）。来源：ZCode 只读 `~/.zcode/cli/db/db.sqlite` 的 `message JOIN part`（仅 user / assistant 的 text part，跳过 synthetic 消息与非 text part），MiniMax Code 流式读取 `%USERPROFILE%\.minimax\v2\sessions\...\messages.jsonl`（仅 user / assistant 的 text，去掉 `<system-reminder>` 块），Codex 只读 `%USERPROFILE%\.codex\thread_history_*.sqlite` 的 `thread_items`（仅 `userMessage` / `agentMessage`，跳过 `# Response annotations:` / `# Selected text:` / `# agents.md instructions` / `<environment_context>` / `<permissions instructions>` / `<user_instructions>` / `<turn_aborted>` 等注入文本）；相邻 assistant 文本合并为一条、过滤运行时通知与片段、单会话上限保留最近 20000 条，服务端按会话缓存规范化结果 45 秒（不可用结果 10 秒，最多 64 个会话），翻页不重复查大库；仅 Windows 支持本机读取，Claude Code / DeepSeek Harness 返回不可用原因「X 暂不支持读取本地完整对话」，缺少会话 ID 或找不到本地记录返回对应原因。展开后顶部显示「完整对话 · 来自 <Agent> 本地记录 · 共 N 条」，有更早记录时显示「加载更早（还有 N 条）」，加载时按滚动高度差保持当前阅读位置，到最早显示「已到最早记录」；再次展开直接用前端缓存不重复请求，折叠恢复 Orbit 轮次与往来摘要；本地记录中的用户气泡仍为纯文本（pre-wrap），助手文本走完整 Markdown 安全渲染；不可用时 toast 原因并保留原对话流。详情页签说明文案与头部重复的「⇄ 往来 N」胶囊已移除（页签计数已表达）；对话气泡最大宽度提升到 96%（助手气泡铺满 96% 流宽，用户气泡右对齐按内容收缩；≤860px 96%、≤480px 98%）；「交互记录」页签去掉底部「交互记录只在本页显示；对话页只留一行摘要」的冗余说明。
- 「交互记录」页签按该会话参与的每条 Agent 往来线程展示方向（→ 发出 / ← 收到）、状态胶囊、请求原文或失败 / 取消原因、最后回复、时间、消息 ID、「复制 ID」「导出文本」与「打开 ↗」（跳到对方会话）；孤儿回复按方向显示「发出 1 条回复 / 收到 1 条回复」。「审批」页签以横条展示该会话的待审批请求：可解决审批提供「允许一次 / 始终允许 / 拒绝 / 详情 ▾ / 看会话 ↗」，外部审批（如 MiniMax Code hook 模式）只读展示、注明需在 Agent 自己的界面中审批且没有决策按钮；最多显示 2 条横条加「还有 N 条，查看全部审批」，展开详情或窄屏时显示为完整卡片；全部处理完后显示空态，会话状态回到工作中 / 完成。
- 会话行右侧的 `↗` 按钮触发跳转（HUD 悬停面板中的会话行与胶囊里的 Agent 图标走同一套服务端跳转逻辑）：Codex 通过已注册的 `codex://threads/<uuid>` 协议打开对应线程，会话 ID 不是 UUID 或深链打开失败时回退为前置 Codex 窗口；ZCode 与 MiniMax Code 没有会话级深链，优先把对应应用窗口带到前台，若窗口已关闭到托盘/后台但进程仍在运行，则再次启动其可执行文件触发应用自身的单实例唤醒（ZCode 重新显示隐藏的主窗口，MiniMax Code 调用 `bringToFront` 恢复或重建主窗口），等待窗口出现后再前置；应用未运行时返回「未找到窗口（应用可能未运行）」；其他 Agent 在网页里不显示跳转按钮，从 HUD 触发时会尝试窗口前置并提示暂不支持（Claude Code 与 DeepSeek Harness 暂无窗口映射）。列表中的会话标题优先显示各 App 内的名称：Codex 读取 `%USERPROFILE%\.codex\session_index.jsonl`（或 `CODEX_HOME` 下同名文件）的 `thread_name`；ZCode 只读查询 `%USERPROFILE%\.zcode\v2\tasks-index.sqlite` 的 `tasks` 表（有 `title_overridden` 时用 `title`，否则用 `cli_title`）；MiniMax Code 只读查询 `%USERPROFILE%\.minimax\v2\sqlite\runtime-state.sqlite` 的 `local_runtime_sessions.title`。两个 SQLite 均通过 Windows 内置 `winsqlite3.dll` 以只读方式打开，不会修改数据库或 `-wal` / `-shm` 文件；取不到标题时回退 hook 标题或 UUID。每次点击的 agent / action / ok / reason 追加写入数据目录的 `actions.log`。
- Codex 桌面应用自己生成的后台线程（例如输入框「建议下一条用户消息」的线程，其 `UserPromptSubmit` 提示词以 `This is an app-generated request` 开头；以及记忆整理线程，标题/提示词以 `## Memory Writing Agent` 开头）会被标记为内部线程：仍在状态里跟踪，但不显示在会话列表、HUD/MCP 统计中，也不能作为 MCP 发送目标；旧版 `state.json` 里未标记的内部线程在加载时按标题与最近消息回退识别。另有一种派生规则：Codex 会话以 `SessionEnd` 结束且仍是 `idle`、没有 `Title` / `AppTitle` / `LastMessage` / 当前工具时（桌面应用创建后直接关闭的空占位线程，Codex 前台历史里也不可见），同样按内部线程隐藏；它不写入持久化的 `internal` 标记，之后同一线程收到真实提示词会重新显示。正在进行中的无标题会话（例如只有 `SessionStart`）不受影响。
- Agent 往来：`/api/state` 的 `agentMessages` 暴露最近 60 条跨会话互发线程（回复嵌套在父消息中），`agentReplies` 快照保留 1 小时窗口内带 `replyTo` 的回复。前端把 `root.replies` 与 `agentReplies` 按 id 去重合并为线程（按 `sentAtMs` 升序），没有 root 的回复合成「孤儿线程」并归到相关会话。往来在工作台按会话归并：列表行显示往来数并可被「有往来 / 等回复」筛出，会话详情「对话」页只留一行摘要，「交互记录」页签展示完整线程（请求与回复带消息 ID、「复制 ID」「导出文本」下载 `orbit-thread-<id>.txt` 与跳转对方会话的「打开 ↗」链接，回复带投递状态胶囊），发送失败、已取消、排队、发送中、等待回复与等待审批以系统分隔行说明，不伪造原文；没有独立「对话」视图、会话对聚合列表或对话内搜索框。
- hooks 事件时间线（`timeline`）仍由后端记录、随 `state.json` 持久化并通过 `/api/state` 返回（`TestRoadmapTimelineAPI` 的后端断言覆盖）；原先工作台的「消息流转」区块与路线图的泳道图 / 单会话时间线 / 配对矩阵界面已删除。
- 为避免历史记录无限增长，服务启动时及之后每小时清理 30 天内无活动且不处于「工作中 / 等待审批」、没有待处理审批或排队消息的会话；清理结果写回 `state.json`。
- 顶部导航「工作台」页签上的角标实时显示待处理审批数量；首次打开需要 URL 中的访问令牌（或手动输入令牌）。

## 接入 Agent

在面板「接入与设置」点击对应的 Agent 卡片展开详情，再点击 **安装 hooks + MCP** 即可（没有 MCP 配置的 Agent 显示为 **安装 hooks**）；也可以在命令行执行 `orbit.exe install --agent <agent>`。对 Codex、ZCode 和 MiniMax Code，`install` / `uninstall` 与面板按钮会同时维护 hooks 和跨 Agent MCP 配置（见下一节），卡片会分别显示 hooks 与 MCP 是否已配置，并给出安装/卸载后的提示（Codex 的 `/hooks` 审核、各客户端重启生效、DeepSeek Harness 的桥接插件命令等）；命令行安装/卸载后同样打印这些提示。卸载只移除本应用自己的 handler 与 MCP 条目，不修改其他设置，并清理因此变空的 `hooks` / `mcp` / `mcpServers` 容器与残留的 `enabled` 开关（仅当文件里只剩它时）；配置文件原本不存在时不会创建空文件。DeepSeek Harness 的桥接插件属于 DSH，卸载不会删除，提示中会说明。如果可执行文件移动过目录，旧 hooks 里的 `commandWindows`（PowerShell `-EncodedCommand`）可能仍指向旧路径；面板的「已接入」会核对当前可执行文件路径，显示「未接入」时重新点击安装即可。

| Agent | 配置文件 | 说明 |
| --- | --- | --- |
| Claude Code | `%USERPROFILE%\.claude\settings.json`（或 `CLAUDE_CONFIG_DIR`） | 使用官方文档确认的 exec form（`command` + `args`）与 `PermissionRequest` / `Stop` 输出格式；支持审批、状态和 Stop 消息注入 |
| Codex | `%USERPROFILE%\.codex\hooks.json`（或 `CODEX_HOME`） | 写入 `SessionStart / UserPromptSubmit / PermissionRequest / Stop / SessionEnd`（`SessionEnd` 按 Codex 限制使用 3 秒超时并同步执行）；需在 Codex 中打开 `/hooks` 审核并允许这些 hooks，之后每次改动 handler 需要重新信任 |
| ZCode | `%USERPROFILE%\.zcode\cli\config.json`（或 `ZCODE_CONFIG_DIR`） | `process` runner，支持审批与 Stop 消息注入 |
| MiniMax Code | `%USERPROFILE%\.minimax\hooks.json`（或 `MINIMAX_DATA_DIR`） | hooks 模式只跟踪状态，人工审批仍在 MiniMax Code 内；ACP 模式支持网页审批与回复 |
| DeepSeek Harness | `%USERPROFILE%\.dsh\hooks.json`（或 `DSH_HOME`） | 依赖 DSH 的 Claude Code hooks 桥接插件，见下文 |

### Codex

- 消息投递：会话处于工作中或等待审批时，消息在 `Stop` hook 通过 `decision: "block"` 续跑注入；会话空闲或已完成时通过 `codex queue --thread <id> --message <text> --resume` 加入线程。`--resume` 会尝试恢复线程，未立即恢复时可在下次打开原线程时取件。Windows 上若标准 npm 启动脚本缺少本机二进制，Orbit 会优先使用 PATH 中现有的 `codex.exe`。`codex queue` 默认 2 分钟超时，超时或非零退出标为失败（超时注明结果未确认）；退出 0 的 `delivered` 只表示消息已成功交给 Codex CLI 队列，不代表模型已经处理。
- 为了不拖慢每次工具调用，没有安装 `PreToolUse` / `PostToolUse`，面板只显示会话级别状态。

### DeepSeek Harness

DSH 没有原生 `hooks.json` 直读能力，需要通过官方桥接插件 `@deepseek-ai/dsh-hooks-claude-code` 运行 Claude Code 风格 hooks：

1. 在 DSH 的 profile 中安装桥接插件（`<profile>` 例如 `web`、`desktop`）：

   ```powershell
   dsh plugin --profile web add npm:@deepseek-ai/dsh-hooks-claude-code
   ```

2. 重启 DSH 后，在面板点击 DeepSeek Harness 的 **安装 hooks**（或 `orbit.exe install --agent deepseek`）。
   本应用会写入：
   - `%USERPROFILE%\.dsh\hooks.json`（或 `DSH_HOME\hooks.json`）中的 shell-form command hooks（DSH 桥只运行 shell form，不支持 `args`）；
   - 已安装桥接插件的 profile 的 `cordis.patch.yml`，追加挂载：
     ```yaml
     - insert:
         - id: orbit-hooks
           name: '@deepseek-ai/dsh-hooks-claude-code'
           config:
             configPath: 'C:\Users\<you>\.dsh\hooks.json'
     ```
3. 修改配置后需要重启 DSH；桥接插件只在进程启动时读取一次配置。
4. 支持状态跟踪、`Stop` 消息注入；DSH 桥不支持 `PermissionRequest`，所以面板不会出现 DSH 的审批卡片。

如果 profile 尚未安装桥接插件，安装会直接报错并给出对应命令，不会提前写入挂载项。

> **从旧版本迁移**：本应用由旧名称改名而来。旧版及早期其他构建写入的 handler 不会被本应用接管、修改或删除，卸载时也会保留；它们需要先在旧版中卸载，再重新执行 `orbit.exe install`（或在面板重新安装 hooks）。数据目录已改为 `%LOCALAPPDATA%\Orbit`，不会读取旧目录的状态与设置。托盘与 HUD 的窗口类名、API 令牌请求头（`X-Orbit-Token`）、DSH 挂载 id（`orbit-hooks`）均已随改名更新。

## 跨 Agent MCP

Orbit 内置 MCP stdio 服务，让一个 Agent 会话调用另一个 Agent 会话，并把对方的回复带回原会话。

`orbit.exe install --agent codex` / `--agent zcode` / `--agent minimax-code`（以及面板的安装按钮）会在安装 hooks 的同时写入 MCP 条目（server key 为 `orbit`，对应工具名形如 `mcp__orbit__send_message`）：

- Codex：`%USERPROFILE%\.codex\config.toml` 的 `[mcp_servers.orbit]`，`command` 指向 `orbit.exe`，`args = ["mcp", "--client=codex"]`。
- ZCode：`%USERPROFILE%\.zcode\cli\config.json` 的 `mcp.servers.orbit`，`args = ["mcp", "--client=zcode"]`。
- MiniMax Code：`%USERPROFILE%\.minimax\mcp.json`（或 `MINIMAX_DATA_DIR\mcp.json`）的 `mcpServers.orbit`，`type` 为 `stdio`，`enabled` / `configured` 为 `true`，`builtin` 为 `false`，`args = ["mcp", "--client=minimax-code"]`。

只修改本应用的条目，保留其他 MCP 配置与 JSON/TOML 格式。改名前的旧 MCP 条目键会在重新执行 `orbit.exe install`（或面板安装）时原地迁移为 `orbit`（按条目是否指向 Orbit 可执行文件识别，不依赖旧键名）；旧工具名不再保留。其他程序的可执行文件写入的旧条目不会被接管（`Status` 不算已安装、`Uninstall` 也不改动它们）。卸载会移除本应用所有指向 Orbit 可执行文件的 MCP 条目并清理变空的容器。修改后重启对应客户端生效（Codex 还需在 `/hooks` 中重新信任变更过的 hooks）。

工具：

- `list_sessions`：列出最近 24 小时活跃的主会话以及自身会话。每项包含限定 `id`（`<agent>:<sessionId>`）、`key`、裸 `sessionId`、`client`、`title`、`project`、`state`、`model`、`live`、`reachable`、`reason`、`steerable`、`self`。发送时优先把限定 `id` 用作 `to`；旧调用继续传裸 `sessionId` 仍然有效。`live` 表示会话进程或 ACP 连接是否仍在；进程已退出或 ACP 已断开时 `reachable` 为 `false`。`reachable` 为 `true` 表示现在可投递，`false` 表示不可投递并附原因，`null` 表示会话空闲、要等到下一回合结束时才能注入。本机未安装（配置目录不存在）的 Agent 的旧会话不会列出。
- `send_message`：向 `to` 发送 `text`；`reply_to` 用于回复一条收到的消息（可省略 `to`，默认回到原发送方）。可选 `idempotency_key`：同一调用方用同一键重试时返回原来的结果，不会重复发送。回复链跳数超过 8，或双方 10 分钟内互发达到 16 条时拒绝，以免循环。排队超过 1 小时仍未投递的消息会过期。不带 `reply_to` 的新消息默认要求对方回复；带 `reply_to` 的回复默认不再要求回复，传 `require_reply: true` 才会附上要求继续回复的尾行。兼容旧参数 `delivery: "queue"`；`delivery: "steer"` 会被明确拒绝，`model` 与 `replaces` 暂不支持。消息首行带 `[Orbit · 来自 <客户端> · <消息 id> · 会话 <会话 id>]`，要求回复时末行给出 `mcp__orbit__send_message` 和 `reply_to`。
- `get_replies`：读取自己发出的消息的回复，支持 `id`、`wait`（0–20 秒长轮询）、`again` 和 `cursor`。回复到达后保留 1 小时；`state` 为 `waiting` / `replied` / `read` / `expired` / `refused` / `notKept`。不传 `cursor` 时保持旧的只返回一次语义；传入 `cursor`（可为空字符串）则按游标读取，返回值带下一次 `cursor`，用同一游标重试会再次得到同一批回复。返回尚未自动投递的回复时会取消排队中的自动投递副本，避免重复；若自动投递已进入 `delivering` 或 `delivered`，则不再以 `replied` 返回该回复，而是标记为 `read`，`again: true` 也不会把已自动投递的回复改回 `replied`；已自动投递或已读的回复同样标记为 `read`。自动投递失败或被取消不会阻塞读取。
- `run_task`：按需启动一个 headless Agent 进程执行一次任务并把结果带回来，不要求对方有活跃会话。`agent` 支持 `codex`（`codex exec`，可用 `model`，`mode` 为 `read-only`（默认）或 `workspace-write`；带 `resume` 续聊时不要传 `mode`）和 `zcode`（ZCode CLI `-p`，`mode` 默认 `plan`，可选 `plan/build/edit/yolo/guarded`，不支持按次指定 `model`，使用 ZCode 当前选中的模型）。`cwd` 必填且必须是已存在目录；`prompt` 最多 20000 字符（ZCode 额外限制 30000 个 UTF-16 字符）；`timeoutSec` 默认 600（1–3600）；`wait` 0–20 秒（默认 20）。可选 `idempotency_key`，同一调用方重试时返回原来的任务。能识别调用方时会记录 `callerClient` / `callerKey` / `callerSessionId`。返回任务对象：`id`、`state`（`queued` / `running` / `succeeded` / `failed` / `timeout` / `cancelled`）、`prompt`、`output`、`sessionId`、`exitCode`、`usage`、`error` 等，提示词随任务记录持久化（最多 20000 字符）。面板的「新建任务」通过受令牌保护的 `POST /api/agent-tasks` 提交同一套参数（强制异步，始终立即返回任务对象，便于后续用 `get_task` 查看）。
- `get_task`：读取 `run_task` 启动的任务，`id` 必填，`wait` 0–20 秒（默认 20）长轮询直到任务进入终态或超时；`sessionId` 可作为 `run_task` 的 `resume` 继续同一会话。任务记录在数据目录 `tasks.json`：重启时未结束的任务归一化为 `failed`（任务已中断，结果未确认），已结束任务保留。
- `cancel_task`：取消尚未结束的 `run_task` 任务，`id` 必填。排队中的任务立即标为 `cancelled`；运行中的任务会终止子进程（Windows 上终止整个 Job Object 进程树）并标为 `cancelled`。已经结束的任务保持原状态。

`run_task` 与消息互发是两条独立路径：`send_message` 给已有会话传话，依赖对方会话在线与 hooks 注入；`run_task` 直接启动一次性 headless 子进程并在 MCP 工具返回中交付结果，不依赖对方会话或回复回投，也没有 `resolveCaller` 要求，因此 MiniMax Code 的 hooks-only 会话只要能调用 Orbit MCP 也可以使用。MiniMax Code 作为调用方时，`orbit.exe install --agent minimax-code` 或面板的安装按钮会把 `orbit.exe mcp --client=minimax-code` 写入它的 `mcp.json`（也可以手动添加同名 `orbit` 条目），修改后重启 MiniMax Code 生效。run_task 默认最多同时运行 2 个任务，其余排队；Windows 上子进程放在 kill-on-close Job Object 中，超时或 daemon 退出会终止整个进程树。ZCode 适配器自动设置 `ELECTRON_RUN_AS_NODE=1`、`ZCODE_BUILTIN_PROVIDER_CONFIG_FILE`（指向安装目录 `resources\config\provider\zcode-builtin.json`）和 `ZCODE_PERSONAL_PROVIDER_CONFIG_FILE`（指向 `%USERPROFILE%\.zcode\v2\provider_config.json`），可用 `ORBIT_ZCODE_EXE` / `ORBIT_ZCODE_SCRIPT` 覆盖可执行文件与 CLI 脚本路径。Codex 的 prompt 通过 stdin 传入，避免 Windows 命令行长度限制。任务子进程的 `ORBIT_DATA_DIR` 指向隔离的临时路径，避免子进程的 Orbit hooks/MCP 把 headless 任务会话写回真实 Orbit 状态或递归调用 Orbit 工具。

调用方识别：Codex 从调用 `_meta` 中的线程标识识别；Claude Code 从 `CLAUDE_CODE_SESSION_ID`、恢复后的 ACP 会话从 MCP 配置注入的 `ORBIT_MCP_SESSION_ID` 识别（环境变量中的会话标识必须已存在于 Orbit，未知标识不会创建新会话）；ZCode 等通过 hook 与 MCP 进程的祖先链匹配会话。无法判断调用方时不会匿名发送。

回复回传路径：被回复方若正在 Codex 回合中，回复在该回合结束时由 `Stop` hook 注入；空闲 Codex 通过 `codex queue ... --resume` 启动新回合（`delivered` 仅表示命令退出 0、消息已进入 Codex CLI 队列，不代表模型已处理）；ACP 会话立即投递；其他已安装 hooks 的会话在回合结束时注入（空闲时等到下一回合结束）。MiniMax Code 的 hooks-only 会话不接收跨 Agent 消息。无论自动投递何时完成，发送方始终可以用 `get_replies` 读取。

## 审批与消息

- **审批**：Claude Code / Codex / ZCode 的 `PermissionRequest` 会显示为「待审批」，可在网页面板或 HUD 上允许或拒绝（HUD 上只提供「允许 / 拒绝」两个按钮，对应审批选项中的首个 allow 与 reject 选项；若审批没有明确的允许与拒绝选项，HUD 不显示按钮，需在网页面板处理）。MiniMax Code 的 hooks 审批只在面板与 HUD 显示「等待 MiniMax Code 内审批」，不可操作。
- **消息**：在会话详情底部的回复框输入消息并发送。Claude Code / Codex / ZCode 以及 DSH 通过 `Stop` hook 把排队消息作为续跑指令送回（`{"decision":"block","reason":"..."}`）；MiniMax Code 的 ACP 会话通过 `session/prompt` 发送。
- **消息状态与中断恢复**：消息状态为 `queued`（排队中，等待 Stop hook 注入）、`delivering`（正在发送）、`delivered`（已送达）或 `failed`（失败，`error` 写出原因）；被 `get_replies` 读取而取消的自动投递副本为 `cancelled`。ACP 会话的 `session/prompt` 请求期间保持 `delivering`，成功返回后才标 `delivered`；prompt 失败标 `failed` 并记录错误。ACP 内部队列中尚未被 worker 取出的消息保持 `queued`，worker 真正开始处理时才标 `delivering`；若请求尚未写入 ACP stdin 就失败，标为“消息未发送”。ACP 进程退出时，仍在排队的消息标 `failed`（消息未发送），正在发送的消息标 `failed`（投递结果未确认）；Orbit 重启加载 `state.json` 时，残留的 `delivering` 会归一化为 `failed`（上次投递结果未确认）并写回 `state.json`，同时同步更新跨 Agent 消息与回复的自动投递状态。失败或中断的消息不会自动重试，避免重复投递；需要时重新发送或通过 `get_replies` 读取回复。Codex 空闲投递通过 `codex queue` 执行，默认 2 分钟超时；即使退出 0 标为 `delivered`，也只表示消息已交给 Codex CLI 队列，不代表模型已经处理；超时或非零退出标 `failed`，超时原因会注明“投递结果未确认”。Windows 下超时会通过 Job Object 终止整个 Codex 子进程树。
- **SSE**：面板通过 `/api/events` 实时刷新会话、审批和消息状态。

## MiniMax Code ACP（可选）

ACP 是 **Agent Client Protocol**（Agent 客户端协议）：外部客户端按这套协议启动并驱动一个代码 Agent，接管它的对话和工具调用审批。ACP 模式由 Orbit 作为 ACP 客户端拉起 MiniMax Code 的 ACP 服务，从而在面板中完成工具审批和消息回复；它与 hooks 接入不冲突——hooks 旁观 MiniMax Code 应用里已有的会话，ACP 托管则由 Orbit 自己新开一个会话，平时在 MiniMax Code 应用里聊天无需启动：

1. 准备 `mcode acp`（默认命令）或设置环境变量 `ORBIT_MCODE_ACP_CMD` 覆盖命令，例如 `npx -y @minimax-ai/code-acp acp`。Windows 上通过 `npx` 等 `.cmd`/`.bat` 包装器启动也受支持；首次运行会由 code-acp 自动把 `@minimax-ai/code` 安装到 `~/.minimax-code/acp-releases/`（需要可从 npm 安装原生 SQLite 依赖）。
2. 在面板「MiniMax Code · ACP 托管会话」点击卡片展开设置，填写工作目录与启动命令，再点击「启动托管会话」。
3. 启动后可新建 ACP 会话；审批和消息都通过 ACP JSON-RPC 完成。MiniMax 原生 hooks 仍会写入 `hooks.json`，面板会忽略同一会话由 ACP 和 hooks 产生的重复事件。
4. 跨 Agent 消息：Orbit 在 `session/new` 中向 ACP 会话注入自己的 MCP 服务（`orbit`，`orbit.exe mcp --client=minimax-code`），因此 ACP 托管会话拥有 `list_sessions`、`send_message`、`get_replies`，可以与其他 Agent 会话互发消息；回复提示里的工具名为 `mcp__orbit__send_message`。恢复会话（`session/resume`）时会在 MCP 配置的 `env` 中注入 `ORBIT_MCP_SESSION_ID=<sessionId>`，并在发起恢复前清空旧 `HookPIDs`，避免重启后依赖 hook 祖先链或误用旧进程链。ACP 会话同时触发的 MiniMax 原生 hooks 只用于记录识别 MCP 调用方的进程链，不再更新会话状态，避免与 ACP 事件重复。

## 命令行

```text
orbit [serve] [--no-hud] [--no-tray] [--no-browser] [--port N]
orbit mcp [--client=<codex|zcode|...>]   （--mcp 为兼容旧配置的等价写法）
orbit hook --agent <claude|codex|zcode|minimax-code|deepseek>
orbit install [--agent <agent>]
orbit uninstall [--agent <agent>]
orbit autostart [status|enable|disable]
orbit status
orbit update [--check] [--prerelease] [--force] [--no-restart]
orbit version
```

`install` / `uninstall` 不带 `--agent` 时作用于全部五个 Agent；对 Codex / ZCode / MiniMax Code 同时维护 hooks 与跨 Agent MCP 配置，并在安装/卸载后打印对应提示（例如 Codex 的 `/hooks` 审核、重启客户端、DSH 桥接插件命令或保留说明）。`mcp` 子命令运行 MCP stdio 服务，通常由客户端按 MCP 配置自动启动（`orbit.exe mcp --client=codex`）。`hook` 子命令供各 Agent 的 hooks 调用：从 stdin 读取事件 JSON，转发到本地服务，任何失败都输出 `{}` 并以 0 退出，不影响宿主 Agent。

## 构建

编译需要 Go 1.24 或更高版本。构建完整 Windows x64 发布包另需 Python 3.11+ 和 npm。

```powershell
go test ./... -count=1
python -B scripts/package_release.py --tag v0.2.1
go run ./cmd/orbit-logo   # 可选：重新导出品牌 PNG / ICO / SVG
```

未注入版本时，`orbit version` 输出 `dev`。正式发布由 `.github/workflows/release.yml` 核对标签和插件版本、构建 Windows 程序、生成 `SHA256SUMS.txt` 并创建 GitHub Release。

`cmd/orbit/rsrc_windows_amd64.syso` 已随仓库提供，用于把 `internal/brand/orbit.ico` 嵌入 `orbit.exe` 的文件资源图标；更换图标后需用 MinGW-w64 的 windres 重新生成再编译：

```powershell
windres -i cmd/orbit/orbit.rc -I internal/brand -O coff -o cmd/orbit/rsrc_windows_amd64.syso --target=pe-x86-64
```

## 更新

[升级与回退指南](docs/distribution.md#升级和回退) · [版本说明](docs/release-0.2.1.md)

`orbit.exe update --check` 查询 GitHub Releases（默认只看稳定版，`--prerelease` 包含预发布）。`orbit.exe update` 下载新的 `orbit.exe`，用发布页的 `SHA256SUMS.txt` 校验 SHA-256，再把当前目录中的 `orbit.exe` 原地替换（先改名为 `orbit.exe.old`，下次启动时清理），因此 hooks 与 MCP 配置里的绝对路径保持不变。存在待审批、进行中的消息投递或运行中的任务时会拒绝升级，除非加上 `--force`。网络失败时只报告错误，不会改动当前程序。也可通过受令牌保护的 `GET /api/update` 与 `POST /api/update` 触发同样的检查与升级。

## 边界与已知限制

- 仅支持 Windows 10 / 11（`windows/amd64`）。支持跨屏停靠，不同 DPI 和独占全屏程序的组合尚未逐一实机验收。
- 网页以桌面宽度为主设计；窄屏布局（860×820 与 390×844）已用无头 Chrome 验收，未在真实手机浏览器或触屏设备上验收。
- 跨 Agent 消息、任务与设置数据只保存在本机 `%LOCALAPPDATA%\Orbit`；服务只监听 `127.0.0.1`，`/api/*` 需要访问令牌，并校验回环 `Host` / `Origin`。
- MiniMax Code 原生 hooks 的审批只能在 MiniMax Code 内处理；面板与 HUD 可直接操作审批的只有 Claude Code / Codex / ZCode 与 ACP 托管会话。
- 干净 Windows 机器上的首次运行提示（UAC / SmartScreen / 杀毒软件）尚未实测：当前构建未嵌入 UAC manifest（64 位程序默认 `asInvoker`，预期不弹 UAC），SmartScreen 与杀软提示取决于是否带 MOTW 及目标机设置；手工核对清单见 [docs/verification.md](docs/verification.md)。
- 未在本机真机验证：Claude Code、DeepSeek Harness 与 `mcode` CLI 的真实会话流程；Codex 交互式会话中的消息续跑（按官方 hooks 文档实现并有接口级测试）；重启客户端后真实 Codex / ZCode 会话之间的完整跨 Agent 来回对话；真实卸载 WebView2 Runtime 的回退路径（已用模拟方式验证自动回退 Edge）；真实 WebView2 面板窗口内的逐项交互（多由无头 Chrome、离屏渲染与单测覆盖）。
- 完整的已验证清单（逐项测试与验收记录）与未验证边界见 [docs/verification.md](docs/verification.md)。

## 许可与品牌

Copyright (c) 2026 Aiys Explore。软件代码采用 [MIT](LICENSE)，Orbit 品牌、Logo 与原创角色美术[单独保留权利](BRANDING.md)。第三方素材沿用各自的许可。
