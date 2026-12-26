package org.threadline.mobile

import android.app.*
import android.content.*
import android.content.pm.ServiceInfo
import android.net.*
import android.os.*
import java.io.IOException
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit
import okhttp3.*
import okio.ByteString
import okio.ByteString.Companion.toByteString
import org.json.JSONObject

// A single outstanding encrypted request doubles as an idle heartbeat.
// Server batches are acknowledged only after dispatch and a local cursor commit.
class Monitor : Service() {
    private lateinit var profile: Profile
    private val prefs by lazy { profile.prefs }
    private val stations by lazy { Stations(this) }
    private fun active() = !stopped && stations.current == profile.slot
    private val nm by lazy { getSystemService(NotificationManager::class.java) }
    private val net by lazy { getSystemService(ConnectivityManager::class.java) }
    @Volatile private var stopped = false
    private val gate = ConnectionGate<Network>()
    private val main = Handler(Looper.getMainLooper())
    private val budget = AlertBudget()
    private val scheduled = mutableSetOf<String>()
    private val grouped = linkedMapOf<String, String>()

    private var pump: Thread? = null
    private var previous = ""
    private var delay = 1L
    private var interruption = 0L

    // Changes and UI updates run on main. Only the receiver owns the cursor.
    private val changed =
        object : ConnectivityManager.NetworkCallback() {
            override fun onLost(network: Network) {
                if (gate.lost(network)) status("等待网络恢复", "手机没有可用网络")
            }

            override fun onAvailable(network: Network) {
                val switching = gate.online()
                if (!gate.available(network)) return
                if (switching) status("正在切换网络", "手机切换了网络") else status("正在连接")
            }
        }

    override fun onBind(intent: Intent?) = null

    override fun onCreate() {
        super.onCreate()
        profile = Profile(this)
        val channels =
            listOf(
                NotificationChannel("connection", "常驻连接", NotificationManager.IMPORTANCE_LOW),
                NotificationChannel("requests", "审批与提问", NotificationManager.IMPORTANCE_HIGH),
                NotificationChannel("errors", "任务失败", NotificationManager.IMPORTANCE_HIGH),
                NotificationChannel("results", "本轮结束", NotificationManager.IMPORTANCE_DEFAULT),
                NotificationChannel("checks", "连接测试", NotificationManager.IMPORTANCE_HIGH),
                NotificationChannel("quota", "Codex 额度", NotificationManager.IMPORTANCE_DEFAULT),
            )
        nm.createNotificationChannels(channels)
    }

    private fun intentFor(
        thread: String = "",
        recent: Boolean = false,
        quota: Boolean = false,
    ): PendingIntent {
        val target =
            Intent(this, MainActivity::class.java).apply {
                action =
                    if (quota) "quota"
                    else if (recent) "recent" else if (thread.isEmpty()) "settings" else "thread"
                data =
                    Uri.Builder().scheme("threadline").authority("local").appendPath(thread).build()
                putExtra("thread", thread)
                putExtra("device", prefs.getString("device", ""))
            }
        return PendingIntent.getActivity(
            this,
            0,
            target,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )
    }

    private fun ongoing(state: String): Notification {
        val stop =
            PendingIntent.getService(
                this,
                0,
                Intent(this, Monitor::class.java).setAction("stop")
                    .setData(Uri.Builder().scheme("threadline").authority("stop").appendPath(profile.slot).build()),
                PendingIntent.FLAG_IMMUTABLE,
            )
        return Notification.Builder(this, "connection")
            .setSmallIcon(R.drawable.ic_notice)
            .setContentTitle("ThreadKite · $state")
            .setContentText("点按查看连接与通知设置")
            .setOnlyAlertOnce(true)
            .setOngoing(true)
            .setShowWhen(false)
            .setContentIntent(intentFor())
            .addAction(Notification.Action.Builder(null, "停止连接", stop).build())
            .build()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val stop = intent?.action == "stop" && intent.data?.lastPathSegment == profile.slot
        if (stop || !prefs.getBoolean("enabled", false)) {
            stopped = true
            gate.close()
            prefs
                .edit()
                .putBoolean("enabled", false)
                .remove("epoch")
                .remove("after")
                .remove("connection")
                .apply()
            stopSelf()
            return START_NOT_STICKY
        }
        if (pump != null) {
            val manual = intent?.action == "reconnect"
            val stale =
                previous.startsWith("已连接") &&
                    System.currentTimeMillis() - prefs.getLong("last", 0) !in 0L..30000L
            if ((manual || stale) && gate.reconnect()) {
                status("正在重新连接", if (manual) null else "心跳超时")
            }
            return START_STICKY
        }
        previous = "等待网络恢复"
        prefs.edit().putString("connection", previous).apply()
        try {
            if (Build.VERSION.SDK_INT >= 34)
                startForeground(
                    1,
                    ongoing(previous),
                    ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE,
                )
            else startForeground(1, ongoing(previous))
            net.registerDefaultNetworkCallback(changed, main)
        } catch (_: RuntimeException) {
            prefs
                .edit()
                .putBoolean("enabled", false)
                .putString("notice", "系统限制后台运行，请检查应用和电池设置")
                .apply()
            stopSelf()
            return START_NOT_STICKY
        }
        pump =
            Thread(
                    {
                        try {
                            monitor()
                        } catch (_: InterruptedException) {
                            // Service shutdown also interrupts offline and backoff waits.
                        }
                    },
                    "threadline-notices",
                )
                .also { it.start() }
        return START_STICKY
    }

    override fun onDestroy() {
        stopped = true
        gate.close()
        main.removeCallbacksAndMessages(null)
        pump?.interrupt()
        runCatching { net.unregisterNetworkCallback(changed) }
        prefs.edit().remove("connection").apply()
        stopForeground(STOP_FOREGROUND_REMOVE)
        super.onDestroy()
    }

    private fun status(value: String, reason: String? = null) {
        if (!active() || !prefs.getBoolean("enabled", false)) return
        if (
            value == previous &&
                (reason == null || prefs.getString("disconnectReason", null) == reason)
        )
            return
        previous = value
        val update = prefs.edit().putString("connection", value)
        if (reason != null) {
            if (interruption == 0L) {
                interruption = SystemClock.elapsedRealtime()
                update.putLong("disconnectedAt", System.currentTimeMillis()).remove("recoveryMs")
            }
            update.putString("disconnectReason", reason)
        } else if (value.startsWith("已连接") && interruption != 0L) {
            update.putLong("recoveryMs", SystemClock.elapsedRealtime() - interruption)
            interruption = 0L
        }
        update.apply()
        nm.notify(1, ongoing(value))
    }

    private fun report(ticket: Long, value: String, reason: String? = null) {
        main.post { if (gate.current(ticket)) status(value, reason) }
    }

    private fun summarize(channel: String, thread: String) {
        main.post {
            if (stopped) return@post
            grouped[thread] = channel
            if (grouped.size > Alerts.limit) grouped.remove(grouped.keys.first())
            if (stopped || !scheduled.add(channel)) return@post
            main.postDelayed(
                {
                    scheduled.remove(channel)
                    if (
                        active() &&
                            prefs.getBoolean("enabled", false) &&
                            prefs.getBoolean(channel, true) &&
                            grouped.containsValue(channel)
                    ) {
                        val title =
                            when (channel) {
                                "requests" -> "多条审批或提问"
                                "errors" -> "多项任务失败"
                                else -> "多项任务已结束"
                            }
                        val n =
                            Notification.Builder(this, channel)
                                .setSmallIcon(R.drawable.ic_notice)
                                .setVisibility(Notification.VISIBILITY_PRIVATE)
                                .setContentTitle(title)
                                .setContentText("点按查看最近提醒")
                                .setAutoCancel(true)
                                .setOnlyAlertOnce(true)
                                .setContentIntent(intentFor(recent = true))
                                .build()
                        nm.notify("summary:" + channel, 4, n)
                    }
                },
                900,
            )
        }
    }

    private fun quotaNotice(kind: String) {
        val title = quotaTitle(kind) ?: return
        if (
            stopped || !prefs.getBoolean("enabled", false) || prefs.getString("role", "") != "owner"
        )
            return
        val n =
            Notification.Builder(this, "quota")
                .setSmallIcon(R.drawable.ic_notice)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setContentTitle(title)
                .setContentText("点按查看剩余额度和重置时间")
                .setAutoCancel(true)
                .setContentIntent(intentFor(quota = true))
                .build()
        nm.notify(kind.trimEnd { it.isDigit() }, 6, n)
    }

    private fun dispatch(e: Alert) {
        val kind = e.kind
        val thread = e.thread
        val tag = "task:" + thread
        main.post {
            val group = grouped[thread] ?: return@post
            if (kind != "clear" || group == "requests") {
                grouped.remove(thread)
                if (!grouped.containsValue(group)) nm.cancel("summary:" + group, 4)
            }
        }
        if (kind == "clear") {
            nm.cancel(tag, 2)
            return
        }
        val channel = e.channel
        if (channel.isEmpty()) return
        val title = e.title
        nm.cancel(tag, if (channel == "requests") 3 else 2)
        if (!prefs.getBoolean(channel, true)) return
        val blocked =
            !nm.areNotificationsEnabled() ||
                nm.getNotificationChannel(channel)?.importance ==
                    NotificationManager.IMPORTANCE_NONE
        if (blocked) {
            prefs.edit().putString("notice", "系统已关闭该类通知").apply()
            return
        }
        if (!budget.allow(channel, SystemClock.elapsedRealtime())) {
            nm.cancel(tag, if (channel == "requests") 2 else 3)
            summarize(channel, thread)
            prefs.edit().putString("notice", "多条提醒已合并，可在最近提醒中查看").apply()
            return
        }
        val n =
            Notification.Builder(this, channel)
                .setSmallIcon(R.drawable.ic_notice)
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setContentTitle(title)
                .setContentText("点按返回对应会话")
                .setAutoCancel(true)
                .setContentIntent(intentFor(thread))
                .build()
        nm.notify(tag, if (channel == "requests") 2 else 3, n)
        prefs.edit().putString("notice", title + " · 已交给系统").apply()
    }

    private fun testResult(event: JSONObject) {
        val id = event.optString("testId", "")
        val pending = prefs.getString("probe", "")
        if (id.isNotEmpty() && id != pending) return
        val matched = id.isNotEmpty()
        val ms = SystemClock.elapsedRealtime() - prefs.getLong("probeStart", 0)
        val info = if (matched && ms in 0L..600000L) "手机收到回包 · ${ms} ms" else "手机收到测试提醒"
        fun report(value: String) {
            if (!stopped && prefs.getString("probe", "") == pending)
                prefs.edit().putString("probeResult", value).putBoolean("probeDone", true).apply()
        }
        if (
            !nm.areNotificationsEnabled() ||
                nm.getNotificationChannel("checks")?.importance ==
                    NotificationManager.IMPORTANCE_NONE
        ) {
            report("$info\n系统测试通知已关闭")
            return
        }
        val token = event.getLong("seq").toString() + "-" + SystemClock.elapsedRealtime()
        val n =
            Notification.Builder(this, "checks")
                .setSmallIcon(R.drawable.ic_notice)
                .setContentTitle("原生通知连接正常")
                .setContentText(info)
                .setAutoCancel(true)
                .setContentIntent(intentFor())
                .setExtras(Bundle().apply { putString("probe", token) })
                .build()
        nm.notify("check", 5, n)
        report("$info\n正在检查系统通知记录…")
        main.postDelayed(
            {
                val posted =
                    runCatching {
                            nm.activeNotifications.any {
                                it.id == 5 &&
                                    it.tag == "check" &&
                                    it.notification.extras.getString("probe") == token
                            }
                        }
                        .getOrNull()
                report(
                    info +
                        "\n" +
                        when (posted) {
                            true -> "系统已列出通知，请下拉确认"
                            false -> "系统未列出通知，可能已被清除"
                            null -> "无法查询系统通知记录"
                        }
                )
            },
            750,
        )
    }

    private fun cursor(immediate: Boolean) =
        JSONObject()
            .put("immediate", immediate)
            .put("epoch", prefs.getString("epoch", ""))
            .put("after", prefs.getLong("after", 0))
            .put("latest", true)

    private fun receive(ticket: Long, response: JSONObject, transport: String) {
        if (!gate.current(ticket) || !active() || !prefs.getBoolean("enabled", false)) return
        val b = response.getJSONObject("value")
        val events = b.getJSONArray("events")
        val latest = linkedMapOf<String, Alert>()
        for (i in 0 until events.length()) {
            val item = events.getJSONObject(i)
            val thread = item.getString("thread")
            // On replay, suppress stale requests already resolved on the Mac.
            val kind = item.getString("kind")
            if (kind.startsWith("quota")) {
                quotaNotice(kind)
                continue
            }
            if (kind == "test") {
                testResult(item)
                continue
            }
            if (kind != "clear" || latest[thread]?.kind !in listOf("done", "failed"))
                latest[thread] = Alert(thread, kind, item.getLong("at"))
        }
        if (latest.isNotEmpty()) {
            for (item in latest.values) if (active() && prefs.getBoolean("enabled", false))
                dispatch(item)
            if (!stopped)
                runCatching { profile.remember(latest.values.toList()) }
                    .onFailure { prefs.edit().putString("notice", "提醒记录保存失败，请查看会话").apply() }
        }
        if (stopped || !prefs.getBoolean("enabled", false)) return
        val update =
            prefs
                .edit()
                .putString("epoch", b.getString("epoch"))
                .putLong("after", b.getLong("after"))
                .putLong("last", System.currentTimeMillis())
        if (b.optBoolean("gap"))
            update
                .putString("notice", "电脑已重启或存在遗漏，请查看会话")
                .putLong("gapAt", System.currentTimeMillis())
        if (events.length() > 0) check(update.commit()) else update.apply()
        delay = 1
        report(ticket, transport)
    }

    private fun stream(link: Link, ticket: Long) {
        val frames = LinkedBlockingQueue<Any>(4)
        val ws =
            http.newWebSocket(
                Request.Builder()
                    .url(link.origin + "/api/native/" + link.id)
                    .header("Origin", link.origin)
                    .build(),
                object : WebSocketListener() {
                    override fun onOpen(ws: WebSocket, response: Response) {
                        frames.offer(true)
                    }

                    override fun onMessage(ws: WebSocket, bytes: ByteString) {
                        if (bytes.size > 524288 || !frames.offer(bytes)) ws.cancel()
                    }

                    override fun onClosing(ws: WebSocket, code: Int, reason: String) {
                        frames.offer(if (code == 4003) Denied() else IOException())
                    }

                    override fun onFailure(ws: WebSocket, t: Throwable, response: Response?) {
                        frames.offer(IOException())
                    }
                },
            )
        gate.track(ticket) {
            frames.offer(IOException())
            ws.cancel()
        }
        fun take(): Any {
            val v = frames.poll(19, TimeUnit.SECONDS) ?: throw IOException()
            if (v is IOException) throw v
            return v
        }
        try {
            check(take() == true)
            var first = true
            while (gate.current(ticket)) {
                val req = link.seal("native.wait", cursor(first))
                first = false
                check(ws.send(req.toByteString()))
                val reply = take() as ByteString
                receive(ticket, link.open(req, reply.toByteArray()), "已连接 · WebSocket")
            }
        } finally {
            ws.cancel()
            gate.track(ticket, null)
        }
    }

    private fun monitor() {
        val link = profile.read()
        if (link == null) {
            stopSelf()
            return
        }
        var lastTicket: Long? = null
        while (!stopped) {
            val ticket = gate.awaitNetwork() ?: return
            if (lastTicket != ticket) {
                delay = 1
                lastTicket = ticket
            }
            try {
                try {
                    stream(link, ticket)
                } catch (e: Denied) {
                    throw e
                } catch (e: InterruptedException) {
                    return
                } catch (e: Exception) {
                    if (!gate.current(ticket)) continue
                    main.post {
                        if (
                            gate.current(ticket) &&
                                !previous.endsWith("HTTPS") &&
                                !previous.startsWith("已断开")
                        )
                            status("正在尝试 HTTPS")
                    }
                    // Some self-hosted reverse proxies do not forward Upgrade.
                    for (i in 0 until 5) {
                        if (!gate.current(ticket)) break
                        receive(
                            ticket,
                            link.call("native.wait", cursor(i == 0)) { call ->
                                gate.track(ticket, call?.let { it::cancel })
                            },
                            "已连接 · HTTPS",
                        )
                    }
                }
            } catch (e: Denied) {
                if (!gate.current(ticket)) continue
                // Serialize global notification cleanup with foreground site switches.
                main.post {
                    if (!active()) return@post
                    profile.clearRecent()
                    nm.cancelAll()
                    prefs.edit().putBoolean("enabled", false)
                        .putString("notice", "配对无效或时间不准，请检查电脑授权")
                        .apply()
                    stopSelf()
                }
                return
            } catch (e: Exception) {
                if (!gate.current(ticket)) continue
                val reason =
                    when (e) {
                        is java.net.UnknownHostException -> "无法解析站点域名"
                        is javax.net.ssl.SSLException -> "HTTPS 安全连接失败"
                        is java.io.InterruptedIOException -> "等待站点响应超时"
                        is java.net.ConnectException -> "无法连接站点"
                        is SiteError -> "站点返回 HTTP ${e.code}"
                        else -> "连接中断或电脑暂不可用"
                    }
                report(ticket, "已断开 · 重试间隔 ${delay} 秒", reason)
                gate.backoff(ticket, delay)
                delay = (delay * 2).coerceAtMost(30)
            }
        }
    }
}
