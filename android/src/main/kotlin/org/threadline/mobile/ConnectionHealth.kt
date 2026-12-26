package org.threadline.mobile

import android.content.SharedPreferences
import android.os.SystemClock
import java.util.concurrent.ConcurrentHashMap

// A process-local sample, deliberately independent of the durable event cursor.
internal object ConnectionHealth {
    private val samples = ConcurrentHashMap<SharedPreferences, Sample>()

    class Sample {
        private val start = SystemClock.elapsedRealtime()
        private var since = start
        private var online = false
        private var connectedMs = 0L
        private var lost = 0
        private var replay = 0
        private var gaps = 0
        private var batches = 0
        private var lastEvent = 0L
        @Volatile var last = 0L
        @Volatile var seconds = 24

        @Synchronized
        fun transition(up: Boolean) {
            if (up == online) return
            val now = SystemClock.elapsedRealtime()
            if (online) {
                connectedMs += now - since
                lost++
            }
            online = up
            since = now
        }

        @Synchronized
        fun batch(gap: Boolean, events: Int, reconnected: Boolean, at: Long) {
            batches++
            if (gap) gaps++
            if (reconnected) replay += events
            if (at > 0) lastEvent = (System.currentTimeMillis() - at).coerceAtLeast(0)
            last = System.currentTimeMillis()
        }

        @Synchronized
        fun summary(): String {
            val now = SystemClock.elapsedRealtime()
            val uptime =
                (connectedMs + if (online) now - since else 0) * 100 /
                    (now - start).coerceAtLeast(1)
            val score = (uptime - 10 * gaps).coerceIn(0, 100)
            return "本次运行 · 连接健康 $score/100 · 在线 $uptime%\n断开 $lost 次 · 重连批次收到 $replay 条 · 缺口 $gaps 次\n收到回包 $batches 次 · 最近事件耗时约 $lastEvent ms（受两端时钟影响）"
        }
    }

    fun start(p: SharedPreferences) = Sample().also { samples[p] = it }

    fun stop(p: SharedPreferences) {
        samples.remove(p)
    }

    fun last(p: SharedPreferences) = samples[p]?.last?.takeIf { it > 0 } ?: p.getLong("last", 0)

    fun fresh(p: SharedPreferences) =
        System.currentTimeMillis() - last(p) in
            0L..maxOf(45000L, ((samples[p]?.seconds ?: 24) + 16) * 1000L)

    fun describe(p: SharedPreferences) = samples[p]?.summary()
}
