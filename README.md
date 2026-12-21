# Orbit

Windows 本地 Agent 小助手：一个置顶的悬浮灵动岛 HUD 与网页面板，统一为哆啦A梦式圆润漫画风（夜空蓝调 / 蓝天白卡 / 泛黄旧纸三主题，圆角纸面卡片、深蓝描边、柔和偏移投影、蓝色胶囊标题、圆形徽标与网点；不使用发光、毛玻璃与渐变，只保留低帧率的矢量图标动画与消息提示）+ 托盘图标（仅监听 `127.0.0.1`），集中查看各 Agent 的会话状态、处理工具审批、给会话追加消息，并通过 MCP 让各 Agent 会话互相发送消息和回复。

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
- HUD 左侧 Logo 按当前主题调色板平涂绘制：蓝色轨道环 + 右上方蓝色卫星点（随主题取夜空亮蓝 `#45b6ff`、日光 `#0f75b8`、暖纸 `#1b78b5`，不再叠加红色圆点），不带方块底，不使用渐变与柔光；悬停面板与快捷操作盘头部使用同款。托盘图标由 `internal/tray` 从 `brand.ICO()` 按系统小图标尺寸加载。
- 网页面板页头使用同一几何的内联 SVG，配色由主题变量 `--logo-a`…`--logo-d` 控制（漫画主题下为单色蓝轨道 + 蓝色卫星点），放在带柔和偏移投影的圆形徽章框内；`/brand-icon.png` 与 `/favicon.ico` 提供透明 PNG/ICO。

## 悬浮灵动岛 HUD

启动后会在主屏顶部居中显示一个置顶、不抢焦点的胶囊（透明像素可穿透点击；仅支持主屏工作区）。

- **外观**：圆润胶囊（平涂表面色 + 实心深蓝描边 + 柔和偏移投影，无渐变、发光、扫光或玻璃质感）；左侧是 Orbit 轨道环 Logo（蓝色轨道 + 蓝色卫星点），中间是每个 Agent 的平涂色块角色（把 logo 融合成纯色块、不画身体也不放白色脸盘：Claude 橙色星芒团、Codex 绿色六瓣团、ZCode 紫色圆角 Z、MiniMax 粉橙品牌渐变波浪块、DeepSeek 蓝色鲸鱼块；未识别的 Agent 使用蓝灰圆角机器人块），色块上直接画一对参考图里 grokbot 风格的小眼（竖药丸眼、弯弧笑眼，出错时 `× ×`）。胶囊右侧只显示两种状态摘要：有待审批时显示琥珀色 `N 需要审批`，否则有工作中的会话时显示蓝色 `N 工作中`，两者都没有时显示灰色 `⋯` 占位（不显示已完成、出错、会话数或待命）；胶囊宽度始终为点击短语「在呢」预留空间，避免短语溢出。竖排停靠且有待审批时，Logo 角上叠加黄底圆形数字徽标。
- **多套主题**：右键菜单「外观」可切换 **跟随系统 / 暗夜 / 日光 / 暖纸**；默认「跟随系统」，读取 Windows 应用亮暗设置（`AppsUseLightTheme`）并约每秒检查一次，系统切换亮暗时 HUD 实时跟随。暗夜为夜空蓝调（深蓝面板、亮蓝描边 `#5cb8f0`、亮蓝主色 `#45b6ff`、朱红点缀 `#ff6f65`、暖黄 `#ffd35c`），日光为蓝天纸白（浅蓝面板、白胶囊与卡片、深蓝描边 `#1b5a8f`、蓝 `#0f75b8`、朱红 `#cf3d35`），暖纸为泛黄旧纸（米黄纸面、米白胶囊、米白卡片、墨蓝描边 `#24577d`、朱红 `#bf3a2e`）；三套主题的文字配色按 WCAG 对比度校准（正文、次要、弱化文字与状态色相对胶囊/面板/卡片表面色的对比度均 ≥ 5:1，允许/拒绝按钮与胶囊「Agent 内审批」标签 ≥ 4.5:1）。选择写入 `hud.json` 的 `theme` 字段，重启后保持。
- **图标动画与消息提示**：所有图标动画均为纯 Go 矢量逐帧绘制（不使用 GIF 或位图序列，随主题、缩放与状态清晰变化）。表情由眼睛承担：待命竖药丸眼偶尔眨眼；工作中斜眼专注 + 3 个思考点依次脉动；等待审批瞪大竖眼 + 呼吸的琥珀色圆环 + `!` 徽标；完成弯弧笑眼 + 绿色 `✓`；出错 `× ×` 眼 + 红色 `!`；说话时图标上方弹出白色气泡、气泡里 3 个点依次弹跳。各状态还有轻微呼吸缩放与上下浮动，新消息或会话事件（如 `UserPromptSubmit`、`PermissionRequest`、`Stop`）触发约 1.7 秒的说话气泡。帧率自适应：仅有空闲状态时每 150ms 一帧（约 6.7fps），有工作中/等待审批/说话/面板/快捷盘/演示/跨 Agent 消息时每 100ms 一帧（10fps），点击反应波浪期间每 50ms 一帧（20fps）。气泡与点击反应是对活动与操作的视觉表现；真正的跨 Agent 互发消息还会在发送方与接收方的图标之间飞过一个彩色消息点（约 0.95 秒，带两枚拖尾点）。
- **悬停展开**：鼠标在胶囊上停留约 140ms 后圆角纸面面板即刻展开（无淡入缩放；移开约 280ms 后收起）。面板为 22px 圆角纸面 + 2.4px 深蓝描边 + 柔和偏移投影，头部是 Orbit Logo + 蓝底「Orbit」胶囊标题与右侧摘要（同样只显示 `N 需要审批` / `N 工作中`）；审批卡片与会话行是圆角小卡片 + 偏移投影，按钮是绿色「允许」/ 浅红「拒绝」胶囊（带偏移投影、悬停压暗与描边）。面板显示最近 2 条待审批（不可在 HUD 解决的显示琥珀描边「Agent 内审批」胶囊）与最多 4 条会话（显示 Agent、标题与状态，点击任意会话跳转到该 Agent 的对话：Codex 线程用深链，其他 Agent 或深链不可用时前置对应应用窗口；标题优先显示各 Agent 应用内标题，不回退提示词或最近回复，取不到应用内标题时显示会话 ID / 未命名会话），超出部分显示「还有 N 条…」。没有待审批时不渲染审批区（布局自动收紧），没有待审批也没有会话时显示网点 + 蓝灰通用机器人 + 蓝色对话气泡的空状态；底部默认显示操作提示「点会话跳转 · 点图标直达 · 点 Logo 打开面板 · 拖动/滚轮/右键」，操作后改为结果提示（如「已允许」「已拒绝」或跳转失败原因）。
- **胶囊热区与点击**：胶囊按绘制几何无缝平铺成三段热区（悬停时对应区域有浅色高亮，只有按下与松开落在同一热区且未拖动才触发）：
  - 最左侧 Logo → 打开或聚焦网页面板（同时播放一次点击反应）；
  - 每个 Agent 图标 → 跳转到该 Agent 最相关的会话（待审批 > 工作中 > 出错 > 已完成 > 空闲，同级取最近活动），没有会话或跳转失败时回退为前置该 Agent 的窗口；图标同时播放说话气泡约 0.95 秒。窗口前置目前支持 Codex（`Codex.exe` / `ChatGPT.exe`）、ZCode 与 MiniMax Code，Claude Code 与 DeepSeek Harness 没有窗口映射，会提示「该 Agent 暂不支持窗口前置」；
  - 右侧状态区（竖排停靠时为底部区）→ 触发点击反应并切换停靠在胶囊内侧的「快捷操作」盘。
  点击反应持续约 1.3 秒：胶囊描边变为朱红并加粗、所有 Agent 色块换弯弧笑眼并叠加黄色星点、图标在各自轮次起跳（逐槽错开约 45ms，首帧即全部笑眼且待命/工作/完成状态也会起跳），点状态区时胶囊文字还会换成状态短语（「在呢 / 嗨 / 嗯？ / 收到」）。点击跳转或打开面板后收起悬停面板与快捷盘，直到指针离开胶囊再移入才重新触发悬停展开。
- **快捷操作盘**：约 340px 宽，圆角纸面 + 偏移投影 + 深蓝描边，头部为 Logo + 蓝底「快捷操作」胶囊标题。
  - 有等待审批的会话时，顶部显示当前一条待审批卡片（标题、摘要与「允许 / 拒绝」胶囊按钮，直接在 HUD 解决真实审批；不可在 HUD 解决的显示「Agent 内审批」）；多条待审批时可用右上角 `‹ ›` 浅蓝圆角按钮翻页（悬停/按下加深），底部提示操作结果（「已允许 / 已拒绝 / 需在 Agent 内审批」等）。
  - 下方三行快捷操作：「打开面板」打开/聚焦网页面板；「复制最近回复」把最近一条会话的回复写入 Windows 剪贴板并提示「已复制最近回复」；「切换外观」按 跟随系统 → 暗夜 → 日光 → 暖纸 循环切换并立即持久化。
  - 快捷操作盘打开时不展开悬停面板；再次点击状态区或鼠标移出胶囊与操作盘约 280ms 后自动收起，底部提示「点状态区收起 · 悬停胶囊看详情」。演示模式下审批、面板与跳转只给演示提示，复制与外观切换可用。
- **拖动停靠**：按住胶囊拖动会实时吸附到最近的工作区边缘（上 / 下 / 左 / 右），松手后位置保存到 `hud.json`，下次启动自动恢复。
- **滚轮缩放**：鼠标停在胶囊上滚动滚轮可实时缩放胶囊（70%–140%，每格 5%）；只缩放胶囊，展开面板保持原大小与可读字号；胶囊状态文字（含点击短语）使用微软雅黑 UI 常规字重（Regular 400），基准 15px、字号下限 14px，缩到 70% 时不再跟着缩小，保持清晰可读；大小随位置一起保存到 `hud.json`，拖动与「重置位置」不会改变大小。
- **字体清晰度**：GDI 文本统一使用微软雅黑 UI 的实际常规字重（Regular 400）与 ClearType 质量栅格化（在 DIB 中取 R/G/B 最大通道作为灰度覆盖率，不产生彩色边缘），不启用粗体也不使用中间字重，避免 Windows 合成伪粗体把笔画糊在一起；标题胶囊高 24px、文字 14px，展开面板与快捷操作盘的字号提升到 12–14px（审批标题 14px、会话标题 13px、状态与提示 12px），通过字号、颜色与留白区分层级。
- **演示模式**：右键菜单勾选「演示模式」后，HUD 每 3 秒循环展示 **待命 → 工作中 → 待审批 → 完成 → 出错** 五种状态（胶囊摘要、Agent 图标动画状态与气泡、展开面板里的会话与审批卡片同步变化）。演示期间仍可点击「允许 / 拒绝」与会话行，但只显示「演示模式：…」提示，不会写入真实数据；退出演示后立即恢复实时状态。
- **右键菜单**：打开面板 / 重置位置 / 重置大小（显示当前百分比）/ 外观（跟随系统 / 暗夜 / 日光 / 暖纸，当前项带勾选）/ 演示模式（勾选开关）/ 退出 HUD（退出 HUD 会同时结束本地服务）。
- **实现**：HUD 本身使用纯 Go 软件光栅器 + GDI 文本蒙版 + Win32 分层窗口（`UpdateLayeredWindow`），不使用 WebView 或第三方 Go 依赖；50ms tick 只做指针/悬停检测、拖动与悬停延时判定（每 100ms 同步工作区与内存快照，跟随系统时每秒检查一次亮暗）；是否重绘由视觉状态签名（主题、视图版本、面板/快捷盘开关、悬停/按下项、提示、说话气泡、点击短语、动画帧序号与帧步长、跨 Agent 飞行点等）决定，签名不变时既不渲染也不调用 `UpdateLayeredWindow`——重绘只发生在动画帧边界与状态变化时，帧率自适应：空闲每 150ms 一帧（约 6.7fps）、活跃每 100ms 一帧（10fps）、点击波浪每 50ms 一帧（20fps）。图标动画为纯 Go 矢量逐帧绘制（呼吸/浮动、眨眼、等待审批圆环呼吸、工作中思考点脉动、说话气泡点、点击起跳与星点），不依赖 GIF、位图序列或 WebView。Agent 色块角色由 `internal/hud/characters_windows.go` 绘制（Claude 星芒团、Codex 六瓣团、ZCode 圆角 Z、MiniMax 粉橙品牌渐变波浪块与通用蓝灰机器人块为纯矢量，其中 ZCode 原标为单色模板，这里取紫色以便在亮/暗背景都可辨；DeepSeek 复用 `internal/agentlogo` 内嵌的官方蓝鲸 PNG，并用品牌蓝补上原 logo 的眼部镂空）；眼型统一为药丸、弯弧与 `×` 三组（参考图 grokbot 风格），按状态静态切换。官方 Agent Logo 资源同时通过 `/logo/<agent>` 提供给网页面板，署名见 `internal/agentlogo/NOTICE.md`。

## 网页面板

- 默认在 daemon 进程内的原生 WebView2 窗口中打开：`internal/webview2` 用纯 Go 手写最小 COM 绑定（`ICoreWebView2Environment` / `ICoreWebView2Controller` / `ICoreWebView2` 与创建回调），内嵌 Microsoft 的 x64 `WebView2Loader.dll`（首次使用解到数据目录，见 `internal/webview2/NOTICE.md`），创建 1200×820 的 Win32 窗口（窗口类 `OrbitPanelWindow`、标题 `Orbit`、Orbit 品牌图标，可缩放）。WebView2 使用独立数据目录 `panel-webview2` 并传入与 Edge 回退相同的精简浏览器参数（`--disable-component-extensions-with-background-pages`、`--disable-background-networking`、`--disable-component-update`、`--disable-sync`、`--disable-default-apps`、`--disable-extensions`、`--no-service-autorun`、`--disable-gpu`）；关闭面板窗口会关闭 WebView2 控制器并释放全部 `msedgewebview2.exe` 进程，daemon 继续运行，之后可再次打开。
- 启动、HUD 右键「打开面板」、点击会话、快捷操作盘「打开面板」、托盘「打开面板」与再次运行 `orbit.exe` 均复用同一个面板窗口并带到前台：再次运行产生的短命 CLI 进程通过受令牌保护的 `POST /api/panel/open` 通知运行中的 daemon 打开或聚焦窗口，自己不再持有窗口。WebView2 仅在 `windows/amd64` 上启用；WebView2 Runtime 缺失、平台不支持或环境/控制器创建失败时，自动回退 Microsoft Edge 应用窗口（`msedge.exe --app=... --user-data-dir=<数据目录>\panel-edge` 加同一组精简参数，拥有独立任务栏窗口、无地址栏与标签页；标题 `Orbit` / `Orbit · 连接中` / `Orbit · 未连接`，失效旧窗口由新窗口替换，启动单飞锁与跨进程命名信号量启动槽避免重复窗口），Edge 也失败时回退默认浏览器。设置 `ORBIT_PANEL_ENGINE=edge` 可直接跳过 WebView2 使用 Edge 窗口。
- 外观与性能：面板整份 `style.css` 为哆啦A梦式圆润漫画风——浅蓝纸面、白色大圆角卡片（18–24px）、深蓝 2px 描边、同色系柔和偏移投影（`box-shadow: 3–5px 3–5px 0`）、圆形徽标/圆点/网点（`radial-gradient` 点阵）与稿纸网格背景；章节标题为蓝底白字胶囊（不带装饰圆点），按钮、计数、标签与输入框均为胶囊形；空状态为蓝白星球 + 蓝色卫星 + 蓝色对话气泡 + 蓝色圆点提示条（不再用红色圆点）。保留静态网点与网格，不使用 `backdrop-filter`、`blur`、`drop-shadow`、发光、渐变文字与 `will-change`。样式表内没有任何 `@keyframes` 或过渡，并在全局守卫中禁用所有 `animation` 与 `transition`；背景只有一层静态 `.gridlines`（网格线 + 轻微网点），原先的环境光晕与暗角层已删除。WebView2 的 8 个精简启动参数（含 `--disable-gpu`）保持不变。字体栈以 `"Microsoft YaHei UI", "Microsoft YaHei", "Segoe UI"` 优先，正文基准 15px，其余字号整体上调 1–2px（并移除仅 macOS 生效的 `-webkit-font-smoothing: antialiased`），沿用 Windows ClearType 渲染。
- 分为「工作台」（待审批、会话与详情、消息流转）、「路线图」（按会话查看的单主线纵向时间线）、「任务」（run_task 任务列表）与「接入与设置」（Agent 接入列表与 MiniMax Code ACP 托管会话：默认折叠为单行概览，点击卡片展开配置路径、hooks 与操作，再次点击收起）四个视图；导航胶囊即时定位，切换视图不播放动画，支持 `#tasks` 等锚点与上次视图记忆。
- **任务页面（run_task 任务列表）**：顶部导航的「任务」页面单独显示按需启动的 headless Agent 任务（`tasks.json` 中保留的记录），不再占用工作台和会话列表的空间；任务按创建时间倒序排列，每张卡片显示 Agent、任务 ID、状态（排队中 / 运行中 / 已完成 / 失败 / 超时）、工作目录、模式/模型/耗时/退出码、错误信息、输出和 sessionId（可复制）。前端接入后每 2 秒从受令牌保护的 `GET /api/agent-tasks` 刷新，切换到「任务」页面时会立即刷新一次；运行中任务完成后会自动更新输出与 sessionId，长输出在卡片内滚动显示。
- 主题：顶部菜单提供「跟随系统 / 暗夜 / 日光 / 暖纸」四种外观，选择写入浏览器本地 `localStorage`；「跟随系统」随 Windows 亮暗设置实时切换。暗夜为夜空蓝调的圆润夜页，日光为蓝天白云的元气原稿，暖纸为泛黄旧纸的怀旧连载；页头 Logo 为透明底内联 SVG，配色随主题变量切换（蓝色轨道 + 蓝色卫星点）。
- 每个 Agent 显示平涂品牌色 + 深蓝描边的角色（内联 SVG：Claude 星芒团、Codex 六瓣团、ZCode 圆角 Z、MiniMax 波浪块与通用机器人块为矢量；DeepSeek 引用 `/logo/deepseek` 并用同色圆补上眼部镂空；药丸/弯弧/`×` 眼睛按状态切换；状态由静态符号表达——工作中显示环绕轨道点、等待审批显示 `!` 徽标、完成显示 `✓`、出错显示 `×` 与红色徽标）；点击任意角色只切换静态笑眼与气泡（不会触发所在行的选择）；SSE 更新采用增量渲染，不会打断输入焦点。
- 会话按 Agent 分组为极简列表，默认只显示状态点、标题、必要的状态徽标与最近活动时间；组头显示会话数、实时状态摘要与最近活动时间，点击组头可收起/展开（折叠状态保存在 `localStorage`）。
- 点击会话行在右侧展开详情（窄屏为列表/详情切换）：显示所属文件夹、模型、会话 ID（仅标识，支持复制，当前版本不是可跳转链接）、最近活动、正在执行的工具、最近一条消息、回复框，以及该会话与其他会话的引用/流转记录。回复草稿在 SSE 增量更新中保持焦点和内容。
- 会话行右侧的 `↗` 按钮触发跳转（HUD 悬停面板中的会话行与胶囊里的 Agent 图标走同一套服务端跳转逻辑）：Codex 通过已注册的 `codex://threads/<uuid>` 协议打开对应线程，会话 ID 不是 UUID 或深链打开失败时回退为前置 Codex 窗口；ZCode 与 MiniMax Code 没有会话级深链，优先把对应应用窗口带到前台，若窗口已关闭到托盘/后台但进程仍在运行，则再次启动其可执行文件触发应用自身的单实例唤醒（ZCode 重新显示隐藏的主窗口，MiniMax Code 调用 `bringToFront` 恢复或重建主窗口），等待窗口出现后再前置；应用未运行时返回「未找到窗口（应用可能未运行）」；其他 Agent 在网页里不显示跳转按钮，从 HUD 触发时会尝试窗口前置并提示暂不支持（Claude Code 与 DeepSeek Harness 暂无窗口映射）。列表中的会话标题优先显示各 App 内的名称：Codex 读取 `%USERPROFILE%\.codex\session_index.jsonl`（或 `CODEX_HOME` 下同名文件）的 `thread_name`；ZCode 只读查询 `%USERPROFILE%\.zcode\v2\tasks-index.sqlite` 的 `tasks` 表（有 `title_overridden` 时用 `title`，否则用 `cli_title`）；MiniMax Code 只读查询 `%USERPROFILE%\.minimax\v2\sqlite\runtime-state.sqlite` 的 `local_runtime_sessions.title`。两个 SQLite 均通过 Windows 内置 `winsqlite3.dll` 以只读方式打开，不会修改数据库或 `-wal` / `-shm` 文件；取不到标题时回退 hook 标题或 UUID。每次点击的 agent / action / ok / reason 追加写入数据目录的 `actions.log`。
- Codex 桌面应用自己生成的后台线程（例如输入框「建议下一条用户消息」的线程，其 `UserPromptSubmit` 提示词以 `This is an app-generated request` 开头；以及记忆整理线程，标题/提示词以 `## Memory Writing Agent` 开头）会被标记为内部线程：仍在状态里跟踪，但不显示在会话列表、HUD/MCP 统计中，也不能作为 MCP 发送目标；旧版 `state.json` 里未标记的内部线程在加载时按标题与最近消息回退识别。另有一种派生规则：Codex 会话以 `SessionEnd` 结束且仍是 `idle`、没有 `Title` / `AppTitle` / `LastMessage` / 当前工具时（桌面应用创建后直接关闭的空占位线程，Codex 前台历史里也不可见），同样按内部线程隐藏；它不写入持久化的 `internal` 标记，之后同一线程收到真实提示词会重新显示。正在进行中的无标题会话（例如只有 `SessionStart`）不受影响。
- 消息流转：`/api/state` 的 `agentMessages` 暴露最近 60 条跨会话互发线程（回复嵌套在父消息中）。面板把它们与「我的回复」合并为时间线，展示发送方 → 接收方、发送/回复状态（排队中、发送中、已送达、失败、待回复、已回复）、回复引用与原文；点击节点或引用可跳到对应会话详情。新消息到达时对应流转卡片以蓝色边框与蓝色偏移投影高亮约 2.4 秒，并让相关 Agent 图标显示气泡说话；发送方与接收方角色之间还会飞出一个 16px 墨线描边的彩色消息点（约 0.92 秒，多条新消息按 220ms 错开，到达后接收方气泡说话约 1.5 秒）。消息点用 Web Animations API（`element.animate`）逐次播放，不写 CSS 动画，也不受全局 CSS 守卫禁用 `animation` / `transition` 的影响；系统开启「减少动态效果」（`prefers-reduced-motion`）时跳过飞行与高亮。发送中/排队中的连线为蓝色实线加静态圆点标记，其余时间不播放持续动画。
- 路线图：以单个会话为中心的纵向时间线——左栏选择会话，右栏从旧到新显示该会话的每一轮，跨 Agent 互发消息与回复从主线分出。数据来自 Orbit 自身 hooks 事件（`prompt` / `tool` / `tool_done` / `approval` / `approval_resolved` / `stop` / `subagent_start` / `subagent_stop` / `session_start` / `session_end` / `compact`）以及 ACP 托管会话的 prompt / 工具调用 / 结束事件。轮次按 `prompt` 起、`stop` 或 `session_end` 收，显示状态（本轮完成 / 出错 / 进行中 / 等待审批 / 已结束 / 未记录结束）、提示词与回复引用、工具/审批/子任务/压缩上下文数量、耗时，以及可折叠的过程步骤（时间到秒、事件种类与工具调用摘要）；没有 `prompt` / `stop` 但存在零散事件的会话聚合为「活动记录」卡片。跨 Agent 互发消息与回复从主线分出：根消息显示「发给 X / X 发来」、状态（已回复、用时、等待回复、已送达、排队中、发送中、发送失败并带原因、已取消）与对方会话标题；回复显示「回复 X / X 回复」、用时与已读/已送达，并可展开「查看原消息」（发送方、接收方、完整时间与原文；同一消息的多条回复各自成支）；本会话发给 Agent 的用户消息以蓝色节点显示在主线上，失败时显示原因。顶部筛选为「全部 / 互发 / 出错」：「互发」只保留跨 Agent 根消息与回复，「出错」列出出错轮次、发送失败的根消息与失败的用户消息。时间线内「查看对方」切换到该消息的对方会话，「在工作台打开 ↗」跳到工作台并打开该会话详情。切换会话、切换筛选或重新进入路线图时默认滚到最新的底部，SSE 更新与 30 秒相对时间重绘保留滚动位置以及已展开的过程与原消息；无会话、无记录、无互发、无出错都有独立空态（非「全部」筛选为空时提供「查看全部记录」）。事件历史随 `state.json` 持久化：每会话保留最近 60 条、快照全局保留最新 600 条（防止 SSE 负载过大），内部后台线程（Codex app-generated 与 Memory Writing Agent）不记录也不显示，30 天清理会话时同步清理历史；旧版 `state.json` 没有历史时按会话的 `LastEvent / LastEventAt` 补一条真实单点事件。限制：不解析各客户端 transcript/SQLite，因此没有 token/费用曲线；Codex 默认未安装 `PreToolUse` / `PostToolUse`，其会话只呈现会话级事件。
- 为避免历史记录无限增长，服务启动时及之后每小时清理 30 天内无活动且不处于「工作中 / 等待审批」、没有待处理审批或排队消息的会话；清理结果写回 `state.json`。
- 顶部导航的「待审批」角标实时显示待处理数量；首次打开需要 URL 中的访问令牌（或手动输入令牌）。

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

- 消息投递：会话处于工作中或等待审批时，消息在 `Stop` hook 通过 `decision: "block"` 续跑注入；会话空闲或已完成时通过 `codex queue --thread <id> --message <text> --resume` 加入线程。`codex queue` 默认 2 分钟超时，超时或非零退出标为失败（超时注明结果未确认）；退出 0 的 `delivered` 只表示消息已成功交给 Codex CLI 队列，不代表模型已经处理。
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

`orbit.exe install --agent codex` / `--agent zcode` / `--agent minimax-code`（以及面板的安装按钮）会在安装 hooks 的同时写入 MCP 条目（server key 保持 `agent-hud`，兼容现有工具名）：

- Codex：`%USERPROFILE%\.codex\config.toml` 的 `[mcp_servers.agent-hud]`，`command` 指向 `orbit.exe`，`args = ["mcp", "--client=codex"]`。
- ZCode：`%USERPROFILE%\.zcode\cli\config.json` 的 `mcp.servers.agent-hud`，`args = ["mcp", "--client=zcode"]`。
- MiniMax Code：`%USERPROFILE%\.minimax\mcp.json`（或 `MINIMAX_DATA_DIR\mcp.json`）的 `mcpServers.agent-hud`，`type` 为 `stdio`，`enabled` / `configured` 为 `true`，`builtin` 为 `false`，`args = ["mcp", "--client=minimax-code"]`。

只修改本应用的条目，保留其他 MCP 配置与 JSON/TOML 格式；旧版 `agent-hud.exe` 条目不会被自动接管，需执行新版安装后才会更新。卸载会移除本应用的 MCP 条目并清理变空的容器。修改后重启对应客户端生效（Codex 还需在 `/hooks` 中重新信任变更过的 hooks）。

工具：

- `list_sessions`：列出最近 24 小时活跃的主会话以及自身会话。每项包含 `id`、`client`、`title`、`project`、`state`、`model`、`reachable`、`reason`、`steerable`、`self`。`reachable` 为 `true` 表示现在可投递，`false` 表示不可投递并附原因，`null` 表示会话空闲、要等到下一回合结束时才能注入。
- `send_message`：向 `to` 发送 `text`；`reply_to` 用于回复一条收到的消息（可省略 `to`，默认回到原发送方）。不带 `reply_to` 的新消息默认要求对方回复；带 `reply_to` 的回复默认不再要求回复，传 `require_reply: true` 才会附上要求继续回复的尾行。兼容旧参数 `delivery: "queue"`；`delivery: "steer"` 会被明确拒绝，`model` 与 `replaces` 暂不支持。消息首行带 `[Orbit · 来自 <客户端> · <消息 id> · 会话 <会话 id>]`，要求回复时末行给出对应客户端的 `send_message` 工具名和 `reply_to`。
- `get_replies`：读取自己发出的消息的回复，支持 `id`、`wait`（0–20 秒长轮询）和 `again`。回复到达后保留 1 小时；`state` 为 `waiting` / `replied` / `read` / `expired` / `refused` / `notKept`。返回尚未自动投递的回复时会取消排队中的自动投递副本，避免重复；若自动投递已进入 `delivering` 或 `delivered`，则不再以 `replied` 返回该回复，而是标记为 `read`，`again: true` 也不会把已自动投递的回复改回 `replied`；已自动投递或已读的回复同样标记为 `read`。自动投递失败或被取消不会阻塞读取。
- `run_task`：按需启动一个 headless Agent 进程执行一次任务并把结果带回来，不要求对方有活跃会话。`agent` 支持 `codex`（`codex exec`，可用 `model`，`mode` 为 `read-only`（默认）或 `workspace-write`；带 `resume` 续聊时不要传 `mode`）和 `zcode`（ZCode CLI `-p`，`mode` 默认 `plan`，可选 `plan/build/edit/yolo/guarded`，不支持按次指定 `model`，使用 ZCode 当前选中的模型）。`cwd` 必填且必须是已存在目录；`prompt` 最多 20000 字符（ZCode 额外限制 30000 个 UTF-16 字符）；`timeoutSec` 默认 600（1–3600）；`wait` 0–20 秒（默认 20）。返回任务对象：`id`、`state`（`queued` / `running` / `succeeded` / `failed` / `timeout`）、`output`、`sessionId`、`exitCode`、`usage`、`error` 等。
- `get_task`：读取 `run_task` 启动的任务，`id` 必填，`wait` 0–20 秒（默认 20）长轮询直到任务进入终态或超时；`sessionId` 可作为 `run_task` 的 `resume` 继续同一会话。任务记录在数据目录 `tasks.json`：重启时未结束的任务归一化为 `failed`（任务已中断，结果未确认），已结束任务保留。

`run_task` 与消息互发是两条独立路径：`send_message` 给已有会话传话，依赖对方会话在线与 hooks 注入；`run_task` 直接启动一次性 headless 子进程并在 MCP 工具返回中交付结果，不依赖对方会话或回复回投，也没有 `resolveCaller` 要求，因此 MiniMax Code 的 hooks-only 会话只要能调用 Orbit MCP 也可以使用。MiniMax Code 作为调用方时，`orbit.exe install --agent minimax-code` 或面板的安装按钮会把 `orbit.exe mcp --client=minimax-code` 写入它的 `mcp.json`（也可以手动添加同名 `agent-hud` 条目），修改后重启 MiniMax Code 生效。run_task 默认最多同时运行 2 个任务，其余排队；Windows 上子进程放在 kill-on-close Job Object 中，超时或 daemon 退出会终止整个进程树。ZCode 适配器自动设置 `ELECTRON_RUN_AS_NODE=1`、`ZCODE_BUILTIN_PROVIDER_CONFIG_FILE`（指向安装目录 `resources\config\provider\zcode-builtin.json`）和 `ZCODE_PERSONAL_PROVIDER_CONFIG_FILE`（指向 `%USERPROFILE%\.zcode\v2\provider_config.json`），可用 `ORBIT_ZCODE_EXE` / `ORBIT_ZCODE_SCRIPT` 覆盖可执行文件与 CLI 脚本路径。Codex 的 prompt 通过 stdin 传入，避免 Windows 命令行长度限制。任务子进程的 `ORBIT_DATA_DIR` 指向隔离的临时路径，避免子进程的 Orbit hooks/MCP 把 headless 任务会话写回真实 Orbit 状态或递归调用 Orbit 工具。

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
4. 跨 Agent 消息：Orbit 在 `session/new` 中向 ACP 会话注入自己的 MCP 服务（`agent-hud`，`orbit.exe mcp --client=minimax-code`），因此 ACP 托管会话拥有 `list_sessions`、`send_message`、`get_replies`，可以与其他 Agent 会话互发消息；回复提示里的工具名为 `mcp__agent-hud__send_message`。恢复会话（`session/resume`）时会在 MCP 配置的 `env` 中注入 `ORBIT_MCP_SESSION_ID=<sessionId>`，并在发起恢复前清空旧 `HookPIDs`，避免重启后依赖 hook 祖先链或误用旧进程链。ACP 会话同时触发的 MiniMax 原生 hooks 只用于记录识别 MCP 调用方的进程链，不再更新会话状态，避免与 ACP 事件重复。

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

`install` / `uninstall` 不带 `--agent` 时作用于全部五个 Agent；对 Codex / ZCode / MiniMax Code 同时维护 hooks 与跨 Agent MCP 配置，并在安装/卸载后打印对应提示（例如 Codex 的 `/hooks` 审核、重启客户端、DSH 桥接插件命令或保留说明）。`mcp` 子命令运行 MCP stdio 服务，通常由客户端按 MCP 配置自动启动（`orbit.exe mcp --client=codex`）。`hook` 子命令供各 Agent 的 hooks 调用：从 stdin 读取事件 JSON，转发到本地服务，任何失败都输出 `{}` 并以 0 退出，不影响宿主 Agent。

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
- 跨 Agent 对话测试（`go test ./...` 已提交）：MCP 协议握手与工具调用（Codex `_meta`、Claude 环境变量、daemon 不可用）、调用方识别与不跨客户端匹配、会话列表、双向发送与回复状态（`waiting`/`replied`/`read`/`expired`/`refused`）、长轮询与等待上限、拒绝发给自己或不可达会话、拒绝 `steer`/`model`/`replaces`、Stop hook 注入排队消息、Codex 活跃会话走 Stop 续跑、空闲会话走 `codex queue --thread ... --message ... --resume` 投递（Windows 下分别覆盖纯 `.cmd` 批处理桩与同目录 `.ps1` 优先两种 shim，修复了 `cmd.exe /c` 参数被写成字面 `\"` 导致 `is not recognized` 的问题）；Codex TOML 与 ZCode JSON 的 MCP 安装/卸载保留其他条目、注释与空行，不接管旧 `agent-hud.exe` 条目；MiniMax Code 的 `mcp.json` 安装/卸载、状态查询与 `ApplyStatus` 覆盖，卸载清理空 `mcp` / `mcpServers` 容器；面板 `/api/clients/{agent}/install|uninstall` 同时处理 hooks 与 MCP 并返回提示，`/api/state` 的 clients 带 `supportsMcp` / `mcpInstalled` / `mcpConfigPath`；Claude/Codex/ZCode/MiniMax Code 卸载移除空 `hooks` 容器且不为不存在的配置创建文件，DSH 安装/卸载提示包含桥接插件命令与保留说明。双客户端真实可执行文件互发仅做过临时配置目录验证，未固化为仓库测试（见下方「未在本机真机验证」）。
- 按需任务 run_task（`go test ./...` 已覆盖）：`run_task` / `get_task` 参数校验、异步任务与长轮询、`tasks.json` 持久化与重启归一化、超时状态、并发排队（默认最多 2 个）；Codex 适配器（假 PowerShell/Cmd shim：参数、stdin 提示词、`resume`、退出码与失败原因解析）和 ZCode 适配器（假 `.cmd`：参数、环境变量、JSON 输出解析、失败退出码）；Windows 下超时通过 Job Object 终止任务子进程树。真实 Codex `codex exec`（stdin）与 ZCode `zcode.cjs -p --json` 在本机临时目录手动探针通过，未固化为付费模型测试。
- 投递状态机与重启恢复（`go test ./...`）：ACP 队列中尚未发送的消息保持 `queued`，worker 取出并开始请求后才进入 `delivering`，成功后才 `delivered`；prompt 错误、请求未写入与进程中途退出区分“消息未发送/投递结果未确认”，队列满返回错误并把消息标为失败；`Store.load` 将残留 `delivering` 归一化为失败、立即写回 `state.json` 并同步 AgentMessage 与回复状态且不自动重试；`codex queue` 非零退出与超时标 `failed`，Windows 超时终止整个 cmd/PowerShell/Codex 子进程树；`get_replies` 与 `BeginDelivery` 竞态下不会重复返回或取消已开始的投递，`again:true` 不把自动投递中的回复改回 `replied`，重复回复只交付一次，离线/未安装 hooks 的目标会被拒绝。
- 真实 daemon 与真实 Codex/ZCode 配置下：`orbit status` 正常，`orbit.exe mcp --client=codex` / `--client=zcode` 的 `list_sessions` 能读回真实会话状态。
- 路线图时间线（`go test ./...` 已提交）：hooks 事件与审批流转按顺序记录（`prompt` / `tool` / `approval` / `approval_resolved` / `stop` 的标签、摘要、状态、引用与时间戳，审批过期与取消同样落事件且不重复）；每会话 60 条环形上限与快照全局 600 条上限、超限保留最新；内部会话不记录也不进入快照；时间线随 `state.json` 持久化并在重载后不产生 ID 冲突、旧 `state.json` 按 `LastEvent` 补种单点事件、会话清理同步移除历史；HTTP 接口空状态返回 `timeline: []`、完整 hook 流程后 `/api/state` 返回 5 条预期事件；`TestRoadmapTimelineAPI` 断言首页/脚本/样式包含单会话时间线结构（`#roadmap-sessions`、`#roadmap-filters`、`rt-timeline`、「查看原消息」等）且不再包含旧泳道、时间范围与详情条标记。无头 Edge（CDP）在临时实例上（6 个隔离 fixture 会话 + 通过 `/api/hooks/codex` 实时注入的会话）验收了单会话路线图：左侧会话列表与切换、按时间升序并默认滚到底部、「全部 13 / 互发 8 / 出错 3」筛选结果与计数、回复分支展开「查看原消息」（发送方/接收方/时间/原文）、轮次过程展开（9 条步骤）、「活动记录」聚合卡、无结束记录的轮次、空会话与空筛选态（含「查看全部记录」）、「查看对方」切换路线图内会话、「在工作台打开 ↗」跳详情并可返回；实时 hook 注入后 SSE 更新出现「进行中」并在 Stop 后转为「本轮完成」，重绘后已展开的过程/原消息保持展开且滚动位置不变；暗夜、日光、暖纸三套主题与 1184×811、1000×700、700×800 视口截图核对无横向溢出、控制台无错误。
- 圆润漫画风 HUD 与资源占用（离屏渲染预览 + 隔离真实实例 + 生产实测）：HUD 改为与网页面板一致的哆啦A梦式圆润漫画风——夜空蓝调 / 蓝天白卡 / 泛黄旧纸三主题，平涂胶囊 + 深蓝描边 + 柔和偏移投影，面板与快捷操作盘为圆角纸面 + 蓝底「Orbit」「快捷操作」胶囊标题与红点，绿色「允许」/ 浅红「拒绝」胶囊按钮，网点 + 蓝灰机器人 + 蓝色对话气泡空状态，蓝色轨道 + 朱红卫星点 Logo；删除全部渐变描边、发光、扫光、呼吸、弹跳、摇晃、眨眼与脉冲动画，状态改用静态圆环/小点/气泡/眼型/徽标，点击反馈为朱红描边 + 状态短语 + 所有色块同时显示的弯弧笑眼/黄色星点/静态气泡（单帧静态，不按时间错峰，约 1.3 秒后按状态签名自动复原）。`go test ./...` 全过（含 `TestClickPokeInteraction` 点击短语与过期、`TestPokeReactionIsStaticForEverySlot` 与 `TestRenderPokeAndDemoPhases`（点击后首帧与反应中间帧逐像素一致，每个色块都已进入反应）、`TestApplySnapshotOnlyMarksDirtyOnChange` 与 `TestSceneKeyTracksVisualState`（快照未变不置脏、`viewGen` 只在视图变化时递增、`sceneKey` 随提示/气泡/点击/hover/面板过期变化）、三主题对比度与 70% 缩放可读性回归）；19 张离屏预览（三主题胶囊/面板/空状态、快捷盘含与不含审批、五阶段演示、点击、提示、70% 缩放）逐张人工核对无裁切、可读。隔离真实实例（临时 `ORBIT_DATA_DIR`，`serve --no-tray --no-browser --port 57482`）：`computer_app_state` 截图确认真实分层窗口；用真实桌面鼠标点击胶囊打开快捷操作盘，点「切换外观」依次暖纸 → 跟随系统（解析为日光）→ 暗夜，每次底部绿色提示「已切换外观：…」，再点胶囊收起快捷盘、悬停展开暗夜面板；10 秒 CPU 窗口空闲 16ms（0.16%，工作集 27.7MB、私有 56.0MB、21 线程），面板悬停展开 0ms（0.00%，工作集 39.1MB、私有 60.7MB）；同机改造前生产基线 203ms/10s（2.03%，工作集 49.0MB、私有 63.5MB、25 线程）。生产部署（14 会话 / 214 条时间线，Codex 10 / ZCode 3 / MiniMax Code 1）：`computer_app_state` 截图确认真实 HUD 已是圆润蓝白漫画风（70% 缩放，3 个 Agent 色块与摘要「8 已完成」和快照一致，`AggregateAgents` 只画有会话的 Agent）且网页面板显示正常；重打包部署后空闲 daemon 四轮 10 秒窗口 CPU 0.0 / 15.6 / 31.3 / 78.1ms（0.00%–0.78%，工作集 37.2–38.3MB、私有 57.6–58.8MB、22–23 线程；更早同版本实例为 15.6–62.5ms、工作集 47.9–48.4MB、私有 61.1–61.7MB、25 线程）；WebView2 面板（6 个进程，无截图/UIA 干扰）多轮 10 秒窗口均为 0ms（0.00%），进程组工作集 347.7–364.5MB、私有 104.7–108.8MB。`hudView` 不含 `Snapshot.Now`，快照不变时不重绘，tick 内仍有 20 次/秒光标检测、10 次/秒工作区查询、100ms 内存快照与 5 秒有效期的应用内标题缓存刷新等后台轮询；Windows 进程 CPU 计时粒度为 15.6ms，故 10 秒窗口读数呈 15.6 / 31.3 / 62.5 / 78.1ms 的台阶，同条件下隔离实例为 16ms。
- 圆润漫画风网页面板与资源占用（无头 Edge 截图 + 隔离 WebView2 实测）：全站样式改为哆啦A梦式圆润漫画风（浅蓝纸面、白色大圆角卡片、蓝色胶囊标题 + 朱红圆点、圆形徽标与圆点、蓝色对话气泡空状态）后，`document.getAnimations()` 为 0，无任何元素带 `backdrop-filter`、`filter`、CSS 动画或过渡，`.bot-aura` / `.enter` / `.is-fresh` / `.leaving` / `.pop` 无残留；工作台、路线图、接入与设置三视图 × 暗夜/日光/暖纸三主题 × 1184×811/1000×700/700×800 视口截图核对（含空状态、会话详情、消息流转 10 张卡片 / 20 个节点、路线图回复分支与 9 条过程步骤展开、筛选「互发」8 条、角色点击静态反应、ACP 卡片），无横向溢出、无文本裁切、控制台无错误；SSE 注入后路线图展开项保持。同一隔离 fixture（8 会话 / 37 条时间线，`POST /api/panel/open` 打开 WebView2 面板，`--disable-gpu` + `d3d11-warp-webgl`，5 秒窗口）：改造前空闲总 CPU 6.52s（GPU 进程 6.06s）、工作集 458.7MB、私有 229.8MB；全静态样式下总 CPU 0.00s（GPU 0）、工作集 384.8MB（-16%）、私有 159.5MB（-31%）；此前仅停动画、保留毛玻璃的对照为 448.5MB / 180.3MB。通过 `/api/agent-tools/send_message` 向 fixture 注入新互发消息：SSE 新增流转卡片并以蓝色边框 + 4px 偏移投影高亮，`.is-fresh` 在 1 秒时仍为 1、约 3 秒后清零，排队连线为蓝色实线 + 静态圆点，期间 `document.getAnimations()` 始终为 0。生产面板（14 会话 / 214 条时间线）WebView2 进程组（不含 daemon）空闲 CPU 0（GPU 进程由改造前约 5.5s/5s 降为 0）、工作集 367.8MB、私有 108.9MB（改造前同口径约 399MB / 152MB）。
- HUD 悬停面板会话标题：优先显示各 Agent 应用内标题（`appTitle`），不回退提示词首行或最近回复，无应用内标题时显示会话 ID / 「未命名会话」；`sessionTitle` 单测覆盖三种分支，真实 daemon `/api/state` 返回的会话已带 `appTitle`；HUD 快照与网页面板共用标题缓存（后台每 5 秒刷新一次），HUD 回调只读缓存，10Hz 轮询不会反复打开标题库或阻塞 HUD 线程。
- 会话列表改版：按 Agent 分组渲染、组头收起/展开与 `localStorage` 持久化、刷新后保持折叠状态、SSE 触发重新渲染时回复输入框保持焦点与草稿；`POST /api/sessions/open` 的 Codex UUID 深链与非法 ID / 打开失败提示、ZCode / MiniMax Code 窗口前置成功与失败分支、其他 Agent 不支持提示、缺失会话 404；只读窗口查找在真实运行中的 ZCode 与 MiniMax Code 窗口上匹配到对应进程；Codex 会话标题从 `session_index.jsonl` 取最新 `thread_name`（重复 id 后写覆盖、空白名称回退、不影响其他 Agent）；ZCode 标题读取 `tasks-index.sqlite`（`title_overridden=1` 用 `title`，否则用 `cli_title`），MiniMax Code 标题读取 `runtime-state.sqlite` 的 `local_runtime_sessions.title`，缺失或空白时回退 hook 标题，`/api/state` 与 MCP `list_sessions` 同步生效；打开动作写入 `actions.log`（成功无 reason、失败带 reason 与时间戳）。
- Codex 内部后台线程过滤：提示词识别（仅 Codex，提示词以 `This is an app-generated request` 或 `## Memory Writing Agent` 开头，忽略大小写与首尾空白）、`internal` 标记持久化、Stop 改写最近消息后仍保持隐藏、旧 `state.json` 无标记时按标题/最近消息回退识别、非 Codex 同名提示词不受影响、正常无标题 Codex 会话照常保留；`TestCodexMemoryWritingAgentSessionsHidden` 覆盖记忆整理线程 UserPromptSubmit → Stop 全流程隐藏、普通提示不误伤、非 Codex 不误伤与重载后快照无泄漏，`TestLegacyCodexMemoryWritingSessionsHiddenOnLoad` 覆盖旧 `state.json` 仅含标题时加载标记；`TestCodexEmptyEndedSessionsHidden` 覆盖只有 `SessionStart`+`SessionEnd` 的 Codex 空占位线程派生隐藏、不落盘 `internal`、非 Codex 与有标题/内容会话不受影响、同线程收到真实提示词后重新可见，`TestLegacyCodexEmptyEndedSessionsHiddenOnLoad` 覆盖旧 `state.json` 仅有 `SessionEnd` 的空线程加载隐藏且时间线不泄漏。
- 30 天非活跃会话清理：保留工作中、等待审批、待处理审批、排队消息以及恰好 30 天边界的会话，超期空闲/已完成会话被删除并持久化。
- 临时实例下的真实 HUD 交互：置顶分层窗口无边框定位；悬停展开面板；鼠标停在胶囊上滚轮缩放（120 刻度 = 5%）并写入 `hud.json`；点击「允许」后对应 Claude Code 审批 hook 返回 `behavior: allow`，点击「拒绝」后 Codex 审批 hook 返回 `behavior: deny`；拖动停靠到左侧、底部、右侧并写入 `hud.json`（左侧/右侧停靠时面板向内侧展开）；面板溢出提示（「还有 N 条待审批」「还有 N 个会话」）；空闲零重绘与按需重绘下的 CPU 实测见上条「圆润漫画风 HUD 与资源占用」；HUD 四套外观（跟随系统 / 暗夜 / 日光 / 暖纸）的渲染、主题解析、右键菜单命令映射、切换持久化与旧 `hud.json` 兼容（缺省回退跟随系统）；HUD 演示模式（五阶段循环顺序与时长、各阶段视图与胶囊摘要、开启/退出恢复真实视图、演示下点击审批与会话不触碰真实 Store）；点击胶囊的朱红描边 / 笑眼 / 黄色星点 / 静态气泡 / 状态短语互动及约 1.3 秒后自动复原；胶囊摘要 `N 出错` / `N 已完成` 文案与优先级；五阶段与点击互动的离屏渲染预览；70% 缩放下胶囊状态文字最小 13px（`statusFontPx` 各缩放档下限、胶囊宽度按最小字号测量且宽于 9px 宽度、胶囊在画布内）；GDI 字重归一（所有请求字重统一使用真实 Regular 400 且测量一致，不启用粗体、避免伪粗体）；三主题文字对比度回归（正文、次要、弱化文字、状态色相对胶囊/面板/卡片表面色的最低对比度，拒绝按钮常态与悬停态、白字绿色允许按钮及胶囊「Agent 内审批」标签均达标）；面板与快捷盘提示文案在各自宽度内不被截断；Agent 色块 + grokbot 眼角色（六款色块轮廓与品牌配色、五状态 + 说话 + 点击反应、点击反应激活与过期（胶囊内为静态单帧）、HUD 胶囊 / 面板 / 浅色与深色预览、网页面板暗夜与日光矩阵及点击反应截图）；透明底 Orbit 标记（几何 SDF、PNG 透明背景与 ICO 多尺寸、HUD 三主题矢量绘制与预览）；点击胶囊快捷操作盘（四边与 70%/100%/140% 布局、命中区、审批翻页与允许/拒绝、复制最近回复、外观循环、演示模式与错误提示、离屏渲染预览）。
- WebView2 面板（临时数据目录实例，WebView2 Runtime 159.0.4402.55）：从零运行 daemon 后由再次运行的 `orbit.exe` 触发 `POST /api/panel/open`，创建并显示 1 个原生 `OrbitPanelWindow`（`pid` 为 daemon、可见、标题 `Orbit`、实际窗口 1200×820、Orbit 图标）；页面在 WebView2 内正常渲染并显示「已连接」（SSE 实时更新），`PrintWindow` 截图核对无空白；浏览器进程命令行确认带有全部 8 个精简参数；进程组实测 6 个 `msedgewebview2.exe`（browser/crashpad/gpu/renderer/utility×2），工作集约 367–391MB、私有内存约 119–149MB；生产 daemon（13 个会话、112 条时间线）打开 WebView2 面板同样为 6 个进程、工作集约 423MB、私有约 163MB，截图确认真实会话列表与「已连接」正常，关闭后 `msedgewebview2.exe` 归零、daemon 与 HUD 继续运行；重复调用 `POST /api/panel/open` 与再次运行 `orbit.exe` 均复用同一窗口（1 个窗口、6 个进程、无额外 orbit 进程残留）；关闭窗口后窗口与全部 `msedgewebview2.exe` 进程归零，daemon 仍存活，再次触发可重新创建并恢复正常；将窗口缩放到 1000×700 后页面随边界重排（响应式布局正常）；`ORBIT_PANEL_ENGINE=edge` 回退路径实测打开 Edge 应用窗口（`Chrome_WidgetWin_1` 标题 `Orbit`、8 个 Edge 进程、精简参数生效、无 WebView2 进程），关闭后进程退出。
- WebView2 不可用时的自动回退（未设置 `ORBIT_PANEL_ENGINE`，仅把 `WEBVIEW2_BROWSER_EXECUTABLE_FOLDER` 指向不存在的目录并设置 `WEBVIEW2_CHANNEL_SEARCH_KIND=1` 来模拟运行时不可用，不改动系统 Runtime/Registry）：临时 daemon 收到 `POST /api/panel/open` 后 WebView2 环境创建失败，自动拉起 Edge 回退窗口——`Chrome_WidgetWin_1` 标题 `Orbit`、使用临时数据目录下的 `panel-edge` 独立配置、8 个 `msedge.exe` 进程（工作集约 400MB、私有约 141MB）、`--app=` 与全部 8 个精简参数生效；没有创建 `OrbitPanelWindow`，也没有 WebView2 进程；关闭窗口后 Edge 进程归零。
- WebView2 真实交互（临时实例，真实 `mouse_event` / `SendInput` 注入 + UIA 读取）：真实鼠标点击切换到「接入与设置」并聚焦输入框；中文输入法键入 `nihao` + 空格后控件值为 `你好`；ASCII 虚拟键一次注入 9 个字符收到 8 个（漏了 1 个数字键）；`ShowWindow(SW_MINIMIZE)` 最小化后调用 `POST /api/panel/open` 恢复为 `iconic=False`、`fgIsPanel=True`、窗口可见 1200×820，UIA 确认仍停留在「接入与设置」且输入框值保留。
- Edge 应用窗口回退（临时数据目录实例）：`msedge --app=... --user-data-dir=...` 打开无地址栏窗口，窗口标题 `Orbit`；`edgeAppArgs` 单测覆盖精简启动参数；临时配置实测该组参数把面板 Edge 实例的渲染进程从 9 个降到 2 个、私有内存从约 470–800MB 降到约 150–240MB，且页面标题、SSE 连接、路线图与浅色渲染正常、无控制台错误；重复调用复用并聚焦同一窗口；加载中的 `Orbit · 连接中` 也会复用；关闭面板后同时快速启动 3 个 `orbit.exe` 进程最终只出现一个面板窗口（进程内单飞锁 + 跨进程命名信号量启动槽，单测覆盖单飞锁与启动槽互斥）；服务停止后标题变为 `Orbit · 未连接`；重启服务后再次打开会关闭失效旧窗口并新开一个，而不是聚焦旧窗口或叠加多个窗口。
- 图标动画、胶囊热区与跨 Agent 通话特效（`gofmt -l .` 无输出、`go vet ./...` 通过、`go test ./... -count=1 -p 1` 16 个有测试包全部 ok）：新增/更新 `interaction_windows_test.go`（胶囊热区无缝平铺与各缩放命中、热区动作分发与按压-松开同区约束、`preferredSession`/`bestSessionKey` 按 待审批 > 工作中 > 出错 > 已完成 > 空闲 + 最近活动选会话、`applySnapshot` 探测 `AgentMessages` 并生成 950ms 飞行点、飞行点渲染与过期清理、`animKey`/帧步长随状态切换、`sceneKey` 随动画帧与飞行点更新）、`hud_test.go`（`TestTalkTracker` 根消息/回复/去重）、`sessionopen_test.go`（Codex 深链失败回退前置、非深链 Agent 前置、组合失败原因、`claude` 回退尝试、HTTP 与 HUD 共用 `OpenSession` 并写 `actions.log`）、`render_windows_test.go`（胶囊只显示 `N 需要审批` / `N 工作中` / `⋯` 占位与宽度预留、点击首帧全部笑眼并按 45ms 逐槽起跳、面板/快捷盘提示文案宽度）与 `demo_windows_test.go`。隔离 HUD 实例（临时 `ORBIT_DATA_DIR` + 复制生产状态 + hook 注入一个 ZCode 工作中会话）：胶囊显示「1 工作中」且不显示已完成/会话数，间隔 130ms 的两帧在眨眼/浮动/思考点上像素不同；真实鼠标（`computer_batch` 桌面点击）点 ZCode 图标后 `actions.log` 写入 `open-session zcode:verify-work-1 action=foreground ok=true` 且前台窗口变为 `ZCode`；移开再悬停展开面板（无审批时不渲染审批区，显示 4 条会话与底部提示），点第一条会话行再写一条 `open-session` 记录；点状态区打开快捷操作盘（提示「点状态区收起 · 悬停胶囊看详情」），再点收起；点 Logo 后在隔离实例中出现 1186×813 的 `OrbitPanelWindow`。生产已部署并重启（首次验证为 PID 29548 / 端口 52736；移除标题装饰红点（含提示圆点改蓝）与 Logo 卫星点改蓝后部署为 PID 4696 / 端口 57673，接入页折叠卡片后最终部署为 PID 32024 / 端口 52180；11 会话无审批）：真实 HUD（70% 缩放）胶囊只显示 3 个图标与灰色 `⋯`，间隔 180ms 两帧不同；悬停面板显示 14 条会话且无审批区；10 秒空闲动画窗口 CPU 46.9ms（0.47%；此前无动画版本生产四轮 10 秒窗口为 0.0 / 15.6 / 31.3 / 78.1ms，处于同一量级），工作集 37.9MB、私有 57.1MB、25 线程；悬停面板保持展开（100ms 活跃帧率）10 秒窗口 CPU 15.6ms（0.16%），工作集 39.5MB、私有 57.9MB；重启后 `orbit.exe status` 正常，新进程 `orbit.exe mcp --client=codex` 的 `list_sessions` 返回 10 条可投递会话（MCP 进程每次调用重新读取 `daemon.json`）。跨 Agent 通话特效：隔离 HUD 实例注入 Codex → ZCode 的 `send_message`，连续 12 帧（每 85ms）抓屏可见双方气泡与绿色消息点带拖尾从 Codex 图标沿弧线飞向 ZCode 图标（约 425–935ms 帧）；隔离无头服务 + 内置浏览器（临时数据目录，真实 `POST /api/agent-tools/send_message` 触发 SSE）捕获 `.flight-particle`（16×16px、`rgb(16,163,127)` 填充、2px 墨线描边、单个运行中的 WAAPI 动画、时长 920ms、32ms 内 transform 位移变化）、`.flow-card.is-fresh` 为真且 `document.getAnimations()` 为 1；该浏览器环境 `prefers-reduced-motion` 为 false，减少动态效果跳过分支仅由代码路径保证、未在浏览器中单独验证；点击波浪 50ms 帧步长由单测覆盖，未单独做 0.85 秒 CPU 计时。移除标题装饰红点：HUD `drawHeadingPill` 去掉标题前的红色圆点并改为左右对称 12px 内边距，网页面板 `.section-head h2` 删除 `::before` 圆点与左侧 29px 内边距，空状态提示圆点 `.detail-peek .dot` 由红色改为蓝色品牌色；Logo 轨道卫星点（随后改蓝）、待审批数量角标与会话状态点保留。新增 `TestHeadingPillHasNoDecorativeRedDot`（三主题下胶囊左侧内边距像素为 accent 而非 pop，宽度 = 文本 + 24）；重新部署后实测生产悬停面板「Orbit」胶囊与快捷操作盘「快捷操作」胶囊均无装饰红点，服务端 `style.css` 不再包含 `section-head h2::before` 且 `.detail-peek .dot` 使用 `--brand`；内置浏览器打开临时实例截图确认网页面板「待审批」「会话」标题胶囊无红点、空状态提示圆点为蓝色；最终生产进程 `orbit.exe status` 正常、`orbit.exe mcp --client=codex` 的 `list_sessions` 返回 10 条可投递会话；`gofmt -l .`、`go vet ./...`、`go test ./... -count=1 -p 1` 全部通过。Logo 卫星点改蓝：HUD `drawLogo` 不再叠加原先的红色圆点（只保留共享标记自身的蓝色卫星点），网页面板 `--logo-d` 三个主题改为与轨道同蓝（`#45b6ff` / `#1e9be6` / `#1b86c9`），空状态插画 `.detail-orb .moon` 也由 `--pop` 改为 `--brand`，`cmd/orbit-logo` 渐变末段去掉粉红并重新生成 `internal/brand/logo.png`、`orbit.ico` 与 `docs/brand/orbit-icon.{png,svg}`；扩展 `TestBrandMarkPaintAndThemes`（旧红点位置透明、卫星点为蓝色）并新增 `TestLogoPNGHasBlueSatellite`（品牌 PNG 卫星点为蓝色且整图无红色像素）；重新部署后生产 HUD（70% 缩放）放大截图确认胶囊 Logo 卫星点为蓝色、无红色圆点（最终进程 PID 4696 上再次被动截屏并放大 Logo 区域核对，蓝色像素 1276、红色像素 0），服务端 `style.css` 的 `--logo-d` 均为蓝色且 `.detail-peek .dot` 与 `.detail-orb .moon` 均使用 `var(--brand)`（日光、暖纸主题与 `orbit.ico` 只核对了生成器/CSS 色值，未逐项单独截图）；内置浏览器打开临时无头实例裁剪截图确认页头 Logo 为蓝色轨道加蓝色卫星点、空状态插画为蓝色星球与蓝色卫星且无红点；当时生产进程 PID 4696 / 端口 57673，`orbit.exe status` 退出码 0，`orbit.exe mcp --client=codex` 的 `list_sessions` 返回 11 条可投递会话（全部 idle、0 待审批）。接入页折叠卡片：Agent 接入列表改为单列概览行（图标 + 名称 + 接入状态/未检测到客户端 + hooks 数量或「支持 hooks 接入」+ 箭头），点击行展开配置路径、hooks 标签、说明与安装/卸载按钮，再次点击收起；ACP 托管会话卡片同样默认折叠只显示状态胶囊，点击展开说明、命令、表单与启停按钮；新增 `TestSetupPageUsesExpandableCards`（断言 HTML/JS/CSS 的折叠结构与移除旧 `.grid` 列表）；临时无头实例（新构建二进制，复制生产状态）内置浏览器核对默认折叠态 5 个 Agent 概览行全部可见、ACP 折叠行紧随其后（1280×720 下页面总高 750px），点击 Codex 展开显示路径/hooks/说明/按钮且 `aria-expanded=true`，再点 ACP 展开表单与按钮时 Codex 保持展开（独立切换），再次点击 ACP 收起；向临时实例注入新 hook 会话触发 SSE 重绘后已展开的 Codex 卡片仍保持展开（`aria-expanded=true`、页面高度不变），切换暗夜主题后展开态与折叠态配色仍清晰可读，控制台 0 条消息；部署后生产 PID 32024 / 端口 52180，`orbit.exe status` 退出码 0，`orbit.exe mcp --client=codex` 的 `list_sessions` 返回 11 条可投递会话（全部 idle、0 待审批），线上 `index.html`/`app.js`/`style.css` 含新的折叠结构且无旧 `.grid` 规则。
- 界面字体与字号：网页面板 `--font` 以 `"Microsoft YaHei UI", "Microsoft YaHei", "Segoe UI"` 优先，body 基准 15px，全部 `font-size`（现 125 处）按 9.5–21px → 11–22px 映射整体上调 1–2px；HUD 状态字号基准 15px / 下限 14px，标题胶囊 24px 高、14px 字，面板与快捷操作盘字号提升到 12–14px；GDI 字体改用 `CLEARTYPE_QUALITY`，文本蒙版取 max(R,G,B) 覆盖率。`TestStatusFontPxFloor`、`TestPanelHintTextFitsWithoutTruncation` 与全量 `gofmt -l .` / `go vet ./...` / `go test ./... -count=1 -p 1`（16 包）通过；离屏 HUD 预览覆盖 MinScale/DefaultScale/MaxScale、light/dark/warm 与超长审批/会话标题，无截断重叠；临时无头实例（1280×720）实测 `getComputedStyle(body).fontFamily` 为 Microsoft YaHei UI、body 15px、`document.fonts.check('15px "Microsoft YaHei UI"')` 为 true，工作台/路线图/接入与设置三视图与展开卡片、暗夜主题无溢出/裁切、控制台 0 条消息；460px iframe 视口仅探测到无横向溢出（iframe 未带令牌，未截取登录后窄屏画面，窄屏布局未完整验收）。生产已部署并重启为 PID 12832 / 端口 64526（备份 `orbit.exe~13`）：`orbit.exe status` 退出码 0，`list_sessions` 返回 13 条全部 idle，HUD 窗口（640×520，70% 缩放）与 `OrbitPanelWindow`（1200×820）存在，生产面板截图确认为微软雅黑 UI 渲染、已连接、页面显示 16 条会话。
- Codex/MiniMax Code 状态不更新修复（hooks 旧路径）：现象为面板上 Codex 与 MiniMax Code 状态长期停在旧值（`state.json` 最后更新分别停在 01:02 与 01:40），只有 ZCode 持续更新（17:11）；原因是程序目录改名后 hooks 里明文 `command` 与 ZCode 配置已指向 `Orbit\orbit.exe`，但 Codex 5 个 Orbit handler（另有 1 个保留的 `rtk hook codex` PreToolUse）与 MiniMax 11 个 handler 的 `commandWindows`（PowerShell `-EncodedCommand` base64）仍指向已删除的 `AgentHUD-Go\orbit.exe`；Windows 下实际执行的是 `commandWindows`（依据是只有不含该字段的 ZCode 持续更新），失败被 `hookcmd` 静默吞掉；同时 `hooks.Status` 只检查 handler 是否为本应用的 `hook --agent`，未核对路径，导致前端仍显示「已接入」。修复：用 `orbit.exe install --agent codex` / `--agent minimax-code` 重写 hooks（5 个 Codex `commandWindows` 与 11 个 MiniMax handler 全部指向 `Orbit\orbit.exe`，原有 `PreToolUse` 的 `rtk hook codex` 保留）；`internal/hooks/configfile.go` 新增 `handlerRunsExe` / `hooksInstalledFor`，核对明文命令与解码后的 `-EncodedCommand` 是否指向当前 exe，`Status` 与 DeepSeek 状态改用该检查，新增 `TestStatusDetectsStaleHookExecutable` 覆盖旧路径、半迁移（明文已改但编码入口未改）与重装三种情况。验证：`gofmt -l .` 无输出、`go vet ./...` 通过、`go test ./... -count=1 -p 1` 16 包全部 ok；临时实例（端口 57499）用真实 hooks.json 中解码出的编码命令与无 BOM JSON stdin 注入，`codex:verify-codex-1/2` 与 `minimax-code:verify-mm-1` 均进入 `working` 且 `/api/state` 可见；生产部署为 PID 42816 / 端口 59870（备份 `orbit.exe~14`），`orbit.exe status` 退出码 0 且 codex / zcode / minimax-code 的 `hooksInstalled` 均为 true。重装时运行中的 Codex 与 MiniMax Code 进程未立即产生新事件，推测需要重启对应应用（或新开会话）才会重新读取 hooks.json；Codex 修改 handler 后需在 `/hooks` 重新审核并允许。重装后生产 `state.json` 仍停在 17:11:58，需重启应用并收到新事件后再次核对 `state.json` 时间与 `/api/state`。
- Codex Memory Writing Agent 内部线程过滤：现象为 `codex:01a288d1-7436-77a0-8893-6292c5fc3a8f`（cwd `C:\Users\ian\.codex\memories`，标题 `## Memory Writing Agent: Phase 2 (Consolidation)`）仍显示在面板并占用 working；原因是内部线程识别只覆盖 `This is an app-generated request`。修复：`internal/model` 新增 `codexMemoryWritingMarker`，`IsCodexInternalPrompt` 同时识别两种提示前缀，`Session.IsInternal()` 对 `Title`/`LastMessage` 做同样判断，`ApplyHookEvent` 在 `UserPromptSubmit` 置 `Internal` 并随状态保存。验证：`gofmt -l .` 无输出、`go vet ./...` 通过、`go test ./... -count=1 -p 1` 16 包全部 ok；生产部署为 PID 36424 / 端口 51322（备份 `orbit.exe~15`），`/api/state` 会话 26→23、Codex 19→16、Codex 工作中 1→0，`01a282ab` / `01a283f7` / `01a288d1` 三个记忆整理会话均持久化 `internal:true` 且时间线为空、不再出现在快照，生产面板（960×656，Codex 16、总 23）完整文本与顶部/中部/底部滚动截图核对均无 `Memory Writing Agent` 行。
- Codex 空占位会话过滤：面板仍有 8 个「未命名会话」（7 个 cwd 在 `C:\Program Files\WindowsApps\OpenAI.Codex_*\app`，1 个在 `C:\Users\ian\Documents\ChatGPT\MapleHarbor`），它们在 `state.json` 里只有 `SessionEnd` 事件、没有 `Title` / `AppTitle` / `LastMessage`，在 `%USERPROFILE%\.codex\sessions` 也没有对应的 rollout 文件，与 Codex 前台历史一致不可见。修复：`Session.IsInternal()` 增加派生判断（Codex、非 ACP、`StatusIdle`、`LastEvent=SessionEnd`、`CurrentTool`/`Title`/`AppTitle`/`LastMessage` 均为空），`Session.IsInternalMarker()` 只保留显式标记供 `store.load` 持久化，避免把空占位会话永久钉死为内部；新增 `TestCodexEmptyEndedSessionsHidden` 与 `TestLegacyCodexEmptyEndedSessionsHiddenOnLoad`。验证：`gofmt -l .` 无输出、`go vet ./...` 通过、`go test ./... -count=1 -p 1` 16 包全部 ok；生产部署为 PID 13244 / 端口 60242（备份 `orbit.exe~16`），`/api/state` 会话 23→15、Codex 16→8（8 条全部有标题），快照与 MCP `list_sessions` 均无空会话与记忆线程，8 个空会话未写持久化 `internal` 且 3 个记忆线程仍保持 `internal:true`；生产面板完整文本与 1200×820 截图确认「会话 15 个」「Codex 8」、无「未命名会话」行。
- ZCode / MiniMax Code 关窗后台调起：现象为关闭窗口后应用进程仍在运行（ZCode 默认关闭到托盘，隐藏 `Chrome_WidgetWin_1`；MiniMax Code 同样隐藏到托盘），会话 `↗` 报「未找到 ZCode / MiniMax Code 窗口（应用可能未运行）」（`actions.log` 00:21:58–00:22:04 ZCode、00:23:06 MiniMax Code 多次 ok:false；Codex 深链不受影响）。修复：`internal/openapp/openapp_windows.go` 在找不到可见窗口时，对 zcode / minimax-code 用 Toolhelp32 查运行中同名进程的 exe 路径确认应用确实在运行，再以独立进程再次启动该 exe 触发 Electron `second-instance`（不传参数、不等待二次进程退出），每 80ms 轮询 `findAppWindow` 最多 2.5s；未运行时不启动，保持原提示；新增 `summonAppWindow` / `findRunningExe` / `supportsSummon` 及单测（重定向/未运行跳过/超时/运行路径识别）。验证：`gofmt -l .` 无输出、`go vet ./...` 通过、`go test ./... -count=1 -p 1` 16 包全部 ok；生产部署 PID 33844 / 端口 53559（备份 `orbit.exe~17`）。实况用 `WM_CLOSE` 关闭生产 ZCode / MiniMax Code 主窗口：窗口均变为 `vis=False` 而进程继续运行（ZCode 18 个进程、MiniMax Code 10 个进程，主进程存活），`POST /api/sessions/open` 分别用 693ms / 572ms 返回 `ok:true, action:"foreground"`，主窗口恢复可见并成为前台窗口，二次启动进程随即退出、进程数不变，`actions.log` 记录 00:28:37 / 00:28:59 两条 ok:true。
- Claude Code 官方 hooks 文档已核对：`PermissionRequest` 返回 `hookSpecificOutput.decision.behavior`，`Stop` 返回 `decision: "block"` + `reason`，exec form 需要 `command` 为真实可执行文件且 `args` 独立传参；当前安装格式与文档一致。

**未在本机真机验证**

- 本机未安装 Claude Code、DeepSeek Harness 和 `mcode` CLI，以上客户端的真实会话流程未实测；ZCode 与 Codex 已安装 hooks 与 MCP 配置，但真实 Codex / ZCode 会话中的完整跨 Agent 来回对话尚未在重启客户端后实测（Codex 还需在 `/hooks` 重新信任变更过的 hooks）。旧版 `agent-hud.exe --mcp --client=codex` 进程会在 Codex 重启后替换为 `orbit.exe mcp --client=codex`。
- Codex 消息续跑与 hooks 事件格式按官方 hooks 文档实现；本机测试覆盖了 hook 输入/输出和 API 流程，未在交互式 Codex 会话中端到端验证。真实 Codex 调用 `orbit mcp` 时 `_meta` 的线程标识格式、以及真实空闲 Codex 经 `codex queue` 回传新回合，仅通过 MCP 协议测试与假 `codex` 命令行验证，未用真实模型回合实测。
- DSH 桥接插件按 `@deepseek-ai/dsh-hooks-claude-code` 源码（rc.5）与 DSH 官方文档核对；未在真实 DSH 中运行。DSH 的 Stop 桥接没有 `stop_hook_active` 循环保护，本应用只在有排队消息时返回 `block`。
- 点击 Codex 会话实际调用 `codex://threads/<uuid>` 打开线程与 MiniMax Code 会话实际抢占前景窗口未在自动化中真实触发（避免切走当前窗口），仅通过注入打开/前置函数验证了接口分支；HUD 点击 ZCode 图标与会话行已在隔离实例上用真实鼠标触发并前置 ZCode 窗口（见上方验证记录），窗口查找能识别运行中的 Codex / ZCode / MiniMax Code 应用。
- 快捷操作盘内的「复制最近回复」直接调用 Win32 剪贴板（避免覆盖当前剪贴板内容）未在真机上触发：交互逻辑由单元测试与离屏渲染预览覆盖，剪贴板写入由注入 `CopyText` 的测试覆盖，Win32 写入函数仅通过编译与 `go vet`；快捷操作盘的开合已由真实鼠标点击验证。
- 仅支持 Windows 10/11。网页按桌面宽度设计，窄屏移动端布局未验收。
- 路线图的跨 Agent 互发分支、发送失败/取消/排队状态、活动记录聚合与出错筛选只在隔离 fixture 实例上用无头 Edge 验收；本机真实数据当前没有跨 Agent 互发消息，真实界面只核验了会话切换、轮次/未记录结束/空态、筛选与主题。700px 宽仅截图确认布局可用，移动端未验收。
- 实际卸载或不存在系统 WebView2 Runtime 的情况未在本机做（本机已安装 159.0.4402.55，且不改动系统 Runtime/Registry）；已用指向不存在目录的 `WEBVIEW2_BROWSER_EXECUTABLE_FOLDER` 模拟运行时不可用并验证自动回退 Edge，也通过 `ORBIT_PANEL_ENGINE=edge` 验证了强制回退。`windows/amd64` 以外的架构未在真机运行；WebView2 窗口的真实鼠标点击、中文输入法和最小化恢复已验证（最小化由 `SW_MINIMIZE` 触发而非点击标题栏按钮；纯 ASCII 合成按键一次注入漏了 1 个字符，未判定是注入时序还是输入法状态）。
- HUD 只读取主屏工作区（多显示器下不会跟随到副屏）；不同系统缩放比例组合下的显示位置未逐一验收。
- MiniMax 原生 hooks 的审批只能在 MiniMax Code 内处理；面板与 HUD 可操作审批的只有 hooks 可解决的 Agent（Claude Code / Codex / ZCode）和 ACP 托管会话。
- `orbit.exe` 的 Windows 文件资源图标（资源管理器 / 快捷方式上显示的图标）尚未嵌入，需要资源编译器生成 `.syso`；托盘图标、HUD Logo、网页面板图标与 favicon 均已使用新图标。
