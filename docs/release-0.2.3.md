## Orbit 0.2.3 · 我的工作与项目时间线

Windows x64 独立版请下载 [orbit-windows-amd64.zip](https://github.com/Aiys-explore/orbit/releases/download/v0.2.3/orbit-windows-amd64.zip)。使用 Magpie 的用户可下载 [orbit-magpie-windows-amd64.zip](https://github.com/Aiys-explore/orbit/releases/download/v0.2.3/orbit-magpie-windows-amd64.zip)。

### 从会话整理工作

- 「我的工作」集中展示需要确认的事项、下一步和等待条件。右键工作可查看常用操作。标记处理结果只更新工作记录，不会代发邮件。
- 支持批量选择哪些会话纳入工作管理，哪些只接收提示。会话归档与工作归档分开处理，切回窗口或手动刷新可同步会话变化。
- 看板支持拖动、拆分和合并工作。手动调整的归属和受保护字段在自动更新时保留。
- 工作、会话和项目时间线可追溯跨会话进度、交付物及前置条件。项目工作台集中管理项目资料、交接记录和操作规范。
- 修复 Windows 短路径与完整目录名混用时会话漏关联的问题。

### 时间与自动分析

- 修复历史片段把导入时间显示为回复时间的问题。优先采用原始会话记录的时间，MiniMax 可区分本轮开始和回复保存时间。缺少原始时间时标明时间来源。
- 可按需启用 Agent 分析，对新增内容判断工作归属、进度和依赖关系。启用前请确认所选模型和数据范围。会话片段和工作摘要可能发送给模型服务商并消耗额度，重要判断请核对原对话。

### 安装与升级

程序未签名。请核对本页附件 SHA256SUMS.txt，退出旧版并备份配置与数据，再按[安装与回退指南](https://github.com/Aiys-explore/orbit/blob/v0.2.3/docs/distribution.md)更新。独立版和 Magpie 版按使用方式选一个即可。
