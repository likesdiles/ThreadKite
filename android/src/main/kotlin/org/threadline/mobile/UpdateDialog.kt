package org.threadline.mobile

import android.app.AlertDialog
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.provider.Settings
import android.view.View
import android.widget.Button
import android.widget.LinearLayout
import android.widget.ScrollView

internal fun MainActivity.updates(site: Link) {
    val installed =
        packageManager.getPackageInfo(packageName, PackageManager.GET_SIGNING_CERTIFICATES)
    val signer =
        installed.signingInfo?.apkContentsSigners?.singleOrNull()?.let {
            java.security.MessageDigest.getInstance("SHA-256")
                .digest(it.toByteArray())
                .joinToString("") { b -> "%02x".format(b) }
        }
    val title = "Android " + installed.versionName
    val owner = prefs.getString("role", "") == "owner"
    val note = text(if (owner) "正在检查电脑随附的版本…" else "请联系机主获取相同签名的安装包。")
    val content =
        LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(22), dp(14), dp(22), dp(10))
            add(note)
            add(text("本机签名 SHA-256\n" + (signer ?: "未报告"), 12, muted), 12)
        }
    var active: UpdateDownload? = null
    val dialog =
        AlertDialog.Builder(this)
            .setTitle(title)
            .setView(ScrollView(this).apply { addView(content) })
            .setNegativeButton("关闭", null)
            .present { active?.pause() }
    if (!owner || !dialog.isShowing) return
    Thread {
            val health =
                runCatching { site.call("connection.health").getJSONObject("value") }.getOrNull()
            runOnUiThread {
                if (!dialog.isShowing || site !== link || isDestroyed || lock.locked)
                    return@runOnUiThread
                val apk = health?.optString("android").orEmpty()
                val matches = signer != null && signer == health?.optString("androidSigner")
                val changes = health?.optString("androidChanges").orEmpty().take(500)
                note.text =
                    when {
                        health == null -> "无法读取版本，请检查电脑连接。"
                        apk.isBlank() -> "电脑未提供可核对版本的正式 APK。"
                        !matches -> "随附 Android $apk。签名不同或无法确认，请保留原应用并核对安装来源。"
                        WorkspacePolicy.newer(apk, installed.versionName.orEmpty()) ->
                            "可升级至 $apk · 签名指纹一致\n$changes"
                        else -> "随附 Android $apk · 暂无更高版本\n$changes"
                    }
                if (matches && WorkspacePolicy.newer(apk, installed.versionName.orEmpty())) {
                    if (health.has("androidSHA256") && health.has("androidBytes")) {
                        var verified: Uri? = null
                        lateinit var install: Button
                        install =
                            button("下载并校验安装包", true) {
                                val uri = verified
                                if (uri == null) {
                                    active?.let {
                                        it.pause()
                                        return@button
                                    }
                                    val download = UpdateDownload()
                                    active = download
                                    install.text = "暂停下载"
                                    val screen = this
                                    Thread {
                                            val result = runCatching {
                                                UpdateProvider.download(
                                                    applicationContext,
                                                    site,
                                                    health,
                                                    download,
                                                ) { pct ->
                                                    runOnUiThread {
                                                        if (dialog.isShowing)
                                                            install.text = "暂停下载  $pct%"
                                                    }
                                                }
                                            }
                                            screen.runOnUiThread {
                                                if (
                                                    dialog.isShowing &&
                                                        site === link &&
                                                        !isDestroyed &&
                                                        !lock.locked
                                                ) {
                                                    active = null
                                                    verified = result.getOrNull()
                                                    val interrupted =
                                                        result.exceptionOrNull() is
                                                            java.io.IOException
                                                    install.isEnabled = true
                                                    install.text =
                                                        if (verified != null) "交给系统安装"
                                                        else if (interrupted) "继续下载" else "重新下载"
                                                    note.text =
                                                        if (verified != null)
                                                            "Android $apk 的文件摘要、签名、包名与版本已核对。请在系统界面确认覆盖安装。"
                                                        else if (download.paused) "已暂停，24 小时内可继续下载。"
                                                        else if (interrupted) "下载中断，请检查连接后继续。"
                                                        else "安装包校验失败，请核对版本及安装来源。"
                                                }
                                            }
                                        }
                                        .start()
                                } else if (!packageManager.canRequestPackageInstalls()) {
                                    runCatching {
                                            startActivity(
                                                Intent(
                                                    Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                                    Uri.parse("package:$packageName"),
                                                )
                                            )
                                        }
                                        .onFailure { say("请在系统设置中允许来自此应用的安装") }
                                } else {
                                    runCatching {
                                            startActivity(
                                                Intent(Intent.ACTION_VIEW)
                                                    .setDataAndType(
                                                        uri,
                                                        "application/vnd.android.package-archive",
                                                    )
                                                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
                                            )
                                        }
                                        .onFailure { say("未找到系统安装器，请从设备与通知下载") }
                                }
                            }
                        content.add(install, 14, 48)
                    }
                    content.add(
                        button("打开设备与通知下载") {
                            dialog.dismiss()
                            workspace(devices = true)
                        },
                        14,
                        48,
                    )
                }
                val releases = health?.optString("releases").orEmpty()
                if (
                    Regex("https://github\\.com/[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+/releases/latest")
                        .matches(releases)
                ) {
                    val result = text("", 15, ink)
                    result.visibility = View.GONE
                    content.add(result, 12)
                    lateinit var check: Button
                    check =
                        button("检查 GitHub 上的 Android 版本") {
                            if (!check.isEnabled) return@button
                            check.isEnabled = false
                            check.alpha = .6f
                            result.visibility = View.VISIBLE
                            result.text = "电脑正在检查最新正式版…"
                            Thread {
                                    val version =
                                        runCatching {
                                                site.call("release.android").getString("value")
                                            }
                                            .getOrNull()
                                    runOnUiThread {
                                        if (
                                            !dialog.isShowing ||
                                                site !== link ||
                                                isDestroyed ||
                                                lock.locked
                                        )
                                            return@runOnUiThread
                                        check.isEnabled = true
                                        check.alpha = 1f
                                        result.text =
                                            WorkspacePolicy.releaseMessage(
                                                version,
                                                installed.versionName.orEmpty(),
                                            )
                                    }
                                }
                                .start()
                        }
                    content.add(check, 10, 48)
                    content.add(
                        button("查看更新说明") {
                            runCatching {
                                    startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(releases)))
                                }
                                .onFailure { say("找不到浏览器") }
                        },
                        6,
                        44,
                    )
                }
            }
        }
        .start()
}
