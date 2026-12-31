## Orbit 0.2.11 · 修复旧备份被占用时的升级失败

- Windows 独立版更新时，如果旧的 MCP 进程仍在使用上一份备份，Orbit 会为本次升级另建备份，无需中断已有连接。
- 新版启动失败时，更新器会尝试恢复本次升级前的程序。仍被占用的备份会保留，后续启动或更新时再尝试清理。

### 升级

从旧版本升级到 0.2.11 时，执行更新的仍是旧版程序。如果遇到旧备份无法删除的提示，可在保存工作后退出相关客户端，重新启动 Orbit 再更新。安装 0.2.11 后，后续升级会使用新的备份机制。

- 独立版可在 Orbit 安装目录运行 `.\orbit.exe update`，也可下载 [Windows x64 独立版](https://github.com/Aiys-explore/orbit/releases/download/v0.2.11/orbit-windows-amd64.zip)。
- Magpie 用户可下载 [Windows x64 插件版](https://github.com/Aiys-explore/orbit/releases/download/v0.2.11/orbit-magpie-windows-amd64.zip)，在 Magpie 中更新插件。
