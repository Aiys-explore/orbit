# Orbit 与鹊楼的功能对照

核对日期为 2026-12-26。Orbit 按本地 0.2.0 候选代码和隔离验收记录，鹊楼按 [npm 0.5.1 清单](https://registry.npmjs.org/magpie-hud/0.5.1) 和[公开说明](https://github.com/hongmaple0820/magpie-plugin-pack/tree/main/plugins/magpie-hud)。后者是作者声明，未对其安装包做性能或功能实测。README 和 npm 清单列出的 MCP 工具数量不同，本文只比较明确列出的功能。

| 用户需求 | Orbit 0.2.0 | 鹊楼公开说明 | 判断 |
| --- | --- | --- | --- |
| 离开 Magpie 继续工作 | 独立 EXE、托盘和工作台。先独立启动可在宿主退出后保留同一进程 | 主打依附 Magpie 的页面和服务 | Orbit 的独立入口有明确优势。宿主直接拉起时受进程生命周期限制 |
| 一眼看出谁在忙 | 每个 Agent 一个角色，可指定首位、独立隐藏、上下排序，待审和出错时临时显示。支持逐角色切换待机动作、透明、三主题、贴边和安静待机 | 悬浮条、侧边栏、单独的桌宠与皮肤 | 共同覆盖桌面状态。Orbit 将每个角色直接绑定到会话和点击目标 |
| 接入、审批与消息 | 检测十种 Agent，已安装的自动出现。原五类按客户端能力处理会话和审批，另五类可在状态接入后配对 MCP 收件箱，立即取件、等信、发信与回复 | 宣称检测 105+ Agent、27 类会话扫描、跨会话投递 | 鹊楼的检测面更宽。检测、读会话、可执行审批是三个不同层次 |
| 额度与用量 | 插件摘要、模型排序与本期占比、可选的 7 天和 30 天本机观测历史。桌面底栏切换今日用量和最高有效套餐使用率，带 80% 和 100% 提示、重置倒计时 | 分渠道额度、历史曲线、费用、重置情报和冷却状态 | 双方都有基础监测。多供应商历史和风控状态仍是 Orbit 缺口 |
| 快速操作 | 三项可选全局快捷键、Alt 临时交互、托盘找回、快捷操作盘、会话跳转 | 侧栏和多个面板入口、MCP 工具 | Orbit 保持完整对话和审批在可信工作台内。插件不接收主令牌 |

## 支持名单的边界

鹊楼是 Magpie 的状态面板。按其[公开说明](https://github.com/hongmaple0820/magpie-plugin-pack/tree/main/plugins/magpie-hud)，宿主名单、能扫描会话的客户端、能提供具体阶段的事件源各有不同。Orbit 将对标说明放在支持范围里，不把鹊楼计为第十一个 Agent。桌面只列检测到的角色，旧会话不构成安装证据。

Orbit 保留 Claude Code、Codex、ZCode、MiniMax Code 和 DeepSeek Harness 原有接入。新增 [Gemini CLI](https://geminicli.com/docs/hooks/reference/)、[Cursor](https://cursor.com/docs/agent/hooks)、[Qwen Code](https://qwenlm.github.io/qwen-code-docs/en/users/features/hooks/) 可选配置状态 Hooks。[OpenCode](https://opencode.ai/docs/build/plugins/server) 和 [GitHub Copilot CLI](https://docs.github.com/en/copilot/reference/hooks-reference) 提供[手动示例](../examples/status-bridges/README.md)。均不通过读取聊天记录推断进度。新增五类的状态通道与收件箱分开。会话由用户确认配对，不按最后活跃窗口猜测。工作台提供 [Gemini](https://geminicli.com/docs/tools/mcp-server/)、[Cursor](https://cursor.com/docs/context/mcp)、[OpenCode v2](https://opencode.ai/docs/mcp-servers/)、[Copilot CLI](https://docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/add-mcp-servers) 和 [Qwen](https://qwenlm.github.io/qwen-code-docs/en/users/features/mcp/) 的本地 MCP 配置片段。OpenCode 如提供会话元数据，Orbit 会核对其与配对会话是否一致。已用模拟客户端验证，实际客户端版本兼容性待验收。

## 本轮取舍

[Magpie 页面接口](https://usemagpie.ai/docs/zh/plugins) 提供三个周期的 `usage:summary`，模型最多 20 个。已接入可见页定时刷新、模型排序和占比。分母采用周期总数，避免把截断的模型列表当作全量。额度由本机缓存单独筛选，超过 24 小时、读取失败或时间不可信的读数标为历史，不作为本轮告警。24 小时是 Orbit 的显示策略。

三个窗口相互重叠，不能直接画出按日或按小时的真实趋势。供应商名字也不足以证明某一会话花费了多少。本版没有新增账簿扫描、逐条请求记录或账号权限。0.2.0 覆盖桌面用量速览和角色自定义。桌面提示优先留给审批，日汇总最多保留 90 秒，额度与日汇总独立过期。另有三项快捷键、角色待机动作选择和本机历史。历史只保留用户开启后各日最后一次观测的汇总，未记录日期保留空缺。分渠道历史、独立皮肤和按会话归集费用仍未实现。

## 分发

[Magpie 发布与上架说明](https://usemagpie.ai/docs/zh/plugins)区分本地安装、npm 搜索和 GitHub 发现。Orbit 的插件位于 `magpie/`，根目录的 `magpie-plugin.json` 指向该子目录。公开发现需要先发布带有原生程序的 npm 包，包内 repository 指向本仓库，再给 GitHub 仓库添加 `magpie-plugin` 主题。普通用户也可以解压插件 ZIP 进行本地安装。没有上传包、添加主题或申请上架。
