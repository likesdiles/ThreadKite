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
import org.json.JSONArray
import org.json.JSONObject

// A single outstanding encrypted request doubles as an idle heartbeat.
// Server batches are acknowledged only after dispatch and a local cursor commit.
class Monitor : Service() {
    private val stations by lazy { Stations(this) }
    private val reminders by lazy { ReminderChannels(this) }
    private val nm by lazy { getSystemService(NotificationManager::class.java) }
    private val net by lazy { getSystemService(ConnectivityManager::class.java) }
    private val workers = linkedMapOf<String, Receiver>()
    private val budget = AlertBudget()
    private var currentNetwork: Network? = null
    private var observing = false
    private var widgetCheck = 0L
    private var widgetPresent = false

    @Synchronized
    private fun widget(): Boolean {
        val now = SystemClock.elapsedRealtime()
        if (now >= widgetCheck) {
            widgetPresent = StatusWidget.installed(this)
            widgetCheck = now + 60000
        }
        return widgetPresent
    }

    private val changed =
        object : ConnectivityManager.NetworkCallback() {
            override fun onLost(network: Network) {
                if (currentNetwork == network) currentNetwork = null
                workers.values.forEach { it.lost(network) }
            }

            override fun onAvailable(network: Network) {
                currentNetwork = network
                workers.values.forEach { it.available(network) }
            }
        }

    override fun onBind(intent: Intent?) = null

    override fun onCreate() {
        super.onCreate()
        reminders.register()
    }

    private fun ongoing(): Notification {
        val stop =
            PendingIntent.getService(
                this,
                0,
                Intent(this, Monitor::class.java).setAction("stopAll"),
                PendingIntent.FLAG_IMMUTABLE,
            )
        val settings =
            PendingIntent.getActivity(
                this,
                0,
                Intent(this, MainActivity::class.java).setAction("settings"),
                PendingIntent.FLAG_IMMUTABLE,
            )
        val connected = workers.values.count { it.connected() }
        val label =
            if (workers.size == 1) workers.values.first().state()
            else "已连接 $connected / ${workers.size} 台电脑"
        return Notification.Builder(this, "connection")
            .setSmallIcon(R.drawable.ic_notice)
            .setContentTitle("ThreadKite · $label")
            .setContentText("点按查看连接与通知设置")
            .setOnlyAlertOnce(true)
            .setOngoing(true)
            .setShowWhen(false)
            .setContentIntent(settings)
            .addAction(Notification.Action.Builder(null, "全部停止", stop).build())
            .build()
    }

    private fun reconcile() {
        StatusWidget.refresh(this)
        val enabled = stations.enabled()
        for (slot in workers.keys.toList()) if (slot !in enabled) workers.remove(slot)?.close()
        for (slot in enabled) workers.getOrPut(slot) { Receiver(Profile(this, slot)) }
        if (workers.isEmpty()) {
            stopSelf()
            return
        }
        try {
            if (Build.VERSION.SDK_INT >= 34)
                startForeground(1, ongoing(), ServiceInfo.FOREGROUND_SERVICE_TYPE_SPECIAL_USE)
            else startForeground(1, ongoing())
            if (!observing) {
                net.registerDefaultNetworkCallback(changed, Handler(Looper.getMainLooper()))
                observing = true
            }
            workers.values.forEach { it.start() }
        } catch (_: RuntimeException) {
            for (slot in enabled) Profile(this, slot)
                .prefs
                .edit()
                .putString("notice", "系统限制后台运行，请检查应用和电池设置")
                .apply()
            stopSelf()
        }
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == "stopAll") {
            for (slot in stations.enabled()) {
                val profile = Profile(this, slot)
                profile.stopNotices()
            }
        }
        reconcile()
        if (intent?.action == "reconnect") workers[stations.current]?.reconnect()
        if (intent?.action == "snooze") {
            val slot = intent.getStringExtra("slot") ?: ""
            workers[slot]?.snooze(
                intent.getStringExtra("thread") ?: "",
                intent.getLongExtra("at", 0),
            )
        }
        return if (workers.isEmpty()) START_NOT_STICKY else START_STICKY
    }

    override fun onDestroy() {
        if (observing) runCatching { net.unregisterNetworkCallback(changed) }
        workers.values.forEach { it.close() }
        workers.clear()
        stopForeground(STOP_FOREGROUND_REMOVE)
        super.onDestroy()
    }

    private inner class Receiver(private val profile: Profile) {
        private val prefs = profile.prefs
        @Volatile private var stopped = false

        private fun active() =
            !stopped && prefs.getBoolean("enabled", false) && profile.slot in stations.saved()

        private val streamClient = http.newBuilder().pingInterval(0, TimeUnit.SECONDS).build()
        private val gate = ConnectionGate<Network>()
        private val main = Handler(Looper.getMainLooper())

        private val scheduled = mutableSetOf<String>()
        private val grouped = linkedMapOf<String, String>()

        @Volatile private var pump: Thread? = null
        private var previous = ""
        private var delay = 1L
        private var interruption = 0L

        private val stats = ConnectionHealth.start(prefs)
        private var failureCount = 0
        private var failedProbes = 0
        private var probeAt = 0L
        private var lastCheckpoint = 0L
        private var awaitingRecovery = false
        private var firstBatch = true
        private val mode
            get() = prefs.getInt("deliveryMode", 0)

        private val power by lazy { getSystemService(PowerManager::class.java) }

        fun lost(network: Network) {
            if (gate.lost(network)) status("等待网络恢复", "手机没有可用网络")
        }

        fun available(network: Network) {
            val switching = gate.online()
            if (!gate.available(network)) return
            if (switching) status("正在切换网络", "手机切换了网络") else status("正在连接")
        }

        private fun intentFor(
            thread: String = "",
            recent: Boolean = false,
            quota: Boolean = false,
        ): PendingIntent {
            val target =
                Intent(this@Monitor, MainActivity::class.java).apply {
                    action =
                        if (quota) "quota"
                        else if (recent) "recent"
                        else if (thread.isEmpty()) "settings" else "thread"
                    data =
                        Uri.Builder()
                            .scheme("threadline")
                            .authority("local")
                            .appendPath(profile.slot)
                            .appendPath(thread)
                            .build()
                    putExtra("thread", thread)
                    putExtra("slot", profile.slot)
                    putExtra("device", prefs.getString("device", ""))
                }
            return PendingIntent.getActivity(
                this@Monitor,
                0,
                target,
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
            )
        }

        fun state() = previous.ifEmpty { "正在连接" }

        fun connected() = previous.startsWith("已连接")

        fun reconnect() {
            if (gate.reconnect()) status("正在重新连接")
        }

        fun start() {
            if (pump != null) {
                if (connected() && !ConnectionHealth.fresh(prefs)) reconnect()
                return
            }
            previous = "等待网络恢复"
            prefs.edit().putString("connection", previous).apply()
            currentNetwork?.let { available(it) }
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
        }

        fun close() {
            stopped = true
            gate.close()
            main.removeCallbacksAndMessages(null)
            pump?.interrupt()
            ConnectionHealth.stop(prefs)
            prefs.edit().remove("connection").apply()
        }

        private fun status(value: String, reason: String? = null) {
            if (!active() || !prefs.getBoolean("enabled", false)) return
            if (
                value == previous &&
                    (reason == null || prefs.getString("disconnectReason", null) == reason)
            )
                return
            previous = value
            stats.transition(connected())
            val update = prefs.edit().putString("connection", value)
            if (reason != null) {
                if (interruption == 0L) {
                    interruption = SystemClock.elapsedRealtime()
                    update
                        .putLong("disconnectedAt", System.currentTimeMillis())
                        .remove("recoveryMs")
                }
                update.putString("disconnectReason", reason)
            } else if (value.startsWith("已连接") && interruption != 0L) {
                update.putLong("recoveryMs", SystemClock.elapsedRealtime() - interruption)
                interruption = 0L
            }
            update.apply()
            if (reason != null) profile.record(reason)
            StatusWidget.refresh(this@Monitor)
            nm.notify(1, ongoing())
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
                                !quiet() &&
                                !blocked(channel) &&
                                grouped.containsValue(channel)
                        ) {
                            val title =
                                when (channel) {
                                    "requests" -> "多条审批或提问"
                                    "errors" -> "多项任务失败"
                                    else -> "多项任务已结束"
                                }
                            val n =
                                Notification.Builder(this@Monitor, reminders.id(channel))
                                    .setSmallIcon(R.drawable.ic_notice)
                                    .setVisibility(Notification.VISIBILITY_PRIVATE)
                                    .setContentTitle(title)
                                    .setContentText("点按查看最近提醒")
                                    .setAutoCancel(true)
                                    .setOnlyAlertOnce(true)
                                    .setContentIntent(intentFor(recent = true))
                                    .build()
                            nm.notify(profile.tag("summary:" + channel), 4, n)
                        }
                    },
                    900,
                )
            }
        }

        private fun quotaNotice(kind: String) {
            val title = quotaTitle(kind) ?: return
            if (!prefs.getBoolean("quota", true) || quiet() || blocked("quota")) {
                profile.record("额度提醒已静默或关闭")
                return
            }
            if (
                stopped ||
                    !prefs.getBoolean("enabled", false) ||
                    prefs.getString("role", "") != "owner"
            )
                return
            val n =
                Notification.Builder(this@Monitor, reminders.id("quota"))
                    .setSmallIcon(R.drawable.ic_notice)
                    .setVisibility(Notification.VISIBILITY_PRIVATE)
                    .setContentTitle(title)
                    .setContentText("点按查看剩余额度和重置时间")
                    .setAutoCancel(true)
                    .setContentIntent(intentFor(quota = true))
                    .build()
            nm.notify(profile.tag(kind.trimEnd { it.isDigit() }), 6, n)
            profile.record("额度提醒 · 已提交系统")
        }

        private fun quiet() =
            ReminderSchedule.quiet(
                java.util.Calendar.getInstance().get(java.util.Calendar.HOUR_OF_DAY),
                prefs.getInt("quietStart", -1),
                prefs.getInt("quietEnd", -1),
            )

        private fun blocked(key: String) =
            !nm.areNotificationsEnabled() ||
                reminders.current(key)?.importance == NotificationManager.IMPORTANCE_NONE

        fun snooze(thread: String, at: Long) {
            if (!active()) return
            profile.changeAlert(thread, at) { e ->
                if (e.channel != "requests") e
                else {
                    nm.cancel(profile.tag("task:" + thread), 2)
                    profile.record("已推迟 5 分钟")
                    e.copy(due = System.currentTimeMillis() + 300000, receipt = "5 分钟后提醒")
                }
            }
        }

        private fun post(e: Alert): Alert {
            val outcome = runCatching { dispatch(e) }.getOrDefault("通知提交失败")
            profile.record(e.title + " · " + outcome)
            val current = e.copy(receipt = outcome)
            if (e.channel != "requests" || !prefs.getBoolean("requests", true))
                return current.copy(due = 0)
            return ReminderSchedule.next(
                current,
                System.currentTimeMillis(),
                prefs.getInt("interval", 5),
                prefs.getInt("repeats", 0),
            )
        }

        private fun repeatDue() {
            val now = System.currentTimeMillis()
            if (prefs.getLong("nextReminder", 0) !in 1L..now) return
            for (e in profile.recent()) if (
                active() && e.channel == "requests" && e.due in 1L..now
            ) {
                profile.changeAlert(e.thread, e.at) { current ->
                    if (current.due !in 1L..now) current
                    else post(current.copy(repeats = current.repeats + 1))
                }
            }
        }

        private fun dispatch(e: Alert): String {
            val kind = e.kind
            val thread = e.thread
            val tag = profile.tag("task:" + thread)
            main.post {
                val group = grouped[thread] ?: return@post
                if (kind != "clear" || group == "requests") {
                    grouped.remove(thread)
                    if (!grouped.containsValue(group)) nm.cancel(profile.tag("summary:" + group), 4)
                }
            }
            if (kind == "clear") {
                nm.cancel(tag, 2)
                return "已处理"
            }
            val channel = e.channel
            if (channel.isEmpty()) return "未知类型"
            val title = e.title
            if (kind != "finished") nm.cancel(tag, if (channel == "requests") 3 else 2)
            if (!prefs.getBoolean(channel, true)) return "应用内已关闭"
            if (blocked(channel)) {
                prefs.edit().putString("notice", "系统已关闭该类通知").apply()
                return "系统已关闭"
            }
            if (quiet()) return "免打扰时段，仅记录"
            if (!budget.allow(channel, SystemClock.elapsedRealtime())) {
                nm.cancel(tag, if (channel == "requests") 2 else 3)
                summarize(channel, thread)
                prefs.edit().putString("notice", "多条提醒已合并，可在最近提醒中查看").apply()
                return "已合并"
            }
            val open = intentFor(thread)
            val builder =
                Notification.Builder(this@Monitor, reminders.id(channel))
                    .setSmallIcon(R.drawable.ic_notice)
                    .setVisibility(Notification.VISIBILITY_PRIVATE)
                    .setContentTitle(title)
                    .setContentText("点按返回对应会话")
                    .setAutoCancel(true)
                    .setContentIntent(open)
                    .addAction(Notification.Action.Builder(null, "查看会话", open).build())
            if (stations.enabled().size > 1)
                builder.setSubText("电脑 " + prefs.getString("device", "").orEmpty().takeLast(4))
            if (kind == "agApproval") builder.setTimeoutAfter(50000L)
            else if (channel == "requests") {
                val snooze =
                    Intent(this@Monitor, Monitor::class.java).apply {
                        action = "snooze"
                        data =
                            Uri.Builder()
                                .scheme("threadline")
                                .authority("later")
                                .appendPath(profile.slot)
                                .appendPath(thread)
                                .appendPath(e.at.toString())
                                .build()
                        putExtra("slot", profile.slot)
                        putExtra("thread", thread)
                        putExtra("at", e.at)
                    }
                builder.addAction(
                    Notification.Action.Builder(
                            null,
                            "5 分钟后提醒",
                            PendingIntent.getService(
                                this@Monitor,
                                0,
                                snooze,
                                PendingIntent.FLAG_IMMUTABLE,
                            ),
                        )
                        .build()
                )
            }
            if (!active()) return "已停止"
            val n = builder.build()
            nm.notify(tag, if (channel == "requests") 2 else 3, n)
            prefs.edit().putString("notice", title + " · 已交给系统").apply()
            return "已提交系统"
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
                    prefs
                        .edit()
                        .putString("probeResult", value)
                        .putBoolean("probeDone", true)
                        .apply()
            }
            if (
                !nm.areNotificationsEnabled() ||
                    reminders.current("checks")?.importance == NotificationManager.IMPORTANCE_NONE
            ) {
                report("$info\n系统测试通知已关闭")
                return
            }
            val token = event.getLong("seq").toString() + "-" + SystemClock.elapsedRealtime()
            val n =
                Notification.Builder(this@Monitor, reminders.id("checks"))
                    .setSmallIcon(R.drawable.ic_notice)
                    .setContentTitle("原生通知连接正常")
                    .setContentText(info)
                    .setAutoCancel(true)
                    .setContentIntent(intentFor())
                    .setExtras(Bundle().apply { putString("probe", token) })
                    .build()
            nm.notify(profile.tag("check"), 5, n)
            report("$info\n正在检查系统通知记录…")
            main.postDelayed(
                {
                    val posted =
                        runCatching {
                                nm.activeNotifications.any {
                                    it.id == 5 &&
                                        it.tag == profile.tag("check") &&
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
                .put("counts", widget())
                .put("separate", true)
                .put("antigravity", true)
                .put("review", JSONArray(prefs.getString("review", "[]") ?: "[]"))
                .put("receipts", JSONArray(prefs.getString("receipts", "[]") ?: "[]"))
                .put(
                    "receiving",
                    prefs.getBoolean("requests", true) && !quiet() && !blocked("requests"),
                )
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
                    latest[if (kind == "finished") "finished:" + thread else thread] =
                        Alert(thread, kind, item.getLong("at"), seq = item.getLong("seq"))
            }
            val outcomes = JSONArray()
            if (latest.isNotEmpty()) {
                val receipts = latest.values.map { if (active()) post(it) else it }
                for (e in receipts) if (e.channel == "requests")
                    outcomes.put(
                        JSONObject()
                            .put("seq", e.seq)
                            .put("state", DeliveryPolicy.receipt(e.receipt))
                    )
                if (active())
                    runCatching {
                            profile.remember(receipts)
                            StatusWidget.refresh(this@Monitor)
                        }
                        .onFailure { prefs.edit().putString("notice", "提醒记录保存失败，请查看会话").apply() }
            }
            if (stopped || !prefs.getBoolean("enabled", false)) return
            if (b.optBoolean("gap")) {
                // No proof that all resolutions reached this phone. Stop old timers
                // but leave the inbox intact for manual reconciliation.
                for (entry in profile.recent()) if (entry.due > 0 && entry.thread !in latest) {
                    profile.changeAlert(entry.thread, entry.at) {
                        it.copy(due = 0, receipt = "接收有缺口，请查看会话")
                    }
                }
            } else if (events.length() < 64) repeatDue()
            if (b.optBoolean("gap")) profile.record("检测到接收缺口")
            val now = SystemClock.elapsedRealtime()
            val review = b.optJSONArray("review")?.toString() ?: "[]"
            val record =
                firstBatch ||
                    events.length() > 0 ||
                    b.optBoolean("gap") ||
                    b.getLong("after") != prefs.getLong("after", 0) ||
                    b.getString("epoch") != prefs.getString("epoch", "") ||
                    review != prefs.getString("review", "[]") ||
                    prefs.contains("receipts")
            stats.batch(
                b.optBoolean("gap"),
                events.length(),
                awaitingRecovery,
                latest.values.maxOfOrNull { it.at } ?: 0L,
            )
            awaitingRecovery = false
            firstBatch = false
            val update =
                prefs
                    .edit()
                    .putString("review", review)
                    .putString("epoch", b.getString("epoch"))
                    .putLong("after", b.getLong("after"))
                    .putLong("last", System.currentTimeMillis())
            if (b.optBoolean("gap"))
                update
                    .putString("notice", "电脑已重启或存在遗漏，请查看会话")
                    .putLong("gapAt", System.currentTimeMillis())
            if (outcomes.length() > 0) update.putString("receipts", outcomes.toString())
            else update.remove("receipts")
            val widget = widget()
            val running = b.optInt("running", 0)
            val pending = b.optInt("pending", 0)
            val changedCounts =
                running != prefs.getInt("running", -1) || pending != prefs.getInt("pending", -1)
            if (widget) update.putInt("running", running).putInt("pending", pending)
            if (record || widget && changedCounts || now - lastCheckpoint >= 300000) {
                if (record) check(update.commit()) else update.apply()
                lastCheckpoint = now
            }
            failureCount = 0
            if (widget && changedCounts) StatusWidget.refresh(this@Monitor)
            delay = 1
            report(ticket, transport)
        }

        private fun stream(link: Link, ticket: Long) {
            val frames = LinkedBlockingQueue<Any>(4)
            val ws =
                streamClient.newWebSocket(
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
                            // Old servers also use 4003 for transient denials. Confirm
                            // revocation with a read-only HTTPS wait before stopping.
                            frames.offer(IOException())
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
            fun take(seconds: Long = 14): Any {
                val v = frames.poll(seconds, TimeUnit.SECONDS) ?: throw IOException()
                if (v is IOException) throw v
                return v
            }
            try {
                check(take() == true)
                var first = true
                while (gate.current(ticket)) {
                    val busy =
                        prefs.getLong("nextReminder", 0) > 0 ||
                            prefs.getInt("running", 0) > 0 ||
                            prefs.getInt("pending", 0) > 0
                    val seconds =
                        DeliveryPolicy.heartbeat(
                            mode,
                            power.isInteractive,
                            power.isPowerSaveMode,
                            busy,
                        )
                    stats.seconds = seconds
                    val req =
                        link.seal(
                            "native.wait",
                            cursor(first).put("idle", true).put("seconds", seconds),
                        )
                    val began = if (first) SystemClock.elapsedRealtime() else 0L
                    first = false
                    check(ws.send(req.toByteString()))
                    val reply = take(seconds + 10L) as ByteString
                    val opened = link.open(req, reply.toByteArray())
                    if (began != 0L && active())
                        prefs
                            .edit()
                            .putLong("latency", SystemClock.elapsedRealtime() - began)
                            .apply()
                    if (began == 0L) failedProbes = 0
                    receive(ticket, opened, "已连接 · WebSocket")
                }
            } finally {
                ws.cancel()
                gate.track(ticket, null)
            }
        }

        private fun monitor() {
            val link = profile.read()
            if (link == null) {
                main.post { if (active()) status("无法读取本机配对，请重新配对") }
                pump = null
                return
            }
            var lastTicket: Long? = null
            while (!stopped) {
                val ticket = gate.awaitNetwork() ?: return
                if (lastTicket != ticket) {
                    delay = 1
                    failureCount = 0
                    failedProbes = 0
                    probeAt = 0
                    if (lastTicket != null) awaitingRecovery = true
                    lastTicket = ticket
                }
                try {
                    try {
                        if (SystemClock.elapsedRealtime() >= probeAt) stream(link, ticket)
                        else throw IOException()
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
                        val now = SystemClock.elapsedRealtime()
                        if (now >= probeAt) {
                            probeAt = now + 1000L * DeliveryPolicy.probeSeconds(failedProbes++)
                        }
                        var immediate = awaitingRecovery || firstBatch
                        stats.seconds = 10
                        while (SystemClock.elapsedRealtime() < probeAt) {
                            if (!gate.current(ticket)) break
                            receive(
                                ticket,
                                link.call("native.wait", cursor(immediate)) { call ->
                                    gate.track(ticket, call?.let { it::cancel })
                                },
                                "已连接 · HTTPS",
                            )
                            immediate = false
                        }
                    }
                } catch (e: Denied) {
                    if (!gate.current(ticket)) continue
                    // Serialize global notification cleanup with foreground site switches.
                    main.post {
                        if (!active()) return@post
                        profile.clearRecent()
                        profile.dismissAll()
                        prefs
                            .edit()
                            .putBoolean("enabled", false)
                            .putString("notice", "配对无效或时间不准，请检查电脑授权")
                            .apply()
                        reconcile()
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
                            is SiteError ->
                                when (e.code) {
                                    403 -> "暂时拒绝访问，正在重新验证。请检查时间和代理"
                                    429 -> "请求受限，稍后自动重试"
                                    else -> "站点返回 HTTP ${e.code}"
                                }
                            else -> "连接中断或电脑暂不可用"
                        }
                    awaitingRecovery = true
                    delay =
                        DeliveryPolicy.backoff(
                            mode,
                            failureCount++,
                            kotlin.random.Random.nextInt(-20, 21),
                        )
                    if (e is SiteError && e.code == 429) delay = maxOf(delay, 30L)
                    if (e is SiteError && e.code == 403) {
                        main.post { if (active() && gate.current(ticket)) profile.dismissAll() }
                        delay = maxOf(delay, 3L)
                    }
                    report(ticket, "已断开 · 重试间隔 ${delay} 秒", reason)
                    gate.backoff(ticket, delay)
                    // A handoff interrupts the wait and resets both backoffs.
                }
            }
        }
    }
}
