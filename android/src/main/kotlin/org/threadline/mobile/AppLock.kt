package org.threadline.mobile

import android.app.Activity
import android.app.KeyguardManager
import android.content.Context
import android.hardware.biometrics.BiometricManager
import android.hardware.biometrics.BiometricPrompt
import android.os.Build
import android.os.CancellationSignal
import android.view.WindowManager
import android.widget.Toast

// This is an optional local screen lock. Never store a PIN or biometric data.
internal class AppLock(private val host: Activity) {
    private val prefs = host.getSharedPreferences("screen", Context.MODE_PRIVATE)
    private val keyguard = host.getSystemService(KeyguardManager::class.java)
    val enabled get() = prefs.getBoolean("locked", false)
    var locked = enabled
        private set
    private var signal: CancellationSignal? = null
    private var credential: (() -> Unit)? = null

    init { if (enabled) host.window.addFlags(WindowManager.LayoutParams.FLAG_SECURE) }

    fun background() {
        if (enabled) locked = true
        // A late biometric success must not reopen a backgrounded app.
        // The legacy device-credential Activity returns via result() instead.
        signal?.cancel()
        signal = null
    }

    fun toggle(done: () -> Unit) {
        val next = !enabled
        authenticate {
            prefs.edit().putBoolean("locked", next).apply()
            if (next) host.window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
            else host.window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
            locked = false
            done()
        }
    }

    fun unlock(done: () -> Unit) = authenticate {
        locked = false
        done()
    }

    fun result(code: Int) {
        val fn = credential
        credential = null
        if (code == Activity.RESULT_OK) fn?.invoke()
    }

    fun close() { signal?.cancel(); signal = null; credential = null }

    private fun authenticate(done: () -> Unit) {
        if (signal != null || credential != null) return
        if (!keyguard.isDeviceSecure) {
            Toast.makeText(host, "请先在系统设置中设置锁屏密码", Toast.LENGTH_LONG).show()
            return
        }
        val cancel = CancellationSignal()
        signal = cancel
        fun passcode() {
            if (host.isDestroyed || signal !== cancel) return
            signal = null
            @Suppress("DEPRECATION")
            val intent = keyguard.createConfirmDeviceCredentialIntent("解锁 ThreadKite", null) ?: return
            credential = done
            runCatching { host.startActivityForResult(intent, REQUEST) }.onFailure { credential = null }
        }
        val builder = BiometricPrompt.Builder(host).setTitle("验证身份 · ThreadKite")
        if (Build.VERSION.SDK_INT >= 30) {
            builder.setAllowedAuthenticators(BiometricManager.Authenticators.BIOMETRIC_STRONG or
                    BiometricManager.Authenticators.DEVICE_CREDENTIAL)
        } else {
            builder.setNegativeButton("使用锁屏密码", host.mainExecutor) { _, _ -> passcode() }
        }
        runCatching {
            builder.build().authenticate(cancel, host.mainExecutor, object : BiometricPrompt.AuthenticationCallback() {
                override fun onAuthenticationSucceeded(result: BiometricPrompt.AuthenticationResult) {
                    if (signal !== cancel || host.isDestroyed) return
                    signal = null
                    done()
                }
                override fun onAuthenticationError(code: Int, message: CharSequence) {
                    if (signal !== cancel) return
                    if (code != BiometricPrompt.BIOMETRIC_ERROR_CANCELED &&
                        code != BiometricPrompt.BIOMETRIC_ERROR_USER_CANCELED) passcode()
                    else signal = null
                }
            })
        }.onFailure { passcode() }
    }
    companion object { const val REQUEST = 27 }
}
