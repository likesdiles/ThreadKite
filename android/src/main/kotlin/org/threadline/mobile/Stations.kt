package org.threadline.mobile

import android.content.Context

// Each profile owns its encrypted credential, notification preferences,
// history and receipt cursor. Keep the original preference file in place.
internal class Stations(private val context: Context) {
    private val index = context.getSharedPreferences("stations", Context.MODE_PRIVATE)
    val current
        get() = index.getString("active", null) ?: "device"

    fun saved(): Set<String> = index.getStringSet("names", setOf("device")).orEmpty().toSet()

    fun enabled() =
        saved().filter { slot ->
            val prefs = Profile(context, slot).prefs
            prefs.contains("pair") &&
                prefs.getString("role", "") in listOf("operator", "owner") &&
                prefs.getBoolean("enabled", false)
        }

    fun activate(name: String, replacing: String? = null) {
        val names = (saved() + name).filter { it != replacing }.toSet()
        check(index.edit().putString("active", name).putStringSet("names", names).commit())
        if (replacing != null && replacing != name) context.deleteSharedPreferences(replacing)
    }

    fun remove(name: String) {
        check(
            index
                .edit()
                .putStringSet("names", saved() - name)
                .apply { if (name == current) remove("active") }
                .commit()
        )
        context.deleteSharedPreferences(name)
    }
}
