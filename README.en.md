# ThreadKite

[简体中文](README.md) · [Download](https://github.com/likesdiles/ThreadKite/releases/latest) · [Release notes](CHANGELOG.md) · [Contributing](CONTRIBUTING.en.md)

[![Latest release](https://img.shields.io/github/v/release/likesdiles/ThreadKite)](https://github.com/likesdiles/ThreadKite/releases/latest)
[![Build and tests](https://github.com/likesdiles/ThreadKite/actions/workflows/release.yml/badge.svg?branch=main)](https://github.com/likesdiles/ThreadKite/actions/workflows/release.yml)
[![License](https://img.shields.io/github/license/likesdiles/ThreadKite)](LICENSE)

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="brand/threadkite/horizontal-dark.svg">
    <img src="brand/threadkite/horizontal-light.svg" width="360" alt="ThreadKite">
  </picture>
</p>

**ThreadKite is a self-hosted web workspace for Codex.** Run Codex on Windows, macOS or Linux. Pick up a conversation from a browser on your phone, tablet or another computer. The optional Android app can notify you when a command needs approval or Codex has a question.

Keep using your **ChatGPT account, OpenAI API key or a third-party API gateway compatible with Codex**. Your computer runs the tools, keeps the project files and connects to the model provider. Pair a device without copying provider credentials to it.

[Web workspace](#web-workspace) · [Accounts and API gateways](#accounts-and-api-gateways) · [Windows](#windows-10-and-11) · [macOS](#macos) · [Linux](#linux) · [Pair a device](#pair-a-device) · [Android](#android-and-notifications)

## New in 0.12.0

- Local images and math render in the conversation. Owners can download linked files, preview PDFs, Office documents, tables, media and charts, and inspect tool results and search sources.
- Mac and Windows support background alerts for projectless chats. The host rechecks access before replay. File downloads from these chats require a matching reply, path and completion time.
- Changing full terminal access requires fresh pairing, even when switching back. This release fixes Windows image paths and respects the Web Push contact saved in the Mac panel over legacy site settings.
- Manage external channels in Connection Details → Devices and Notifications. Pause or delete them to stop delivery. Revoking a device or clearing the Web Push contact leaves those channels active.
- Local Mac builds support a persistent signing identity. Keep using the same certificate and build from source to retain it. Public downloads do not contain your personal signature.

### Highlights from 0.11.1

- Mac and Windows recover older projectless chats omitted by the Codex list. Only IDs in the authorized index are checked. Archive status stays unchanged and the combined view removes duplicates.
- Windows can discover preview services started by your account in the shared project or its subdirectories. Choose a port to create a preview. Manual ports remain available.
- If projectless sync is already enabled, refresh the phone page after upgrading. Existing pairings are preserved.

### Highlights from 0.11.0

- **Copy a pairing link on Windows.** Choose **配对手机 → 复制配对链接** and open it on your phone. The QR code and link share one five-minute invitation. Keep the dialog open until pairing completes.
- **Keep notification channels on the host.** Mac and Windows store settings, enabled status and the latest 20 receipts per site. Upgrading migrates channels in the current pairing scope. Changing projects or revoking a device leaves delivery active. A paired owner can pause or delete the channel.
- **Sync projectless chats.** On Mac or Windows, open **共享项目** and enable **同步已有及新增的无项目会话（仅机主）**. Save and select **无项目会话 · 仅机主** in the phone’s project picker. This setting is off by default and separate from automatic project sync.
- **Switch between Codex and Antigravity in one workspace.** Select a chat or open a notification to read it in the main pane. The sidebar stays visible on wide screens. On a phone, tap the top-left button to return to the list.
- **Start a chat with the selected provider.** Filter by Antigravity and choose a project or independent chat in the sidebar. The list marks drafts and messages that need a receipt check.
- **Update the host on Mac or Windows.** Save drafts and finish transfers first. After upgrading, refresh the page or reopen the Android workspace. Keep the existing Android 0.6.1 app.

### Sites and clients

- **Private sites for friends.** An administrator can create a site on a Linux server and send its owner a single `.threadline` file. Each site has its own hostname and relay key. Only one computer can connect per site. See the [server setup guide (Chinese)](docs/sites.md).
- **Same setup on Mac and Windows.** Choose projects, import a site, pair a phone, check connectivity and revoke individual devices or all pairings. Both panels support Web Push contact settings and explicit preview ports for a single project.
- **Windows installer.** [Download ThreadKite-Setup.exe](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/ThreadKite-Setup.exe) for x64 or ARM64. Updates preserve projects and pairings. macOS uses a menu bar app. Windows uses the system tray and supports optional PowerShell access.
- **Web and Android.** Continue Gemini sessions through Antigravity with project and device permissions. Android 0.6.1 adds approval and result notifications.

### Received a `.threadline` file?

Install the standard desktop app on the computer running Codex. Select your projects, open **连接与网络 → 导入站点** (Network → Import site), choose the file and check the hostname with the administrator. Save, enable access and scan the QR code on **your own computer** or copy the pairing link and open it on your phone. A phone browser is enough. Keep the file private and remove extra copies after setup.

The administrator can suspend or resume a relay, reissue the configuration to invalidate the old key, or permanently delete a suspended site. Deletion leaves local projects and conversations intact. Revoke lost phones on the computer as well, since direct connections can remain active.

## Web workspace

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screens/desktop-dark.png">
  <img src="docs/screens/desktop.png" width="100%" alt="Desktop browser showing the project selector and pinned threads on the left, with a Codex reply, code block and message composer on the right">
</picture>

**Desktop browser.** Search and filter conversations in the sidebar while keeping your current thread and draft open. Review code, drag in attachments and download files that Codex produces. The host serves the web app, so there is no separate frontend to deploy.

<p align="center">
  <img src="docs/screens/overview.png" width="30%" alt="Mobile web view with pinned and running tasks across two projects">
  <img src="docs/screens/approval.png" width="30%" alt="A shell command awaiting approval with options to cancel the turn or allow it once">
  <img src="docs/screens/preview.png" width="30%" alt="Selecting a button on a development site and adding feedback to a draft">
</p>

**Mobile browser.** From left to right, find a running task, review its proposed command and select an element on a local development site to send feedback. Screenshots show the Chinese interface with sample projects and simulated conversations.

| While away from the computer | What you can do |
| --- | --- |
| A task is still running | Check progress, add instructions or interrupt the turn. On supported Codex versions you can edit and reorder queued prompts |
| Codex needs input | Review approval requests, answer questions and fill out supported MCP forms. An unanswered question can remain open after the turn ends |
| A change is ready | Browse authorized files, inspect images and Mermaid diagrams, or download an artifact |
| A local website needs review | Preview an allowed HTTP port, select an element or mark a screenshot, then review the draft before sending it |
| Several projects are active | On hosts with multiple projects, filter recent and pinned conversations by project or task status |

### Web and Android workspace shortcuts

- Type `@` to search project files and insert a path into the draft. Type `/` to list commands available to your device. Owners can open `/git`, select a line in a diff and add a comment to the draft for review before sending.
- Owners can select a Codex approval policy when starting a turn. Leave the selector unchanged to inherit the session policy. **Never ask** leaves sandbox restrictions in place, so blocked operations may fail.
- Owners can grant session access for supported requests. Batch review shows the full commands and changes before confirmation. It approves only the listed requests and grants temporary permissions for the current turn. Questions and MCP forms still require individual answers.

### Troubleshoot website previews

If a port is missing, first open `http://127.0.0.1:PORT` on the host. Windows, macOS and Linux check the process owner and working directory. Windows checks local fixed drives. If the process cannot be verified, enter the allowed port in the host settings and save. Start the development server under your account from the shared project or a subdirectory, then choose **刷新端口** (Refresh ports). A service started elsewhere can be missing even if its source is in the project. Mac multi-project mode does not accept manual `-ports`.

If the port appears but the site blocks embedding with `frame-ancestors 'none'`, try **新窗口打开** (Open in new window) in the private preview. Keep admin pages protected and avoid creating public links to them.

### Equations and local downloads

Replies render LaTeX locally with `$…$`, `$$…$$`, `\(…\)`, `\[…\]` and fenced `math` blocks. Scroll wide equations horizontally. Copying a reply keeps the original LaTeX.

Ask Codex to create the file in the current working directory and return a Markdown download link. Tap the download button to save it in the browser or choose a destination in the Android system picker. The file must exist on the host. In projectless and single-thread sessions, the host verifies the original assistant reply, completion time and exact path for the owner. If the file changes, ask for a new link. This grants no directory browsing access.

Owners can preview PDFs, DOCX and PPTX text, saved XLSX values, CSV/TSV tables, SVG, AVIF, HEIC/HEIF stills and device-compatible audio or video. Download the original for exact Office formatting, encrypted documents and legacy formats. Antigravity project chats check the current device grant. Independent chats cannot read project files.

Expanded replies retain Markdown, formulas and file links. Code blocks support syntax highlighting, expandable JSON, CSV and TSV tables, and common line, bar, scatter and pie charts from ECharts or Plotly JSON. Mermaid also handles common pie, mindmap, timeline and Gantt syntax. HTML previews disable scripts, form submission and remote assets. Owners can request available search sources and tool results on demand. MCP app interactions stay on the desktop.

### Codex project discovery

Mac and Windows first check the project tables in `state_5.sqlite`. If those tables are absent, they read `local-projects` and `project-order` from `.codex-global-state.sqlite`. Only a missing SQLite project index permits the legacy `.codex-global-state.json` fallback. An empty or damaged index never restores a stale list of shares. Automatic sync is for new local projects and owner devices only.

### Projectless conversations and permissions

Keep at least one fixed project on the host. CLI users can add `-projectless` to the project host command. Only paired owners see existing and new conversations listed in Codex’s local `projectless-thread-ids` setting. When the Codex list omits older chats, Mac and Windows retrieve metadata in batches for those indexed IDs only. This leaves archive status unchanged and does not load conversation turns. A missing or unreadable index yields an empty group. Disabling the option withdraws this group while preserving independent folder grants.

ThreadKite matches conversation IDs without sharing their working directories. The group has no file browser, uploads, Git, terminal or port previews. The original account, shared service and writer-lock rules still apply. Codex can execute instructions with the original conversation’s permissions.

With task control and the shared Codex service enabled, the host watches loaded projectless chats, including chats that appear in the index late. Owners can receive alerts through Android background notifications, Web Push or configured notification channels without first opening the chat on the phone. The host checks the ID again before replaying or sending a queued alert. Removing the ID stops new alerts through this group. Already delivered notifications remain on the device.

Owners can still manage pairings and notifications in **连接详情 → 设备与通知**. Switching back to a regular project restores the tools enabled for that project.

## Accounts and API gateways

First check that Codex can complete a conversation on the host under the same operating system account that will run ThreadKite.

| How Codex connects | Configuration and usage |
| --- | --- |
| Official ChatGPT sign-in | Sign in to Codex with ChatGPT. Owners can see five-hour and weekly limits when reported by Codex |
| OpenAI API key | Keep the API key configured in Codex. Check API billing and usage in your provider account |
| Third-party API gateway or self-hosted model proxy | Configure the custom provider, base URL and authentication in Codex on the host. Test the models and tools you need against that gateway |

<p align="center">
  <img src="docs/screens/codex-usage.png" width="34%" alt="Example ChatGPT usage card with five-hour and weekly limits">
  <img src="docs/screens/codex-auth.png" width="34%" alt="A custom provider and model for the current thread, above the default Codex authentication setting">
</p>

The left image shows sample ChatGPT limits. The right image shows a custom provider. Select the model name next to the composer to compare the thread's provider with the host's default sign-in. An older thread may retain a previous provider. Codex supplies these labels. They cannot establish which upstream server handled an individual request.

**Fast mode** is available from the model picker on the web and Android. It shows the current setting reported by Codex. When a thread is idle and you have write access, you can turn Fast mode on or off for the next and subsequent turns. New threads can also follow the host default. Changes apply only to that thread and leave the host default intact. Fast mode may use more quota. Support depends on the Codex version, model and provider.

**The API gateway and the ThreadKite relay have separate jobs.** Codex uses the gateway for model requests. A ThreadKite relay connects your devices to the host across networks. You can use an API gateway on a local network, or use a self-hosted relay with official ChatGPT sign-in. Only enter a ThreadKite pairing invitation on the remote device.

## Antigravity App and Gemini

Open **Antigravity** in the Windows control panel or **Antigravity App…** in the Mac control panel. Select a paired owner. The default scope follows all current and future shared Codex projects. You can also choose one project. Confirm access and enable ThreadKite under **Automations** in Antigravity App. Access is off by default, even for paired devices. You can also share a single conversation.

**Switch chats in the main workspace.** Codex and Antigravity share the same conversation list and reading area. Use the sidebar on wide screens or the upper-left list button on phones. Select the title to switch Gemini chats. Choose **新建 Antigravity 对话** to start a chat and select the project and type when prompted.

When discovery follows Codex, the Web workspace and Android WebView automatically list existing Gemini main conversations in shared projects. You do not need to resume them on the desktop. Older conversations with only search data are read-only and may be incomplete. Browse earlier messages, choose a model for one turn, attach files or images, follow tool progress and receive completion alerts. Gemini reads uploaded files by path on the host. The workspace keeps drafts separate and checks receipts after a disconnect. Use the shared list to search, filter and pin conversations. Project hooks support follow-up queues, text supplements and stopping at an invocation boundary. A dedicated folder automation lets you start a conversation with that folder mounted.

Opt into **per-call review** to inspect arguments and approve or deny a tool before it runs. You can also request a stop before the next model call or when the current call returns. **Main conversations started on the host also wait for review.** A working hook denies the call after about 50 seconds without an answer. Existing permissions stay unchanged. Use the desktop to respond to a native prompt that has already appeared or to interrupt generation immediately.

[Setup and revocation](docs/antigravity.md#english-setup) · [Review controls and limits](docs/antigravity.md#review-tools-and-request-a-stop) · [Desktop preview](docs/screens/antigravity-desktop.png) · [Phone preview](docs/screens/antigravity-mobile.png) · [Android approval example](docs/screens/antigravity-review.png)

## Downloads

Choose the download for the computer that runs Codex. The links below cover [ThreadKite 0.12.0 and Android 0.6.1](https://github.com/likesdiles/ThreadKite/releases/tag/v0.12.0). Check [latest releases](https://github.com/likesdiles/ThreadKite/releases/latest) for newer builds.

| Device | Download | What runs there |
| --- | --- | --- |
| Windows 10 / 11 | **[ThreadKite-Setup.exe](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/ThreadKite-Setup.exe)** · [SHA-256](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/ThreadKite-Setup.exe.sha256) | Tray app, automatic x64 / ARM64 selection |
| Windows ZIP | [x64 ZIP](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/threadkite-0.12.0-windows-amd64.zip) · [ARM64 ZIP](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/threadkite-0.12.0-windows-arm64.zip) | Portable GUI or CLI with a scheduled task |
| macOS 13+ | [Apple Silicon](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/threadkite-darwin-arm64.tar.gz) | Menu bar app with a compatible Codex desktop client |
| Linux | [x64](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/threadkite-0.12.0-linux-amd64.tar.gz) · [ARM64](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/threadkite-0.12.0-linux-arm64.tar.gz) | User-level systemd service with Codex CLI |
| Desktop, iPhone, iPad or Android browser | Open your pairing link | Responsive web workspace served by the host |
| Android 9+ | [Signed APK](https://github.com/likesdiles/ThreadKite/releases/download/v0.12.0/ThreadKite-android-0.6.1.apk) | Web workspace plus native notifications, file handling and app lock |

Download the matching `.sha256` file. On Windows compare the result of `Get-FileHash .\ThreadKite-Setup.exe -Algorithm SHA256` with the checksum, substituting your filename. On macOS use `shasum -a 256 -c threadkite-darwin-arm64.tar.gz.sha256`. On Linux use `sha256sum -c` with your checksum file.

These desktop builds are previews. The Mac app is ad hoc signed and has no Apple notarization. The Windows executables have no Authenticode signature. Verify the source and checksum before running them.

## Set up a host

### Windows 10 and 11

**Use `ThreadKite-Setup.exe` for Windows 10 or 11.** One installer selects x64 or ARM64, installs for the current user and adds a Start menu shortcut.

1. Verify the source and SHA-256, open the installer and select **安装并打开** (Install and open). If prompted, allow WebView2 to download. Sign in to Codex. If the CLI is missing, open the official guide from the panel and choose **重新检测** (Check again) after installation.
2. Choose **从 Codex 选择** (Select from Codex) or **添加文件夹** (Add folder). Only the primary project is available to authorized collaborators. Additional projects are owner-only.
3. On the same LAN, select **一键启用并配对** (Enable and pair) and confirm the folders. Export the public certificate, verify its fingerprint and trust it on the phone before scanning or opening the copied link. The panel shows the paired device name.

Reopen the panel via the tray or Start menu. Right-click the tray icon to pair another phone. Closing an unused code cancels the invitation. For remote access import a private station file for an existing relay under **连接与网络** (Network). See [operations](docs/operations.en.md) for host setup and [Antigravity](docs/antigravity.md) for Gemini sessions.

<details>
<summary>Portable app and source builds</summary>

For portable use, extract the ZIP for your CPU to a stable directory and open `ThreadKite.exe`. The GUI includes the background host and mobile web app.

**Build directly on Windows.** Install Go 1.26, Node.js 24 and Microsoft Edge WebView2 Runtime. Open a regular PowerShell window at the repository root. Run each command after the previous one succeeds.

```powershell
npm.cmd --prefix web ci --ignore-scripts
npm.cmd --prefix web run build
npm.cmd --prefix web run desktop
go build -tags 'webui,desktop,production' -trimpath -ldflags '-s -w -H windowsgui' -o .local/ThreadKite.exe ./cmd/threadline
Start-Process .\.local\ThreadKite.exe
```

On macOS or Linux, run `npm --prefix web ci --ignore-scripts`. Install NSIS 3.09 or later and run `make windows-setup` for `.local/windows/ThreadKite-Setup.exe` and its SHA-256 file. Use `make windows` for portable previews or `make portable` for full archives with legacy CLI tools.

</details>

When you enable automatic sync, choose **选择已有项目** to review existing projects. You can also use **从 Codex 选择** at any time. Windows preserves fixed folders and exclusions. Older profiles without a sync start time use the last settings write as a conservative cutoff. Select older folders manually when needed. Use **添加文件夹** for local CLI folders missing from the index. Automatic project sync is optional. It shares only future local projects with owners and leaves previously unselected folders private. If the index becomes unavailable, automatic shares are withdrawn and manually selected projects stay accessible. Antigravity can follow this same catalog without pinning individual folders.

**任务防休眠** (Prevent idle sleep) can be off, limited to AC power or enabled on battery as well. It applies while attached Codex tasks run or await approval. It does not override lid closure or manual sleep. During a relay outage, pairing pauses until the connection recovers.

![Windows project and pairing panel with sample data](docs/screens/windows-control.png)

Adding a folder grants project access. Unattached history can remain read-only in independent mode. The **Codex** tab has two independent options. Both default to off. Changing either option and saving requires fresh pairing, even if you return to an earlier setting. Reauthorize Antigravity for the new device if needed.

- **连接 Codex 共享服务** (Connect to the shared Codex service). Save, then choose **打开共享 CLI** (Open shared CLI). The phone and computer can continue the same conversation, approve commands and interrupt the current turn. **打开共享桌面版** (Open shared desktop) is experimental and requires a compatible Microsoft Store build. Finish any work in independent windows and exit them yourself. Wait for **桌面版已连接** (Desktop connected). Existing independent tasks cannot be transferred while running.
- **允许机主设备使用完整终端** (Allow full terminal access for owner devices). Requires ConPTY on Windows 10 version 1809 or later and Windows PowerShell. In the Web or Android workspace, open a project and choose **终端 → 启动本机终端** (Terminal → Start local terminal). The shell can access files outside the project with your Windows account permissions. Close it explicitly or let it expire after 10 minutes without input.

![Windows shared Codex service, desktop status and PowerShell permission with sample data](docs/screens/windows-codex.png)

These screenshots use the embedded panel with sample data. The [Windows x64 tests](.github/workflows/release.yml) check WebView2 startup, settings migration, the official CLI proxy, named pipes, writer locks and interactive PowerShell. ARM64 is cross-compiled only. Microsoft Store desktop handoff, tray interactions, login startup, power management and live Gemini reviews still need manual verification.

**Optional Windows CLI.** The ZIP includes a script that uses a per-user scheduled task. Use only one host manager at a time. To use the CLI, extract the ZIP and open PowerShell in the directory containing `threadline.exe`.

```powershell
codex --version
.\install-windows.ps1
```

1. Enter the full path to the project you want to authorize.
2. Leave **Station file** empty for a trusted LAN, or enter the path to your private [relay configuration](#access-across-networks).
3. Specify local preview ports such as `5173,8080`, or press Enter to skip previews. Windows requires an explicit port list.
4. The installer checks compatibility, registers a task at logon and starts it immediately. Use the printed invitation to [pair a device](#pair-a-device).

Run `.\install-windows.ps1 pair` for a new invitation or `.\install-windows.ps1 check` to test compatibility. The `stop` option disables the task and `start` enables it again. Keep the profile under `%APPDATA%\Threadline\Resident` private. The agent starts its own Codex server. A running task in a separate process cannot be taken over mid-turn.

### macOS

Keep the extracted folder intact. Run `Install.command`, open ThreadKite from your user Applications folder and choose the projects to share. Select LAN or a configured relay, then enable pairing. Click the menu bar icon to open the control panel. Right-click it for pairing, pause and connection diagnostics. Revoke individual devices under Device Management. General Settings includes login and sleep options.

![Mac control panel with example projects, sidebar navigation and a pairing button](docs/screens/mac-control.png)

The official desktop integration uses an experimental shared interface. Check compatibility first. If an independent desktop process owns the thread, let the turn finish and save your work before following the prompt to reopen the shared desktop. See the [desktop integration guide in Chinese](docs/native.md).

### Linux

Use a regular account with Codex CLI and a working `systemctl --user` session. From the extracted directory run the installer without sudo.

```sh
codex --version
./install-linux.sh
```

Choose a project, station file and optional preview ports. If an official shared socket is available you can opt into it. Otherwise the service starts its own Codex server. Use `./install-linux.sh pair` to generate a new invitation. The installer also supports `check`, `stop` and `start`. Inspect logs with `journalctl --user -u threadline.service`.

## Pair a device

1. Keep the host signed in, awake and online. On a trusted LAN, allow local access to TCP 8787. Transfer only the public `Threadline-LAN.cer` certificate to your other device through a trusted channel. Verify its SHA-256 fingerprint against the host before trusting it. Never transfer the private key.
2. Generate a fresh invitation on the computer. Check the HTTPS hostname and open the link in your chosen browser, or scan the QR code in the Android app. Each invitation expires after five minutes and works only once.
3. Bookmark the site home page after pairing. Each browser profile and native app pairs separately. Clearing site data can remove a browser's pairing.

For iPhone and iPad, open the site in Safari. Add it to the Home Screen and grant notification permission for background Web Push on iOS or iPadOS 16.4 or later. The native Android app requires a certificate trusted by the system. A manually installed user CA may only work in a browser.

### Access across networks

Use a Linux server you control with Docker, Compose v2, OpenSSL and available ports. Point `desk.example.com` and `*.view.example.com` at the server, replacing the example domain with yours. Allow inbound TCP 80 and 443. Keep UDP 443 available for the bundled Caddy configuration. If you already run a reverse proxy, review [deployment options](docs/deploy.md) before changing it.

On macOS, `Deploy.command` can deploy the relay over SSH and import the private site configuration. For any host platform, you can instead run these commands from the full source tree on the Linux server. The first displays the DNS plan. The second creates credentials and starts the services.

```sh
./deploy/setup.sh example.com --plan
./deploy/setup.sh example.com
```

Securely copy `deploy/.env` to a private file outside the shared project on the host. Restrict access to your user account. Supply that path at the Windows or Linux installer's station prompt, or import it in the Mac app. The host makes an outbound connection to the relay. Never expose the Codex control socket to the internet.

## Android and notifications

Install the [signed APK](https://github.com/likesdiles/ThreadKite/releases/latest/download/ThreadKite-android.apk) and scan or paste your HTTPS invitation. Enable background reception for each computer and grant notification permission. Run the built-in test, then check the notification category, volume, vibration and battery restrictions.

<p align="center">
  <img src="docs/screens/android-sound-050.png" width="31%" alt="Separate Android sound and vibration tests for each notification category">
  <img src="docs/screens/android-schedule-050.png" width="31%" alt="Repeat alerts and quiet hours in Android settings">
</p>

[Watch the short Android demo](docs/screens/android-demo.mp4) · [English operations guide](docs/operations.en.md) · [Detailed Android guide in Chinese](docs/android.md)

- **Smart** reduces idle traffic when the screen turns off. **Real-time** retries more frequently. **Battery saver** can wait up to five minutes after repeated failures. Incoming events can end a wait early.
- Android maintains its own connection without Google FCM. Network changes, force-stop, Do Not Disturb and vendor battery controls can affect delivery. After a temporary refusal, check the clocks and proxy. A confirmed revocation requires a new invitation.
- Browser Web Push depends on the browser and its push service. External channels include Telegram, email, webhooks, DingTalk, Feishu, ntfy and Gotify. Enabled channels run in parallel by default.
- Set the Web Push contact in General Settings on each computer. Clearing it disables Web Push on that host. Android background delivery and external channels remain independent. Owners can pause or delete channels under Devices and Notifications on the phone before revoking the pairing.
- Optional Android-first delivery waits up to 60 seconds for an approval and 120 seconds for a question before external fallback while an owner device is available. Keep parallel delivery for critical work.

## Security and updates

Pair only trusted devices. Choose the smallest project scope and role needed. Full terminal access grants the rights of the host account. Use separate workers for unrelated users. Revoke lost devices on the host. Changing the Codex account does not revoke existing pairings.

Mac and Windows keep separate grants on each computer. Changing terminal access requires fresh pairing even if you switch back. Editing only the Web Push contact preserves pairings.

Control requests use device-specific encryption over HTTPS. Trust the server delivering the web app. A relay can observe timing and traffic sizes, and the HTTPS endpoint can see preview traffic. Public preview links grant access to the selected development service, including its exposed APIs. Revoke them when finished.

Finish transfers before an upgrade. Preserve the profile and pairing database. For the Windows GUI, disable the ThreadKite automation in Antigravity, exit the tray app, replace the files in place, then reopen the app and re-enable the automation. For the Windows CLI and Linux, stop the service with the old installer and run the new one. The Mac installer retains `previous.app`. Install Android updates over the existing app after checking the [signing certificate](android/release-cert.sha256). The web interface updates with the host. Native features require the corresponding APK.

See [deployment, privacy and recovery](docs/operations.en.md) and the [security policy](SECURITY.md). Keep pairing links, credentials, private projects and unreviewed diagnostics out of public issues.

## Try it locally and contribute

Use Go 1.26 or later, Node.js 24, npm and a compatible Codex CLI. Run the following from the repository root.

```sh
npm --prefix web ci --ignore-scripts
make lab
```

Open the printed loopback URL on the same computer. The lab uses a temporary project, the CLI and a simulated model. Stop it before running the test suite.

```sh
(cd web && npx playwright install chromium webkit)
make verify
```

See [Contributing](CONTRIBUTING.en.md) for Android, macOS and relay tests. The [0.9.0 release workflow](https://github.com/likesdiles/ThreadKite/actions/runs/51964080413) covers signed Android upgrades on API 28–36, Mac packaging and x64 startup checks on Windows and Linux. ARM64 Windows and Linux binaries were cross-compiled. Real-device battery life and notification delivery depend on the device and network.

## Community and license

Thanks to the [LINUX DO community](https://linux.do) for feedback and suggestions. Issues and pull requests are welcome.

ThreadKite is an independent project released under the [Apache License 2.0](LICENSE). It is unaffiliated with OpenAI. Product names belong to their respective owners.
