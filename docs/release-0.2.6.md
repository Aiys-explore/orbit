## Orbit 0.2.6 · 自动分析修复与完整模型选单

修复项目自动分析的几个问题，并补全模型选择：

- 自动分析不再每次创建新的 `orbit-judge-mini-*` 临时项目，改为复用固定的临时工作目录。
- Windows 下后台启动 MiniMax Code 分析时不再弹出命令提示符窗口；分析会话不再切入 Plan 模式，不会停在计划审批。只读限制仍由 Orbit 强制。
- 项目自动分析的 Codex 模型选单改为读取 Codex 实际生效的模型目录（`config.toml` 中的 `model_catalog_json`，未设置时回退 `models_cache.json`），列出全部可见模型（含 `zcode/GLM-5.4` 等 Magpie 路由模型），并按目录显示各模型的思考强度。
- MiniMax 模型选单改为读取 MiniMax Code 的 `config.yaml`，列出其中全部原生模型与 Magpie 路由模型，显示模型名称并按模型提供思考强度；配置缺失时回退内置列表。

### 升级

- 独立版可在 Orbit 安装目录运行 `.\orbit.exe update`，也可下载 [Windows x64 独立版](https://github.com/Aiys-explore/orbit/releases/download/v0.2.6/orbit-windows-amd64.zip)。
- Magpie 用户可下载 [Windows x64 插件版](https://github.com/Aiys-explore/orbit/releases/download/v0.2.6/orbit-magpie-windows-amd64.zip)，在 Magpie 中更新插件。
