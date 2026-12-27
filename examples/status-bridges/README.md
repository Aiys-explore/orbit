# OpenCode 和 GitHub Copilot CLI 状态桥接

这两个示例默认不执行。Orbit 不会替你安装、修改或移除它们。已用模拟事件检查，尚未用真实账号验收。只在自己信任的本地环境中启用。先启动 Orbit，再在副本中将所有占位路径换成已核验的本机 orbit.exe 绝对路径，保留正斜杠。路径变更时同步更新副本。

- **OpenCode v2** 需要 [Plugin.define 和 ctx.event.subscribe](https://opencode.ai/docs/build/plugins/server)。将副本保存为独立的 `~/.config/opencode/plugins/orbit-status.js`，使用自定义配置目录时按[插件发现规则](https://opencode.ai/docs/plugins/)调整。仅订阅 [session.status](https://opencode.ai/docs/build/api)，从 data.sessionID 和 data.status.type 取值。busy 对应工作，随后 idle 对应本轮结束，不代表任务成功。忽略重试、重复和无开始的空闲事件。插件至多同时记住 256 个忙碌会话。旧版插件接口不兼容。
- **GitHub Copilot CLI** 需要支持 [exec、args 和 PascalCase 事件](https://docs.github.com/en/copilot/reference/hooks-reference)的版本。在可信任、仅供本机测试的项目中，将副本保存为 `.github/hooks/orbit-status.json`。避免提交带有本地路径的文件。保留事件名大小写，确保传入 hook_event_name 和 session_id。此示例只面向命令行。Copilot 原始输入可能含正文和路径，Orbit 回调在本机筛掉这些字段。

不要覆盖已有文件。按客户端提示审查并重新加载，运行一次简单任务，检查对应角色能否从工作状态恢复。若未显示，请确认客户端能被 Orbit 发现、版本与示例一致且插件已获准加载。手动接入没有可供 Orbit 核对的配置状态，请以实际事件为准。停用时移出自己添加的副本并重新加载，再卸载或移动 Orbit。

两种接入都只传事件名和会话编号，不接收审批、会话内容、续写或 MCP 消息。
