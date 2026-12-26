package org.threadline.mobile

import android.app.NotificationManager
import android.content.*

class Recovery : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent) {
        if (
            intent.action != Intent.ACTION_BOOT_COMPLETED &&
                intent.action != Intent.ACTION_MY_PACKAGE_REPLACED
        )
            return
        sync(context)
    }

    companion object {
        fun sync(context: Context) {
            val slots = Stations(context).enabled()
            val service = Intent(context, Monitor::class.java)
            if (
                slots.isEmpty() ||
                    !context
                        .getSystemService(NotificationManager::class.java)
                        .areNotificationsEnabled()
            ) {
                context.stopService(service)
                return
            }
            runCatching { context.startForegroundService(service) }
                .onFailure {
                    for (slot in slots) {
                        val profile = Profile(context, slot)
                        profile.prefs.edit().putString("connection", "系统暂时限制后台启动").apply()
                        profile.record("后台启动受限")
                    }
                }
        }
    }
}
