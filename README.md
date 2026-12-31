![Orbit · 多个 Agent，一个工作台。Windows 本地优先](docs/media/overview-zh.png)

<p align="center">
  <a href="https://github.com/Aiys-explore/orbit/releases/latest/download/orbit-windows-amd64.zip"><strong>下载 Windows 独立版</strong></a>　·　<a href="magpie/README.md">安装 Magpie 插件</a>　·　<a href="docs/guide.md">使用指南</a>　·　<a href="https://github.com/Aiys-explore/orbit/releases">更新日志</a>　·　<a href="README.en.md">English</a>
</p>

Orbit 把不同 Agent 的对话整理到同一项工作里。桌面上的小角色告诉你谁在忙，工作台帮你看清**哪件事等你决定、哪件事还缺材料、哪件事已经交付**。

## 先看今天需要你做什么

打开「我的工作」，就能看到几个项目的进度。比如，封面插画还在等客户提供配色，新版手册已经改好，正等你看最后一遍。

![我的工作看板。封面在等配色，手册待确认，术语表已完成](docs/media/work-board.png)

### 一份手册，两个 Agent，一条时间线

Codex 修好目录，检查了 24 页。MiniMax Code 复核手机排版时，发现附录还有两张旧图。Codex 换好图后，你可以直接从「待我处理」打开原对话，核对预览版。

![新版手册上线的工作时间线，显示两段对话的三条回复](docs/media/my-work.png)

*以上是独立版的实际界面，使用虚构项目演示。你可以把多段会话拖到同一项工作，也可以让某段会话只发提醒。*

## 从桌面提醒到项目交接

| 桌面伙伴 | 跨 Agent 协作 |
| --- | --- |
| ![桌面胶囊的五种外观](docs/media/orbit-modes-0.2.0.gif) | ![模拟 Codex 与 Gemini 收发消息](docs/media/orbit-handoff-rc8.gif) |
| 悬停看进度，点击角色返回会话。支持面板审批的请求，可以直接允许或拒绝。 | 配好 MCP 后，Agent 可以向另一个会话发消息、取回回复。动图演示配对收件箱。 |

**工作管理**　用列表处理眼前的事，用看板查看所有项目。展开工作记录，按工作、会话或项目回看进度，也能把下一步交给 Agent。

**项目与客户**　关联本地文件夹，在项目时间线上查看并行工作。为周期事项设提醒，交接时带上已确认的背景。[查看项目协作示例](docs/standalone-office-preview.md)

**项目记忆**　例如，客户要求每版手册都附术语表，只有这次封面要用橙色。你可以把前者存到客户主线，把后者留在本项目。勾选材料、预览，再逐条核对建议及来源，确认后保存。[了解记忆提炼](docs/standalone-office-preview.md#跨会话语义提炼)

**用量与控制**　查看可用的模型用量和费用估算。套餐额度来自缓存，可能有延迟。可以按项目暂停自动分析，或只让指定会话参与工作整理。

## 第一次使用

适用于 **Windows 10 / 11 x64**。发布程序未签名，请先从[发布页](https://github.com/Aiys-explore/orbit/releases/latest)下载并核对 `SHA256SUMS.txt`。

| 选择入口 | 如何开始 |
| --- | --- |
| [独立版](https://github.com/Aiys-explore/orbit/releases/latest/download/orbit-windows-amd64.zip) · 完整工作台 | 解压到固定目录，运行 `orbit.exe`。在「接入与设置」连接助手，再关联项目文件夹。Codex 用户请在 `/hooks` 中审核要信任的通知。 |
| [Magpie 插件](https://github.com/Aiys-explore/orbit/releases/latest/download/orbit-magpie-windows-amd64.zip) · 状态和用量速览 | 已有 Magpie 时，解压后运行 `Install-Orbit.cmd`。插件与独立版共用本机实例，完整对话和审批请打开工作台。 |

### 你常用的 Agent 能做什么？

Orbit 可以检测十种客户端。检测到客户端后，由你选择要启用的接入方式。

| 接入方式 | 客户端 | 能力 |
| --- | --- | --- |
| 会话接入 | Claude Code、Codex、ZCode、MiniMax Code、DeepSeek Harness | 会话、消息和审批能力因客户端而异。Claude Code、Codex、ZCode 支持面板审批。 |
| 状态通知 | Gemini CLI、Cursor、Qwen Code | 在接入页配置状态事件。Cursor 只接入部分事件。 |
| 手动桥接 | OpenCode v2、GitHub Copilot CLI | 按[示例](examples/status-bridges/README.md)连接状态通知。 |

后两组默认只同步状态。互发消息需另配 MCP 和配对收件箱。原生 MiniMax Code 的审批在客户端内处理，ACP 托管会话可在面板审批。[接入细节与限制](docs/guide.md#接入-agent)

## 数据留在哪里？

Orbit 服务只监听 `127.0.0.1`，默认将数据保存在 `%LOCALAPPDATA%\Orbit`。请保护好数据目录和带令牌的面板链接。

**调用模型前请核对材料范围。** 启用自动分析或确认发送记忆提炼材料后，所选 Agent 可能把对话片段和摘要发送给模型服务商并消耗额度。重要结论请回看原文。

[安装、升级与回退](docs/distribution.md) · [命令行与构建](docs/guide.md#命令行) · [验证范围](docs/verification.md) · [版本说明](docs/release-0.2.10.md)

© 2026 Aiys Explore · 代码采用 [MIT 许可](LICENSE)。品牌、Logo 与原创角色美术[单独保留权利](BRANDING.md)。第三方素材保留各自许可。
