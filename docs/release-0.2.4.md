## Orbit 0.2.4 · 桌面头像与状态提醒

Windows x64 用户可下载 [独立版](https://github.com/Aiys-explore/orbit/releases/download/v0.2.4/orbit-windows-amd64.zip) 或 [Magpie 插件版](https://github.com/Aiys-explore/orbit/releases/download/v0.2.4/orbit-magpie-windows-amd64.zip)。本次动效更新适用于独立版的桌面胶囊。

### 从蓝色头像查看整体状态

- Orbit 汇总受监控会话的状态，切到迷你胶囊也能看到提醒。
- 有任务出错时优先显示红色感叹号。错误解除后，若还有待审批的操作，会显示黄色提醒。没有错误或待审批操作、仍有任务运行时，头像上方会出现跳动的圆点。
- 最后一个任务完成时，Orbit 会短暂露出笑脸，随后回到待机。工作台保留会话的完成状态。

### 头像会跟随鼠标

- Orbit 和全部十种 Agent 角色在空闲时按各自的节奏轻轻摇摆，眼睛跟随鼠标移动。
- 鼠标移远后仍保留视线跟随，胶囊会降低刷新频率。复用头像图像和绘图缓冲区，减少重复绘制和内存分配。
- 想让头像保持安静，可在「外观」中选择「空闲时暂停动画」或「减少动态效果」。

### 安装与升级

程序未签名。请核对附件 [SHA256SUMS.txt](https://github.com/Aiys-explore/orbit/releases/download/v0.2.4/SHA256SUMS.txt)，退出旧版并备份配置与数据，再按[安装与回退指南](https://github.com/Aiys-explore/orbit/blob/v0.2.4/docs/distribution.md)更新。
