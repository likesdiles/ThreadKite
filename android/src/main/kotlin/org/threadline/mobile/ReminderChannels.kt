package org.threadline.mobile

import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.content.Context
import android.media.AudioAttributes
import android.media.AudioManager
import android.media.RingtoneManager
import android.os.Vibrator
import android.provider.Settings

// Channel selection applies to the installation, not just one paired station.
// Both the Activity and the running receiver read the current choice.
internal class ReminderChannels(private val context: Context) {
    private val manager = context.getSystemService(NotificationManager::class.java)
    private val prefs = context.getSharedPreferences("reminderChannels", Context.MODE_PRIVATE)
    private val types = ReminderPolicy.types
    private val original = manager.notificationChannels.map { it.id }.toSet()
    val legacy = types.keys.filter { it != "connection" && it in original }

    private fun base(key: String) =
        ReminderPolicy.channel(key, key in legacy, prefs.getBoolean(key, false))

    val patterns =
        linkedMapOf(
            "默认" to emptyList<Long>(),
            "短振动" to listOf(0L, 180L),
            "双振动" to listOf(0L, 220L, 150L, 220L),
            "长振动" to listOf(0L, 650L),
            "不振动" to emptyList(),
        )

    fun pattern(key: String) = prefs.getInt("pattern." + key, 0)

    fun id(key: String): String {
        val index = pattern(key)
        return if (index == 0) base(key) else "$key.pattern.$index"
    }

    fun choosePattern(key: String, index: Int): Boolean {
        val current = current(key) ?: return false
        if (
            !manager.areNotificationsEnabled() ||
                current.importance == NotificationManager.IMPORTANCE_NONE
        )
            return false
        val target = if (index == 0) base(key) else "$key.pattern.$index"
        val existing = manager.getNotificationChannel(target)
        if (existing?.importance == NotificationManager.IMPORTANCE_NONE) return false
        if (existing == null) {
            val label = patterns.keys.elementAt(index)
            val pattern = patterns.getValue(label)
            val channel =
                if (index == 0) create(key, target)
                else
                    NotificationChannel(
                            target,
                            types.getValue(key).name + " · " + label,
                            current.importance,
                        )
                        .apply {
                            setSound(current.sound, current.audioAttributes)
                            if (pattern.isNotEmpty()) vibrationPattern = pattern.toLongArray()
                            enableVibration(pattern.isNotEmpty())
                            lockscreenVisibility = Notification.VISIBILITY_PRIVATE
                        }
            manager.createNotificationChannel(channel)
        }
        prefs.edit().putInt("pattern." + key, index).apply()
        return true
    }

    fun current(key: String): NotificationChannel? = manager.getNotificationChannel(id(key))

    private fun create(key: String, channelId: String): NotificationChannel {
        val spec = types.getValue(key)
        val quiet = key == "connection"
        val level =
            when {
                quiet -> NotificationManager.IMPORTANCE_LOW
                spec.urgent -> NotificationManager.IMPORTANCE_HIGH
                else -> NotificationManager.IMPORTANCE_DEFAULT
            }
        val title = if (key in legacy) spec.name + " · 加强" else spec.name
        return NotificationChannel(channelId, title, level).apply {
            if (quiet) {
                setSound(null, null)
                enableVibration(false)
            } else {
                val audio =
                    AudioAttributes.Builder()
                        .setUsage(AudioAttributes.USAGE_NOTIFICATION)
                        .setContentType(AudioAttributes.CONTENT_TYPE_SONIFICATION)
                        .build()
                setSound(Settings.System.DEFAULT_NOTIFICATION_URI, audio)
                vibrationPattern = spec.pattern.toLongArray()
                enableVibration(true)
                lockscreenVisibility = Notification.VISIBILITY_PRIVATE
            }
        }
    }

    fun register() {
        val missing =
            types.keys.mapNotNull { key ->
                val channelId = id(key)
                if (manager.getNotificationChannel(channelId) == null) create(key, channelId)
                else null
            }
        if (missing.isNotEmpty()) manager.createNotificationChannels(missing)
    }

    // Never delete an existing channel or route around a disabled category.
    fun choices() =
        legacy.filter { key ->
            current(key)?.importance != NotificationManager.IMPORTANCE_NONE &&
                manager.getNotificationChannel(key)?.importance !=
                    NotificationManager.IMPORTANCE_NONE &&
                manager.getNotificationChannel("$key.v2")?.importance !=
                    NotificationManager.IMPORTANCE_NONE
        }

    val configured
        get() = legacy.any { prefs.contains(it) }

    fun selected(key: String) = id(key) != key

    fun suggested(key: String): Boolean {
        if (prefs.contains(key)) return selected(key)
        val channel = current(key) ?: return false
        return channel.importance >= NotificationManager.IMPORTANCE_DEFAULT && channel.sound != null
    }

    fun select(keys: List<String>, selection: BooleanArray) {
        if (!manager.areNotificationsEnabled()) return
        val available = choices()
        val edit = prefs.edit()
        for ((index, key) in keys.withIndex()) {
            if (key !in available) continue
            val next = selection[index]
            val target = ReminderPolicy.channel(key, true, next)
            if (manager.getNotificationChannel(target) == null)
                manager.createNotificationChannel(create(key, target))
            edit.putBoolean(key, next).remove("pattern." + key)
        }
        edit.apply()
    }

    fun describe(channel: NotificationChannel?, defaultMuted: Boolean): String {
        val sound =
            when (channel?.sound) {
                null -> null
                Settings.System.DEFAULT_NOTIFICATION_URI -> if (defaultMuted) null else "默认铃声"
                else -> "自选铃声"
            }
        return ReminderPolicy.summary(
            channel?.importance,
            sound,
            channel?.shouldVibrate() == true,
            channel?.vibrationPattern?.toList(),
        )
    }

    fun defaultMuted() =
        runCatching {
                RingtoneManager.getActualDefaultRingtoneUri(
                    context,
                    RingtoneManager.TYPE_NOTIFICATION,
                ) == null
            }
            .getOrDefault(false)

    @Suppress("DEPRECATION")
    fun deviceStatus(): String {
        val audio = context.getSystemService(AudioManager::class.java)
        val mode =
            when (audio.ringerMode) {
                AudioManager.RINGER_MODE_SILENT -> "手机静音"
                AudioManager.RINGER_MODE_VIBRATE -> "仅振动"
                else -> "响铃模式"
            }
        val stream = AudioManager.STREAM_NOTIFICATION
        val volume = audio.getStreamVolume(stream)
        val max = audio.getStreamMaxVolume(stream)
        val dnd =
            when (manager.currentInterruptionFilter) {
                NotificationManager.INTERRUPTION_FILTER_ALL -> "勿扰关闭"
                NotificationManager.INTERRUPTION_FILTER_UNKNOWN -> "勿扰状态未知"
                else -> "勿扰开启，可能限制提醒"
            }
        return buildString {
            if (!manager.areNotificationsEnabled()) append("系统未允许通知\n")
            append("$mode · 通知音量 $volume/$max\n$dnd")
            if (!context.getSystemService(Vibrator::class.java).hasVibrator()) append("\n设备未报告振动能力")
        }
    }

    fun preview(key: String): String {
        val spec = types.getValue(key)
        require(key != "connection")
        val channel = current(key) ?: return "请先开启后台通知"
        if (
            !manager.areNotificationsEnabled() ||
                channel.importance == NotificationManager.IMPORTANCE_NONE
        )
            return "系统已关闭通知，请先检查系统设置"
        val message =
            Notification.Builder(context, channel.id)
                .setSmallIcon(R.drawable.ic_notice)
                .setContentTitle("本机测试 · " + spec.name)
                .setContentText("请确认声音与振动是否符合预期")
                .setVisibility(Notification.VISIBILITY_PRIVATE)
                .setAutoCancel(true)
                .setTimeoutAfter(15000)
                .build()
        return runCatching {
                manager.notify("preview:$key", 7, message)
                "已提交通知，请核对铃声与振动"
            }
            .getOrDefault("系统未接收测试，请检查通知设置")
    }
}
