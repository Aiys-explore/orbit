# Orbit 0.2.1 · 桌面连接与接入设置

- 修复 Windows 版 Magpie 打开 Orbit 时可能一直提示「插件服务未就绪」的问题。
- 工作台「接入与设置」直接提供「接入图解」。总览和角色设置只列出检测到的 Agent。各项接入能力和操作可在对应的 Agent 卡片查看。
- 插件使用 Orbit 名称和内置图标。部分搜索列表仍按 npm 包名显示。

## Windows 10 / 11 x64

**独立使用**　下载并解压 `orbit-windows-amd64.zip`，运行 `orbit.exe`。升级前请先完成待处理的审批和任务，从托盘退出旧版，再启动新版。已设置登录自启的用户请确认快捷方式指向新程序。

**在 Magpie 中使用**　在「插件 → 发现」搜索 `orbit-desktop-companion`，核对发布者 `aiys-explore`。安装或更新后重新打开侧栏的 Orbit。插件自带桌面程序，可直接显示悬浮胶囊。已有独立版运行时会复用它，更新插件不会替换另行安装的独立版。

Windows 程序未签名。下载后可用 `SHA256SUMS.txt` 核对文件。代码采用 MIT 许可，品牌、Logo 和角色美术的权利说明见 `BRANDING.md`。

## English

Orbit 0.2.1 fixes a startup issue in Magpie Desktop on Windows, adds the Orbit name and embedded icon to the plugin manifest, and puts the illustrated connection guide directly in the workbench setup view.

For standalone use, extract `orbit-windows-amd64.zip` and run `orbit.exe`. The optional Magpie plugin (`orbit-desktop-companion` by `aiys-explore`) includes the desktop app and reuses a running instance. Upgrade an existing standalone installation separately. The Windows binaries are unsigned. Verify downloads with `SHA256SUMS.txt`.
