# Orbit

[中文](README.md) · [Release notes](docs/release-0.2.5.md) · [Magpie recording](docs/media/magpie-0.2.0.mp4)

Orbit gives each coding agent a small animated character on your Windows desktop. Hover to check progress, click a character to return to a session, or review a pending request in the native panel. Connect Claude Code, Codex, ZCode, MiniMax Code or DeepSeek Harness. The workbench also supports cross-agent messaging, MCP, ACP and one-off headless tasks.

![Five native HUD modes with demo data](docs/media/orbit-modes-0.2.0.gif)

### Quiet background tasks in 0.2.5

On Windows, Orbit now suppresses terminal windows when running automatic analysis, starting background tasks or delivering messages to Codex. Existing settings still apply.

### Desktop avatars in 0.2.4

The blue Orbit avatar shows the highest-priority status across monitored sessions, even in mini mode. Errors take priority over pending approvals and active work. All ten agent avatars sway gently when idle and follow the pointer with their eyes. The capsule refreshes less often when the pointer moves farther away.

### Installed clients and status events

The desktop, workbench and Magpie plugin list detected clients, including clients with no active session. Detection checks known commands and configuration locations. Leftover directories can cause false positives. Custom paths can be missed. Restart Orbit after changing the system PATH. Detection alone does not install integrations.

Orbit 0.2.0 also accepts status events from Gemini CLI, Cursor, Qwen Code, OpenCode v2 and GitHub Copilot CLI. The first three have opt-in configuration with backups beside existing files. The last two use [manual examples](examples/status-bridges/README.md). Their status hooks forward event names and session IDs only. To exchange messages, merge the MCP fragment from the workbench, run `request_pairing` in the intended chat, then enter its eight-character code for that session within two minutes. A paired assistant can call `list_sessions`, `send_message`, `read_inbox` and `get_replies`. With `read_inbox` and `wait: 20`, an idle client can wait up to 20 seconds for new mail. A gold envelope indicates pending mail. This does not launch a closed client. Pairing expires after eight hours and grants no approval or task tools. These five integrations were tested with synthetic clients. Local Codex and MiniMax Code were also tested with real client processes and a loopback model fixture.

The native WebView2 window now runs in a separate child process that exits when the window closes. Hover near an idle character for a greeting, or use the desktop menu to choose one of two gestures or simple idle motion for each character.

## Choose an entry point

Find the latest version on [GitHub Releases](https://github.com/Aiys-explore/orbit/releases). The Windows x64 builds are unsigned. Compare the ZIP's SHA-256 with a trusted copy of the matching manifest before opening it.

| Download | First launch |
| --- | --- |
| `orbit-windows-amd64.zip` | Extract to a permanent folder and open `orbit.exe`. Under 接入与设置, choose the agents you want to connect. |
| `orbit-magpie-windows-amd64.zip` | Extract to a writable folder. With Magpie installed, run `Install-Orbit.cmd` and confirm only if you trust the package. The script starts Orbit and installs the plugin locally. For manual installation, run `magpie plugin add "$PWD"` inside the extracted `orbit-desktop-companion` folder in PowerShell. |

Both entry points reuse one local instance. If you need Orbit to keep running when Magpie closes, launch the standalone EXE **before** opening Magpie. Windows can terminate processes started by the plugin when the host exits. Finish active tasks before changing launch order or upgrading.

## Make it yours

Right-click the HUD to choose classic, glass, floating characters, mini or edge mode. Pick a first character, drag across displays, and choose dark, light or warm paper. Pause idle animation for a quieter desktop. Hold Alt to interact through click-through mode. Use the tray to restore a hidden HUD and disable click-through.

![Ten Orbit characters and their 32 px expressions](docs/media/orbit-characters-rc7.png)

The bottom row is a rendering test. The five new integrations support status and optional paired mailboxes. Their approval expressions are previews. [Mail arriving and being picked up](docs/media/orbit-mail-rc9.gif) · [Watch a simulated Codex and Gemini exchange](docs/media/orbit-handoff-rc8.gif) · [OpenCode working and earlier animation](docs/media/orbit-messages.gif) · [See the original character states](docs/media/character-states.png).

## Usage and privacy

The optional Magpie page displays limited status summaries, appearance settings, and today's, 7-day and 30-day usage. Model percentages use the whole period as their denominator. Missing values are shown as a dash. Costs are estimates. Cached quotas can lag behind the provider.

The plugin service binds to loopback. An independent page ticket keeps the daemon token out of the plugin page. Use the trusted workbench for full conversations and approvals. Keep the data directory, page links and runtime files private. Installing the plugin does not install hooks or MCP integrations.

## Upgrade, remove or build

Keep a private backup. Disable the plugin and quit Orbit before upgrading. Extract the new version to a separate folder and verify agent paths after moving the EXE. To roll back, exit the new instance and start the previous copy. Removing only the plugin leaves shared data in place. The standalone uninstaller also removes Orbit's agent integrations and asks whether to delete shared data.

Build on Windows x64 with Go, Python 3.11+ and npm. Run `python -B scripts/package_release.py` for a new, isolated output directory. See [packaging and checks](docs/distribution.md) and [verification scope](docs/verification.md).

## License

Copyright (c) 2026 Aiys Explore. The code is licensed under [MIT](LICENSE). Rights in Orbit branding, logos and original character artwork are [reserved separately](BRANDING.md). Third-party materials retain their respective licenses.
