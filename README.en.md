![Orbit · Many agents. One workbench. Local-first on Windows.](docs/media/overview-en.png)

<p align="center">
  <a href="https://github.com/Aiys-explore/orbit/releases/latest/download/orbit-windows-amd64.zip"><strong>Download for Windows</strong></a>　·　<a href="docs/guide.en.md#choose-an-entry-point">Magpie plugin</a>　·　<a href="docs/guide.en.md">User guide</a>　·　<a href="https://github.com/Aiys-explore/orbit/releases">Releases</a>　·　<a href="README.md">中文</a>
</p>

Orbit brings conversations from different agents together around the work they share. Desktop characters show who’s busy. The workbench shows **what needs your decision, what’s blocked and what’s done**.

## See what needs your attention

Open **My Work** (我的工作) to see your projects side by side. The illustrator is waiting for the client’s colors. The new handbook is ready for your final review.

![Board showing work in progress, a blocked illustration, a handbook awaiting review and two completed items](docs/media/work-board.png)

### One handbook, two agents, one timeline

Codex fixes the links in the table of contents and checks all 24 pages. MiniMax Code tests the mobile layout and spots two outdated images in the appendix. Once Codex replaces them, open the original conversation from **Needs my review** (待我处理) to check the preview.

![The handbook timeline combines three replies from two conversations, newest first](docs/media/my-work.png)

*These screenshots show the standalone app’s Chinese interface with fictional projects. Drag conversations onto the same work item, or keep a conversation out of the board and receive notifications only.*

## From a desktop alert to a handoff

| Desktop characters | Cross-agent messages |
| --- | --- |
| ![Five ways to display the desktop characters](docs/media/orbit-modes-0.2.0.gif) | ![Simulated mailbox exchange between Codex and Gemini](docs/media/orbit-handoff-rc8.gif) |
| Hover for progress, click to return to a session and approve or deny supported requests from the panel. | With MCP configured, one agent can message another session and collect its reply. The animation shows paired inboxes in action. |

**Work tracking** · Switch between a focused list and the full board. Trace a decision by work item, conversation or project, then hand the next step to an agent.

**Projects and clients** · Link local folders, track parallel work on a project timeline and set reminders for recurring tasks. Choose whether to include approved context in handoffs. [Project walkthrough (Chinese)](docs/standalone-office-preview.md)

**Project memory** · A client wants a glossary in every handbook, but an orange cover only for this edition. Keep the glossary rule at client level and the color choice in this project. Select excerpts, preview what will be sent and review each suggestion against its sources before saving. [Memory review (Chinese)](docs/standalone-office-preview.md#跨会话语义提炼)

**Usage and controls** · Check model usage, cost estimates and cached quotas where available. Pause automatic analysis for a project or choose which conversations to include.

## Get started

Orbit runs on **Windows 10 and 11 x64**. The binaries are unsigned. Verify your download against a trusted copy of `SHA256SUMS.txt` from the [release page](https://github.com/Aiys-explore/orbit/releases/latest).

| Choose an entry point | First launch |
| --- | --- |
| [Standalone](https://github.com/Aiys-explore/orbit/releases/latest/download/orbit-windows-amd64.zip) · Full workbench | Extract to a permanent folder and run `orbit.exe`. Connect an agent under 接入与设置, then link a project folder. In Codex, review the hooks you want to trust under `/hooks`. |
| [Magpie plugin](https://github.com/Aiys-explore/orbit/releases/latest/download/orbit-magpie-windows-amd64.zip) · Status and usage | With Magpie installed, extract the ZIP and run `Install-Orbit.cmd`. Both entry points share one local instance. Open the workbench for full conversations and approvals. |

### What can your agent do?

Orbit detects ten clients. You choose which integrations to enable.

| Integration | Clients | Capabilities |
| --- | --- | --- |
| Sessions | Claude Code, Codex, ZCode, MiniMax Code, DeepSeek Harness | Session and messaging support varies. Claude Code, Codex and ZCode support panel approvals. |
| Status hooks | Gemini CLI, Cursor, Qwen Code | Configure status events from the setup page. Cursor supports a subset of events. |
| Manual status bridges | OpenCode v2, GitHub Copilot CLI | Follow the [bridge examples](examples/status-bridges/README.md) to forward status events. |

The last two groups share status only by default. Messaging requires separate MCP and inbox pairing. Handle native MiniMax Code approvals in the client. ACP-managed sessions support panel approvals. [Integration details](docs/guide.en.md#installed-clients-and-status-events)

## Where does your data go?

Orbit listens only on `127.0.0.1` and stores data in `%LOCALAPPDATA%\Orbit` by default. Keep your data folder and token-bearing panel links private.

**Check what you share with a model.** When you enable automatic analysis or confirm a memory extraction request, your agent may send excerpts and summaries to its provider and incur charges. Check important decisions against the original conversation.

[Upgrade, remove or build](docs/guide.en.md#upgrade-remove-or-build) · [Verification scope (Chinese)](docs/verification.md) · [Release history](https://github.com/Aiys-explore/orbit/releases)

© 2026 Aiys Explore · Code is [MIT licensed](LICENSE). Orbit branding, logos and original character artwork are [reserved separately](BRANDING.md). Third-party materials retain their own licenses.
