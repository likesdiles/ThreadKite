# ThreadKite

[English](README.en.md) · [参与贡献](CONTRIBUTING.md) · [更新记录](CHANGELOG.md)

[![最新正式版](https://img.shields.io/github/v/release/likesdiles/ThreadKite)](https://github.com/likesdiles/ThreadKite/releases/latest)
[![构建验证](https://github.com/likesdiles/ThreadKite/actions/workflows/release.yml/badge.svg?branch=main)](https://github.com/likesdiles/ThreadKite/actions/workflows/release.yml)
[![许可证](https://img.shields.io/github/license/likesdiles/ThreadKite)](LICENSE)

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="brand/threadkite/horizontal-dark.svg">
    <img src="brand/threadkite/horizontal-light.svg" width="360" alt="ThreadKite">
  </picture>
</p>

**ThreadKite 是自托管的 Codex 远程工作台。** 在 Windows、macOS 或 Linux 上运行 Codex，用手机、平板或另一台电脑的浏览器接着工作。Android 还可以安装原生客户端，锁屏后接收审批和提问提醒。

电脑上可使用 **ChatGPT 官方账号、OpenAI API Key 或兼容 Codex 的第三方 API 中转站**。模型请求由电脑上的 Codex 发出，手机只需配对。

[下载最新版](https://github.com/likesdiles/ThreadKite/releases/latest) · [Windows 快速开始](#windows-快速开始) · [macOS 和 Linux](#macos-和-linux) · [Web 工作台](#web-工作台) · [账号与中转站](#账号与中转站) · [安卓客户端](#安卓客户端)

## 0.12.0 更新

- 手机对话直接显示本地图片和数学公式。机主可下载回复中的文件，预览 PDF、Office 文档、表格、音视频与图表，按需查看工具输出和搜索来源。
- Mac 和 Windows 支持无项目会话的后台提醒。移出授权范围后停止发送新提醒，补发前重新核对权限。下载无项目会话中的文件需要核对原回复、路径和完成时间。
- 两端切换完整终端权限后需重新配对，切回原设置也不会恢复旧设备。修复 Windows 部分图片路径无法读取、Mac 旧站点文件覆盖 Web Push 邮箱设置的问题。
- 机主可在手机「连接详情 → 设备与通知」管理独立渠道。撤销配对或清空 Web Push 邮箱不会停发钉钉等渠道，停发请先暂停或删除渠道。
- Mac 自用构建支持复用本机固定签名。使用固定签名的用户请用原证书从源码构建，公开下载包不包含个人签名。

### 0.11.1 的主要功能

- Mac 和 Windows 补齐 Codex 列表遗漏的历史无项目会话。仅按已授权的 ID 分批读取标题和时间，保留原有归档状态。全部项目视图自动去重。
- Windows 支持自动发现项目内的网页预览服务。只列出当前用户在该项目或子目录启动的服务。选择端口后才会创建预览，仍可手动指定端口。
- 已开启无项目同步的用户升级后刷新手机页面即可。首次使用请在「共享项目」勾选「同步已有及新增的无项目会话（仅机主）」并保存。无需重新配对。

### 0.11.0 的主要功能

- **Windows 复制配对链接**。点击「配对手机 → 复制配对链接」，在自己的手机上打开。链接与二维码共用一次邀请，五分钟内有效，配对完成前请保持窗口打开。
- **钉钉等通知渠道保存在被控电脑上**。Mac 和 Windows 按站点分别保存配置、启用状态和最近 20 条记录。升级会迁移当前配对范围的渠道。更改项目或撤销设备后仍会发送通知，只有当前机主能管理，停发请暂停或删除渠道。
- **无项目会话自动同步**。在 Mac 或 Windows 的「共享项目」勾选「同步已有及新增的无项目会话（仅机主）」并保存。回到手机，从「全部项目」切到「无项目会话 · 仅机主」。以后在 Codex 新建的无项目对话会自动列出，无需逐个添加工作目录。
- **直接切换 Codex 和 Antigravity**。两种会话共用主对话区，点列表或通知即可打开。宽屏保留侧栏，手机点左上角返回列表。
- **按来源新建对话**。筛选 Antigravity 后，在侧栏选择项目对话或独立对话。切换会话时，列表用「草稿」「待核对」等提示标记未完成的消息。
- **更新电脑端即可**。Mac 和 Windows 安装包都内置新版工作台。先保存草稿并完成文件传输，更新后刷新网页或重新打开安卓工作台。已安装 Android 0.6.1 的用户无需重装。

### 站点与客户端

- **给朋友分配独立站点**。在 Linux 服务器的[站点管理台](docs/sites.md)添加用户，下载一份 `.threadline` 私下发给本人。每人独立域名和中继密钥，一个站点同时接入一台电脑。
- **Mac 和 Windows 接入步骤一致**。两端都能选择项目、导入站点、扫码配对、诊断连接、撤销单台或全部配对，还能设置 Web Push 通知联系人和单项目预览端口。
- **Windows 图形安装包**。[下载 ThreadKite-Setup.exe](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/ThreadKite-Setup.exe)，自动选择 x64 或 ARM64，覆盖安装保留项目和配对。Windows 从托盘打开，可选授权 PowerShell。Mac 从菜单栏打开。
- **网页与安卓**。按项目和设备授权 Antigravity 后，手机可接续 Gemini 会话。Android 0.6.1 增加审批和结果通知。

### 收到朋友发来的 `.threadline` 怎么用？

1. 在运行 Codex 的电脑上安装普通版 ThreadKite，选择要共享的项目。
2. 打开「连接与网络 → 导入站点」，选择收到的文件，向管理员核对显示的域名，保存并启用手机入口。
3. 用手机扫描**自己电脑上**的二维码，或复制配对链接后在手机浏览器打开。站点文件含密钥，导入成功后请清理下载和传输副本。

管理员可随时停用或恢复中继，文件遗失时可重签并作废旧文件。永久删除前需先停用，朋友电脑上的项目和会话会保留。已建立的直连可能继续工作，手机遗失时还要在电脑上撤销配对。

## Web 工作台

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screens/desktop-dark.png">
  <img src="docs/screens/desktop.png" width="100%" alt="桌面浏览器中的 ThreadKite，左侧按项目搜索、置顶和筛选会话，右侧显示当前对话、代码和输入框">
</picture>

**电脑浏览器**可以在左侧搜索项目和会话，在右侧查看代码、继续对话或拖入附件。切换筛选条件时，当前对话和草稿会保留。宽屏、平板和手机使用同一个站点，无需另外部署前端。

<p align="center">
  <img src="docs/screens/overview.png" width="30%" alt="手机浏览器按项目筛选最近会话和进行中的任务">
  <img src="docs/screens/approval.png" width="30%" alt="在手机浏览器检查待执行的命令并选择是否允许">
  <img src="docs/screens/preview.png" width="30%" alt="预览电脑上的网页，选中按钮后将修改意见放入对话草稿">
</p>

**手机浏览器**也能处理完整流程。上图从左到右依次是筛选进行中的任务、审批命令、点选网页元素并把修改意见放进草稿。截图来自隔离演练环境。

1. 在运行 Codex 的电脑上授权项目，生成一次性配对邀请。
2. 在目标浏览器打开邀请链接或扫码，核对 HTTPS 站点和电脑名称。每个设备或浏览器单独配对，邀请五分钟内有效。
3. 配对后收藏站点首页，日常使用直接打开首页。iPhone 和 iPad 可通过 Safari 添加到主屏幕。后台 Web Push 需要 iOS / iPadOS 16.4+ 和通知权限。

### Codex 项目识别

Mac 和 Windows 先检查当前账号的 `state_5.sqlite` 项目表。没有项目表时，读取 `.codex-global-state.sqlite` 中的 `local-projects` 和 `project-order`。仅在两处都没有项目索引时才读取旧版 `.codex-global-state.json`。有效的空列表表示项目已移除，读取出错也不会改用旧文件重新共享。

自动同步只覆盖开启后新增的本地项目。已有项目可以在电脑端勾选并保存，无需逐个查找目录。自动新增的项目仅机主可见，固定项目沿用原有权限。

Mac 和 Windows 分别管理本机授权。在一台电脑上配对或允许终端，不会给另一台电脑授权。切换完整终端权限后需重新配对，切回原设置也不会恢复旧二维码或旧设备。仅修改 Web Push 联系邮箱会保留配对。

### 无项目会话与目录授权

无项目同步默认关闭，与「自动同步新增项目」分开设置。沿用现有项目主机，至少保留一个固定项目。命令行主机可在项目参数之外加 `-projectless`。开启后，已配对的机主设备可以查看已有和新增的无项目会话，协作者不可见。关闭并保存可撤回这一分组，单独共享过的目录仍按原设置生效。

主机只读 Codex 本地 `.codex-global-state.sqlite` 的 `projectless-thread-ids`，按会话 ID 与 Codex 返回的记录匹配。如果 Codex 的列表遗漏历史会话，Mac 和 Windows 会按索引中的 ID 补读会话标题和时间，不加载对话正文，也不改变归档状态。历史记录很多时会分批补齐。索引缺失或无法读取时分组为空。不会递归共享目录，也不为该分组提供文件浏览、上传、Git、终端或端口预览。接续仍受原会话的账号、共享服务和写锁限制。发送的指令仍可由 Codex 按原会话权限执行。

开启任务控制并连接 Codex 共享服务后，电脑会监听服务中已加载的无项目会话。即使 Codex 稍后才把会话写入索引，也无需先在手机点开对话。机主可通过 Android 后台通知、浏览器推送或已启用的通知渠道接收提醒。移出分组后，主机会停止通过该分组发送新提醒，并在补发前重新核对权限。已送达的通知不会自动撤回。

在「无项目会话」中，机主仍可打开「连接详情 → 设备与通知」管理配对和通知。切回普通项目后，终端等入口按该项目的实际设置显示。

## 账号与中转站

| 电脑上的 Codex 怎么接入模型 | 在 ThreadKite 中怎么用 |
| --- | --- |
| ChatGPT 官方账号 | 在电脑上登录 ChatGPT 并确认 Codex 能对话。机主可查看 Codex 提供的五小时和每周额度 |
| OpenAI API Key | 沿用电脑端的 API Key 配置，费用和用量在 API 账户查看 |
| 第三方 API 中转站或自建网关 | 在电脑端 Codex 配置自定义提供方、接口地址和认证，先测试一次对话。可用模型和工具取决于网关对 Codex 协议的支持 |

<p align="center">
  <img src="docs/screens/codex-usage.png" width="34%" alt="官方 ChatGPT 账号的模拟额度和提醒设置">
  <img src="docs/screens/codex-auth.png" width="34%" alt="自定义提供方示例，分别显示当前会话提供方、会话模型和 Codex 默认认证">
</p>

左图为官方账号的示例额度，右图为自定义提供方。点击输入框旁的模型名，可分别查看当前会话提供方和电脑默认认证。旧会话可能沿用原提供方。API Key 和中转站的余额请到相应服务查看。

**快速模式**　在网页或安卓端点击输入框旁的模型名，可查看 Codex 报告的快速模式状态。会话可写且空闲时可开启或关闭，从下一轮起生效。新会话也可选择「跟随 Codex」。切换只影响当前会话，电脑端的默认设置保持不变。快速模式可能消耗更多额度，是否可用取决于 Codex 版本、模型和提供方。

**两个地址各有用途。** 模型中转站的地址填在电脑的 Codex 配置里。ThreadKite 自托管中继负责让浏览器或安卓客户端跨网连接电脑，配对时使用它的 HTTPS 站点。两者可独立选择，同一局域网内使用 ThreadKite 也可以继续通过中转站调用模型。请勿把模型密钥、登录文件或中继密钥粘贴进配对框。

## Antigravity App 与 Gemini

在 Windows 控制面板选择「Antigravity」，或在 Mac 控制面板点「Antigravity App…」。选择已配对的机主设备，默认范围是「全部共享项目 · 跟随 Codex 自动授权」，也可指定单个项目。确认权限后在 Antigravity 的「自动化」启用 ThreadKite。默认关闭，现有配对不会自动获得访问权。也可以只共享一条会话。

**在主工作区切换会话。** Codex 和 Antigravity 共用同一个会话列表和对话区。宽屏点侧栏即可切换，手机点左上角返回列表。点标题可切换已授权的 Gemini 会话。新建时选择「新建 Antigravity 对话」，再选目标项目和类型。只有一种可用类型时可直接点对应按钮。

跟随 Codex 并开启发现后，Web 和安卓工作台会自动列出共享项目中已有的 Gemini 主会话，无需在电脑上继续对话。仅剩搜索索引的旧记录可只读查看，消息可能不完整。完整会话支持翻看历史、选择本轮模型、添加文件和图片、查看工具进度和接收完成提醒。附件传到电脑后由 Gemini 按路径读取。切换对话时分别保留草稿，断线后可核对回执。主列表支持搜索、按来源筛选和置顶。项目任务可补充文字、排队和请求在下一次调用边界停止。启用单目录自动化后，可直接在手机上新建挂载该目录的项目对话。

选择「逐次审批工具、下一步停止」后，可在工具执行前查看参数、同意或拒绝本次调用，也可请求在下一次模型调用前或调用结束时停止当前轮。**该项目从电脑发起的主会话也会等待审批**，正常情况下约 50 秒无人答复会拒绝本次调用。原有授权保持不变。已弹出的原生审批卡和立即中断仍需在电脑处理。

[安装、授权与撤销方法](docs/antigravity.md) · [审批流程和限制](docs/antigravity.md#逐次审批与下一步停止) · [宽屏预览](docs/screens/antigravity-desktop.png) · [手机预览](docs/screens/antigravity-mobile.png) · [安卓审批卡示例](docs/screens/antigravity-review.png)

## 可以做什么

| 能力 | 使用方式 |
| --- | --- |
| 继续原会话 | 查看历史，在已接入的会话里继续对话、审批、补充和中断任务 |
| 提示词队列 | 在兼容的 Codex 共享服务上使用原生队列，查看、编辑和调整待发消息 |
| 回答问题 | 逐题选择选项或输入回答，填写兼容的 MCP 表单 |
| 管理多个项目 | 汇总置顶与最近会话，切换项目查看该项目的全部未归档会话 |
| 传送文件 | 浏览器可拖放文件，安卓可多选附件，传到工作电脑后交给 Codex，远程下载产物 |
| 查看图片与图表 | 对话内显示图片和 Mermaid，支持放大、查看原图和导出 PNG |
| 预览本地网站 | 选择开发端口，转发网页与 WebSocket，点选元素或圈选截图后放入草稿 |
| 及时处理任务 | 接收待审批、待回答、任务失败和任务结束通知 |
| 查看官方额度 | ChatGPT 登录时查看五小时与每周窗口，以及可用的额度提醒 |
| 保持后台连接 | Windows 系统托盘或旧版登录计划任务、Linux 用户服务、Mac 菜单栏常驻。Mac 和 Windows 图形版可在 Codex 任务期间防止自动睡眠 |

### Web 与安卓工作台快捷操作

- 在输入框键入 `@` 搜索项目文件，选中后将路径写入草稿。输入 `/` 查看当前设备能用的命令。机主可用 `/git` 审阅差异，点击行号把评论插入草稿，核对后再发送。
- 机主可在发送新一轮消息时选择 Codex 审批模式。保留默认选项会沿用会话设置。「从不询问」不会扩展沙箱权限，无法执行的操作可能直接失败。
- 支持会话授权的请求可由机主选择「本会话允许」。批量批准前可逐项核对完整内容，确认后仅批准列出的请求，临时权限仅本轮生效。问题和 MCP 表单仍需单独回答。

## 下载与平台支持

从 [GitHub Releases](https://github.com/likesdiles/ThreadKite/releases/latest) 下载对应平台安装包和同名 `.sha256`。Android 选 `ThreadKite-android.apk`，Mac 选文件名含 `darwin-arm64` 的压缩包。Windows 和 Linux 按系统架构选择 amd64 或 arm64。下载后在同一目录运行 `shasum -a 256 -c 文件名.sha256`，Windows 使用 PowerShell 的 `Get-FileHash 文件名 -Algorithm SHA256` 比对。

[版本记录与回滚](CHANGELOG.md) · [贡献指南](CONTRIBUTING.md) · [私密问题反馈](https://github.com/likesdiles/ThreadKite/security/advisories/new)

下表提供 [ThreadKite 0.12.0 和 Android 0.6.1](https://github.com/likesdiles/ThreadKite/releases/tag/v0.12.0) 的直达下载。网页由工作电脑提供，浏览器端无需安装 Codex。

| 平台 | 下载或入口 | 运行方式 |
| --- | --- | --- |
| Windows 10 / 11 | **[ThreadKite-Setup.exe](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/ThreadKite-Setup.exe)** · [SHA-256](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/ThreadKite-Setup.exe.sha256) | 图形客户端，自动选择 x64 或 ARM64 |
| Windows ZIP | [x64](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/threadkite-0.12.0-windows-amd64.zip) · [ARM64](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/threadkite-0.12.0-windows-arm64.zip) | 便携图形版或命令行登录计划任务 |
| macOS 13+ | [Apple Silicon](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/threadkite-darwin-arm64.tar.gz) | 原生菜单栏应用，接入兼容的官方 Codex 桌面客户端 |
| Linux | [x64](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/threadkite-0.12.0-linux-amd64.tar.gz) · [ARM64](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/threadkite-0.12.0-linux-arm64.tar.gz) | 本机 Codex CLI 和 `systemctl --user` |
| Web | [浏览器配对步骤](#web-工作台) | 电脑、平板、iPhone 和安卓手机均可打开自己的 HTTPS 站点 |
| Android 9+ | [正式签名 APK](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/ThreadKite-android-0.6.1.apk) | 原生后台通知、文件选择和应用锁，建议更新系统 WebView |

普通用户使用预编译 Mac 包，无需安装 Go、Node.js 或单独的 Codex CLI。Mac 包含官方桌面内置 CLI 的接入逻辑。

**Mac 当前使用本地签名，未经 Apple 公证。** 下载后核对来源与校验值。系统拦截时，先确认来源，再按 macOS 的应用安全提示操作。Windows 和 Linux 包也属于未做系统发行签名的预览版。

Mac 包中保留 `ThreadKite.app`、`Install.command` 和 `Deploy.command` 的完整目录结构。跨网部署会读取应用内的部署资源。

## Windows 快速开始

**Windows 10 / 11 推荐使用 `ThreadKite-Setup.exe`。** 同一个文件支持 x64 和 ARM64。安装器会自动选版本、创建开始菜单快捷方式，整个过程使用当前 Windows 账号。

1. **安装并打开**。核对来源和 SHA-256，双击 `ThreadKite-Setup.exe`，点「安装并打开」。若提示缺少 WebView2，按提示联网安装。请先登录 Codex，未检测到时可在面板打开官方指南，安装后点「重新检测」。
2. **选择项目**。点「从 Codex 选择」或「添加文件夹」。只有第一个项目可供已授权的协作者访问，其他项目仅机主可见。
3. **配对手机**。电脑和手机连到同一局域网，点「一键启用并配对」并核对共享范围。首次使用先导出公开证书，在手机核对指纹并信任。扫码或点击「复制配对链接」，用手机浏览器打开。配对成功后会显示设备名。

在 PowerShell 中运行 `Get-FileHash .\ThreadKite-Setup.exe -Algorithm SHA256`，与上表的 [SHA-256](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/ThreadKite-Setup.exe.sha256) 核对。安装包未经 Windows 发行签名。

关闭窗口后从托盘或开始菜单重新打开。后续配对可右键托盘图标，关闭未使用的二维码会取消此次邀请。跨网访问需在「连接与网络」导入已有中继的私有站点文件。升级、卸载和迁移见[常驻客户端](docs/resident.md)。授权 Gemini 时请看 [Antigravity](docs/antigravity.md)。

<details>
<summary>便携版与源码构建</summary>

无需安装时，选择对应架构的 Windows ZIP，解压到固定目录，双击 `ThreadKite.exe`。图形版内置后台主机和手机网页，无需运行脚本或另启 `threadline.exe`。

**直接在 Windows 上构建**。安装 Go 1.26、Node.js 24 和 Microsoft Edge WebView2 运行时，在仓库根目录用普通用户的 PowerShell 逐行运行。每一步成功后再继续。

```powershell
npm.cmd --prefix web ci --ignore-scripts
npm.cmd --prefix web run build
npm.cmd --prefix web run desktop
go build -tags 'webui,desktop,production' -trimpath -ldflags '-s -w -H windowsgui' -o .local/ThreadKite.exe ./cmd/threadline
Start-Process .\.local\ThreadKite.exe
```

在 Mac 或 Linux 上先执行 `npm --prefix web ci --ignore-scripts`。安装 NSIS 3.09 或更新版本后运行 `make windows-setup`，生成 `.local/windows/ThreadKite-Setup.exe` 和 SHA-256 校验文件。只构建便携预览版可运行 `make windows`。完整命令行兼容包使用 `make portable`。

</details>

需要跟进新项目时，可勾选「自动同步 Codex 此后新增的本地项目」。开启时会检查已有项目，点「选择已有项目」勾选并保存。也可以随时点「从 Codex 选择」。升级时保留固定目录和排除记录。旧版没有记录同步开启时间时，Windows 以旧配置最后保存时间为准，无法确认是新增的目录需手动选择。只在 CLI 打开过的文件夹可能不在索引里，请用「添加文件夹」。Antigravity 的跟随模式会同步这些目录，无需逐个固定。长任务可选择「任务防休眠 → 仅接通电源时」，该设置只在已接入的 Codex 任务运行或等待审批时生效。

![Windows 控制面板，展示项目筛选、侧栏和配对入口](docs/screens/windows-control.png)

手动添加文件夹只授权项目范围。独立模式下未接入的历史会话可能只读。在「Codex」中可分别开启两项功能，默认都关闭。更改任一开关并保存后，需重新配对，原邀请和旧设备不能沿用。若使用 Antigravity，请为新配对的设备重新授权。

- **连接 Codex 共享服务**。保存后点「打开共享 CLI」，在同一服务中接续对话、审批命令或中断当前任务。「打开共享桌面版」适用于支持共享地址的 Microsoft Store 版本，仍在实验阶段。请等原任务结束并自行退出旧窗口。查看面板的「桌面版已连接」状态，独立窗口里的任务无法直接迁移。
- **允许机主设备使用完整终端**。需要 Windows 10 1809 及以上的 ConPTY 和 Windows PowerShell。用已配对的机主设备在 Web 或 Android 工作台进入项目，点「终端 → 启动本机终端」。命令以当前 Windows 用户身份运行，可访问项目外的文件。结束终端或连续 10 分钟不输入会关闭会话。

![Windows 的 Codex 共享状态、共享 CLI、桌面版与机主 PowerShell 权限](docs/screens/windows-codex.png)

关闭窗口后，客户端保留在系统托盘。选择退出会停止手机入口。详见[迁移与使用说明](docs/resident.md)。

以上截图使用内嵌面板和模拟数据。[Windows x64 自动测试](.github/workflows/release.yml)检查 WebView2 启动、设置迁移、官方 CLI 代理、命名管道、写锁和 PowerShell 交互。ARM64 目前只做交叉构建。Microsoft Store 桌面接续、托盘操作、登录启动、电源策略和真实 Gemini 审批仍需实机验证。

### Windows 命令行安装（可选）

ZIP 中的命令行安装脚本使用登录计划任务。图形客户端和脚本只选一种方式管理主机。

1. 从[下载表](#下载与平台支持)选择 x64 或 ARM64 的 ZIP 包，核对 SHA-256 后解压。
2. 在含有 `threadline.exe` 的目录打开 PowerShell，执行以下命令。

```powershell
codex --version
.\install-windows.ps1
```

接下来按提示完成配置。

1. 输入允许访问的项目目录。站点文件一栏留空可使用局域网，跨网访问则输入[自托管中继](docs/deploy.md#自托管中继)生成的私有站点文件路径。要预览网页时，填写明确允许的开发端口，例如 `5173,8080`。
2. 安装器会创建当前用户的计划任务并立即启动服务。局域网首次连接先[核对证书](#局域网使用)，再在浏览器打开输出的邀请链接。安装了安卓客户端也可以粘贴邀请链接配对。

再配对用 `.\install-windows.ps1 pair`，检查 Codex 兼容性用 `.\install-windows.ps1 check`。停止并禁用登录启动用 `stop`，恢复用 `start`。脚本版默认启动专用 Codex 服务，无法直接接管其他独立进程中正在运行的任务。

## macOS 和 Linux

- **macOS 13+，Apple Silicon**。解压后双击 `Install.command`，打开 ThreadKite，选择项目和连接方式。可先用[局域网](#局域网使用)试用，也可用下方部署助手跨网连接。官方 Codex 桌面接入依赖实验性共享接口，请先完成[兼容性检测](docs/native.md)。
- **Linux x64 / ARM64**。安装并配置 Codex CLI，在有 `systemctl --user` 的登录会话中用普通用户运行 `./install-linux.sh`。选择项目和站点后，用 `./install-linux.sh pair` 生成新邀请。详见 [Windows 和 Linux 常驻指南](docs/resident.md)。

## 一键部署

想让朋友共用服务器、各自连接自己的电脑，请使用[私有站点管理](docs/sites.md)。管理员在服务器创建独立站点、下载配置，也可单独停用或重签。

以下步骤使用 Mac 安装包中的部署助手。Windows 和 Linux 用户可在服务器上[从源码部署](docs/deploy.md#从源码手动部署)，再把站点文件导入常驻客户端。

**准备服务器和 DNS → 双击部署助手 → 选择自己的项目 → 手机扫码**

手机和电脑在同一网络时，可以先跳到[局域网使用](#局域网使用)。

### 1. 准备服务器与域名

准备一台 Linux x86_64 或 ARM64 服务器，以及可以管理 DNS 的域名。SSH 登录账号需要能直接使用 Docker。

| 准备项 | 要求 |
| --- | --- |
| 服务端软件 | Docker、Docker Compose v2 插件、OpenSSL、tar |
| SSH | 可以登录目标服务器，密码或密钥认证由系统 SSH 处理 |
| DNS | 控制域名和预览通配域名均指向服务器公网 IPv4 |
| 防火墙与安全组 | 放行入站 TCP 80、443 |
| 端口占用 | TCP 80、443 和部署配置中的 UDP 443 不得被其他服务占用 |
| 下载网络 | 服务器可以拉取 `caddy:2-alpine` 镜像 |

以你持有的 `example.com` 为例，添加以下两条 A 记录。

| 主机记录 | 完整域名 | 记录值 | 用途 |
| --- | --- | --- | --- |
| `desk` | `desk.example.com` | 服务器公网 IPv4 | 浏览器、安卓客户端和工作电脑连接 |
| `*.view` | `*.view.example.com` | 同一个公网 IPv4 | 为每个网页预览分配独立地址 |

域名服务商若自动补全后缀，只填写「主机记录」列。预览使用独立子域名，避免直接与控制页共用来源。

部署助手面向有空闲端口的服务器。已有 Nginx、Caddy 或其他站点使用这些端口时，先阅读[外部反向代理与多站点部署](docs/deploy.md#多台电脑)，保留已有服务。

### 2. 双击部署助手

在 Mac 安装包的解压目录中双击 `Deploy.command`。

1. 输入基础域名，例如 `example.com`。
2. 按提示核对 DNS，输入 SSH 地址，例如 `ubuntu@desk.example.com` 或 `ubuntu@服务器公网IP`。
3. 核对域名和目标服务器，输入 `y` 确认部署。
4. 首次 SSH 登录先核对服务器指纹，再完成系统要求的认证，等待部署结束。

助手会自动执行以下操作。

- 上传随安装包提供的预编译 Linux 中继和部署文件。
- 在服务器 `~/threadline-relay` 建立 Docker Compose 部署，启动中继与 Caddy。
- 通过 Caddy 申请控制站点证书，并为有效预览地址按需签发证书。
- 自动生成站点密钥，通过 SSH 将站点配置保存到当前 Mac 的私有目录。
- 在 Mac 设置中提供「跨网访问 · desk.example.com」选项。

无需将完整源码上传到服务器，也无需手动复制中继密钥。相同站点再次运行助手会校验并复用原有安装和密钥，不会自动升级现有中继。

**部署助手不会安装 Docker、购买域名、修改 DNS 或开放云安全组。** 这些步骤需要先准备好。助手不会保存 SSH 密码。

### 3. 安装 Mac 客户端并授权项目

1. 双击 `Install.command`，核对后输入 `y`。应用安装到当前用户的「应用程序」目录。
2. 打开 ThreadKite，选择自己希望远程访问的项目。缺少的项目可以用「添加文件夹」补充。
3. 在「连接与网络」中选择「跨网访问 · 你的站点」。
4. 点击「一键启用并配对」。
5. 如果 Codex 正在独立窗口里运行，先等待任务结束并保存工作，按提示正常退出并重开共享窗口。

可按需勾选「自动同步新增项目（仅机主设备）」和「登录 Mac 后自动启动」。完整终端权限默认关闭，开启后具备当前 Mac 账号的 Shell 权限。

![ThreadKite 原生控制窗口，展示示例项目](docs/screens/mac-control.png)

### 4. 手机扫码

使用手机浏览器打开配对二维码，或在 Android 客户端中扫码。邀请五分钟内有效，且只能使用一次。新设备和新浏览器需要单独生成邀请。

Mac 上左键点击菜单栏纸鸢图标打开控制窗口，右键选择「配对手机…」生成新码。需要解绑单台手机时，在「设备管理」核对设备后撤销配对。完成配对后，日常打开原站点或安卓应用即可，无需重复部署。

首次签发证书可能需要等待 DNS 生效。中继已启动但 Mac 尚未接入时，站点可能返回 503。遇到证书错误请先排查，确认后再配对。

### 服务器状态检查

使用部署助手安装时，在服务器运行以下命令查看服务状态。

```sh
cd ~/threadline-relay
docker compose --env-file deploy/.env -f deploy/compose.yaml ps
```

完整流程、失败恢复和现有反向代理配置见[自托管中继手册](docs/deploy.md#自托管中继)。

<details>
<summary>从源码在服务器启动</summary>

下载本仓库源码并进入仓库根目录。服务器需要 Docker、Compose v2 和 OpenSSL，首次构建还需要能获取构建依赖。

```sh
# 查看 DNS 和端口计划，不创建站点或启动容器
./deploy/setup.sh example.com --plan

# 生成站点配置、登记路由并启动 Caddy 和中继
./deploy/setup.sh example.com
```

自定义控制域名与预览域名时使用。

```sh
./deploy/setup.sh desk.example.com view.example.com personal
```

将生成的 `deploy/.env` 安全传到工作电脑的私有目录，仅允许当前用户读取。Windows 和 Linux 用户在安装时输入该文件的路径。Mac 用户可将文件保存为下方路径并设置权限。

```sh
chmod 600 "$HOME/.threadline-relay"
```

上述路径表示你在 Mac 上保存的站点文件。打开 ThreadKite，选择「连接与网络 → 导入站点」，导入该文件并授权项目。

检查配置可以使用以下命令。它会初始化缺失的配置，但不会启动容器。

```sh
./deploy/setup.sh example.com --check
```

查看状态时，在源码根目录执行。

```sh
docker compose --env-file deploy/.env -f deploy/compose.yaml ps
```

手动部署重复执行启动命令会重建容器，现有连接会短暂中断。请保留 `deploy/.env`、路由和证书数据。详见[从源码手动部署](docs/deploy.md#从源码手动部署)。

</details>

### 可选的 STUN 直连优化

基础部署通过 HTTPS 中继即可跨网使用，不要求打洞成功。配对后，支持 WebRTC 的机主页面会尝试建立直连，失败时继续使用中继。

如需自托管 STUN，在服务器解压匹配架构的 Linux 发布包，在该解压目录执行。

```sh
sudo sh ./stun.sh ./threadline-stun
```

在云安全组和主机防火墙放行入站 UDP 3478，再从另一网络测试。

```sh
./threadline-stun -check desk.example.com:3478
```

STUN 只响应地址查询，不承担文件转发。NAT 类型、浏览器和 UDP 限制仍可能阻止 P2P 直连。此步骤独立于 `Deploy.command`，不会自动包含在基础部署中。详见[连接与维护](docs/resident.md#连接与维护)。

## 局域网使用

局域网自签证书建议用支持该证书的浏览器打开。Android 原生应用要求系统信任的 HTTPS 证书。仅手动安装用户证书可能无法连接。

同一可信 Wi-Fi 下，无需服务器、域名或公网入口。Windows 和 Linux 在安装时将站点文件留空，默认使用 TCP 8787。通过可信渠道取得电脑上的公开证书 `Threadline-LAN.cer`，核对 SHA-256 后在远程设备上信任它，再打开邀请链接。

Mac 用户按以下步骤操作。

1. 安装并打开 Mac 客户端，在「共享项目」勾选项目，在「连接与网络」打开「免服务器连接向导」。
2. 选择「局域网 · 同一 Wi-Fi 下使用」，启用并配对。
3. 首次连接按「显示证书」提示，将公开的 `.cer` 证书通过可信方式传给手机。
4. 核对指纹并在接收设备和浏览器中信任证书，再扫码。iPhone 安装后还需开启根证书信任。

访客 Wi-Fi、路由器隔离和 Mac 防火墙可能阻止互访。请只传输公开证书，不要传输私钥。原生 Android 客户端需要系统信任站点证书，建议使用有效的自托管 HTTPS 站点。

局域网模式可以私有预览，没有公网时不能创建外网可访问的分享链接。模型 API 和外部通知是否可用，仍取决于电脑能否访问相应服务。详见[局域网说明](docs/deploy.md#局域网)。

## 安卓客户端

**同一个正式 APK 可以连接不同用户、不同域名的自托管站点。** 站点地址来自二维码或邀请链接，没有写死服务器域名，用户无需重新编译应用。

下载正式签名 APK，安装后在应用中扫描工作电脑的配对码或粘贴邀请链接，核对域名后连接。正式桌面发布包附带同一 APK，机主也可从已配对网页的「… → 设备与通知 → 下载安卓客户端」获取。

- 正式包只连接 HTTPS，证书需受 Android 系统信任。
- 原生后台连接不依赖 Google FCM、手机厂商推送账号或应用商店。
- 开启后有一条常驻通知。系统省电、后台限制、强停和断网仍会影响实时触达。
- Android 0.4.0 配合电脑端 0.7.0 起支持[系统多文件选择](docs/screens/android-attachments.png)，对话网页链接可交给外部浏览器打开。
- Android 0.3.3 配合电脑端 0.6.5 起支持系统文件保存窗口，可保存文件、APK、图片和 Mermaid PNG。
- 0.6.0 起，后台接收支持智能、实时和省电模式。「连接详情」可检查断线原因和恢复时间。临时拒绝后自动重试，只在确认撤销后停用。请先升级电脑至 0.9.0。
- 0.5.0 起，各站点可单独开启后台通知，同时接收。切换站点不会中断其他电脑。
- 覆盖升级需沿用相同包名和签名。先不要卸载，以便保留配对和通知偏好。

安装、升级和后台设置见[Android 手册](docs/android.md)。[观看 12 秒安卓提醒演示](docs/screens/android-demo.mp4)，录屏来自隔离模拟器，未录制声音。

<p>
  <img src="docs/screens/android-sound-050.png" width="245" alt="分类型声音与振动测试">
  <img src="docs/screens/android-schedule-050.png" width="245" alt="重复提醒和免打扰时段">
</p>

在「设备与通知」编辑钉钉等外部渠道，勾选「安卓优先」即可延迟未处理的审批和提问。默认仍按各自开关并行发送。额度不足通知可另行订阅，只发送通用提示。

## 会话提供方与版本检查

打开会话后，点「…」或输入框旁的模型名。会话模型和提供方来自 Codex 对该会话的报告。旧会话可能保留自定义提供方，即使默认认证显示已登录 ChatGPT。未加载的历史会话会标注「会话记录的提供方」。这项检查不发送模型请求，不能证明每次请求的最终网络地址。

机主可在「… → 连接详情」展开「版本与更新」，分别查看电脑端、网页、Android 安装包、原生客户端和 Codex 的版本。绑定了发布仓库的构建支持手动检查 GitHub 正式版。0.7.2 起，电脑优先读取该仓库最新正式版的标签和同一标签下的 APK 列表，正常查询无需 GitHub API 配额。页面无法识别时才尝试匿名 API，遇到限流会暂停 API 重试。电脑端和 Android 共用 2 分钟的成功缓存。自建包可在构建时设置 `THREADKITE_REPOSITORY=组织名/仓库名`。检查更新不会自动安装。

需要反馈问题时，先点「预览脱敏诊断包」查看导出内容，再决定是否保存 JSON。仅包含版本、连接与接口可用状态，不导出项目、账号、站点、消息、操作日志或配对信息。

## 通知

机主在手机「连接详情 → 设备与通知」管理渠道。Mac 和 Windows 在各自的「通用设置」中配置 Web Push 联系邮箱。清空邮箱只关闭这台电脑的 Web Push，安卓后台和自定义渠道仍可工作。撤销配对前如需停发自定义渠道，请先暂停或删除渠道。

| 接收方式 | 适用场景与限制 |
| --- | --- |
| Android 原生连接 | 希望关闭网页后继续接收。需允许通知并保持后台连接 |
| 浏览器直连通知 | 无需 Google 推送服务。至少保留一个可运行的本站标签页 |
| Web Push | 页面关闭后也可能收到。依赖浏览器推送服务、系统权限和网络 |
| 自定义通知渠道 | 由工作电脑向接收服务发送，浏览器关闭后仍可用 |

自定义渠道支持飞书、钉钉、企业微信、PushPlus、Server 酱 Turbo、ntfy、Gotify、Bark、Telegram、SMTP 邮件及 Webhook。可分别选择待审批、待回答、任务失败和任务结束事件。额度提醒使用独立设置。

大陆网络下，Chrome 推送注册或收取可能受 Google 服务可达性影响。iOS / iPadOS 16.4+ 的后台 Web Push 需要 Safari 添加到主屏幕后授权。选择能在接收网络访问的通知方式，并分别测试本机显示和远程触达。

Android 0.4.3 新安装默认使用加强提醒。覆盖升级后，在「连接与通知 → 声音与振动 → 选择加强提醒」勾选类别并应用。可以直接测试审批、任务失败和本轮结束的铃声与振动。详见[安卓通知设置](docs/android.md#声音与振动)。

渠道显示「服务已受理」只代表服务成功响应，仍需在接收端确认实际通知。高频场景可使用原生连接或自托管 ntfy / Gotify，同时核对系统限频与省电策略。详见[渠道配置](docs/deploy.md#自定义通知渠道)。

## 文件与网页预览

**公式**在手机上直接排版，支持 `$…$`、`$$…$$`、`\(…\)`、`\[…\]` 和 `math` 代码块。长公式可以左右滑动。复制整条回复会保留原始 LaTeX。

**下载回复中的文件**。让 Codex 在当前工作目录里生成文件并给出 Markdown 下载链接。机主点击回复里的下载按钮，浏览器会保存文件，Android 客户端会弹出系统保存窗口。链接指向的文件必须真实存在于工作电脑上。无项目会话和单会话模式还会核对原回复、完成时间和文件路径。文件修改后请让 Codex 重新发送链接。此操作不授予目录浏览权限。

**预览文件**。机主可以在回复或项目文件列表中点「预览」。PDF 支持翻页、放大，DOCX、PPTX 提取正文，XLSX 显示各工作表的已保存数据，CSV 和 TSV 可横向滚动。音视频能否播放取决于设备解码器。支持 SVG、AVIF 和 HEIC/HEIF 首图。旧版二进制 Office 文件、加密文档和需要完整排版的内容请下载原件查看。Antigravity 项目会话沿用设备的项目授权，独立会话无法借用项目目录。

**查看代码和数据**。展开长回复后可继续查看 Markdown、公式和文件链接。常用语言支持语法高亮，JSON 可以逐层展开，CSV 和 TSV 支持表格视图。用 `echarts` 或 `plotly` 代码块提供 JSON 数据，可以查看常用的折线、柱状、散点和饼图。Mermaid 还支持饼图、思维导图、时间轴和甘特图的常用写法。图表保留源码和复制入口。

**查看工具结果**。机主展开工作记录后可以点「查看来源」或「查看结果」。仅当电脑上的 Codex 返回可识别的结果时，手机才会展示来源、文本、结构化数据和音频等内容。HTML 预览禁用脚本、表单提交和外部资源。第三方 MCP 应用仅显示可读取的结果，应用内操作仍在电脑上完成。

**文件**可从浏览器拖入对话，发送时才上传到工作电脑。机主也可以从项目文件列表直接下载。浏览器下载可按存储能力使用磁盘续传或有界内存缓冲，原生 Android 保留当前页面内的暂停进度。

**图片**直接显示在会话中，包括 Markdown 插图和指向本地图片的普通链接。滚动接近时读取预览，远离时释放。点图读取原件，可放大或保存。图片最大 12 MiB，预览像素存在上限。外站图片不会自动抓取。Mermaid 在本地绘制，可直接在对话中查看。

**网页预览**支持选择本机 HTTP 开发端口，按需转发 `/api` 与 `/ws`。默认五小时到期，可提前撤销。私有预览与访客分享分开授权，公开链接需机主主动创建。持有公开链接的人可访问对应开发服务的接口，请只分享可安全公开的测试环境。

**端口没出现时**，先确认服务可通过电脑上的 `http://127.0.0.1:端口` 访问。Windows、Mac 和 Linux 自动发现时会核对进程所属用户和工作目录。Windows 仅检查本机固定磁盘的项目，无法确认归属时可在电脑端手动填写允许的端口并保存。请用当前账号从共享项目目录或其子目录启动开发服务，再点「刷新端口」。Mac 多项目模式不接受手动 `-ports`。仅把源码放在项目里，服务仍从其他目录启动，端口就不会自动出现。

**端口已列出但页面无法内嵌时**，可在私有预览右上角点「新窗口打开」。网站设置的 `frame-ancestors 'none'` 会阻止网页内嵌。请保留管理后台的保护，避免创建公开链接。

具体格式、权限、文件大小、断点恢复和端口发现条件见[文件传输](docs/deploy.md#文件传输)与[网页预览](docs/deploy.md#网页预览)。

## 工作原理

```mermaid
flowchart LR
    browser["手机 / 远程浏览器"]
    android["通用 Android 客户端"]
    relay["自己的服务器<br/>Caddy HTTPS + Go Relay"]
    agent["Windows / macOS / Linux<br/>ThreadKite Agent"]
    codex["官方 Codex App Server"]
    desktop["macOS 官方 Codex 桌面客户端"]
    provider["ChatGPT 官方账号 / API Key / 兼容中转站"]
    files["本地项目 / Git / 终端"]
    preview["本地 Web 开发服务"]

    browser <-->|HTTPS| relay
    android <-->|HTTPS / WebSocket| relay
    relay <-->|WSS + Yamux 反向隧道| agent
    agent <-->|本机协议| codex
    desktop <-->|共享服务| codex
    codex --> provider
    codex --> files
    agent --> files
    agent <-->|端口代理| preview
    browser <-.->|可用时直连部分文件与预览资源| agent
```

Web 工作台由工作电脑提供。手机通过可信 HTTPS 站点取得页面，再与 Agent 交换加密控制请求。跨网时，工作电脑主动连接服务器，无需给工作电脑开放公网入站端口。模型请求仍由电脑上的 Codex 按原供应商配置发起。

局域网模式可以不经过公网服务器。跨网 WebRTC 只优化支持的部分数据操作，首次加载、协商、控制命令和无法直连的请求仍使用原站点。

## 安全与权限

- 配对邀请五分钟内有效，一次使用后换发独立设备密钥。不要公开二维码或邀请链接。
- 控制请求与响应通过 HTTPS 传输，并使用设备级 AES-GCM 加密。浏览器前端分发方仍必须可信。
- 中继可以观察主机名、流量时间与大小。HTTPS 终止方能看到预览流量，请自行管理服务器与访问日志。
- 机主、任务控制和只读设备拥有不同权限，文件工具会校验设备和项目授权。项目列表不能替代操作系统隔离。
- Codex 执行权限由工作电脑配置决定。开启完整终端后，Shell 可访问当前账号有权访问的其他目录。
- 新增项目仅在明确开启自动同步后向机主设备开放，协作者保留既有授权范围。
- 手机撤销、预览关闭和账号退出分别处理。切换 Codex 账号不会自动撤销已配对设备。
- 数据库和站点凭据保存在工作电脑私有目录，建议启用系统磁盘加密。不要提交 `.env`、`.threadline`、签名、私钥或配对数据库。

当前尚未完成独立第三方安全审计。团队共享执行环境前请阅读[协作与权限](docs/deploy.md#协作与权限)。安全模型详见[权限范围](docs/scope.md)。

## 常见问题

### Mac 和 Android 要按每位用户重新打包吗

不需要。统一 Mac 包在用户自己的电脑上发现项目，选择局域网或导入自己的站点文件。统一 Android 包从配对链接读取站点地址。服务器域名、项目路径与设备密钥不随安装包分发。

### 能否直接填写服务器域名和密钥

目前 Mac 图形界面支持选择已部署站点或导入私有站点文件。域名、预览域和中继密钥由部署助手生成并导入，尚未提供独立的「填写域名与密钥」表单。

### 手机能看到历史，为什么不能继续

历史可见不代表任务已接入当前共享服务。原独立窗口仍占用会话时，先等任务结束，保存工作并按提示重开共享桌面。没有写入权限时会保持只读，详见[历史接续说明](docs/native.md#登录后能看历史但不能操作)。

### 电脑需要一直开着吗

需要。Windows、Linux 和 Mac 都要保持登录、联网和唤醒。Windows 的托盘客户端、旧版计划任务或 Linux 的用户服务需要保持运行。Mac 上的 ThreadKite 在菜单栏运行。关闭控制窗口会退出界面进程，手机代理仍运行。可开启任务期间防自动睡眠，合盖、手动睡眠和系统强制睡眠仍可能断线。

### 项目更新会同步到手机吗

已授权会话通过同一服务同步状态。选择「自动同步新增项目（仅机主设备）」后，之后发现的新项目自动向机主开放。未选择的已有项目不会因此开放。调整固定项目或站点可能要求重新配对。

### 没有安装包，可以先试界面吗

可以从源码构建并运行本地演练。它需要官方 Codex CLI，使用临时项目、真实 CLI 和本地模拟模型，浏览器连接终端显示的回环地址。回环地址不能给其他手机直接访问。

### 升级时如何保留配对

Windows 图形版先关闭 Antigravity 中的 ThreadKite 自动化并退出托盘客户端，更新后在同一路径重新启动并恢复自动化。Windows 脚本版和 Linux 先使用安装脚本的 `stop` 选项停止服务，保留配置目录，再运行新版安装脚本。Mac 用户退出旧菜单栏应用，运行新 Mac 包的 `Install.command`。安装器会保留旧版备份。Android 使用同签名 APK 覆盖安装。不要清空浏览器站点数据、私有配置目录或中继密钥。详见[升级与运维](docs/deploy.md#运维)。

## 开发与构建

### 环境与本地演练

需要 Go 1.26+、Node.js 22.12+ 和 npm，建议使用 Node.js 24。实际运行和会话测试还需要可正常使用的官方 Codex CLI。Mac 原生 GUI 构建需要 Apple Silicon、Swift 和 Xcode Command Line Tools。

在仓库根目录执行。

```sh
npm --prefix web ci
make build
.local/threadline -lab
```

安装 Chromium 与 WebKit 后运行常规回归。

```sh
(cd web && npx playwright install chromium webkit)
make verify
```

`make verify` 包括前端检查与构建、Go 静态检查和竞态测试，以及浏览器回归。测试使用专用临时数据，仍需安装 Git、OpenSSL、lsof 等本机工具。原生桌面验证、中继和协作容器验证需要各自的系统环境。

### 发布构建

```sh
# Apple Silicon Mac 上构建 GUI 安装包和源码包
make package

# 交叉构建 Windows / Linux 的 amd64、arm64 包
make portable

# 检查本地 Mac 安装包及其下载流程
./scripts/verify-package.sh
```

产物位于 `.local/packages/`，同目录生成 SHA-256 文件。Mac 包包含 `Install.command` 和 `Deploy.command`。`make package` 不会自动构建 Android。

需要分发 Android 时，按[Android 构建说明](docs/android.md#从源码构建)配置 JDK 21、Kotlin CLI、Android SDK Platform 36 和 Build Tools 36.0.0，再执行。

```sh
make android
```

普通构建仅生成开发包，位于 .local/development。正式 APK 由维护者单独签名，打包脚本验证版本、证书和文件摘要后才嵌入。发布者必须安全保存并持续使用原签名。自行生成的签名不能覆盖安装维护者签名的客户端，签名私钥不得进入源码包。

[发布工作流](.github/workflows/release.yml)会从源码测试和构建 APK。推送匹配版本的标签后，使用受保护的签名密钥，检查 APK、各桌面包和校验值，通过验证后发布正式 Release。维护者请先按[发布与覆盖升级](docs/android.md#发布与覆盖升级)配置密钥、证书和标签保护。在本地执行 `make release` 同样要求原签名。

### 项目结构

```text
android/       Kotlin 原生 Android 客户端
brand/         ThreadKite 品牌资源
cmd/           Go 主程序与 STUN 命令
deploy/        Caddy、Docker Compose 与服务器部署
internal/      Codex 接入、权限、通知、中继和文件传输
macos/         原生 Mac 控制窗口与菜单栏程序
scripts/       安装、构建、部署和验证脚本
web/           Vue + TypeScript 响应式工作台
docs/          详细手册与验证记录
```

## 文档与贡献

| 文档 | 内容 |
| --- | --- |
| [macOS 接入](docs/native.md) | 共享服务、官方登录、额度、正常重开与恢复 |
| [部署手册](docs/deploy.md) | 局域网、中继、预览、多电脑、通知和运维 |
| [Android](docs/android.md) | 安装、升级、系统保存和后台通知 |
| [Windows / Linux](docs/resident.md) | 图形版、CLI 常驻、用户服务与 STUN |
| [权限范围](docs/scope.md) | 授权、协议边界与失败处理 |
| [设计说明](docs/design.md) | 手机交互与布局设计 |
| [验证记录](docs/verification.md) | 已验证场景、平台和未覆盖条件 |

欢迎提交 Issue、Pull Request、文档修正和复现用例。提交代码前运行相应测试，涉及权限、配对和文件传输时同时补充授权边界用例。

反馈时请说明版本、操作系统、浏览器、复现步骤和脱敏后的错误信息。不要公开服务器密钥、机器人令牌、配对链接、登录凭据或真实项目内容。

## 社区支持

本项目链接并认可 [LINUX DO 社区](https://linux.do)。ThreadKite 在社区分享与讨论，感谢社区佬友的反馈与建议，欢迎到社区交流使用体验，也欢迎在 GitHub 提交 Issue 和 Pull Request。

## 许可证

使用 [Apache License 2.0](LICENSE) 开源。第三方依赖声明随发布包附带。

ThreadKite 是独立的开源项目，与 OpenAI、Codex 或 ChatGPT 无官方隶属或背书关系。相关名称归各自权利人所有。
