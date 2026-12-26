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
data class Alert(val thread: String, val kind: String, val at: Long) {
    val channel
        get() =
            when (kind) {
                "question",
                "approval" -> "requests"
                "failed" -> "errors"
                "done" -> "results"
                else -> ""
            }

    val title
        get() =
            when (kind) {
                "question" -> "Codex 正在等你回答"
                "approval" -> "Codex 正在等待审批"
                "failed" -> "Codex 任务失败"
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
