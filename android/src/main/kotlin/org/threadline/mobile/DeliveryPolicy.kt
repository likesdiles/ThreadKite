package org.threadline.mobile

// Keep these bounded by the server lease, including the owner fallback window.
internal object DeliveryPolicy {
    val modes = listOf("智能", "实时", "省电")

    fun heartbeat(mode: Int, interactive: Boolean, saving: Boolean, busy: Boolean): Int =
        when {
            mode == 1 || busy -> 24
            mode == 2 || saving -> 48
            interactive -> 24
            else -> 36
        }

    fun backoff(mode: Int, failures: Int, jitter: Int): Long {
        val maximum =
            when (mode) {
                1 -> 30
                2 -> 300
                else -> 120
            }
        val base = minOf(1 shl failures.coerceIn(0, 9), maximum)
        return (base + base * jitter.coerceIn(-20, 20) / 100).coerceIn(1, maximum).toLong()
    }

    fun probeSeconds(count: Int) = minOf(1800, 120 shl count.coerceIn(0, 4))

    fun receipt(result: String) =
        when (result) {
            "已提交系统",
            "已合并" -> "submitted"
            "通知提交失败" -> "failed"
            "已处理" -> "resolved"
            else -> "muted"
        }
}
