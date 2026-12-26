# 参与 ThreadKite

先阅读 [README](README.md) 和 [安全说明](SECURITY.md)。以虚构项目复现问题。请勿提交本机日志、站点配置或真实对话。

1. 使用 go.mod 指定的 Go、Node 24 和兼容的 Codex CLI。执行 `npm --prefix web ci --ignore-scripts`，在 web 目录执行 `npx playwright install chromium webkit`，回到仓库根目录。
2. 运行 `make verify`。涉及 macOS、共享会话、中继或工作环境的改动分别运行 `make verify-mac-ui`、`make verify-native`、`make verify-relay`、`make verify-workers`。后两项需要 Docker。
3. 参考 [Android](docs/android.md) 运行 `make test-android android`。在全新模拟器运行 `scripts/android.sh qa` 后设置 ANDROID_SERIAL，再执行 `python3 scripts/android-smoke.py`。它只接受未安装 ThreadKite 的模拟器，会写入测试下载文件和测试配对。
4. 逐个复核新增文件。同步更新 scripts/release-files.txt，暂存后执行 `node scripts/test-release.mjs` 和 `git diff --cached --check`。文件清单必须与 Git 索引一致。构建产物仅保存在 .local 下。

提交时说明用户影响、复现步骤、已验证的平台和回滚方式。更改签名、工作流、安全边界和依赖版本请单独说明原因。

[English guide](CONTRIBUTING.en.md)

在独立 Android 16 英文模拟器中设置 ANDROID_SERIAL。运行 `THREADKITE_SOAK_HOURS=24 python3 scripts/android-smoke.py` 可做长时间测试，最长 72 小时。测试轮询新通知、记录内存和崩溃状态，定期重建测试端口转发。保持电脑唤醒，不要连接用户设备。此测试无法替代厂商设备锁屏和耗电实测。
