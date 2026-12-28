package org.threadline.mobile

// Quota alerts have no thread and must not appear in the task inbox.
fun quotaTitle(kind: String): String? =
    when (kind) {
        "quota5h20" -> "Codex 5 小时额度剩余不超过 20%"
        "quota5h10" -> "Codex 5 小时额度剩余不超过 10%"
        "quotaWeek20" -> "Codex 每周额度剩余不超过 20%"
        "quotaWeek10" -> "Codex 每周额度剩余不超过 10%"
        "quotaRestored" -> "Codex 套餐内额度已恢复可用"
        else -> null
    }

// One current entry per conversation. This class also runs in the JVM tests.
data class Alert(
    val thread: String,
    val kind: String,
    val at: Long,
    val receipt: String = "",
    val due: Long = 0,
    val repeats: Int = 0,
    val seq: Long = 0,
) {
    val channel
        get() =
            when (kind) {
                "agApproval",
                "question",
                "approval" -> "requests"
                "agFailed",
                "failed" -> "errors"
                "agDone",
                "done",
                "finished" -> "results"
                else -> ""
            }

    val title
        get() =
            when (kind) {
                "question" -> "Codex 正在等你回答"
                "approval" -> "Codex 正在等待审批"
                "agApproval" -> "Antigravity 有工具调用等待审批"
                "agDone" -> "Antigravity 任务已完成"
                "agFailed" -> "Antigravity 任务失败"
                "failed" -> "Codex 任务失败"
                "finished" -> "Codex 本轮结束，仍有问题待回答"
                "done" -> "Codex 本轮已结束"
                else -> ""
            }
}

object Alerts {
    const val limit = 32
    const val lifetime = 24 * 60 * 60 * 1000L

    fun update(
        old: List<Alert>,
        incoming: List<Alert>,
        now: Long,
        enabled: (String) -> Boolean,
    ): List<Alert> {
        val current = linkedMapOf<String, Alert>()
        for (e in old.asReversed()) if (now - e.at in -120000L..lifetime) current[e.thread] = e
        for (e in incoming) {
            if (e.thread.isEmpty()) continue
            if (e.kind == "finished" && current[e.thread]?.channel == "requests") continue
            if (e.kind == "clear") {
                if (current[e.thread]?.channel == "requests") current.remove(e.thread)
            } else if (e.channel.isNotEmpty()) {
                current.remove(e.thread)
                if (enabled(e.channel)) current[e.thread] = e
            }
        }
        // Preserve outstanding requests ahead of normal results when a burst fills the list.
        return current.values
            .toList()
            .asReversed()
            .sortedBy { it.channel != "requests" }
            .take(limit)
    }
}

// Deliver the first events immediately. Separate budgets keep routine completions
// from muting urgent prompts. The full list is updated independently of the budget.
class AlertBudget {
    private val windows = mutableMapOf<String, Pair<Long, Int>>()

    @Synchronized
    fun allow(channel: String, now: Long): Boolean {
        val (start, count) = windows[channel] ?: Pair(now, 0)
        if (now - start >= 1000 || now < start) {
            windows[channel] = Pair(now, 1)
            return true
        }
        if (count >= 2) return false
        windows[channel] = Pair(start, count + 1)
        return true
    }
}

// Keep existing station preferences and burst budgets keyed by logical event.
internal data class Reminder(val name: String, val pattern: List<Long>, val urgent: Boolean = true)

internal object ReminderPolicy {
    val types =
        linkedMapOf(
            "requests" to Reminder("审批与提问", listOf(0, 220, 150, 220)),
            "errors" to Reminder("任务失败", listOf(0, 650)),
            "results" to Reminder("本轮结束", listOf(0, 180)),
            "checks" to Reminder("连接测试", listOf(0, 250)),
            "quota" to Reminder("Codex 额度", listOf(0, 200), urgent = false),
            "connection" to Reminder("常驻连接", emptyList(), urgent = false),
        )

    fun channel(key: String, legacy: Boolean, selected: Boolean): String {
        require(key in types)
        return if (key == "connection" || (legacy && !selected)) key else "$key.v2"
    }

    fun summary(level: Int?, sound: String?, vibration: Boolean, pattern: List<Long>?): String {
        if (level == null) return "尚未创建"
        if (level == 0) return "系统已关闭"
        if (level < 3) return "静默"
        val buzz =
            when {
                !vibration -> "振动关"
                pattern == types.getValue("requests").pattern -> "双振动"
                pattern == types.getValue("errors").pattern -> "长振动"
                pattern == types.getValue("results").pattern -> "短振动"
                else -> "振动开"
            }
        return listOf(if (level >= 4) "高优先级" else "常规", sound ?: "无铃声", buzz).joinToString(" · ")
    }
}

internal object ReminderSchedule {
    fun quiet(hour: Int, start: Int, end: Int): Boolean =
        when {
            hour !in 0..23 || start !in 0..23 || end !in 0..23 -> false
            start > end -> hour >= start || hour < end
            else -> hour in start until end
        }

    fun next(e: Alert, now: Long, minutes: Int, limit: Int): Alert {
        val due =
            if (e.kind != "agApproval" && e.channel == "requests" && e.repeats < limit.coerceIn(0, 5) && minutes in 1..60)
                now + minutes * 60000L
            else 0L
        return e.copy(due = due)
    }
}
