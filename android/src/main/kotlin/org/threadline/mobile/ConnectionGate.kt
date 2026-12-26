package org.threadline.mobile

import java.util.concurrent.Semaphore
import java.util.concurrent.TimeUnit

// Exactly one receiver. A ticket covers one default network until a handoff,
// a deliberate refresh, or shutdown. Old calls must never start HTTPS fallback.
class ConnectionGate<N : Any> {
    private val wake = Semaphore(0)
    private var network: N? = null
    private var generation = 0L
    private var closed = false
    private var cancel: (() -> Unit)? = null

    @Synchronized fun current(ticket: Long) = !closed && network != null && generation == ticket

    @Synchronized fun online() = network != null && !closed

    @Synchronized
    fun available(next: N): Boolean {
        if (closed || next == network) return false
        network = next
        invalidate()
        return true
    }

    @Synchronized
    fun lost(old: N): Boolean {
        if (closed || old != network) return false
        network = null
        invalidate()
        return true
    }

    @Synchronized
    fun reconnect(): Boolean {
        if (!online()) return false
        invalidate()
        return true
    }

    @Synchronized
    fun close() {
        if (closed) return
        closed = true
        invalidate()
    }

    private fun invalidate() {
        generation++
        val active = cancel
        cancel = null
        wake.drainPermits()
        wake.release()
        active?.invoke()
    }

    // A handoff can also race with construction of a new socket or call.
    @Synchronized
    fun track(ticket: Long, action: (() -> Unit)?) {
        if (current(ticket)) cancel = action else action?.invoke()
    }

    fun awaitNetwork(): Long? {
        while (true) {
            synchronized(this) {
                if (closed) return null
                wake.drainPermits()
                if (network != null) return generation
            }
            wake.acquire()
        }
    }

    fun backoff(ticket: Long, seconds: Long) {
        if (current(ticket)) wake.tryAcquire(seconds, TimeUnit.SECONDS)
    }
}
