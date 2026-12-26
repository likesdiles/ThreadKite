package org.threadline.mobile

import android.content.Context
import android.content.pm.ApplicationInfo
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.Base64
import java.io.IOException
import java.security.KeyStore
import java.util.concurrent.TimeUnit
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import javax.crypto.spec.SecretKeySpec
import okhttp3.Call
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONArray
import org.json.JSONObject

val http =
    OkHttpClient.Builder()
        .followRedirects(false)
        .followSslRedirects(false)
        .retryOnConnectionFailure(false)
        .connectTimeout(8, TimeUnit.SECONDS)
        .readTimeout(19, TimeUnit.SECONDS)
        .callTimeout(24, TimeUnit.SECONDS)
        .pingInterval(20, TimeUnit.SECONDS)
        .build()

class Denied : IOException()

class SiteError(val code: Int) : IOException()

// Same request envelope and nonce-bound reply as web/src/api.ts.
class Link(val origin: String, val token: String) {
    init {
        require(Regex("[a-f0-9]{32}\\.[a-f0-9]{64}").matches(token))
    }

    val id = token.substringBefore('.')
    private val key =
        SecretKeySpec(
            token.substringAfter('.').chunked(2).map { it.toInt(16).toByte() }.toByteArray(),
            "AES",
        )

    fun seal(op: String, data: JSONObject): ByteArray {
        val plain =
            JSONObject()
                .put("op", op)
                .put("body", data)
                .put("at", System.currentTimeMillis() / 1000)
                .toString()
                .toByteArray()
        val box = Cipher.getInstance("AES/GCM/NoPadding")
        box.init(Cipher.ENCRYPT_MODE, key)
        check(box.iv.size == 12)
        box.updateAAD("tl1:request:$id".toByteArray())
        return box.iv + box.doFinal(plain)
    }

    fun open(request: ByteArray, reply: ByteArray): JSONObject {
        require(reply.size in 28..524288)
        val nonce = request.take(12).joinToString("") { "%02x".format(it.toInt() and 255) }
        val box = Cipher.getInstance("AES/GCM/NoPadding")
        box.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(128, reply, 0, 12))
        box.updateAAD("tl1:response:$id:$nonce".toByteArray())
        val result = JSONObject(String(box.doFinal(reply, 12, reply.size - 12), Charsets.UTF_8))
        if (result.has("error")) throw IOException("Agent unavailable")
        return result
    }

    fun call(
        op: String,
        data: JSONObject = JSONObject(),
        track: ((Call?) -> Unit)? = null,
    ): JSONObject {
        val request = seal(op, data)
        val req =
            Request.Builder()
                .url("$origin/api/link/$id")
                .header("Origin", origin)
                .post(request.toRequestBody("application/octet-stream".toMediaType()))
                .build()
        val call = http.newCall(req)
        track?.invoke(call)
        try {
            call.execute().use { res ->
                if (res.code == 403 && res.header("X-ThreadKite-Pairing") == "revoked")
                    throw Denied()
                if (!res.isSuccessful) throw SiteError(res.code)
                val body = res.body ?: throw IOException()
                require(!body.source().request(524289))
                return open(request, body.bytes())
            }
        } finally {
            track?.invoke(null)
        }
    }

    companion object {
        fun invite(context: Context, input: String): Link {
            val url = input.trim().toHttpUrl()
            val debug = context.applicationInfo.flags and ApplicationInfo.FLAG_DEBUGGABLE != 0
            require(url.isHttps || (debug && url.host == "127.0.0.1"))
            require(
                url.username.isEmpty() &&
                    url.password.isEmpty() &&
                    url.encodedPath == "/" &&
                    url.query == null
            )
            return Link(
                url.newBuilder().fragment(null).build().toString().dropLast(1),
                url.fragment ?: "",
            )
        }
    }
}

class Profile(private val context: Context, val slot: String = Stations(context).current) {
    val prefs = context.getSharedPreferences(slot, Context.MODE_PRIVATE)

    companion object {
        private val historyLock = Any()
    }

    private fun aad() = ("threadline.alerts:" + prefs.getString("device", "")).toByteArray()

    fun recent(): List<Alert> =
        synchronized(historyLock) {
            val blob = prefs.getString("recent", null) ?: return@synchronized emptyList()
            runCatching {
                    val bytes = Base64.decode(blob, Base64.NO_WRAP)
                    val cipher = Cipher.getInstance("AES/GCM/NoPadding")
                    cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, bytes, 0, 12))
                    cipher.updateAAD(aad())
                    val items =
                        JSONArray(
                            String(cipher.doFinal(bytes, 12, bytes.size - 12), Charsets.UTF_8)
                        )
                    val rows =
                        List(items.length()) { i ->
                            val item = items.getJSONArray(i)
                            Alert(
                                item.getString(0),
                                item.getString(1),
                                item.getLong(2),
                                item.optString(3, ""),
                                item.optLong(4, 0),
                                item.optInt(5, 0),
                                item.optLong(6, 0),
                            )
                        }
                    val active =
                        Alerts.update(rows, emptyList(), System.currentTimeMillis()) { true }
                    if (active.size != rows.size) writeRecent(active)
                    active
                }
                .getOrDefault(emptyList())
        }

    fun clearRecent() =
        synchronized(historyLock) { prefs.edit().remove("recent").remove("nextReminder").apply() }

    fun remember(events: List<Alert>) =
        synchronized(historyLock) {
            if (!prefs.getBoolean("enabled", false)) return@synchronized
            val current = recent()
            val next =
                Alerts.update(current, events, System.currentTimeMillis()) {
                    prefs.getBoolean(it, true)
                }
            if (next == current) return@synchronized
            writeRecent(next)
        }

    fun changeAlert(thread: String, at: Long, change: (Alert) -> Alert) =
        synchronized(historyLock) {
            val list = recent()
            val updated = list.map { if (it.thread == thread && it.at == at) change(it) else it }
            if (list != updated) writeRecent(updated)
        }

    fun tag(value: String) = "site:$slot:$value"

    fun stopNotices() =
        synchronized(historyLock) {
            prefs
                .edit()
                .putBoolean("enabled", false)
                .remove("epoch")
                .remove("after")
                .remove("review")
                .remove("receipts")
                .remove("connection")
                .remove("nextReminder")
                .apply()
            val entries = recent()
            if (entries.any { it.due != 0L }) writeRecent(entries.map { it.copy(due = 0) })
            dismissAll()
        }

    fun dismissAll() {
        val nm = context.getSystemService(android.app.NotificationManager::class.java)
        nm.activeNotifications
            .filter { it.tag?.startsWith(tag("")) == true }
            .forEach { nm.cancel(it.tag, it.id) }
    }

    // Fixed labels only. No hostnames, paths, conversations or credentials.
    fun record(label: String) =
        synchronized(historyLock) {
            val now = System.currentTimeMillis()
            val rows =
                prefs.getString("delivery", "").orEmpty().lines().filter {
                    now - (it.substringBefore('|').toLongOrNull() ?: 0) in 0..Alerts.lifetime
                }
            prefs
                .edit()
                .putString("delivery", (listOf("$now|$label") + rows.take(49)).joinToString("\n"))
                .apply()
        }

    private fun writeRecent(next: List<Alert>) {
        if (next.isEmpty()) return clearRecent()
        val items = JSONArray()
        for (v in next) items.put(
            JSONArray()
                .put(v.thread)
                .put(v.kind)
                .put(v.at)
                .put(v.receipt)
                .put(v.due)
                .put(v.repeats)
                .put(v.seq)
        )
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key())
        cipher.updateAAD(aad())
        val bytes = cipher.iv + cipher.doFinal(items.toString().toByteArray())
        prefs
            .edit()
            .putLong("nextReminder", next.map { it.due }.filter { it > 0 }.minOrNull() ?: 0L)
            .putString("recent", Base64.encodeToString(bytes, Base64.NO_WRAP))
            .apply()
    }

    private fun key(): SecretKey {
        val alias = "threadline.device"
        val store = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
        (store.getKey(alias, null) as? SecretKey)?.let {
            return it
        }
        return KeyGenerator.getInstance("AES", "AndroidKeyStore").run {
            init(
                KeyGenParameterSpec.Builder(
                        alias,
                        KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT,
                    )
                    .setBlockModes("GCM")
                    .setEncryptionPaddings("NoPadding")
                    .setKeySize(256)
                    .build()
            )
            generateKey()
        }
    }

    fun save(link: Link, role: String) {
        val cipher = Cipher.getInstance("AES/GCM/NoPadding")
        cipher.init(Cipher.ENCRYPT_MODE, key())
        val bytes = cipher.iv + cipher.doFinal((link.origin + "/#" + link.token).toByteArray())
        check(
            prefs
                .edit()
                .clear()
                .putString("pair", Base64.encodeToString(bytes, Base64.NO_WRAP))
                .putString("device", link.id)
                .putString("role", role)
                .commit()
        )
    }

    fun read(): Link? {
        val text = prefs.getString("pair", null) ?: return null
        return runCatching {
                val bytes = Base64.decode(text, Base64.NO_WRAP)
                val cipher = Cipher.getInstance("AES/GCM/NoPadding")
                cipher.init(Cipher.DECRYPT_MODE, key(), GCMParameterSpec(128, bytes, 0, 12))
                Link.invite(
                    context,
                    String(cipher.doFinal(bytes, 12, bytes.size - 12), Charsets.UTF_8),
                )
            }
            .getOrNull()
    }
}
