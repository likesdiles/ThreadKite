package org.threadline.mobile

import java.util.concurrent.FutureTask
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException

private fun connectionTests() {
    val gate = ConnectionGate<String>()
    fun <T> async(work: () -> T) =
        FutureTask<T> { work() }.also { Thread(it).apply { isDaemon = true }.start() }
    fun waiting(task: FutureTask<*>) {
        try {
            task.get(50, TimeUnit.MILLISECONDS)
            error("Receiver ran before network change")
        } catch (_: TimeoutException) {}
    }

    val startup = async { gate.awaitNetwork() }
    check(!gate.reconnect())
    waiting(startup)
    check(gate.available("wifi"))
    val wifi = checkNotNull(startup.get(2, TimeUnit.SECONDS))
    var cancelled = 0
    gate.track(wifi) { cancelled++ }
    check(!gate.available("wifi") && cancelled == 0)
    check(gate.available("cell") && cancelled == 1)
    check(!gate.lost("wifi") && !gate.current(wifi))
    val cell = checkNotNull(gate.awaitNetwork())
    gate.track(cell) { cancelled++ }
    // Late registration or cleanup from the old request must not own the new one.
    gate.track(wifi) { cancelled++ }
    gate.track(wifi, null)
    check(cancelled == 2 && gate.lost("cell") && cancelled == 3)
    check(!gate.current(cell) && !gate.reconnect())
    val offline = async { gate.awaitNetwork() }
    waiting(offline)
    check(gate.available("wifi"))
    val restored = checkNotNull(offline.get(2, TimeUnit.SECONDS))
    check(restored != wifi)
    val retry = async { gate.backoff(restored, 30) }
    waiting(retry)
    check(gate.reconnect())
    retry.get(2, TimeUnit.SECONDS)
    check(!gate.current(restored))
    val manual = checkNotNull(gate.awaitNetwork())
    check(gate.current(manual))
    // A callback arriving just before backoff must wake the next attempt too.
    check(gate.available("cell"))
    async { gate.backoff(manual, 30) }.get(2, TimeUnit.SECONDS)
    check(gate.lost("cell"))
    val shutdown = async { gate.awaitNetwork() }
    waiting(shutdown)
    gate.close()
    check(shutdown.get(2, TimeUnit.SECONDS) == null && !gate.available("cell"))
    println("Android offline wait, handoff, stale calls, manual retry and shutdown passed")
}

private fun reminderTests() {
    with(ReminderPolicy) {
        val r = types.getValue("requests")
        val error = types.getValue("errors")
        val done = types.getValue("results")
        check(r.urgent && error.urgent && done.urgent)
        check(r.pattern == listOf(0L, 220L, 150L, 220L))
        check(error.pattern.last() > done.pattern.last() && done.pattern.last() > 0L)
        check(types.getValue("connection").pattern.isEmpty())
        for (key in types.keys) {
            val target = if (key == "connection") key else "$key.v2"
            check(channel(key, legacy = true, selected = false) == key)
            check(channel(key, legacy = false, selected = false) == target)
            check(channel(key, legacy = true, selected = true) == target)
        }
        check(summary(0, "默认铃声", true, r.pattern) == "系统已关闭")
        check(summary(2, "默认铃声", true, r.pattern) == "静默")
        check(summary(3, null, false, r.pattern) == "常规 · 无铃声 · 振动关")
        check(summary(4, "默认铃声", true, r.pattern) == "高优先级 · 默认铃声 · 双振动")
        check(summary(4, null, true, error.pattern).endsWith("长振动"))
        check(summary(4, null, true, done.pattern).endsWith("短振动"))
        check(summary(4, null, true, listOf(0L, 123L)).endsWith("振动开"))
        check(runCatching { channel("unknown", false, false) }.isFailure)
    }
    println("Android reminder routing, patterns, quiet channel and diagnostics passed")
}

fun main() {
    val approval = Alert("ag-1", "agApproval", 1L)
    check(approval.channel == "requests" && approval.title.contains("等待审批"))
    check(ReminderSchedule.next(approval, 1L, 5, 2).due == 0L)
    check(Alerts.update(listOf(approval), listOf(Alert("ag-1", "clear", 2L)), 2L) { true }.isEmpty())
    check(Alert("ag-1", "agDone", 1L).channel == "results")
    check(Alert("ag-2", "agFailed", 2L).channel == "errors")
    check(Alert("ag-1", "agDone", 1L).title == "Antigravity 任务已完成")
    reminderTests()
    val site = "https://desk.test"
    with(WorkspacePolicy) {
        check(releaseMessage("0.10.1", "0.9.9").contains("有新版"))
        check(releaseMessage("0.4.2", "0.4.2").contains("已安装最新"))
        check(releaseMessage("0.4.1", "0.4.2").contains("本机版本高于"))
        check(releaseMessage("bad", "0.4.2") == releaseMessage(null, "0.4.2"))
        check(newer("0.10.1", "0.9.9"))
        check(!newer("1.1.0", "1.1.0"))
        check(!newer("whatever", "1.1.0"))
        check(external(site, "https://github.com/sample?q=x#doc", true))
        check(external(site, "http://example.com", true))
        check(!external(site, "https://example.com", false))
        for (url in
            listOf(
                "$site/api/link/a",
                "$site/app/notifications",
                "javascript:alert(1)",
                "intent://test",
                "content://test",
                "file:///path",
                "https://user:pw@test.example",
                "https://test.example/#" + "a".repeat(32) + "." + "b".repeat(64),
            )) {
            check(!external(site, url, true))
        }
        check(!validSize(-1, 0, false) && !validSize(13L shl 20, 0, true))
        check(validSize(512L shl 20, 512L shl 20, false))
        check(!validSize(513L shl 20, 0, false) && !validSize(1, 1L shl 30, false))
    }
    check(quotaTitle("quotaWeek10")?.contains("10%") == true)
    check(quotaTitle("quota5h20")?.contains("20%") == true)
    check(quotaTitle("quotaRestored") != null && quotaTitle("quotaPrivate") == null)
    check(Alerts.update(emptyList(), listOf(Alert("", "quota5h20", 1L)), 1L) { true }.isEmpty())
    connectionTests()
    val start = 2_000_000_000_000L
    val pending = Alert("important", "question", start)
    check(DeliveryPolicy.heartbeat(0, false, false, false) == 36)
    check(DeliveryPolicy.heartbeat(2, true, false, false) == 48)
    check(DeliveryPolicy.heartbeat(1, false, true, false) == 24)
    check(DeliveryPolicy.backoff(2, 99, 50) == 300L)
    check(DeliveryPolicy.probeSeconds(99) == 1800)
    check(DeliveryPolicy.receipt("通知提交失败") == "failed")
    val completed = pending.copy(kind = "finished")
    check(Alerts.update(emptyList(), listOf(pending, completed), start) { true } == listOf(pending))
    val batch = List(1000) { Alert("task-$it", "done", start + it) }
    var log = listOf(pending)
    for (events in batch.chunked(64)) log = Alerts.update(log, events, start + 1000) { true }
    check(log.size == 32 && log.first() == pending && log[1] == batch.last())
    check(Alerts.update(log, emptyList(), start + Alerts.lifetime + 2000) { true }.isEmpty())
    check(ReminderSchedule.quiet(23, 22, 7) && ReminderSchedule.quiet(6, 22, 7))
    check(!ReminderSchedule.quiet(7, 22, 7) && !ReminderSchedule.quiet(19, 22, 7))
    check(ReminderSchedule.quiet(9, 9, 11) && !ReminderSchedule.quiet(9, -1, -1))
    check(ReminderSchedule.next(pending, start, 5, 2).due == start + 300000L)
    check(ReminderSchedule.next(pending.copy(repeats = 2), start, 5, 2).due == 0L)
    check(ReminderSchedule.next(pending.copy(kind = "done"), start, 5, 2).due == 0L)
    val clear = pending.copy(kind = "clear")
    check(Alerts.update(log, listOf(clear), start + 1000) { true } == log.drop(1))
    val done = pending.copy(kind = "done")
    check(Alerts.update(listOf(pending), listOf(done, clear), start) { true } == listOf(done))
    check(Alerts.update(listOf(pending), listOf(done), start) { it != "results" }.isEmpty())
    check(Alerts.update(emptyList(), listOf(pending, pending), start) { true } == listOf(pending))
    val budget = AlertBudget()
    check((1..1000).count { budget.allow("results", 100L) } == 2)
    check(budget.allow("requests", 100L) && budget.allow("errors", 100L))
    check(!budget.allow("results", 1099L) && budget.allow("results", 1100L))
    println(
        "Android alert retention, expiry, request priority, channel controls and burst limits passed"
    )
}
