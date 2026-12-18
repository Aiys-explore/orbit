# Orbit

Windows 本地 Agent 小助手：一个置顶的悬浮灵动岛 HUD + 深色霓虹风网页面板 + 托盘图标（仅监听 `127.0.0.1`），集中查看各 Agent 的会话状态、处理工具审批、给会话追加消息，并通过 MCP 让各 Agent 会话互相发送消息和回复。

支持 **Claude Code、Codex、ZCode、MiniMax Code、DeepSeek Harness**。不包含工作树、终端、任务编排或多 Agent 调度。

## 快速开始

从源码首次运行前先构建（需要 Go 1.24 或更高版本，详见下方「构建」）：

```powershell
go build -o orbit.exe ./cmd/orbit
.\orbit.exe
```

默认行为：启动本地服务、显示悬浮灵动岛 HUD 与托盘图标，并在 daemon 进程内的原生 WebView2 窗口（Microsoft Edge WebView2 Runtime，使用独立数据目录 `panel-webview2` 与精简浏览器参数）中打开面板；WebView2 运行时不可用、平台不支持（仅 `windows/amd64`）或创建失败时，自动回退 Microsoft Edge 应用窗口（无地址栏与标签页，独立配置目录 `panel-edge`），二者都不可用时回退默认浏览器。再次运行会复用已经运行的实例，并将已打开的面板窗口带到前台。

```powershell
.\orbit.exe serve --no-hud --no-tray --no-browser --port 18765
.\orbit.exe status
.\orbit.exe version
.\orbit.exe help
```

- 数据目录：`%LOCALAPPDATA%\Orbit`（可用 `ORBIT_DATA_DIR` 覆盖），包含 `daemon.json`（PID、端口、访问令牌）、`state.json`、`settings.json`、`hud.json`（悬浮 HUD 停靠位置、胶囊大小与外观）、`actions.log`（点击会话动作的 JSONL 记录）、`panel-webview2`（WebView2 面板用户数据目录）、`WebView2Loader.dll`（从 `orbit.exe` 内嵌的官方 x64 loader 解出的文件），以及 `panel-edge`（Edge 回退窗口的独立配置目录）。
- 面板地址会带令牌参数打开；令牌也会在 `daemon.json` 中。静态页面本身不含数据，`/api/*` 与 `/api/events` 需要令牌（`X-Orbit-Token` 请求头、`Authorization: Bearer` 或 `?token=`）。
- 托盘右键菜单：打开面板 / 退出。
- 不需要悬浮 HUD 时可使用 `--no-hud` 或环境变量 `ORBIT_NO_HUD=1`。
- 面板引擎默认 WebView2；可用环境变量 `ORBIT_PANEL_ENGINE=edge` 强制回退 Edge 应用窗口，`ORBIT_PANEL_ENGINE=browser` 直接使用默认浏览器。

## 品牌与图标

- 应用图标：透明底的 Orbit 标记——倾斜的轨道环 + 轨道上的卫星点 + 贯穿环心的脉冲波形，不含方形底板，可直接叠在任意亮暗背景上。SVG 源文件与透明 PNG 保存在 `docs/brand/orbit-icon.svg`、`docs/brand/orbit-icon.png`。
- `internal/brand` 是品牌资产与几何的单一来源：`mark.go` 用同一份 64×64 网格几何与有向距离描述标记，`go:embed` 嵌入 `logo.png`（512×512 透明 PNG）与 `orbit.ico`（16/24/32/48/64/128/256 多尺寸），对外提供 `PNG()` 与 `ICO()`；`go run ./cmd/orbit-logo` 可从同一几何重新导出 PNG、ICO、SVG 与文档副本。
- HUD 左侧 Logo 按当前主题调色板矢量绘制（暗夜：青 → 蓝 → 紫 → 粉；日光：深青 → 蓝 → 紫 → 玫红；暖纸：墨绿 → 琥珀 → 棕 → 玫红），不带方块底，配各主题的柔光；悬停面板头部使用同款。托盘图标由 `internal/tray` 从 `brand.ICO()` 按系统小图标尺寸加载。
- 网页面板页头使用同一几何的内联 SVG，渐变由主题变量 `--logo-a`…`--logo-d` 控制，已去掉原来的方形描边环；`/brand-icon.png` 与 `/favicon.ico` 提供透明 PNG/ICO。

## 悬浮灵动岛 HUD

启动后会在主屏顶部居中显示一个置顶、不抢焦点的胶囊（透明像素可穿透点击；仅支持主屏工作区）。

- **外观**：玻璃质感胶囊 + 由已接入 Agent 品牌色组成的霓虹渐变描边、外发光与流动高光；等待审批时叠加琥珀色呼吸脉冲。左侧是透明底的 Orbit 轨道环 + 脉冲波形 Logo（随主题变色），中间是每个 Agent 的色块角色（把 logo 融合成纯色块、不画身体也不放白色脸盘：Claude 橙色星芒团、Codex 绿色六瓣团、ZCode 紫色圆角 Z、MiniMax 粉橙渐变波浪块、DeepSeek 蓝色鲸鱼块；未识别的 Agent 使用灰蓝圆角机器人块），色块上直接画一对参考图里 grokbot 风格的小眼（竖药丸眼、弯弧笑眼，出错时 `× ×`），右侧是状态摘要（按优先级显示 `N 待审批` / `N 工作中` / `N 出错` / `N 已完成` / `N 个会话` / `待命`）。
- **多套主题**：右键菜单「外观」可切换 **跟随系统 / 暗夜 / 日光 / 暖纸**；默认「跟随系统」，读取 Windows 应用亮暗设置（`AppsUseLightTheme`）并约每秒检查一次，系统切换亮暗时 HUD 实时跟随。暗夜保持深色霓虹，日光为浅色玻璃 + 深色文字，暖纸为米色纸感；三套主题的文字配色按 WCAG 对比度校准（正文、次要、弱化文字与状态色相对各表面渐变的对比度均 ≥ 5:1，允许/拒绝按钮与胶囊「Agent 内审批」标签 ≥ 4.5:1）。选择写入 `hud.json` 的 `theme` 字段，重启后保持。
- **状态动画**：表情全部由眼睛承担，色块随状态变化动作——待命漂浮、竖药丸眼眨动；工作中斜眼专注 + 色块轻晃起伏 + 轨道点；等待审批瞪大竖眼 + 色块弹跳 + 琥珀光圈 + `!` 徽标；完成弯弧笑眼 + 色块跳动 + 绿色 `✓`；出错 `× ×` 眼 + 摇头抖动 + 红色 `!`。出现新消息或新的会话事件（如 `UserPromptSubmit`、`PermissionRequest`、`Stop`）时，对应的 Agent 眼睛上下弹动并弹出气泡。这是对活动与消息的视觉表现，不是 Agent 之间的真实对话。
- **悬停展开**：鼠标在胶囊上停留约 140ms 后面板展开（移开约 280ms 后收起）。面板显示最近 2 条待审批（每条有「允许」/「拒绝」按钮，不可在 HUD 解决的显示「Agent 内审批」）、最多 4 条会话（显示 Agent、标题与状态，点击任意会话打开网页面板；标题优先显示各 Agent 应用内标题，不回退提示词或最近回复，取不到应用内标题时显示会话 ID / 未命名会话），超出部分显示「还有 N 条…」；底部在操作后显示结果提示（如「已允许」「已拒绝」）。
- **点击互动与快捷操作**：单击胶囊时保留轻跳 / 青色波纹 / 所有 Agent 色块依次跳起、弯弧笑眼、星星与冒泡 / 状态短语（「在呢 / 嗨 / 嗯？ / 收到」）的互动，同时弹出停靠在胶囊内侧的「快捷操作」盘（约 340px 宽）：
  - 有等待审批的会话时，顶部显示当前一条待审批卡片（标题、摘要与「允许 / 拒绝」按钮，直接在 HUD 解决真实审批；不可在 HUD 解决的显示「Agent 内审批」）；多条待审批时可用右上角 `‹ ›` 翻页，底部提示操作结果（「已允许 / 已拒绝 / 需在 Agent 内审批」等）。
  - 下方三行快捷操作：「打开面板」打开/聚焦网页面板；「复制最近回复」把最近一条会话的回复写入 Windows 剪贴板并提示「已复制最近回复」；「切换外观」按 跟随系统 → 暗夜 → 日光 → 暖纸 循环切换并立即持久化。
  - 快捷操作盘打开时不展开悬停面板；再次点击胶囊或鼠标移出胶囊与操作盘约 280ms 后自动收起。演示模式下审批与打开面板只给演示提示，复制与外观切换可用。
- **拖动停靠**：按住胶囊拖动会实时吸附到最近的工作区边缘（上 / 下 / 左 / 右），松手后位置保存到 `hud.json`，下次启动自动恢复。
- **滚轮缩放**：鼠标停在胶囊上滚动滚轮可实时缩放胶囊（70%–140%，每格 5%）；只缩放胶囊，展开面板保持原大小与可读字号；胶囊状态文字（含点击短语）使用微软雅黑 UI 常规字重（Regular 400），基准 14px、字号下限 13px，缩到 70% 时不再跟着缩小，保持清晰可读；大小随位置一起保存到 `hud.json`，拖动与「重置位置」不会改变大小。
- **字体清晰度**：GDI 文本统一使用微软雅黑 UI 的实际常规字重（Regular 400），不启用粗体也不使用中间字重，避免 Windows 合成伪粗体把笔画糊在一起；展开面板（448px 宽）与快捷操作盘的字号整体提升 1–2px，通过字号、颜色与留白区分层级。
- **演示模式**：右键菜单勾选「演示模式」后，HUD 每 3 秒循环展示 **待命 → 工作中 → 待审批 → 完成 → 出错** 五种状态（胶囊摘要、Agent 图标状态与动画、展开面板里的会话与审批卡片同步变化）。演示期间仍可点击「允许 / 拒绝」与会话行，但只显示「演示模式：…」提示，不会写入真实数据；退出演示后立即恢复实时状态。
- **右键菜单**：打开面板 / 重置位置 / 重置大小（显示当前百分比）/ 外观（跟随系统 / 暗夜 / 日光 / 暖纸，当前项带勾选）/ 演示模式（勾选开关）/ 退出 HUD（退出 HUD 会同时结束本地服务）。
- **实现**：HUD 本身使用纯 Go 软件光栅器 + GDI 文本蒙版 + Win32 分层窗口（`UpdateLayeredWindow`），不使用 WebView 或第三方 Go 依赖；Agent 色块角色由 `internal/hud/characters_windows.go` 绘制（Claude 星芒团、Codex 六瓣团、ZCode 圆角 Z、MiniMax 渐变波浪块与通用机器人块为纯矢量，其中 ZCode 原标为单色模板，这里取紫色以便在亮/暗背景都可辨；DeepSeek 复用 `internal/agentlogo` 内嵌的官方蓝鲸 PNG，并用品牌蓝补上原 logo 的眼部镂空）；眼型统一为药丸、弯弧与 `×` 三组（参考图 grokbot 风格），按状态切换。官方 Agent Logo 资源同时通过 `/logo/<agent>` 提供给网页面板，署名见 `internal/agentlogo/NOTICE.md`。

## 网页面板

- 默认在 daemon 进程内的原生 WebView2 窗口中打开：`internal/webview2` 用纯 Go 手写最小 COM 绑定（`ICoreWebView2Environment` / `ICoreWebView2Controller` / `ICoreWebView2` 与创建回调），内嵌 Microsoft 的 x64 `WebView2Loader.dll`（首次使用解到数据目录，见 `internal/webview2/NOTICE.md`），创建 1200×820 的 Win32 窗口（窗口类 `OrbitPanelWindow`、标题 `Orbit`、Orbit 品牌图标，可缩放）。WebView2 使用独立数据目录 `panel-webview2` 并传入与 Edge 回退相同的精简浏览器参数（`--disable-component-extensions-with-background-pages`、`--disable-background-networking`、`--disable-component-update`、`--disable-sync`、`--disable-default-apps`、`--disable-extensions`、`--no-service-autorun`、`--disable-gpu`）；关闭面板窗口会关闭 WebView2 控制器并释放全部 `msedgewebview2.exe` 进程，daemon 继续运行，之后可再次打开。
- 启动、HUD 右键「打开面板」、点击会话、快捷操作盘「打开面板」、托盘「打开面板」与再次运行 `orbit.exe` 均复用同一个面板窗口并带到前台：再次运行产生的短命 CLI 进程通过受令牌保护的 `POST /api/panel/open` 通知运行中的 daemon 打开或聚焦窗口，自己不再持有窗口。WebView2 仅在 `windows/amd64` 上启用；WebView2 Runtime 缺失、平台不支持或环境/控制器创建失败时，自动回退 Microsoft Edge 应用窗口（`msedge.exe --app=... --user-data-dir=<数据目录>\panel-edge` 加同一组精简参数，拥有独立任务栏窗口、无地址栏与标签页；标题 `Orbit` / `Orbit · 连接中` / `Orbit · 未连接`，失效旧窗口由新窗口替换，启动单飞锁与跨进程命名信号量启动槽避免重复窗口），Edge 也失败时回退默认浏览器。设置 `ORBIT_PANEL_ENGINE=edge` 可直接跳过 WebView2 使用 Edge 窗口。
- 分为「工作台」（待审批、会话与详情、消息流转）、「路线图」（会话泳道时间轴）与「接入与设置」（Agent 接入卡片、MiniMax Code ACP 托管会话）三个视图，切换时带滑片与淡入缩放动画（`viewIn` / `sectionIn` 与导航滑片过渡）。
- 主题：顶部菜单提供「跟随系统 / 暗夜 / 日光 / 暖纸」四种外观，选择写入浏览器本地 `localStorage`；「跟随系统」随 Windows 亮暗设置实时切换。页头 Logo 为透明底内联 SVG，渐变随主题变量切换。
- 每个 Agent 显示与 HUD 同款的色块角色（内联 SVG：Claude 星芒团、Codex 六瓣团、ZCode 圆角 Z、MiniMax 渐变波浪块与通用机器人块为矢量；DeepSeek 引用 `/logo/deepseek` 并用同色圆补上眼部镂空；grokbot 风格的药丸/弯弧/`×` 眼睛按状态切换，说话与点击时眼睛弹动）；点击任意角色会播放跳起 / 弯弧笑眼互动并冒泡（不会触发所在行的选择）；SSE 更新采用增量渲染，不会打断动画或输入焦点。
- 会话按 Agent 分组为极简列表，默认只显示状态点、标题、必要的状态徽标与最近活动时间；组头显示会话数、实时状态摘要与最近活动时间，点击组头可收起/展开（折叠状态保存在 `localStorage`）。
- 点击会话行在右侧展开详情（窄屏为列表/详情切换）：显示所属文件夹、模型、会话 ID（仅标识，支持复制，当前版本不是可跳转链接）、最近活动、正在执行的工具、最近一条消息、回复框，以及该会话与其他会话的引用/流转记录。回复草稿在 SSE 增量更新中保持焦点和内容。
- 会话行右侧的 `↗` 按钮触发跳转：Codex 通过已注册的 `codex://threads/<uuid>` 协议打开对应线程；ZCode 与 MiniMax Code 没有会话级深链，改为尝试把对应应用窗口带到前台；其他 Agent 不显示跳转按钮。列表中的会话标题优先显示各 App 内的名称：Codex 读取 `%USERPROFILE%\.codex\session_index.jsonl`（或 `CODEX_HOME` 下同名文件）的 `thread_name`；ZCode 只读查询 `%USERPROFILE%\.zcode\v2\tasks-index.sqlite` 的 `tasks` 表（有 `title_overridden` 时用 `title`，否则用 `cli_title`）；MiniMax Code 只读查询 `%USERPROFILE%\.minimax\v2\sqlite\runtime-state.sqlite` 的 `local_runtime_sessions.title`。两个 SQLite 均通过 Windows 内置 `winsqlite3.dll` 以只读方式打开，不会修改数据库或 `-wal` / `-shm` 文件；取不到标题时回退 hook 标题或 UUID。每次点击的 agent / action / ok / reason 追加写入数据目录的 `actions.log`。
- Codex 桌面应用自己生成的后台线程（例如输入框「建议下一条用户消息」的线程，其 `UserPromptSubmit` 提示词以 `This is an app-generated request` 开头）会被标记为内部线程：仍在状态里跟踪，但不显示在会话列表、HUD/MCP 统计中，也不能作为 MCP 发送目标；正常但未进入 `session_index.jsonl` 的无标题 Codex 会话不受影响。
- 消息流转：`/api/state` 的 `agentMessages` 暴露最近 60 条跨会话互发线程（回复嵌套在父消息中）。面板把它们与「我的回复」合并为时间线，展示发送方 → 接收方、发送/回复状态（排队中、发送中、已送达、失败、待回复、已回复）、回复引用与原文；点击节点或引用可跳到对应会话详情。新消息到达时播放飞行动画并让相关 Agent 图标说话；发送中/排队中的连线带流动光点。
- 路线图（轻量版）：独立「路线图」视图按会话绘制 SVG 泳道时间轴，数据来自 Orbit 自身 hooks 事件（`prompt` / `tool` / `tool_done` / `approval` / `approval_resolved` / `stop` / `subagent_start` / `subagent_stop` / `session_start` / `session_end` / `compact`）以及 ACP 托管会话的 prompt / 工具调用 / 结束事件，并在泳道之间叠加跨 Agent 消息弧线（排队中、失败、回复与普通消息）。工作会话按事件序列推导「工作中 / 等待审批」条带，活跃会话延伸到当前时间；节点用形状区分提示词、工具、审批、结束与子任务等类型。时间范围有「自动」（依次取能覆盖全部记录的最小范围：最近 30 分钟 → 2 小时 → 24 小时 → 全部）与手动 `30m / 2h / 24h / 全部`；点击节点或弧线显示详情（时间、会话、状态、原文摘要）并可跳到会话，点击左侧泳道标签直接打开该会话详情；悬停/选中态与空态都有独立样式，浅色与深色主题自适应。事件历史随 `state.json` 持久化：每会话保留最近 60 条、快照全局保留最新 600 条（防止 SSE 负载过大），内部后台线程（Codex app-generated）不记录也不显示，30 天清理会话时同步清理历史；旧版 `state.json` 没有历史时按会话的 `LastEvent / LastEventAt` 补一条真实单点事件。限制：不解析各客户端 transcript/SQLite，因此没有 token/费用曲线，也没有子 Agent 精确并行泳道；Codex 默认未安装 `PreToolUse` / `PostToolUse`，其泳道只呈现会话级事件。
- 为避免历史记录无限增长，服务启动时及之后每小时清理 30 天内无活动且不处于「工作中 / 等待审批」、没有待处理审批或排队消息的会话；清理结果写回 `state.json`。
- 顶部导航的「待审批」角标实时显示待处理数量；首次打开需要 URL 中的访问令牌（或手动输入令牌）。

## 接入 Agent

在面板「Agent 接入」卡片点击 **安装 hooks** 即可；也可以在命令行执行 `orbit.exe install --agent <agent>`。卸载只移除本应用自己的 handler，不修改其他设置。对 Codex 和 ZCode，`install` / `uninstall` 还会同时维护跨 Agent MCP 配置（见下一节）。

| Agent | 配置文件 | 说明 |
| --- | --- | --- |
| Claude Code | `%USERPROFILE%\.claude\settings.json`（或 `CLAUDE_CONFIG_DIR`） | 使用官方文档确认的 exec form（`command` + `args`）与 `PermissionRequest` / `Stop` 输出格式；支持审批、状态和 Stop 消息注入 |
| Codex | `%USERPROFILE%\.codex\hooks.json`（或 `CODEX_HOME`） | 写入 `SessionStart / UserPromptSubmit / PermissionRequest / Stop / SessionEnd`（`SessionEnd` 按 Codex 限制使用 3 秒超时并同步执行）；需在 Codex 中打开 `/hooks` 审核并允许这些 hooks，之后每次改动 handler 需要重新信任 |
| ZCode | `%USERPROFILE%\.zcode\cli\config.json`（或 `ZCODE_CONFIG_DIR`） | `process` runner，支持审批与 Stop 消息注入 |
| MiniMax Code | `%USERPROFILE%\.minimax\hooks.json`（或 `MINIMAX_DATA_DIR`） | hooks 模式只跟踪状态，人工审批仍在 MiniMax Code 内；ACP 模式支持网页审批与回复 |
| DeepSeek Harness | `%USERPROFILE%\.dsh\hooks.json`（或 `DSH_HOME`） | 依赖 DSH 的 Claude Code hooks 桥接插件，见下文 |

### Codex

- 消息投递：会话处于工作中或等待审批时，消息在 `Stop` hook 通过 `decision: "block"` 续跑注入；会话空闲或已完成时通过 `codex queue --thread <id> --message <text> --resume` 加入线程。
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

> **从旧版本迁移**：本应用由 Agent HUD 改名而来。旧版 Agent HUD（`agent-hud.exe`）与早期 Agent HUD Go（`agent-hud-go.exe`）写入的 handler 不会被本应用接管、修改或删除，卸载时也会保留；它们需要先在旧版中卸载，再重新执行 `orbit.exe install`（或在面板重新安装 hooks）。数据目录已改为 `%LOCALAPPDATA%\Orbit`，不会读取旧目录的状态与设置。托盘与 HUD 的窗口类名、API 令牌请求头（`X-Orbit-Token`）、DSH 挂载 id（`orbit-hooks`）均已随改名更新。

## 跨 Agent MCP

Orbit 内置 MCP stdio 服务，让一个 Agent 会话调用另一个 Agent 会话，并把对方的回复带回原会话。

`orbit.exe install --agent codex` / `--agent zcode` 会在安装 hooks 的同时写入 MCP 条目（server key 保持 `agent-hud`，兼容现有工具名）：

- Codex：`%USERPROFILE%\.codex\config.toml` 的 `[mcp_servers.agent-hud]`，`command` 指向 `orbit.exe`，`args = ["mcp", "--client=codex"]`。
- ZCode：`%USERPROFILE%\.zcode\cli\config.json` 的 `mcp.servers.agent-hud`，`args = ["mcp", "--client=zcode"]`。

只修改本应用的条目，保留其他 MCP 配置与 JSON/TOML 格式；旧版 `agent-hud.exe` 条目不会被自动接管，需执行新版安装后才会更新。修改后重启对应客户端生效（Codex 还需在 `/hooks` 中重新信任变更过的 hooks）。

工具：

- `list_sessions`：列出最近 24 小时活跃的主会话以及自身会话。每项包含 `id`、`client`、`title`、`project`、`state`、`model`、`reachable`、`reason`、`steerable`、`self`。`reachable` 为 `true` 表示现在可投递，`false` 表示不可投递并附原因，`null` 表示会话空闲、要等到下一回合结束时才能注入。
- `send_message`：向 `to` 发送 `text`；`reply_to` 用于回复一条收到的消息（可省略 `to`，默认回到原发送方）。不带 `reply_to` 的新消息默认要求对方回复；带 `reply_to` 的回复默认不再要求回复，传 `require_reply: true` 才会附上要求继续回复的尾行。兼容旧参数 `delivery: "queue"`；`delivery: "steer"` 会被明确拒绝，`model` 与 `replaces` 暂不支持。消息首行带 `[Orbit · 来自 <客户端> · <消息 id> · 会话 <会话 id>]`，要求回复时末行给出对应客户端的 `send_message` 工具名和 `reply_to`。
- `get_replies`：读取自己发出的消息的回复，支持 `id`、`wait`（0–20 秒长轮询）和 `again`。回复到达后保留 1 小时；`state` 为 `waiting` / `replied` / `read` / `expired` / `refused` / `notKept`。返回尚未自动投递的回复时会取消排队中的自动投递副本，避免重复；已自动投递或已读的回复标记为 `read`。

调用方识别：Codex 从调用 `_meta` 中的线程标识识别；Claude Code 等从会话环境变量识别；ZCode 等通过 hook 与 MCP 进程的祖先链匹配会话。无法判断调用方时不会匿名发送。

回复回传路径：被回复方若正在 Codex 回合中，回复在该回合结束时由 `Stop` hook 注入；空闲 Codex 通过 `codex queue ... --resume` 启动新回合；ACP 会话立即投递；其他已安装 hooks 的会话在回合结束时注入（空闲时等到下一回合结束）。MiniMax Code 的 hooks-only 会话不接收跨 Agent 消息。无论自动投递何时完成，发送方始终可以用 `get_replies` 读取。

## 审批与消息

- **审批**：Claude Code / Codex / ZCode 的 `PermissionRequest` 会显示为「待审批」，可在网页面板或 HUD 上允许或拒绝（HUD 上只提供「允许 / 拒绝」两个按钮，对应审批选项中的首个 allow 与 reject 选项；若审批没有明确的允许与拒绝选项，HUD 不显示按钮，需在网页面板处理）。MiniMax Code 的 hooks 审批只在面板与 HUD 显示「等待 MiniMax Code 内审批」，不可操作。
- **消息**：在会话详情底部的回复框输入消息并发送。Claude Code / Codex / ZCode 以及 DSH 通过 `Stop` hook 把排队消息作为续跑指令送回（`{"decision":"block","reason":"..."}`）；MiniMax Code 的 ACP 会话通过 `session/prompt` 发送。
- **SSE**：面板通过 `/api/events` 实时刷新会话、审批和消息状态。

## MiniMax Code ACP（可选）

ACP 是 **Agent Client Protocol**（Agent 客户端协议）：外部客户端按这套协议启动并驱动一个代码 Agent，接管它的对话和工具调用审批。ACP 模式由 Orbit 作为 ACP 客户端拉起 MiniMax Code 的 ACP 服务，从而在面板中完成工具审批和消息回复；它与 hooks 接入不冲突——hooks 旁观 MiniMax Code 应用里已有的会话，ACP 托管则由 Orbit 自己新开一个会话，平时在 MiniMax Code 应用里聊天无需启动：

1. 准备 `mcode acp`（默认命令）或设置环境变量 `ORBIT_MCODE_ACP_CMD` 覆盖命令，例如 `npx -y @minimax-ai/code-acp acp`。
2. 在面板「MiniMax Code · ACP 托管会话」区域填写工作目录与启动命令，点击「启动托管会话」。
3. 启动后可新建 ACP 会话；审批和消息都通过 ACP JSON-RPC 完成。MiniMax 原生 hooks 仍会写入 `hooks.json`，面板会忽略同一会话由 ACP 和 hooks 产生的重复事件。

## 命令行

```text
orbit [serve] [--no-hud] [--no-tray] [--no-browser] [--port N]
orbit mcp [--client=<codex|zcode|...>]   （--mcp 为兼容旧配置的等价写法）
orbit hook --agent <claude|codex|zcode|minimax-code|deepseek>
orbit install [--agent <agent>]
orbit uninstall [--agent <agent>]
orbit status
orbit version
```

`install` / `uninstall` 不带 `--agent` 时作用于全部五个 Agent；对 Codex / ZCode 同时维护 hooks 与跨 Agent MCP 配置。`mcp` 子命令运行 MCP stdio 服务，通常由客户端按 MCP 配置自动启动（`orbit.exe mcp --client=codex`）。`hook` 子命令供各 Agent 的 hooks 调用：从 stdin 读取事件 JSON，转发到本地服务，任何失败都输出 `{}` 并以 0 退出，不影响宿主 Agent。

## 构建

需要 Go 1.24 或更高版本，无第三方 Go 依赖：

```powershell
go test ./... -count=1
go build -o orbit.exe ./cmd/orbit
go run ./cmd/orbit-logo   # 可选：重新导出品牌 PNG / ICO / SVG
```

## 已实现与未验证边界

**已验证**

- `go test ./...`：状态存储、hook 输入解析与输出格式、各 Agent 配置安装/卸载（含旧版 Agent HUD / 早期 Agent HUD Go handler 保留不接管）、HTTP API 与 SSE（含 `POST /api/panel/open` 的令牌校验与回调触发）、品牌图标嵌入与 PNG/ICO 校验、网页品牌位与图标路由、ACP 客户端（使用 fake ACP 服务验证审批与消息）、托盘窗口创建与退出；HUD 的停靠计算与持久化、胶囊缩放归一化与滚轮步进、70%/100%/140% 下四边布局与命中区域（面板尺寸保持不变）、状态聚合、审批选项映射、消息/事件说话检测、画布光栅与裁剪、文本蒙版、场景渲染、操作回调、真实分层窗口创建与 `Run`/`Quit` 退出；WebView2 宿主的内嵌 loader 校验/解出、x64 架构门槛、COM 回调的 `QueryInterface`/引用计数与 `HRESULT` 判定；Edge 应用窗口参数（含精简参数）与可执行文件查找、面板窗口标题分类（`Orbit` / `Orbit · 连接中` / `Orbit · 未连接`）、启动单飞锁与跨进程命名信号量启动槽。
- 跨 Agent MCP：`list_sessions` / `send_message` / `get_replies` 的工具 schema、MCP 协议握手与工具调用、调用方识别（Codex `_meta`、Claude 环境变量、进程祖先链）、长轮询、回复保留与过期、已读/取消重复投递、拒绝发给自身或不可达会话、拒绝 `steer` / `model` / `replaces`、daemon 不可用提示。
- 临时配置目录下的真实可执行文件端到端：hook shim 调用、审批等待/返回、排队消息在 Stop hook 注入、面板安装/卸载 hooks、单实例复用、托盘优雅退出、PowerShell 编码命令包装 stdin 转发、网页桌面宽度验收。
- 跨 Agent 对话测试（`go test ./...` 已提交）：MCP 协议握手与工具调用（Codex `_meta`、Claude 环境变量、daemon 不可用）、调用方识别与不跨客户端匹配、会话列表、双向发送与回复状态（`waiting`/`replied`/`read`/`expired`/`refused`）、长轮询与等待上限、拒绝发给自己或不可达会话、拒绝 `steer`/`model`/`replaces`、Stop hook 注入排队消息、Codex 活跃会话走 Stop 续跑、空闲会话走 `codex queue --thread ... --message ... --resume` 投递（Windows 下分别覆盖纯 `.cmd` 批处理桩与同目录 `.ps1` 优先两种 shim，修复了 `cmd.exe /c` 参数被写成字面 `\"` 导致 `is not recognized` 的问题）；Codex TOML 与 ZCode JSON 的 MCP 安装/卸载保留其他条目、注释与空行，不接管旧 `agent-hud.exe` 条目。双客户端真实可执行文件互发仅做过临时配置目录验证，未固化为仓库测试（见下方「未在本机真机验证」）。
- 真实 daemon 与真实 Codex/ZCode 配置下：`orbit status` 正常，`orbit.exe mcp --client=codex` / `--client=zcode` 的 `list_sessions` 能读回真实会话状态。
- 路线图时间线（`go test ./...` 已提交）：hooks 事件与审批流转按顺序记录（`prompt` / `tool` / `approval` / `approval_resolved` / `stop` 的标签、摘要、状态、引用与时间戳，审批过期与取消同样落事件且不重复）；每会话 60 条环形上限与快照全局 600 条上限、超限保留最新；内部会话不记录也不进入快照；时间线随 `state.json` 持久化并在重载后不产生 ID 冲突、旧 `state.json` 按 `LastEvent` 补种单点事件、会话清理同步移除历史；HTTP 接口空状态返回 `timeline: []`、完整 hook 流程后 `/api/state` 返回 5 条预期事件，首页/脚本/样式包含路线图视图。无头 Edge（CDP）在临时实例上验收了路线图视图的浅色与深色主题（7 条泳道、32 个事件节点、11 条工作/等待条带、4 条消息弧线，无横向溢出），点击事件节点弹出详情并出现「在会话中查看」，点击泳道标签跳回工作台并打开对应会话详情，切到「全部」范围后范围按钮与说明同步更新。
- HUD 悬停面板会话标题：优先显示各 Agent 应用内标题（`appTitle`），不回退提示词首行或最近回复，无应用内标题时显示会话 ID / 「未命名会话」；`sessionTitle` 单测覆盖三种分支，真实 daemon `/api/state` 返回的会话已带 `appTitle`；HUD 快照与网页面板共用标题缓存（后台每 5 秒刷新一次），HUD 回调只读缓存，10Hz 轮询不会反复打开标题库或阻塞 HUD 线程。
- 会话列表改版：按 Agent 分组渲染、组头收起/展开与 `localStorage` 持久化、刷新后保持折叠状态、SSE 触发重新渲染时回复输入框保持焦点与草稿；`POST /api/sessions/open` 的 Codex UUID 深链与非法 ID / 打开失败提示、ZCode / MiniMax Code 窗口前置成功与失败分支、其他 Agent 不支持提示、缺失会话 404；只读窗口查找在真实运行中的 ZCode 与 MiniMax Code 窗口上匹配到对应进程；Codex 会话标题从 `session_index.jsonl` 取最新 `thread_name`（重复 id 后写覆盖、空白名称回退、不影响其他 Agent）；ZCode 标题读取 `tasks-index.sqlite`（`title_overridden=1` 用 `title`，否则用 `cli_title`），MiniMax Code 标题读取 `runtime-state.sqlite` 的 `local_runtime_sessions.title`，缺失或空白时回退 hook 标题，`/api/state` 与 MCP `list_sessions` 同步生效；打开动作写入 `actions.log`（成功无 reason、失败带 reason 与时间戳）。
- Codex 内部后台线程过滤：提示词识别（仅 Codex，提示词以 `This is an app-generated request` 开头）、`internal` 标记持久化、Stop 改写最近消息后仍保持隐藏、旧 `state.json` 无标记时按标题/最近消息回退识别、非 Codex 同名提示词不受影响、正常无标题 Codex 会话照常保留。
- 30 天非活跃会话清理：保留工作中、等待审批、待处理审批、排队消息以及恰好 30 天边界的会话，超期空闲/已完成会话被删除并持久化。
- 临时实例下的真实 HUD 交互：置顶分层窗口无边框定位；悬停展开面板；鼠标停在胶囊上滚轮缩放（120 刻度 = 5%）并写入 `hud.json`；点击「允许」后对应 Claude Code 审批 hook 返回 `behavior: allow`，点击「拒绝」后 Codex 审批 hook 返回 `behavior: deny`；拖动停靠到左侧、底部、右侧并写入 `hud.json`（左侧/右侧停靠时面板向内侧展开）；面板溢出提示（「还有 N 条待审批」「还有 N 个会话」）；空闲状态 CPU 约为单核 5%；HUD 四套外观（跟随系统 / 暗夜 / 日光 / 暖纸）的渲染、主题解析、右键菜单命令映射、切换持久化与旧 `hud.json` 兼容（缺省回退跟随系统）；HUD 演示模式（五阶段循环顺序与时长、各阶段视图与胶囊摘要、开启/退出恢复真实视图、演示下点击审批与会话不触碰真实 Store）；点击胶囊的轻跳 / 波纹 / 说话冒泡 / 状态短语互动；胶囊摘要 `N 出错` / `N 已完成` 文案与优先级；五阶段与点击互动的离屏渲染预览；70% 缩放下胶囊状态文字最小 13px（`statusFontPx` 各缩放档下限、胶囊宽度按最小字号测量且宽于 9px 宽度、胶囊在画布内）；GDI 字重归一（所有请求字重统一使用真实 Regular 400 且测量一致，不启用粗体、避免伪粗体）；三主题文字对比度回归（正文、次要、弱化文字、状态色相对胶囊/面板/卡片渐变各 stop 的最低对比度，拒绝按钮常态与悬停态、白字绿色允许按钮及胶囊「Agent 内审批」标签均达标）；面板与快捷盘提示文案在各自宽度内不被截断；Agent 色块 + grokbot 眼角色（六款色块轮廓与品牌配色、五状态 + 说话 + 点击反应、点击反应错峰与过期、HUD 胶囊 / 面板 / 浅色与深色预览、网页面板暗夜与日光矩阵及点击反应截图）；透明底 Orbit 标记（几何 SDF、PNG 透明背景与 ICO 多尺寸、HUD 三主题矢量绘制与预览）；点击胶囊快捷操作盘（四边与 70%/100%/140% 布局、命中区、审批翻页与允许/拒绝、复制最近回复、外观循环、演示模式与错误提示、离屏渲染预览）。
- WebView2 面板（临时数据目录实例，WebView2 Runtime 159.0.4402.55）：从零运行 daemon 后由再次运行的 `orbit.exe` 触发 `POST /api/panel/open`，创建并显示 1 个原生 `OrbitPanelWindow`（`pid` 为 daemon、可见、标题 `Orbit`、实际窗口 1200×820、Orbit 图标）；页面在 WebView2 内正常渲染并显示「已连接」（SSE 实时更新），`PrintWindow` 截图核对无空白；浏览器进程命令行确认带有全部 8 个精简参数；进程组实测 6 个 `msedgewebview2.exe`（browser/crashpad/gpu/renderer/utility×2），工作集约 367–391MB、私有内存约 119–149MB；生产 daemon（13 个会话、112 条时间线）打开 WebView2 面板同样为 6 个进程、工作集约 423MB、私有约 163MB，截图确认真实会话列表与「已连接」正常，关闭后 `msedgewebview2.exe` 归零、daemon 与 HUD 继续运行；重复调用 `POST /api/panel/open` 与再次运行 `orbit.exe` 均复用同一窗口（1 个窗口、6 个进程、无额外 orbit 进程残留）；关闭窗口后窗口与全部 `msedgewebview2.exe` 进程归零，daemon 仍存活，再次触发可重新创建并恢复正常；将窗口缩放到 1000×700 后页面随边界重排（响应式布局正常）；`ORBIT_PANEL_ENGINE=edge` 回退路径实测打开 Edge 应用窗口（`Chrome_WidgetWin_1` 标题 `Orbit`、8 个 Edge 进程、精简参数生效、无 WebView2 进程），关闭后进程退出。
- WebView2 不可用时的自动回退（未设置 `ORBIT_PANEL_ENGINE`，仅把 `WEBVIEW2_BROWSER_EXECUTABLE_FOLDER` 指向不存在的目录并设置 `WEBVIEW2_CHANNEL_SEARCH_KIND=1` 来模拟运行时不可用，不改动系统 Runtime/Registry）：临时 daemon 收到 `POST /api/panel/open` 后 WebView2 环境创建失败，自动拉起 Edge 回退窗口——`Chrome_WidgetWin_1` 标题 `Orbit`、使用临时数据目录下的 `panel-edge` 独立配置、8 个 `msedge.exe` 进程（工作集约 400MB、私有约 141MB）、`--app=` 与全部 8 个精简参数生效；没有创建 `OrbitPanelWindow`，也没有 WebView2 进程；关闭窗口后 Edge 进程归零。
- WebView2 真实交互（临时实例，真实 `mouse_event` / `SendInput` 注入 + UIA 读取）：真实鼠标点击切换到「接入与设置」并聚焦输入框；中文输入法键入 `nihao` + 空格后控件值为 `你好`；ASCII 虚拟键一次注入 9 个字符收到 8 个（漏了 1 个数字键）；`ShowWindow(SW_MINIMIZE)` 最小化后调用 `POST /api/panel/open` 恢复为 `iconic=False`、`fgIsPanel=True`、窗口可见 1200×820，UIA 确认仍停留在「接入与设置」且输入框值保留。
- Edge 应用窗口回退（临时数据目录实例）：`msedge --app=... --user-data-dir=...` 打开无地址栏窗口，窗口标题 `Orbit`；`edgeAppArgs` 单测覆盖精简启动参数；临时配置实测该组参数把面板 Edge 实例的渲染进程从 9 个降到 2 个、私有内存从约 470–800MB 降到约 150–240MB，且页面标题、SSE 连接、路线图与浅色渲染正常、无控制台错误；重复调用复用并聚焦同一窗口；加载中的 `Orbit · 连接中` 也会复用；关闭面板后同时快速启动 3 个 `orbit.exe` 进程最终只出现一个面板窗口（进程内单飞锁 + 跨进程命名信号量启动槽，单测覆盖单飞锁与启动槽互斥）；服务停止后标题变为 `Orbit · 未连接`；重启服务后再次打开会关闭失效旧窗口并新开一个，而不是聚焦旧窗口或叠加多个窗口。
- Claude Code 官方 hooks 文档已核对：`PermissionRequest` 返回 `hookSpecificOutput.decision.behavior`，`Stop` 返回 `decision: "block"` + `reason`，exec form 需要 `command` 为真实可执行文件且 `args` 独立传参；当前安装格式与文档一致。

**未在本机真机验证**

- 本机未安装 Claude Code、DeepSeek Harness 和 `mcode` CLI，以上客户端的真实会话流程未实测；ZCode 与 Codex 已安装 hooks 与 MCP 配置，但真实 Codex / ZCode 会话中的完整跨 Agent 来回对话尚未在重启客户端后实测（Codex 还需在 `/hooks` 重新信任变更过的 hooks）。旧版 `agent-hud.exe --mcp --client=codex` 进程会在 Codex 重启后替换为 `orbit.exe mcp --client=codex`。
- Codex 消息续跑与 hooks 事件格式按官方 hooks 文档实现；本机测试覆盖了 hook 输入/输出和 API 流程，未在交互式 Codex 会话中端到端验证。真实 Codex 调用 `orbit mcp` 时 `_meta` 的线程标识格式、以及真实空闲 Codex 经 `codex queue` 回传新回合，仅通过 MCP 协议测试与假 `codex` 命令行验证，未用真实模型回合实测。
- DSH 桥接插件按 `@deepseek-ai/dsh-hooks-claude-code` 源码（rc.5）与 DSH 官方文档核对；未在真实 DSH 中运行。DSH 的 Stop 桥接没有 `stop_hook_active` 循环保护，本应用只在有排队消息时返回 `block`。
- 点击 Codex 会话实际调用 `codex://threads/<uuid>` 打开线程、点击 ZCode / MiniMax Code 会话实际抢占前景窗口这两项未在自动化中真实触发（避免切走当前窗口），仅通过注入打开/前置函数验证了接口分支，并验证了窗口查找能识别运行中的两个应用。
- 点击胶囊快捷操作盘的真实鼠标点击（按约束不自动移动鼠标 / 抢占焦点）与「复制最近回复」直接调用 Win32 剪贴板（避免覆盖当前剪贴板内容）未在真机上触发：交互逻辑由单元测试与离屏渲染预览覆盖，剪贴板写入由注入 `CopyText` 的测试覆盖，Win32 写入函数仅通过编译与 `go vet`。
- 仅支持 Windows 10/11。网页按桌面宽度设计，窄屏移动端布局未验收。
- 实际卸载或不存在系统 WebView2 Runtime 的情况未在本机做（本机已安装 159.0.4402.55，且不改动系统 Runtime/Registry）；已用指向不存在目录的 `WEBVIEW2_BROWSER_EXECUTABLE_FOLDER` 模拟运行时不可用并验证自动回退 Edge，也通过 `ORBIT_PANEL_ENGINE=edge` 验证了强制回退。`windows/amd64` 以外的架构未在真机运行；WebView2 窗口的真实鼠标点击、中文输入法和最小化恢复已验证（最小化由 `SW_MINIMIZE` 触发而非点击标题栏按钮；纯 ASCII 合成按键一次注入漏了 1 个字符，未判定是注入时序还是输入法状态）。
- HUD 只读取主屏工作区（多显示器下不会跟随到副屏）；不同系统缩放比例组合下的显示位置未逐一验收。
- MiniMax 原生 hooks 的审批只能在 MiniMax Code 内处理；面板与 HUD 可操作审批的只有 hooks 可解决的 Agent（Claude Code / Codex / ZCode）和 ACP 托管会话。
- `orbit.exe` 的 Windows 文件资源图标（资源管理器 / 快捷方式上显示的图标）尚未嵌入，需要资源编译器生成 `.syso`；托盘图标、HUD Logo、网页面板图标与 favicon 均已使用新图标。
