# 在手机上使用 Antigravity App

[English setup](#english-setup)

这是 ThreadKite 的可选源码预览，默认关闭。现有配对不会自动获得权限。在 Windows 或 Mac 上同时运行 ThreadKite 项目主机和 Antigravity App，在浏览器或 Android 工作台进入「会话 → Antigravity App」。桌面 App 负责 Gemini 登录、模型和计费。无需安装 agy，也不会接入 Gemini 消费版应用的聊天记录。

<img src="screens/antigravity.png" width="340" alt="手机 Web 页面指定 Flash 接续桌面上的 Gemini 对话，模型记住了第一轮口令，页面显示任务已完成">

截图来自 macOS arm64、Antigravity App 2.43.1 和 Chromium 手机视口的实际联调。实测过原会话接续和单轮指定 Flash。项目发现、手机新建、文件传输、历史翻页和断线回执使用隔离的模拟 AgentAPI 回归。Android 16 模拟器另以测试数据验证后台通知、点击进入新发现的会话和撤权。Windows 图形版使用同一套授权、审批与通知逻辑，已交叉编译，尚未完成 Windows 真机与 Google 账号联调。Linux 主机尚未实测。Codex 的平台支持不变。

## 首次设置

1. 使用同一系统账号运行 ThreadKite 和 Antigravity App。Windows 开发包双击 `ThreadKite.exe`，Mac 使用新版菜单栏应用。从源码打包可分别运行 `make portable` 和 `make package`。先启动项目主机并配对机主设备。仍需 Codex 环境，单会话主机和演练模式没有此入口。
2. 在 Windows 控制面板点「Antigravity」，或在 Mac 控制面板点「Antigravity App…」。Mac 菜单栏也提供「设置 Antigravity App…」。两端均显示已有授权和自动化连接状态，可在这里撤销授权。
3. 选择可信项目和已配对的机主设备，建议先用只读权限。在 Windows 面板授权前，需要先把自动同步的项目加入固定列表并保存。Mac 无法获取列表时可从手机「连接详情 → 设备与通知 → 本机设备 ID」复制 32 位 ID。不要粘贴邀请链接或密钥。只共享一条会话时，跳过项目授权，按下文的单会话方式操作。
4. 在 Antigravity App 的「自动化」中检查并手动开启 ThreadKite [Sidecar](https://antigravity.google/docs/sidecars/)。无需预先允许执行命令或读取文件。请保持主机程序路径稳定。
5. 开启发现后，在 Antigravity App 里打开或继续该项目的一条主会话。首次授权后刷新手机工作台页面，进入「Antigravity App」。以后要获取新登记的对话，点对话框右上角的刷新按钮。刷新整个页面会清除草稿。

![Windows 选择机主、项目和逐次审批权限的界面示例](screens/windows-antigravity.png)

图中使用 Windows 客户端内嵌界面和模拟数据。Windows 用当前用户专属的本机命名管道连接 Sidecar，Mac 使用私有 Unix 套接字。两者都依赖官方 [AgentAPI](https://antigravity.google/docs/sidecars/#agentapi)。Windows 上的 `~` 指 `%USERPROFILE%`，建议把程序放在不含 `%` 或 `!` 的固定本地路径。只用图形版授权时无需执行下方命令。

| 电脑端权限 | 参数 | 机主设备获得的能力 |
| --- | --- | --- |
| 发现项目对话 · 只读 | `read` | 查看授权后打开或继续的主会话及其已有历史 |
| 发现项目对话 · 可发送和添加附件 | `send` | 只读能力、以用户身份发送、添加文件和图片 |
| 仅新建和接续独立对话 | `create` | 在自动化专属项目中创建和继续本设备新建的对话，不写入所选文件夹 |
| 发现、发送、附件和新建 | `all` | 同时启用 `send` 和 `create` |
| 发现和发送 · 逐次审批工具、下一步停止 | `review` | 在 `send` 基础上审批项目主会话的单次工具调用、请求停止当前轮 |
| 逐次审批、下一步停止和新建独立对话 | `review-all` | 同时启用 `review` 和 `create`，独立对话不支持审批和停止 |
| 撤销项目授权 | `off` | 关闭该设备在该项目的规则，保留单会话设置和 Hooks |

命令行主机也可以在本机运行以下命令。将示例 ID 和项目路径替换为本机值，路径须为项目的真实绝对路径。使用同一程序、设备 ID 和目录，将 `read` 改为其他模式即可调整权限。

```sh
.local/threadline -antigravity-access read \
  -antigravity-device 0123456789abcdef0123456789abcdef \
  -project "/Users/example/Work/demo"
```

**共享范围**。发现功能使用项目的 [Hooks](https://antigravity.google/docs/hooks/)。`SessionStart` 或 `PreInvocation` 触发登记，限单根目录项目的主会话，不扫描其他历史。下拉框按登记时间和短 ID 标识会话。每条项目规则最多登记 128 条，包含新建的独立对话。变更模式或撤权后重新授权时会使用新登记表，之前的项目会话需重新打开，旧独立对话仍可在电脑查看。重复设置相同模式会保留当前登记。

**已有配置**。开启发现时，ThreadKite 只会在项目缺少 `.agents/hooks.json` 时新建文件。若提示手动合并，普通发现模式使用 `~/.threadkite-ag/hooks.example.json`，审批模式使用 `~/.threadkite-ag/hooks.review.json`。检查程序路径，只添加或替换项目文件里的 `threadkite` 项，保留其他 Hooks，再重新授权。从旧版升级到审批模式也需这样操作。审批版增加了 `PostInvocation`，并把 `PreToolUse` 超时改为 60 秒。请勿将含本机路径的配置提交到仓库。

## 逐次审批与下一步停止

在菜单中选择「发现和发送 · 逐次审批工具、下一步停止」，或在上面的命令中将 `read` 换成 `review`。需要同时新建独立对话时用 `review-all`。主机需开启控制权限（命令行加 `-control`），Sidecar 需支持 `--as-user`。保持主机和自动化在线，重新打开项目主会话，在手机上进入该会话的最新页。

**开启前请确认范围。** 这项授权会让项目内活动主会话的工具调用等待机主处理，包括在电脑发起的任务。工具参数可能含路径、命令、文件内容或密钥，请只授权可信设备。原来的 `read`、`send`、`create`、`all` 均不会自动获得审批权。同一设备的单会话授权优先，不能用于审批。独立对话没有项目 Hooks。

<img src="screens/antigravity-review.png" width="340" alt="安卓审批卡显示 read_file、文件路径、有效期、拒绝本次、同意本次和下一步停止">

上图截自 Android 模拟器，使用模拟工具请求。Chromium、WebKit 和 Android 测试运行了实际的 ThreadKite 主机、配对、Hook 和 Sidecar，使用模拟 AgentAPI 和合成事件。审批与停止尚未在真实 Gemini 任务上端到端验证。

1. **核对参数。** 在最新页查看 [PreToolUse](https://antigravity.google/docs/hooks/#pretooluse) 请求，也可点安卓后台提醒进入。通知不含工具参数。参数超过 8 KiB 或无法完整展示时，正常运行的 Hook 会要求在电脑确认（`force_ask`）。
2. **决定本次调用。** 点「同意本次」后还要点「确认同意本次」。`auto_approve` 仅对本次默认询问生效，显式 Ask 或 Deny 规则仍有效。「拒绝本次」只拒绝这个工具调用，Gemini 仍可能尝试别的操作。多台机主设备中只有第一个有效决定生效。过期或已消费的请求无法再次使用。
3. **请求停止。**「下一步停止」会拒绝当前待批调用，并在同一轮下一次有效的 [PreInvocation](https://antigravity.google/docs/hooks/#preinvocation) 或 [PostInvocation](https://antigravity.google/docs/hooks/#postinvocation) 请求结束。看到「已请求停止」时请等候结果。已经发出的模型请求、执行中的命令或后台任务可能继续。新一轮不继承停止请求。已弹出的原生审批卡和即时中断仍在电脑处理，ThreadKite 不操作桌面窗口或快捷键。

**暂停手机入口仍保留项目规则。** 长时间离线前，请先撤销逐次审批或切回只发送权限，以免电脑发起的工具请求继续等待。

**无人应答时**，正常工作的 Hook 等待约 50 秒后返回 `deny`。所有适用审批权在等待中撤销或无法连接 Sidecar 时，也会拒绝待批调用。若 Hook 未启动、崩溃或超过外部超时，Antigravity 可能按[常规权限策略](https://antigravity.google/docs/hooks/#timeouts-and-failure-behavior)继续。保留 App 自身的权限限制。要停止等待手机审批，可把相关设备都切换为 `send` 或 `all`，或用 `off` 撤销项目权限。

## 只共享一条会话

1. 在命令行主机目录执行一次 `.local/threadline -antigravity-setup`，在 Antigravity App 的「自动化」中开启 ThreadKite。已有同一配置时跳过初始化。把上文的 `threadkite` 项合并到可信项目的 Hooks。已知主会话 ID 时可跳过 Hooks 和下条消息，但缺少工具开始和后台完成提醒。
2. 在要共享的桌面对话发送以下整行文字。这会消耗一次普通模型请求。检查 `~/.threadkite-ag/selected.json` 的更新时间、项目路径和会话 ID。标记只用于识别，不授予访问权。

```text
ThreadKite: identify this conversation. Reply OK only. No tools.
```

3. 将设备 ID、文件中的 `root` 和 `thread` 填入 `~/.threadkite-ag/grants.json`。下方是示例，已有其他条目时请保留。设备与会话的组合必须唯一。Mac 目录权限为 `0700`，文件为 `0600`。Windows 保留 ThreadKite 创建的私有访问控制列表。刷新手机工作台，核对只读内容后，按需把 `send` 改为 `true`。

```json
[
  {
    "device": "0123456789abcdef0123456789abcdef",
    "root": "/Users/example/Work/demo",
    "thread": "aaaaaaaa-1234-4321-9876-abcdef123456",
    "name": "网站改版",
    "send": false
  }
]
```

## 使用与撤销

- **接续与新建**。发送需要主机开启 `-control`、授权可写且 AgentAPI 支持 `--as-user`。空闲时可沿用桌面模型或选择本轮模型，具体取决于账号和版本。点「＋」新建还需要 `new-conversation`。独立对话位于自动化专属项目，不挂载选中的项目目录，不提供项目附件和项目 Hook 提醒。要在指定文件夹中开始工作，请在桌面创建项目会话后接续。
- **消息与附件**。纯文本最多 16 KiB，带附件时正文最多 12 KiB。暂不接受以短横线开头的消息。点回形针后选择文件或图片，每次最多 8 个，单个最多 512 MiB，合计最多 1 GiB。发送时分块上传，可暂停。文件保存在电脑用户缓存的 `ThreadlineAttachments` 下，24 小时后可被清理。手机历史中的附件列表只显示文件名。发送给 Gemini 的文字带有本机临时路径，模型按需读取，可能要求在电脑确认，无法保证按原生图片理解。请检查工具权限、账号费用、本机进程参数和日志的可见性。
- **阅读**。按步骤更新消息与工具状态。点「更早消息」向前翻页，点「较新消息」逐页返回，或「返回最新」继续发送。每页最多 100 条记录，读取窗口 2 MiB，正文总计最多 160 KiB，每条最多 32 KiB。原始工具输出和被截断的内容请在桌面查看。切换对话、翻页或点通知时，当前页面分别保留各对话的草稿和本轮模型。
- **回执**。桌面回复在发送前发生变化时，本条不会提交。看到「本条未发送」或「未创建对话」时，检查桌面、授权和自动化。断线后在原页面重新打开对应对话或新建入口，主机会查询回执，不自动重发。结果仍未确认时，先检查电脑是否已经收到，再点「已核对」。
- **提醒**。安装含本功能的 Android 客户端并开启后台通知，或让支持直连通知的浏览器保持接收页运行。项目 Hook 收到空闲的完成或失败事件后，主机会核对状态，向授权机主设备发提醒。点通知会重新检查授权。短时间内的事件可能合并。暂时无法核实时最多重试一分钟，新一轮开始、撤权或主机重启会结束重试。
- **撤权**。项目规则和单会话授权彼此独立，同一设备的单会话条目优先。要完全撤权，请对相关项目选择 `off`，再从 `grants.json` 删除对应条目。仅清空该文件仍可能通过项目规则访问。已显示的内容和已提交的请求无法撤回。完整停用时在桌面关闭 ThreadKite 自动化，移除自己添加的 Hook 和 `~/.gemini/config/sidecars/threadkite/sidecar.json`。清理个人设置前请备份。

## English setup

This opt-in source preview brings Antigravity App conversations to the ThreadKite Web workspace and Android WebView. The desktop App handles Google sign-in, model access and billing. You do not need agy. The integration does not access chats from the consumer Gemini app.

The [mobile screenshot](screens/antigravity.png) shows a real conversation resumed with Flash on macOS arm64 and Antigravity App 2.43.1. Tests for discovery, creation from the phone, uploads, pagination and receipt recovery use a simulated AgentAPI. Android 16 emulator tests use local fixtures for background alerts, opening a newly discovered conversation and revocation. The Windows GUI and its Antigravity integration cross-compile for x64 and ARM64. Native Windows operation with a live Google account remains unverified. Linux hosts remain unverified.

### Grant access on Windows or macOS

1. Use the same OS account for ThreadKite and Antigravity App. Open `ThreadKite.exe` on Windows or the menu app on Mac. Build from source with `make portable` or `make package` respectively. Start a regular project host and pair an owner device. The Codex host environment is still required. Lab mode and hosts limited to one Codex thread omit the feature.
2. Choose **Antigravity** in the Windows panel or **Antigravity App…** in the Mac panel. The Mac menu also has **设置 Antigravity App…**. Both panels show existing rules and Sidecar connectivity.
3. Select a trusted project and a paired owner. Start with read-only access. On Windows, add a synced project to the fixed list and save before granting access. If the Mac cannot read the device list, copy the 32-character device ID from **连接详情 → 设备与通知 → 本机设备 ID** on the phone. Keep invitations and keys private. For one conversation only, skip the project rule and use the single-conversation instructions below.
4. Review and enable the ThreadKite [Sidecar](https://antigravity.google/docs/sidecars/) under **Automations** in Antigravity App. No unattended tool or file access is required. Keep the executable at the same path.
5. For project discovery, open or resume a main conversation in that single-folder project on the host. Reload the workspace once and open **会话 → Antigravity App** (Conversations → Antigravity App). Use the refresh button in the dialog to pick up new conversations without losing drafts.

The [Windows permissions panel](screens/windows-antigravity.png) shows the embedded view with simulated data. Windows uses a local named pipe restricted to the current user. macOS uses a private Unix socket. Both use the official [AgentAPI](https://antigravity.google/docs/sidecars/#agentapi). On Windows, `~` refers to `%USERPROFILE%`. Use a stable executable path without `%` or `!`.

| Mode | Access for this owner device |
| --- | --- |
| `read` | Discover conversations opened or resumed after authorization and read their earlier messages. |
| `send` | Read, send as the user, and attach files or images to project conversations. |
| `create` | Start and resume this device’s own conversations in the automation’s dedicated project. The selected folder is not mounted. |
| `all` | Enable both `send` and `create`. |
| `review` | Enable `send`, review individual tool calls in main project conversations and request a stop for the current turn. |
| `review-all` | Enable `review` and `create`. Independent conversations have no project hooks for review or stopping. |
| `off` | Revoke this project rule only. Leave manual grants and hooks in place. |

For a command-line host, use the following command locally. Substitute your device ID and canonical project path. Change `read` to another mode to adjust or revoke the rule.

```sh
.local/threadline -antigravity-access read \
  -antigravity-device 0123456789abcdef0123456789abcdef \
  -project "/Users/example/Work/demo"
```

Discovery uses [Hooks](https://antigravity.google/docs/hooks/) on `SessionStart` and `PreInvocation`. It does not scan your conversation history. The picker shows the registration time and a short ID. Each rule can register up to 128 conversations including independent ones. Changing modes or revoking and reauthorizing starts a fresh list. Reopen project conversations on the host to register them again. Earlier independent conversations remain available on the desktop. Reapplying the same mode preserves the list.

ThreadKite creates `.agents/hooks.json` only when absent. If prompted to merge, use `~/.threadkite-ag/hooks.example.json` for ordinary discovery or `~/.threadkite-ag/hooks.review.json` for either review mode. Check the executable path, add or replace just the `threadkite` entry in the project file, preserve other hooks and retry authorization. Upgrading an existing hook to review mode requires this step too. The review configuration adds `PostInvocation` and sets the `PreToolUse` timeout to 60 seconds. Keep machine-specific files out of source control.

### Review tools and request a stop

Select **发现和发送 · 逐次审批工具、下一步停止** in the menu or change `read` to `review` in the command above. Use `review-all` if you also need to create independent conversations. Enable host control (`-control` on the command line) and use a Sidecar that supports `--as-user`. Keep both running. Reopen a project conversation on the host and go to its latest page on the phone.

**Check the scope before enabling review.** Tool calls in active main conversations in this project will wait for an owner, including tasks started on the host. Only authorize trusted devices. The arguments may include paths, commands, file contents or secrets. Existing `read`, `send`, `create` and `all` grants never gain review access automatically. A manual grant for the same device and conversation takes precedence and cannot approve tools. Independent conversations have no project hooks.

The [Android review card](screens/antigravity-review.png) shows a simulated request on an emulator. Chromium, WebKit and Android tests used real ThreadKite pairing, host, hook and Sidecar processes with synthetic events and a simulated AgentAPI. Review and stop controls still need end-to-end verification on a live Gemini task.

1. **Inspect the request.** Open the latest page or tap the Android alert. The alert omits tool arguments. The [PreToolUse](https://antigravity.google/docs/hooks/#pretooluse) card shows the proposed tool and its arguments. A working hook requests desktop confirmation (`force_ask`) if the arguments exceed 8 KiB or cannot be shown in full.
2. **Decide once.** Tap **同意本次** (Approve once), then **确认同意本次** (Confirm). The `auto_approve` decision covers this default prompt only. Explicit Ask and Deny rules still apply. **拒绝本次** (Deny once) blocks that call. Gemini may try something else. Only the first valid response from an authorized device counts. Expired or consumed requests cannot be reused.
3. **Request a stop.** **下一步停止** (Stop at the next step) denies pending calls and requests termination at the next applicable [PreInvocation](https://antigravity.google/docs/hooks/#preinvocation) or [PostInvocation](https://antigravity.google/docs/hooks/#postinvocation) in this turn. **已请求停止** means the request is pending. An in-flight model request, running command or background job may continue. A fresh turn does not inherit the stop. Use the desktop for an existing native prompt or an immediate interrupt. ThreadKite does not control desktop windows or simulate keys.

Pausing phone access leaves project hooks in place. Revoke or downgrade review permissions before an extended absence.

**If no one answers**, a working hook returns `deny` after about 50 seconds. Loss of all applicable review grants during the wait or an unavailable Sidecar also leads to denial. If the hook fails to start, crashes or hits its external timeout, Antigravity can [continue with normal permission checks](https://antigravity.google/docs/hooks/#timeouts-and-failure-behavior). Keep App permissions in place. To stop waiting for phone decisions, change all applicable rules to `send` or `all`, or revoke them with `off`.

### Share only one conversation

Run `.local/threadline -antigravity-setup` once and enable ThreadKite under **Automations**. Merge the hook entry as described above. Send the following exact line in the chosen desktop conversation. This uses one normal model turn. Check the timestamp, root and conversation ID in `~/.threadkite-ag/selected.json`. The marker only identifies the conversation. If you already know the root conversation ID, you can skip the marker and hooks. Without hooks, tool-start events and background results are unavailable.

```text
ThreadKite: identify this conversation. Reply OK only. No tools.
```

Use the JSON example in [只共享一条会话](#只共享一条会话) for `~/.threadkite-ag/grants.json`. Supply your device ID, canonical root, conversation UUID and display name. Keep one entry per owner device and conversation. On macOS set directory permissions to 0700 and file permissions to 0600. On Windows keep the private ACL created by ThreadKite. Review read-only access before setting `send` to `true`.

### Using the workspace

- **Send and create.** Sending requires host control (`-control`), write permission and AgentAPI support for `--as-user`. When idle, keep the desktop model or choose one for this turn, subject to your account and App version. The plus button requires `new-conversation`. Independent conversations have no project attachments or project hook alerts. To work in a particular folder, start the conversation there on the host and resume it on the phone.
- **Attach files.** Enter up to 16 KiB of text, or 12 KiB with attachments. Avoid a leading hyphen. The paperclip accepts up to eight files per message, 512 MiB each and 1 GiB total. Chunked transfers support pausing. The host stores files in the user cache under `ThreadlineAttachments`. They become eligible for cleanup after 24 hours. The attachment list in mobile history shows filenames. Gemini receives local paths in the prompt and may need desktop approval to read them. Native image input is unavailable. Review desktop tool permissions, billing, local process arguments and log visibility.
- **Read history.** Use **更早消息** (Older), **较新消息** (Newer) and **返回最新** (Latest). Earlier pages are read-only. Each page covers up to 100 steps in a 2 MiB window, with 160 KiB of text and 32 KiB per message. Check the desktop for truncated content and raw tool output. Drafts and model choices stay separate in memory until the page reloads or closes.
- **Check receipts.** If a reply changes before you send, the host refuses the stale request. If submission or creation was refused, check the desktop, permissions and automation. After a disconnect, return to the same conversation or creation entry on the same page to check the receipt. ThreadKite never resends automatically. If the result remains uncertain, check the desktop before selecting **已核对** (Checked).
- **Receive results.** Enable the updated Android background receiver or keep the direct browser receiver running. The host confirms idle completion and failure events from project hooks. Opening an alert rechecks access. Alerts can coalesce. Unconfirmed events are retried for up to one minute. Another turn, revocation or host restart ends those retries.
- **Revoke access.** Manual grants take precedence. To revoke both paths, set the device’s project rules to `off` and remove its entries from `grants.json`. Clearing that file alone leaves project rules active. Already displayed content and submitted requests cannot be recalled. To uninstall, disable the automation and remove only your added hook and `~/.gemini/config/sidecars/threadkite/sidecar.json`. Back up personal settings first.
