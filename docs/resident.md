# ThreadKite 常驻客户端

Windows 与 Linux 版使用当前登录用户的 Codex CLI、项目和配置。先安装官方 Codex CLI，运行 `codex --version` 并在本机确认已能对话。首次授权一个项目，关闭完整终端权限。手机仍通过网页或原安卓应用使用。配置中保存的站点文件内容和配对库不能分享。

## Windows 10 / 11

1. 下载对应处理器的 ZIP，核对校验值并解压。在该目录打开 PowerShell，运行 `.\install-windows.ps1`。如策略禁止本地脚本，先核对脚本和系统管理策略。
2. 输入项目目录。局域网使用时站点文件留空，跨网使用时选自己的 `.threadline` 文件。需要端口预览时填入明确允许的本机开发端口，例如 `5173,8080`。Windows 不会自动枚举其他进程的工作目录。
3. 安装助手创建当前用户的登录计划任务并立即启动，输出配对地址。`.\install-windows.ps1 pair` 重新配对。用 `check` 检测协议，`stop` 停止并禁用，`start` 恢复。配置在 `%APPDATA%\Threadline\Resident`，程序在 `%LOCALAPPDATA%\Threadline\Resident`。
4. 从相同用户安装的 CLI 通过标准输入输出启动专用 App Server。保留原有登录配置。不能接管其他独立进程正在写入的会话。正式部署前请实测登录启动、电源策略和企业限制。

## Linux

1. 解压匹配系统架构的 tar.gz。用日常账号在图形登录会话运行 `./install-linux.sh`，需要可用的 `systemctl --user`。无需 root 权限。安装 `lsof` 可以自动发现当前项目的开发端口。
2. 根据提示选择授权目录、站点文件和可选端口。有官方共享 Unix 套接字时可选择复用，否则使用独立标准输入输出服务。安装后写入用户级 systemd 单元，登录启动，异常退出 15 秒后重试。
3. 用 `./install-linux.sh pair`、`check`、`stop`、`start` 管理。日志在 `journalctl --user -u threadline.service`，配置位于 `~/.config/Threadline/Resident`，程序位于 `~/.local/share/threadline`。不要求开启注销后的后台运行。

## 连接与维护

- 局域网入口默认 TCP 8787，首次配对请从电脑取出显示的公开 `Threadline-LAN.cer`，通过可信渠道核对 SHA-256 后在手机信任，再打开配对地址。不要传私钥。IP 变化会更换证书和配对范围。可在同一子网运行 `threadline -discover` 查看发现的局域网入口，始终核对证书。
- 站点文件支持 `DESK_HOST`、`THREADLINE_RELAY_KEY`、`THREADLINE_PREVIEW_DOMAIN`。切换站点或项目要先停止服务，保留原配置目录的私密备份，移走 `profile.json` 后重新安装并配对。普通覆盖升级复用原配置。
- 跨网模式通过已有 HTTPS 站点完成配对与加密协商，之后自动尝试 WebRTC。默认使用本站域名的 UDP 3478 查询公网地址。需要打洞时，在自托管 Linux 服务器解压相应 Linux 包并执行 `sudo sh ./stun.sh ./threadline-stun`。确认入站 UDP 3478 在云安全组和主机防火墙中放行。用另一网络执行 `./threadline-stun -check 你的站点域名:3478` 检查。服务只应答地址查询，不转发文件。停用方法为 `sudo systemctl disable --now threadline-stun`。
- Windows 和 Linux 包为预览版，未做系统发行签名。使用相应平台的 SHA-256 校验文件核验发布包。
