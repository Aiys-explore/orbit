## Orbit 0.2.10 · 交接时优先显示当前工作关联的对话

- 在「交给AI接着做」中选好 Agent 和项目后，列表直接展示前 4 条可接手的对话，向下滚动可查看更多。
- 当前工作关联的对话标有「本工作」，优先排在前面。关联对话和其他对话各自按最近更新时间从新到旧排列，关键词搜索结果沿用相同顺序。
- 后台更新导致列表重新排序时，已选对话保持不变。如果该对话变忙或无法接收消息，Orbit 会清空选择和预览，避免发错对象。

### 升级

- 独立版可在 Orbit 安装目录运行 `.\orbit.exe update`，也可下载 [Windows x64 独立版](https://github.com/Aiys-explore/orbit/releases/download/v0.2.10/orbit-windows-amd64.zip)。
- Magpie 用户可下载 [Windows x64 插件版](https://github.com/Aiys-explore/orbit/releases/download/v0.2.10/orbit-magpie-windows-amd64.zip)，在 Magpie 中更新插件。
