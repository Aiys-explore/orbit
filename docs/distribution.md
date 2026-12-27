# Orbit 分发与验收

Windows 10 / 11 x64 用户只需选一个 ZIP。先从可信的同一版本发布页取得 `SHA256SUMS.txt`，在下载目录执行 `Get-FileHash .\orbit-windows-amd64.zip -Algorithm SHA256`，与清单中同名文件比对。下载插件时请换成插件 ZIP 文件名。哈希不一致时停止安装。当前程序未签名。

| 使用场景 | 下载文件 | 首次使用 |
| --- | --- | --- |
| 直接运行 | `orbit-windows-amd64.zip` | 完整解压到固定目录，双击 `orbit.exe`。从托盘打开工作台，在「接入与设置」选择 Agent |
| Magpie 侧栏 | `orbit-magpie-windows-amd64.zip` | 按[插件安装指南](../magpie/README.md)添加本地目录。自带同一份主程序，无需重复下载 |

两个入口复用正在运行的实例，默认共享 `%LOCALAPPDATA%\Orbit`。隐藏胶囊后可用托盘恢复。Windows 上需要退出 Magpie 后仍常驻时，先独立运行 Orbit，再打开 Magpie。由宿主启动的子进程可能随宿主退出。插件声明 `usage:summary`，还会读取本机额度缓存并在回环地址提供页面服务。不要分享数据目录、页面链接或安装后生成的 `launch/runtime.js`。

## 升级和回退

1. 完成任务，停用插件，从托盘退出 Orbit。保留原安装包、程序目录和私有数据备份。不要用卸载工具做升级。
2. 新版解压至新目录，启动一个入口。核对外观、会话和接入状态。路径改变可能使原 hooks 或 MCP 仍指向旧程序，只对确认需要更新的 Agent 重新配置。
3. 异常时先关新版，再从原目录启动旧程序或重新添加旧插件。保留升级后的数据副本，核对设置兼容性后再决定是否恢复备份。构建脚本不迁移用户数据，也不自动回退。
4. 只卸插件可在 Magpie 中移除。完整卸载前停用插件并备份数据，双击同目录 `orbit-uninstall.exe`。「是」删除共享数据，「否」保留数据，两者都会移除程序与 Agent 接入。「取消」退出卸载。

### 原地更新和恢复范围

独立版的 `orbit.exe update --check` 只检查 GitHub Releases。执行 `orbit.exe update` 前先备份旧版完整目录与数据。它只替换主程序，保持现有 Hook 和 MCP 路径。使用插件内置程序时，通过 Magpie 更新包。若希望卸载工具和离线指南也同步，请使用完整 ZIP，在原路径切换整个程序目录。

更新时若有待审批、投递中消息或运行中任务，默认取消更新。下载后再检查一次。安装失败或新版启动后两秒内退出时会尝试恢复旧程序。超过这个时间的异常、旧版本升级器自身的行为以及数据恢复都需要单独核对。不要把 `orbit.exe.old` 当作长期备份。

使用登录启动时检查启动文件夹与 `orbit.exe autostart status`。已有 `Orbit.lnk` 时复用快捷方式，避免叠加注册表启动项。更换安装路径后需单独确认快捷方式的目标。

## 本地构建

在仓库根目录使用 Windows PowerShell，建议固定 Go 1.27.5、Python 3.14.6、Node 24.18.0 和 npm 11.16.0。脚本使用 Python 3.11+ 标准库和本机 Go、npm。无需启动 Magpie 或桌面服务。

```powershell
python -B scripts/package_release.py
```

默认生成 `.orbit-build-c/candidates/<版本>-<随机标识>/`。可指定尚不存在的目录，显式复制已有介绍片。省略 `--video` 时不附视频。脚本仅检查 MP4 文件头与原件哈希，不检查画面和音轨。

```powershell
$out = ".orbit-build-c/candidates/check-a"
$video = ".orbit-build-c/release/0.2.0/orbit-0.2.0.mp4"
python -B scripts/package_release.py --out $out --video $video
if ($LASTEXITCODE -ne 0) { throw "打包失败" }
python -B scripts/verify_release.py --out $out --video $video
```

使用同一份源文件、工具链和视频，再指定另一个新目录构建。比较两份 `SHA256SUMS.txt` 的 SHA-256，完全相同表示清单记录的文件逐一相同。多人并行时先固定源码快照，包含未跟踪的插件和资源。Go 使用 `-trimpath -buildvcs=false`、amd64 v1、关闭 CGO。ZIP 固定顺序、时间与权限。TGZ 在白名单暂存目录通过离线 `npm pack --ignore-scripts` 生成。不同工具链或压缩库版本可能改变字节。

构建只对刚生成的两个 EXE 分别调用 `version` 和 `--version`。静态校验器对照当前工作树及 Go 许可，不解压、不运行待检包。校验清单、包内二进制、插件哈希、README、声明和文件白名单，拒绝重复条目、额外文件和链接。它不能证明发行者身份或可执行文件源码来源。回归命令为 `python -B scripts/test_package_release.py -v`，测试用目录在 `.orbit-build-c/pack-tests/`。

## 文件布局和兼容性

- 输出根目录有两个 ZIP、`orbit-desktop-companion-<版本>.tgz`、`orbit.exe`、`orbit-uninstall.exe`、`LICENSE`、`BRANDING.md`、`NOTICE.txt`、可选 `orbit-<版本>.mp4` 和两空格分隔的 `SHA256SUMS.txt`。
- 独立 ZIP 根目录含两个 EXE、`README.txt` 和 `NOTICE.txt`。插件 ZIP 保留 `orbit-desktop-companion/` 前缀，TGZ 使用 `package/`，核心插件目录均为同一组 21 个文件，含项目 LICENSE 和 BRANDING.md。插件 ZIP 另附 `Install-Orbit.cmd`、离线图解和状态桥接示例。安装命令需要用户确认。
- 不覆盖已有目录、根程序、`magpie/bin` 或源码树中的 `NOTICE.txt`。历史 `check_release.py` 和 GUI 工具写死了旧路径，部分会启动服务或改写旧包。检查新目录请使用上述校验命令。新联调工具直接接收候选目录，使用临时配置。

## 发布前复核

- 两个 ZIP 和 TGZ 都包含 NOTICE.txt。已核对五份 PNG 与 [Agent HUD 上游资产](https://github.com/jazzenchen/agent-hud-open/tree/69b255649e0ecba19426f862c5215fd7ebe4a3c3/src/packages/hud/src/assets) 的 Git 对象一致，并附上[上游 Apache 2.0 许可](https://github.com/jazzenchen/agent-hud-open/blob/69b255649e0ecba19426f862c5215fd7ebe4a3c3/LICENSE)、原有 LobeHub MIT 和第三方说明。上游集合的声明还提到本项目没有使用的其他资源。
- 对照 [Microsoft.Web.WebView2 1.0.3856.49](https://www.nuget.org/packages/Microsoft.Web.WebView2/1.0.3856.49) 核实 x64 加载器逐字节一致，带入 SDK 的 LICENSE.txt 与 NOTICE.txt。另附 Go 工具链许可。离线校验会检查七份说明和许可、加载器与五个 PNG 的摘要。[WebView2 分发说明](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/distribution) 区分了加载器和运行时。未将完整浏览器运行时打入安装包。
- Aiys Explore 的软件代码使用 [MIT](../LICENSE)。品牌、Logo 和原创角色美术[单独保留权利](../BRANDING.md)。核对三个包中的 LICENSE、BRANDING.md 和 NOTICE.txt。
- 核对版本、变更说明、截图、安装与回退实测，检查 Git 待发布文件无票据、配置或私有数据。npm 包只检查暂存目录产生的 TGZ，勿直接打包源码目录。GitHub Release、npm 发布和插件上架须另行授权。
