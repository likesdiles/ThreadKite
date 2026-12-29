# ThreadKite 私有站点管理

适合你提供中继、朋友使用自己电脑的场景。每人一份站点配置，一个随机子域名和独立的中继密钥。管理台只展示昵称、站点、创建时间和中继状态。朋友使用自己的 Codex 和项目，在自己的电脑上配对手机。无需公共信道、注册或邀请码。

## 一次性部署

以下用 `pool.example.org` 举例。请替换成你控制的独立域名。保持原私人域名及其反向代理不变。

1. 将 `*.pool.example.org` 的 DNS 指向服务器，为它准备通配符 HTTPS 证书。请确认现有代理能单独为这个域名提供服务。`*.example.org` 证书不能覆盖第二层的用户域名。无需给每位朋友单独改 DNS。
2. 将 `threadkite-sites-linux.tar.gz` 传至有 systemd 的 Linux x86_64 或 arm64 服务器并核验校验和。源码构建可在仓库完成 Web 构建后运行 `sh scripts/sites-archive.sh`，包在 `.local/packages/`。
3. 确认服务器上的 9081 和 18080 空闲，解压后安装。先查看服务定义，再执行安装。

```sh
tar -xzf threadkite-sites-linux.tar.gz
cd threadkite-sites
sh install-sites.sh pool.example.org --print-unit
sudo sh install-sites.sh pool.example.org
sudo systemctl status threadkite-sites --no-pager
```

脚本创建专用系统账号、独立服务和私有目录，检测到同名服务、账号或目录时退出。脚本不更改 DNS、证书、反向代理、防火墙或原有中继。不要对已有安装重复执行。

## 使用多域名证书时限制域名分配

通配符证书可跳过本节。使用 HTTP 验证的多域名证书时，预先签发一组随机域名，按行写入只允许管理员修改的 `/etc/threadkite-sites/hosts`。每行格式为 `u-` 加 24 位小写十六进制字符、英文句点和基础域名。文件内不放用户信息或凭据。证书覆盖的域名是公开信息。

在 `/etc/systemd/system/threadkite-sites.service.d/hosts.conf` 写入下面两行，执行 `sudo systemctl daemon-reload` 和 `sudo systemctl restart threadkite-sites`。重启会短暂断开中继。不在管理页面中填写证书。

```ini
[Service]
Environment=THREADLINE_SITE_HOSTS=/etc/threadkite-sites/hosts
```

后台显示已分配数量和上限。已停用站点保留域名。名额用完后会拒绝创建。扩容时先让证书和代理覆盖新增域名，再追加到清单并重启服务，保留已签发的所有站点。如果清单无效或缺少已分配域名，服务会拒绝启动。

## 只代理朋友站点

两个端口都绑定在服务器的 127.0.0.1。管理端口 9081 只供 SSH 隧道访问，不要通过公网代理。只将朋友域名的 HTTPS 流量转到 18080，保留 Host 和 WebSocket 升级头，禁用缓存。不要记录请求头、凭据或正文。示例适用于反向代理与服务共享宿主机网络的情况。

如果现有代理在 Docker 桥接网络中，容器的 127.0.0.1 指向容器自身。请先为代理安排到宿主机数据端口的专用转发，或在独立 IP 的宿主机代理上接入。不要覆盖现有 Compose、抢占现有 443 或把 9081 映射到公网。

**使用宿主机 Caddy**，在已有配置中单独增加站点块，替换证书路径，校验配置后再重载。

```caddy
*.pool.example.org {
    tls /etc/ssl/pool/fullchain.pem /etc/ssl/pool/privkey.pem
    reverse_proxy 127.0.0.1:18080
}
```

**使用宿主机 Nginx**，将下列内容作为独立的 server 块，替换证书路径，先执行 `sudo nginx -t`。只在校验通过后重载。

```nginx
server {
    listen 443 ssl;
    server_name *.pool.example.org;
    ssl_certificate /etc/ssl/pool/fullchain.pem;
    ssl_certificate_key /etc/ssl/pool/privkey.pem;
    access_log off;
    client_max_body_size 3m;
    location / {
        proxy_pass http://127.0.0.1:18080;
        proxy_http_version 1.1;
        proxy_set_header Host $http_host;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        proxy_read_timeout 300s;
        proxy_buffering off;
        proxy_cache off;
    }
}
```

## 从自己电脑登录

在服务器终端用 `sudo cat /var/lib/threadkite-sites/admin.key` 读取管理密钥。不要放进网址、聊天、环境变量或发给朋友。随后在自己的电脑终端运行下列命令，将最后的登录名和主机替换成自己的 SSH 地址。

```sh
ssh -o ExitOnForwardFailure=yes -N -L 127.0.0.1:9081:127.0.0.1:9081 user@server
```

保持这个终端开启，在电脑浏览器访问 `http://127.0.0.1:9081/`，输入管理密钥。管理页刷新后需要重新登录。若电脑本地端口冲突，只改命令的第一个 9081 和浏览器地址即可。管理完成后退出页面，按 Ctrl+C 关闭隧道，朋友的中继仍在运行。

## 添加一位朋友

1. 点「添加用户」，输入昵称，点「创建站点」并下载 `.threadline`。关闭下载窗口后无法再次提取原密钥。通过可信渠道只发给对应的朋友，不要发送管理密钥、私人站点文件或自己的配对码。
2. 朋友安装本次配套的 Mac 或 Windows 客户端，确认本机 Codex 能正常使用。选择需要共享的项目，打开「连接与网络」，点击「导入站点」。选择收到的文件，核对显示的域名，保存并启用手机入口，无需填写域名、密钥或网页预览域名。
3. 朋友用手机扫描自己电脑产生的配对二维码，在手机上核对域名与项目。确认导入成功后妥善清理下载和传输副本。每个站点同一时间只允许一台电脑连接，另一台电脑应新建站点。
4. 后台在线表示该电脑已连接中继。首次部署建议让手机切换至蜂窝网络完成配对，再检查停用、重新启用和其他站点。若站点离线，检查服务器状态、DNS、证书、Host 和 WebSocket 转发。

## 停用、恢复、重签和删除

- **停用**会立即断开这台电脑的中继并拒绝新连接。重启服务器后仍保持停用。**重新启用**后电脑可用原文件重连。
- **删除**仅对已停用用户显示。核对昵称和域名后点「确认删除」。删除后无法恢复，原配置永久失效，朋友电脑上的项目和会话不受影响。可用原昵称重新创建，系统会分配新地址和新密钥。使用固定域名清单时，服务器只保留已删除地址的摘要，防止新用户接管旧浏览器保存过配对和草稿的地址。请以「可新建」计数为准，清单耗尽前需增加证书覆盖的域名。
- **重签配置**会断开中继并永久作废旧文件，保留原域名。请把新文件交给本人重新导入。怀疑文件泄露时，先停用再重签，交付新文件后才重新启用。重签不会自动恢复已停用站点。
- 管理范围限于本站中继。已建立的设备直连、局域网连接和电脑本地的手机授权需由朋友在「设备管理」中单独撤销。手机遗失时应撤销该设备。此模式不分配独立的网页预览域名。
- 同一管理目录只运行一个进程。当前最多 256 个站点，含已停用记录。昵称和站点元数据、密钥摘要保存在 `sites.json`。私密备份 `/var/lib/threadkite-sites/` 并保留权限，目录 0700、文件 0600。恢复旧备份可能恢复旧密钥或旧启用状态，请先隔离入口并核对记录。
- 服务配置在 `/etc/systemd/system/threadkite-sites.service`。使用 `sudo journalctl -u threadkite-sites` 排查启动故障。要整体下线，移除新增的站点代理并执行 `sudo systemctl disable --now threadkite-sites`，保留数据目录。
