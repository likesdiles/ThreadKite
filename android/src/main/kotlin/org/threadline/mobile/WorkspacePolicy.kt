package org.threadline.mobile

import java.net.URI

internal object WorkspacePolicy {
    fun newer(next: String, current: String): Boolean {
        fun parts(v: String) = v.takeIf { Regex("[0-9]{1,5}(\\.[0-9]{1,5}){2}").matches(it) }
            ?.split('.')?.map { it.toInt() }
        val a = parts(next) ?: return false
        val b = parts(current) ?: return false
        return a.indices.firstOrNull { a[it] != b[it] }?.let { a[it] > b[it] } ?: false
    }

    val imageTypes = arrayOf("image/jpeg", "image/png", "image/webp")
    const val maxFiles = 8

    fun validSize(size: Long, total: Long, screenshot: Boolean): Boolean {
        val limit = if (screenshot) 12L shl 20 else 512L shl 20
        return size in 0..limit && total in 0..((1L shl 30) - size)
    }

    // Keep links separate from pairing, same-site API routes and native downloads.
    fun external(origin: String, link: String, gesture: Boolean): Boolean {
        if (!gesture || link.length > 8192 || '\\' in link) return false
        val target = runCatching { URI(link) }.getOrNull() ?: return false
        val site = URI(origin)
        if (target.scheme?.lowercase() !in listOf("http", "https") ||
            target.host.isNullOrBlank() || target.rawUserInfo != null ||
            target.port !in -1..65535 || target.port == 0) return false
        if (target.host.trimEnd('.').equals(site.host.trimEnd('.'), true)) return false
        val decoded = listOf(target.path, target.query, target.fragment).joinToString(" ")
        return !Regex("[a-fA-F0-9]{32}\\.[a-fA-F0-9]{64}|tl\\.device:").containsMatchIn(decoded)
    }
}
