# 参与 ThreadKite

先阅读 [README](README.md) 和 [安全说明](SECURITY.md)。以虚构项目复现问题。请勿提交本机日志、站点配置或真实对话。

1. 使用 go.mod 指定的 Go、Node 24 和兼容的 Codex CLI。执行 `npm --prefix web ci --ignore-scripts`，在 web 目录执行 `npx playwright install chromium webkit`，回到仓库根目录。
2. 运行 `make verify`。涉及 macOS、共享会话、中继或工作环境的改动分别运行 `make verify-mac-ui`、`make verify-native`、`make verify-relay`、`make verify-workers`。后两项需要 Docker。
3. 参考 [Android](docs/android.md) 运行 `make test-android android`。在全新模拟器运行 `scripts/android.sh qa` 后设置 ANDROID_SERIAL，再执行 `python3 scripts/android-smoke.py`。它只接受未安装 ThreadKite 的模拟器，会写入测试下载文件和测试配对。
4. 逐个复核新增文件。同步更新 scripts/release-files.txt，暂存后执行 `node scripts/test-release.mjs` 和 `git diff --cached --check`。文件清单必须与 Git 索引一致。构建产物仅保存在 .local 下。

提交时说明用户影响、复现步骤、已验证的平台和回滚方式。更改签名、工作流、安全边界和依赖版本请单独说明原因。

[English guide](CONTRIBUTING.en.md)

在独立 Android 16 英文模拟器中设置 ANDROID_SERIAL。运行 `THREADKITE_SOAK_HOURS=24 python3 scripts/android-smoke.py` 可做长时间测试，最长 72 小时。测试轮询新通知、记录内存和崩溃状态，定期关闭模拟器的 Wi-Fi 和数据网络，核对游标停止、代理拒绝与恢复补收。每天独立运行两小时模拟器测试，手动工作流可选择 1 至 4 小时。保持电脑唤醒，不要连接用户设备。此测试无法替代厂商设备锁屏和耗电实测。

## 维护正式版本

- 获取最新标签，执行 `node scripts/previous-release.mjs` 读取上一正式版的 APK 摘要和版本，审核变更。仅桌面升级保留原安卓清单、源码、证书、许可和构建脚本，工作流复用经过哈希和签名核对的原包。变更安卓时必须同时提高版本名和版本码。
- 合并前在分支或拉取请求运行检查。主分支成功后，从同一提交创建版本标签。正式签名只用于受限发布环境。手动运行和普通分支仅演练，定时任务只做耐久测试。发布页面包含 CycloneDX 依赖清单。用 `gh attestation verify 文件名 --repo likesdiles/ThreadKite` 核对来源。发布失败时先核对草稿和最新版本，公开文件不可替换。
- Mac 可在有证书的构建机设置 THREADKITE_DEVELOPER_ID 和 THREADKITE_NOTARY_PROFILE（钥匙串中的公证配置）。Windows 可在打包机安装 osslsigncode 并指定 THREADKITE_WIN_CERT、THREADKITE_WIN_KEY、THREADKITE_WIN_TIMESTAMP。不要提交密钥。未配置时 Mac 默认使用临时签名，Windows 不签名。Mac 自用构建可另行配置[本机固定签名](docs/deploy.md#mac-本机固定签名)，发布流程不会使用个人证书。
- 实体机测试请固定亮度、网络、负载、锁屏和时长，分别比较关闭、单站点、多站点、HTTPS 回退和长期离线。每组记录系统电量、进程内存、流量、事件数、重复与缺失、发送至手机接收和提交系统的延迟中位数及 P95。用户观察时间与系统提交时间分开记录。
