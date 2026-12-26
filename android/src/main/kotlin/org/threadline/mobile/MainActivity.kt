package org.threadline.mobile

import android.Manifest
import android.app.*
import android.content.*
import android.content.pm.PackageManager
import android.content.res.ColorStateList
import android.content.res.Configuration
import android.graphics.*
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.RippleDrawable
import android.net.Uri
import android.os.*
import android.provider.Settings
import android.text.InputType
import android.view.*
import android.webkit.*
import android.widget.*
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import org.json.JSONObject

class MainActivity : Activity() {
    private val stations by lazy { Stations(this) }
    private lateinit var profile: Profile
    private val prefs
        get() = profile.prefs

    private val displayPrefs by lazy { getSharedPreferences("display", MODE_PRIVATE) }
    private val lock by lazy { AppLock(this) }
    private lateinit var shield: LinearLayout
    private var pendingLaunch: Intent? = null
    private var pendingScan: String? = null
    private val dialogs = mutableSetOf<AlertDialog>()
    private var repairing = false
    private var pairingPage = false
    private var incoming: Intent? = null
    private var shareText: String? = null
    private var nightMode = false
    private val dark
        get() =
            resources.configuration.uiMode and Configuration.UI_MODE_NIGHT_MASK ==
                Configuration.UI_MODE_NIGHT_YES

    private val surface
        get() = if (dark) Color.rgb(31, 33, 46) else Color.WHITE

    private var link: Link? = null
    private var web: WebView? = null
    private val documents = DocumentSave(this)
    private var picker: ValueCallback<Array<Uri>>? = null
    private var screenshot = false
    private val pickerIO = java.util.concurrent.Executors.newSingleThreadExecutor()
    private lateinit var root: FrameLayout
    private var label: TextView? = null
    private var status: TextView? = null
    private var startButton: Button? = null
    private var reconnectButton: Button? = null
    private var testButton: Button? = null
    private var testNote: TextView? = null
    private var diagnostics: TextView? = null
    private var inbox: LinearLayout? = null
    private var inboxVersion: String? = null
    private val channels = ReminderPolicy.types.mapValues { it.value.name }
    private val reminders by lazy { ReminderChannels(this) }
    private var soundInfo: TextView? = null
    private val soundRows = linkedMapOf<String, TextView>()
    private val channelButtons = linkedMapOf<String, Button>()
    private val nm by lazy { getSystemService(NotificationManager::class.java) }
    private val good
        get() = if (dark) Color.rgb(101, 214, 174) else Color.rgb(10, 120, 88)

    private val warning
        get() = if (dark) Color.rgb(255, 176, 128) else Color.rgb(165, 74, 12)

    private var panel: ScrollView? = null
    private var resumed = false
    private var pairing = false
    private val ink
        get() = if (dark) Color.rgb(237, 238, 248) else Color.rgb(28, 30, 52)

    private val accent
        get() = if (dark) Color.rgb(181, 177, 255) else getColor(R.color.kite_indigo)

    private val muted
        get() = if (dark) Color.rgb(181, 186, 209) else Color.rgb(86, 95, 117)

    private val bg
        get() = if (dark) Color.rgb(17, 19, 28) else Color.rgb(246, 247, 252)

    private val main = Handler(Looper.getMainLooper())

    private fun dp(n: Int) = (n * resources.displayMetrics.density).toInt()

    private fun round(color: Int, r: Int = 18) =
        GradientDrawable().apply {
            setColor(color)
            cornerRadius = dp(r).toFloat()
        }

    private fun LinearLayout.add(v: View, gap: Int = 0, height: Int = -2) {
        addView(
            v,
            LinearLayout.LayoutParams(
                    -1,
                    if (height > 0) {
                        v.minimumHeight = dp(height)
                        -2
                    } else height,
                )
                .apply { topMargin = dp(gap) },
        )
    }

    private fun text(s: String, size: Int = 15, color: Int = ink, bold: Boolean = false) =
        TextView(this).apply {
            text = s
            textSize = size.toFloat()
            setTextColor(color)
            setLineSpacing(dp(3).toFloat(), 1f)
            if (bold) setTypeface(Typeface.DEFAULT, Typeface.BOLD)
        }

    private fun button(s: String, primary: Boolean = false, fn: () -> Unit) =
        Button(this).apply {
            text = s
            textSize = 16f
            isAllCaps = false
            setTypeface(Typeface.DEFAULT, Typeface.BOLD)
            setTextColor(if (primary) Color.WHITE else accent)
            stateListAnimator = null
            elevation = 0f
            background =
                RippleDrawable(
                    ColorStateList.valueOf(0x204741f2),
                    round(if (primary) getColor(R.color.kite_indigo) else surface, 16),
                    null,
                )
            setOnClickListener { fn() }
        }

    private fun LinearLayout.card(): LinearLayout {
        val card =
            LinearLayout(this@MainActivity).apply {
                orientation = LinearLayout.VERTICAL
                setPadding(dp(18), dp(17), dp(18), dp(17))
                background = round(surface)
            }
        add(card, 16)
        return card
    }

    private fun page(): LinearLayout {
        web?.visibility = View.GONE
        panel?.let { root.removeView(it) }
        inbox = null
        inboxVersion = null
        diagnostics = null
        testButton = null
        testNote = null
        label = null
        status = null
        startButton = null
        reconnectButton = null
        channelButtons.clear()
        soundInfo = null
        soundRows.clear()
        val scroll = ScrollView(this).also { panel = it }
        scheduleRefresh()
        scroll.setBackgroundColor(bg)
        val body = LinearLayout(this)
        body.orientation = LinearLayout.VERTICAL
        scroll.addOnLayoutChangeListener { _, left, _, right, _, _, _, _, _ ->
            val margin = maxOf(dp(22), (right - left - dp(580)) / 2)
            if (body.paddingLeft != margin) body.setPadding(margin, dp(12), margin, dp(30))
        }
        body.setPadding(dp(22), dp(12), dp(22), dp(30))
        scroll.addView(body)
        root.addView(scroll, FrameLayout.LayoutParams(-1, -1))
        val brand = LinearLayout(this).apply { gravity = Gravity.CENTER_VERTICAL }
        brand.addView(
            ImageView(this).apply { setImageResource(R.mipmap.ic_launcher) },
            dp(32),
            dp(32),
        )
        brand.addView(text("   ThreadKite", 20, ink, true))
        brand.addView(View(this), LinearLayout.LayoutParams(0, 1, 1f))
        brand.addView(
            text("v" + packageManager.getPackageInfo(packageName, 0).versionName, 13, muted)
        )
        body.add(brand)
        return body
    }

    override fun onCreate(saved: Bundle?) {
        super.onCreate(saved)
        nightMode = dark
        root = FrameLayout(this)
        root.setBackgroundColor(bg)
        if (Build.VERSION.SDK_INT >= 30) {
            window.setDecorFitsSystemWindows(false)
            root.setOnApplyWindowInsetsListener { v, i ->
                val pad =
                    i.getInsets(
                        WindowInsets.Type.systemBars() or
                            WindowInsets.Type.displayCutout() or
                            WindowInsets.Type.ime()
                    )
                v.setPadding(pad.left, pad.top, pad.right, pad.bottom)
                // The child WebView already sits inside the cutout, bars and IME.
                WindowInsets.CONSUMED
            }
        }
        profile = Profile(this)
        shield = LinearLayout(this)
        styleShield()
        setContentView(
            FrameLayout(this).apply {
                addView(root)
                addView(shield)
            }
        )
        privacy()
        if (Build.VERSION.SDK_INT >= 33)
            onBackInvokedDispatcher.registerOnBackInvokedCallback(0) { back() }
        if (Build.VERSION.SDK_INT >= 30) {
            val current = profile
            Thread {
                    runCatching {
                        val exit =
                            getSystemService(ActivityManager::class.java)
                                .getHistoricalProcessExitReasons(packageName, 0, 1)
                                .firstOrNull()
                        if (exit != null && exit.timestamp > current.prefs.getLong("exitTime", 0)) {
                            val reason =
                                when (exit.reason) {
                                    ApplicationExitInfo.REASON_CRASH,
                                    ApplicationExitInfo.REASON_CRASH_NATIVE -> "上次运行异常退出"
                                    ApplicationExitInfo.REASON_LOW_MEMORY -> "系统内存不足，进程已回收"
                                    ApplicationExitInfo.REASON_ANR -> "上次运行无响应"
                                    else -> ""
                                }
                            if (reason.isNotEmpty()) current.record(reason)
                            current.prefs.edit().putLong("exitTime", exit.timestamp).apply()
                        }
                    }
                }
                .start()
        }
        pendingLaunch = intent
        if (!lock.locked) resumeContent()
    }

    private fun styleShield() {
        shield.apply {
            removeAllViews()
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setPadding(dp(32), dp(32), dp(32), dp(32))
            setBackgroundColor(bg)
            add(text("ThreadKite 已锁定", 22, ink, true))
            add(button("解锁", true) { unlock() }, 24, 52)
        }
    }

    // Keep the WebView, file grants and pending picker intact on a night-mode
    // change. Only rebuild native panels with no editable invitation field.
    override fun onConfigurationChanged(config: Configuration) {
        super.onConfigurationChanged(config)
        if (nightMode == dark) return
        nightMode = dark
        theme.applyStyle(R.style.AppTheme, true)
        root.setBackgroundColor(bg)
        styleShield()
        if (Build.VERSION.SDK_INT >= 30) {
            val light =
                WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or
                    WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS
            window.insetsController?.setSystemBarsAppearance(if (dark) 0 else light, light)
        }
        if (panel != null && !pairingPage) {
            val offset = panel?.scrollY ?: 0
            when {
                inbox != null -> recent()
                diagnostics != null -> diagnose()
                soundInfo != null -> sounds()
                else -> settings()
            }
            panel?.let { scroll -> scroll.post { scroll.scrollTo(0, offset) } }
        }
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        setIntent(intent)
        pendingScan = null
        dismissDialogs()
        pendingLaunch = intent
        if (!lock.locked) resumeContent()
    }

    // AlertDialog has its own window. Hiding the Activity content alone still
    // leaves site names, confirmation buttons and share previews accessible.
    private fun AlertDialog.Builder.present(onDismiss: () -> Unit = {}): AlertDialog {
        val dialog = create()
        if (lock.locked || isFinishing || isDestroyed) {
            onDismiss()
            return dialog
        }
        if (lock.enabled) dialog.window?.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        dialogs.add(dialog)
        dialog.setOnDismissListener {
            dialogs.remove(dialog)
            onDismiss()
        }
        dialog.show()
        return dialog
    }

    private fun dismissDialogs() {
        dialogs.toList().forEach { it.dismiss() }
        dialogs.clear()
    }

    private fun privacy() {
        root.visibility = if (lock.locked) View.INVISIBLE else View.VISIBLE
        shield.visibility = if (lock.locked) View.VISIBLE else View.GONE
    }

    private fun unlock() {
        lock.unlock {
            privacy()
            resumeContent()
        }
    }

    private fun resumeContent() {
        pendingScan?.let {
            pendingScan = null
            if (pairingPage && pendingLaunch == null) confirmPair(it)
        }
        val next = pendingLaunch ?: return
        pendingLaunch = null
        if (link == null) link = profile.read()
        val slot = next.getStringExtra("slot")
        if (
            slot != null &&
                slot != profile.slot &&
                slot in stations.saved() &&
                next.action in listOf("quota", "thread", "recent", "settings", "project")
        ) {
            val target = Profile(this, slot)
            val saved = target.read()
            if (saved != null && next.getStringExtra("device") == saved.id) {
                guarded {
                    changeSite(target, saved, null)
                    launch(next)
                }
                return
            }
        }
        if (next.action == Intent.ACTION_SEND || next.action == Intent.ACTION_SEND_MULTIPLE) {
            acceptShare(next)
            setIntent(Intent(this, MainActivity::class.java))
            if (link == null) pairScreen() else workspace()
        } else if (link == null) pairScreen() else launch(next)
    }

    override fun onStop() {
        lock.background()
        if (lock.locked) dismissDialogs()
        privacy()
        super.onStop()
    }

    private fun launch(intent: Intent) {
        if (
            intent.action == "quota" &&
                intent.getStringExtra("device") == link?.id &&
                prefs.getString("role", "") == "owner"
        ) {
            workspace(usage = true)
            return
        }
        if (intent.action == "recent" && intent.getStringExtra("device") == link?.id) {
            recent()
            return
        }
        if (intent.action == "project" && intent.getStringExtra("device") == link?.id) {
            val id = intent.getStringExtra("project").orEmpty()
            if (id.matches(Regex("[a-zA-Z0-9_-]{1,128}"))) {
                guarded { workspace(reload = true, project = id) }
                return
            }
        }
        if (intent.action == "settings") {
            settings()
            return
        }
        val id =
            if (intent.action == "thread" && intent.getStringExtra("device") == link?.id)
                intent.getStringExtra("thread")
            else null
        workspace(id)
    }

    override fun onResume() {
        super.onResume()
        resumed = true
        if (lock.locked) unlock()
        Recovery.sync(this)
        scheduleRefresh()
    }

    override fun onPause() {
        resumed = false
        main.removeCallbacks(tick)
        super.onPause()
    }

    private fun scheduleRefresh() {
        main.removeCallbacks(tick)
        if (resumed && panel != null && link != null) main.post(tick)
    }

    private val tick =
        object : Runnable {
            override fun run() {
                refresh()
                if (resumed && panel != null)
                    main.postDelayed(
                        this,
                        when {
                            checking() -> 800L
                            diagnostics != null || inbox != null -> 3000L
                            prefs.getString("connection", "").orEmpty().startsWith("已连接") -> 10000L
                            else -> 2500L
                        },
                    )
            }
        }

    private fun refresh() {
        if (panel == null || link == null) return
        if (soundInfo != null) {
            refreshSounds()
            return
        }
        if (inbox != null) {
            refreshRecent()
            return
        }
        val enabled = prefs.getBoolean("enabled", false)
        val system = getSystemService(NotificationManager::class.java).areNotificationsEnabled()
        val last = prefs.getLong("last", 0)
        val state =
            if (prefs.getString("role", "") == "reader") "只读设备"
            else if (!system) "系统通知未授权"
            else if (enabled) {
                val current = prefs.getString("connection", "正在连接").orEmpty()
                if (current.startsWith("已连接") && System.currentTimeMillis() - last !in 0L..45000L)
                    "心跳超时"
                else current
            } else "后台连接已关闭"
        val connected = state.startsWith("已连接")
        label?.text = state
        label?.setTextColor(if (connected) good else if (enabled) warning else muted)
        val notice = prefs.getString("notice", null)
        val hint =
            when {
                state == "等待网络恢复" -> "网络恢复后会自动连接，期间暂停重试。"
                state.startsWith("已断开") && diagnostics == null ->
                    prefs.getString("disconnectReason", null)
                state == "心跳超时" -> "可点「立即重连」，保留上次接收进度。"
                else -> null
            }
        status?.text =
            if (prefs.getString("role", "") == "reader") "仅可查看会话"
            else
                listOfNotNull(
                        "最近心跳  " + stamp(last),
                        hint,
                        notice?.takeIf { it.isNotEmpty() && (connected || !enabled) },
                    )
                    .joinToString("\n")
        reconnectButton?.visibility =
            if (enabled && system && state != "等待网络恢复" && (!connected || diagnostics != null))
                View.VISIBLE
            else View.GONE
        startButton?.text = if (enabled) "停止后台连接" else "开启后台通知"
        val pending = checking()
        val waiting = enabled && system && !connected
        testButton?.isEnabled = !pending && !waiting
        testButton?.alpha = if (pending || waiting) .6f else 1f
        testButton?.text =
            when {
                waiting -> "连接后可测试推送"
                pending -> "等待回包…"
                else -> "测试原生推送"
            }
        val result =
            when {
                !connected -> null
                !pending && !prefs.getBoolean("probeDone", true) -> "15 秒内没有收到回包，请检查连接"
                pending -> prefs.getString("probeResult", null)
                else ->
                    prefs.getString("probeResult", null)?.let {
                        val time = prefs.getLong("probeTime", 0)
                        (if (time > 0) "上次测试  " + stamp(time) else "上次测试") + "\n" + it
                    }
            }
        testNote?.visibility = if (result == null) View.GONE else View.VISIBLE
        testNote?.text = result
        if (diagnostics != null) refreshDiagnostics()
    }

    private fun stamp(time: Long): String {
        if (time == 0L) return "暂无"
        return SimpleDateFormat("MM-dd HH:mm:ss", Locale.ROOT).format(Date(time))
    }

    private fun checking() =
        !prefs.getBoolean("probeDone", true) &&
            SystemClock.elapsedRealtime() - prefs.getLong("probeStart", 0) in 0L..15000L

    private fun probe(current: Link) {
        if (checking()) return
        if (!nm.areNotificationsEnabled()) {
            systemNotifications()
            return
        }
        if (reminders.current("checks")?.importance == NotificationManager.IMPORTANCE_NONE) {
            channelSettings("checks")
            return
        }
        if (
            !prefs.getBoolean("enabled", false) ||
                !prefs.getString("connection", "").orEmpty().startsWith("已连接") ||
                System.currentTimeMillis() - prefs.getLong("last", 0) !in 0L..45000L
        ) {
            say("请先开启后台通知并等待连接")
            return
        }
        val id = java.util.UUID.randomUUID().toString().replace("-", "").take(24)
        prefs
            .edit()
            .putString("probe", id)
            .putLong("probeTime", System.currentTimeMillis())
            .putBoolean("probeDone", false)
            .putString("probeResult", "正在向电脑发送测试请求…")
            .putLong("probeStart", SystemClock.elapsedRealtime())
            .apply()
        refresh()
        Thread {
                val ok =
                    runCatching {
                            current
                                .call("native.test", JSONObject().put("testId", id))
                                .getBoolean("value")
                        }
                        .getOrDefault(false)
                runOnUiThread {
                    if (
                        prefs.getString("probe", "") == id && !prefs.getBoolean("probeDone", true)
                    ) {
                        prefs
                            .edit()
                            .putString(
                                "probeResult",
                                if (ok) "电脑已受理，正在等待手机收到…" else "未确认电脑受理，请检查网络",
                            )
                            .putBoolean("probeDone", !ok)
                            .apply()
                        if (!isDestroyed) refresh()
                    }
                }
            }
            .start()
    }

    private fun pairScreen(replace: Boolean = false) {
        repairing = replace
        pairingPage = true
        page().apply {
            if (link != null) add(button("返回连接设置") { if (!pairing) settings() }, 8, 44)
            add(text(if (replace) "重新配对" else "连接你的电脑", 27, ink, true), 22)
            add(text("在 Mac 菜单栏打开 ThreadKite，选择「配对手机」。也可从已配对的手机添加设备。", 15, muted), 10)
            add(
                button("扫描配对二维码", true) {
                    if (
                        checkSelfPermission(Manifest.permission.CAMERA) !=
                            PackageManager.PERMISSION_GRANTED
                    )
                        requestPermissions(arrayOf(Manifest.permission.CAMERA), 2)
                    else scan()
                },
                28,
                54,
            )
            val box = card()
            box.add(text("使用一次性链接", 16, ink, true))
            val field =
                EditText(this@MainActivity).apply {
                    hint = "粘贴 HTTPS 配对链接"
                    inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
                    isSaveEnabled = false
                    importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO
                    textSize = 15f
                    setSingleLine(true)
                    setTextColor(ink)
                    setHintTextColor(muted)
                    setPadding(dp(12), 0, dp(12), 0)
                    background = round(bg, 10)
                }
            box.add(field, 14, 50)
            box.add(button("连接电脑") { confirmPair(field.text.toString()) }, 8, 49)
            add(
                text(
                    "同一 Wi-Fi 下，原生应用需要系统信任的 HTTPS 证书。若电脑使用局域网自签证书，请在核对指纹后用支持该证书的浏览器连接。",
                    14,
                    muted,
                ),
                16,
            )
            add(text("邀请仅可使用一次，5 分钟内有效。请只连接自己信任的站点。", 13, muted), 16)
        }
    }

    private fun scan() {
        startActivityForResult(Intent(this, ScannerActivity::class.java), 3)
    }

    override fun onActivityResult(code: Int, result: Int, data: Intent?) {
        super.onActivityResult(code, result, data)
        if (code == AppLock.REQUEST) lock.result(result)
        if (code == DocumentSave.REQUEST) documents.selected(result, data)
        if (code == 3 && result == RESULT_OK && pairingPage) {
            val invite = data?.getStringExtra("invite").orEmpty()
            if (lock.locked) pendingScan = invite else confirmPair(invite)
        }
        if (code == 5) {
            val callback = picker ?: return
            if (result != RESULT_OK || data == null) {
                picker = null
                callback.onReceiveValue(null)
                return
            }
            readPicker(callback, data, screenshot)
        }
    }

    private fun readPicker(
        callback: ValueCallback<Array<Uri>>,
        data: Intent,
        image: Boolean,
        shared: Boolean = false,
    ) {
        // Cloud-backed providers can block even for a size query.
        pickerIO.execute {
            val files = runCatching { selectedFiles(data, image) }.getOrNull()
            main.post {
                if (picker !== callback || isDestroyed) return@post
                picker = null
                if (shared && data !== incoming) {
                    callback.onReceiveValue(null)
                    return@post
                }
                if (files == null)
                    say(
                        if (image) "请选取 12 MiB 以内的 PNG、JPEG 或 WebP 图片"
                        else "请选择最多 8 个可读取的文件，单个不超过 512 MiB，合计不超过 1 GiB。云文件请先保存到本机。"
                    )
                callback.onReceiveValue(files)
                if (shared && files != null && data === incoming) {
                    incoming = null
                    shareHint()
                }
            }
        }
    }

    private fun selectedFiles(data: Intent, image: Boolean): Array<Uri> {
        val files = linkedSetOf<Uri>()
        val max = if (image) 1 else WorkspacePolicy.maxFiles
        data.data?.let { files.add(it) }
        data.clipData?.let { clip ->
            require(clip.itemCount <= max)
            repeat(clip.itemCount) { files.add(requireNotNull(clip.getItemAt(it).uri)) }
        }
        require(files.size in 1..max)
        var total = 0L
        for (uri in files) {
            require(uri.scheme == "content" && !uri.authority.isNullOrEmpty())
            val mime = contentResolver.getType(uri)
            if (image) require(mime in WorkspacePolicy.imageTypes)
            require(mime != android.provider.DocumentsContract.Document.MIME_TYPE_DIR)
            val size =
                requireNotNull(contentResolver.openAssetFileDescriptor(uri, "r")).use { fd ->
                    if (fd.length >= 0) fd.length
                    else {
                        val field = android.provider.OpenableColumns.SIZE
                        contentResolver.query(uri, arrayOf(field), null, null, null)?.use { c ->
                            if (c.moveToFirst() && !c.isNull(0)) c.getLong(0) else -1L
                        } ?: -1L
                    }
                }
            require(WorkspacePolicy.validSize(size, total, image))
            total += size
        }
        return files.toTypedArray()
    }

    override fun onRequestPermissionsResult(
        code: Int,
        permissions: Array<out String>,
        results: IntArray,
    ) {
        super.onRequestPermissionsResult(code, permissions, results)
        if (results.firstOrNull() != PackageManager.PERMISSION_GRANTED) {
            say("未授权，可在系统设置中开启")
            return
        }
        if (code == 2) scan() else if (code == 4) startMonitor()
    }

    private fun say(value: String) {
        Toast.makeText(this, value, Toast.LENGTH_LONG).show()
    }

    private fun confirmPair(input: String) {
        if (pairing) return
        val invitation = runCatching { Link.invite(this, input) }.getOrNull()
        if (invitation == null) {
            say("请使用电脑生成的完整 HTTPS 配对链接")
            return
        }
        AlertDialog.Builder(this)
            .setTitle("信任这台电脑？")
            .setMessage(invitation.origin + "\n\n此站点会提供远程控制页面。请核对域名。")
            .setNegativeButton("取消", null)
            .setPositiveButton("确认连接") { _, _ ->
                val replaceSlot = if (repairing && link != null) profile.slot else null
                pairing = true
                say("正在验证邀请…")
                Thread {
                        val work = runCatching {
                            val response =
                                invitation.call(
                                    "claim",
                                    JSONObject().put("name", "ThreadKite Android"),
                                )
                            val result = response.getJSONObject("value")
                            val current = Link(invitation.origin, result.getString("token"))
                            check(current.id == invitation.id)
                            val role = result.optString("role", "reader")
                            val saved = Profile(this, "station-" + java.util.UUID.randomUUID())
                            saved.save(current, role)
                            saved to current
                        }
                        runOnUiThread {
                            pairing = false
                            if (!isDestroyed)
                                work
                                    .onSuccess { changeSite(it.first, it.second, replaceSlot) }
                                    .onFailure {
                                        say(
                                            if (it is Denied) "邀请已用过、过期或设备时间不准，请生成新邀请"
                                            else "连接失败，请检查地址、证书和网络"
                                        )
                                    }
                        }
                    }
                    .start()
            }
            .present()
    }

    private fun startMonitor(reconnect: Boolean = false) {
        if (link == null || prefs.getString("role", "") == "reader") return
        if (reconnect && !prefs.getBoolean("enabled", false)) return
        if (
            Build.VERSION.SDK_INT >= 33 &&
                checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) !=
                    PackageManager.PERMISSION_GRANTED
        ) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), 4)
            return
        }
        if (!getSystemService(NotificationManager::class.java).areNotificationsEnabled()) {
            systemNotifications()
            return
        }
        if (!reconnect) prefs.edit().putBoolean("enabled", true).apply()
        val service = Intent(this, Monitor::class.java)
        if (reconnect) service.action = "reconnect"
        runCatching { startForegroundService(service) }
            .onFailure {
                prefs.edit().putString("connection", "系统暂时限制后台启动").apply()
                say("系统未允许启动后台服务，请返回应用后重试")
            }
        refresh()
    }

    private fun addReconnect(card: LinearLayout) {
        reconnectButton =
            button("立即重连") {
                    startMonitor(reconnect = true)
                    reconnectButton?.isEnabled = false
                    main.postDelayed({ reconnectButton?.isEnabled = true }, 1500)
                }
                .also { card.add(it, 6, 48) }
    }

    private fun stopMonitor() {
        profile.stopNotices()
        StatusWidget.refresh(this)
        Recovery.sync(this)
        refresh()
    }

    private fun systemNotifications() {
        runCatching {
            startActivity(
                Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                    .putExtra(Settings.EXTRA_APP_PACKAGE, packageName)
            )
        }
    }

    private fun recent() {
        page().apply {
            add(text("最近提醒", 27, ink, true), 22)
            add(text("仅在本机保留 24 小时内的 32 个会话。待处理提醒优先，当前状态以会话为准。", 14, muted), 6)
            add(button("返回连接设置") { settings() }, 12, 46)
            add(button("通知与断线记录") { deliveryLog() }, 8, 46)
            inbox =
                LinearLayout(this@MainActivity).also {
                    it.orientation = LinearLayout.VERTICAL
                    add(it)
                }
        }
        refreshRecent()
    }

    private fun refreshRecent() {
        val view = inbox ?: return
        val version = prefs.getString("recent", "").orEmpty()
        if (inboxVersion == version) return
        inboxVersion = version
        Thread {
                val entries = profile.recent()
                runOnUiThread {
                    if (isDestroyed || inbox !== view || inboxVersion != version)
                        return@runOnUiThread
                    view.removeAllViews()
                    if (entries.isEmpty()) {
                        view.card().add(text("暂无任务提醒", 16, muted))
                        return@runOnUiThread
                    }
                    for (item in entries) {
                        val color =
                            when (item.channel) {
                                "requests" -> accent
                                "errors" -> warning
                                else -> good
                            }
                        val row = view.card()
                        row.add(text(item.title + "  ›", 16, color, true))
                        row.add(
                            text(stamp(item.at) + "  ·  会话 " + item.thread.takeLast(6), 14, muted),
                            5,
                        )
                        if (item.receipt.isNotBlank()) row.add(text(item.receipt, 14, muted), 4)
                        row.isFocusable = true
                        row.setOnClickListener {
                            nm.cancel(
                                profile.tag("task:" + item.thread),
                                if (item.channel == "requests") 2 else 3,
                            )
                            workspace(item.thread)
                        }
                    }
                    view.add(
                        button("清空最近提醒") {
                            AlertDialog.Builder(this@MainActivity)
                                .setTitle("清空本机的提醒记录？")
                                .setMessage("电脑上的任务和会话将保留。")
                                .setNegativeButton("取消", null)
                                .setPositiveButton("清空") { _, _ ->
                                    profile.clearRecent()
                                    StatusWidget.refresh(this@MainActivity)
                                    prefs.edit().remove("delivery").apply()
                                    channels.keys.forEach {
                                        nm.cancel(profile.tag("summary:" + it), 4)
                                    }
                                    refreshRecent()
                                }
                                .present()
                        },
                        18,
                        48,
                    )
                }
            }
            .start()
    }

    private fun channelSettings(key: String) {
        val id = reminders.id(key)
        if (nm.getNotificationChannel(id) == null) {
            systemNotifications()
            return
        }
        runCatching {
                startActivity(
                    Intent(Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS)
                        .putExtra(Settings.EXTRA_APP_PACKAGE, packageName)
                        .putExtra(Settings.EXTRA_CHANNEL_ID, id)
                )
            }
            .onFailure { systemNotifications() }
    }

    private fun chooseReminders() {
        if (!nm.areNotificationsEnabled()) return systemNotifications()
        val keys = reminders.choices()
        if (keys.isEmpty()) {
            say("请先在系统设置中开启需要的通知类别")
            return
        }
        val checked = BooleanArray(keys.size) { reminders.suggested(keys[it]) }
        AlertDialog.Builder(this)
            .setTitle("选择使用加强提醒的类别")
            .setMultiChoiceItems(keys.map { channels.getValue(it) }.toTypedArray(), checked) {
                _,
                i,
                on ->
                checked[i] = on
            }
            .setNegativeButton("取消", null)
            .setPositiveButton("应用选择") { _, _ ->
                if (!lock.locked && soundInfo != null) {
                    reminders.select(keys, checked)
                    refreshSounds()
                }
            }
            .present()
    }

    private fun sounds() {
        reminders.register()
        page().apply {
            add(text("声音与振动", 27, ink, true), 20)
            val info = card()
            soundInfo = text("").also { info.add(it) }
            info.add(text("点击类别调整铃声和振动。测试仅在本机显示，连续提醒可能被系统减弱。", 14, muted), 8)
            if (reminders.legacy.isNotEmpty()) {
                info.add(
                    text("升级后保留原设置。选中的类别将使用新的系统通知类别，取消勾选可切回原类别。已关闭的类别不会切换。此选择对所有站点生效。", 14, muted),
                    10,
                )
                info.add(button("选择加强提醒", true) { chooseReminders() }, 12, 48)
            }
            for ((key, title) in channels) {
                val group = card()
                val row = button(title + "   ›") { channelSettings(key) }
                row.gravity = Gravity.START or Gravity.CENTER_VERTICAL
                row.setPadding(0, 0, 0, 0)
                group.add(row, 0, 48)
                soundRows[key] = text("", 14, muted).also { group.add(it, 2) }
                if (key != "connection") {
                    val testTitle =
                        when (key) {
                            "checks" -> "测试连接提醒"
                            "quota" -> "测试额度提醒"
                            else -> "测试" + title
                        }
                    group.add(
                        button(testTitle) {
                            when {
                                !nm.areNotificationsEnabled() -> systemNotifications()
                                !prefs.getBoolean(key, true) -> say("请先在「任务提醒」中开启此类别")
                                reminders.current(key)?.importance ==
                                    NotificationManager.IMPORTANCE_NONE -> channelSettings(key)
                                else -> say(reminders.preview(key))
                            }
                        },
                        8,
                        48,
                    )
                    group.add(
                        button("振动模式") {
                            val options = reminders.patterns.keys.toTypedArray()
                            AlertDialog.Builder(this@MainActivity)
                                .setTitle("$title · 振动模式")
                                .setSingleChoiceItems(options, reminders.pattern(key)) { dialog, i
                                    ->
                                    if (!reminders.choosePattern(key, i)) say("请在系统中检查通知类别是否已开启")
                                    dialog.dismiss()
                                    refreshSounds()
                                }
                                .setNegativeButton("取消", null)
                                .present()
                        },
                        6,
                        46,
                    )
                }
            }
            add(button("系统通知设置") { systemNotifications() }, 14, 48)
            add(button("返回连接设置") { settings() }, 8, 48)
        }
        refreshSounds()
    }

    private fun refreshSounds() {
        val defaultMuted = reminders.defaultMuted()
        val status = reminders.deviceStatus() + if (defaultMuted) "\n系统默认通知铃声为空" else ""
        soundInfo?.let { if (it.text != status) it.text = status }
        for ((key, row) in soundRows) {
            val channel = reminders.current(key)
            val disabled = key != "connection" && !prefs.getBoolean(key, true)
            val mode =
                when {
                    key !in reminders.legacy -> ""
                    reminders.selected(key) -> "加强 · "
                    else -> "原类别 · "
                }
            val state =
                if (disabled) "当前站点已关闭此类任务提醒" else mode + reminders.describe(channel, defaultMuted)
            if (row.text != state) row.text = state
            row.setTextColor(
                if (
                    disabled ||
                        channel?.importance == NotificationManager.IMPORTANCE_NONE ||
                        (key != "connection" &&
                            (channel == null ||
                                channel.importance < NotificationManager.IMPORTANCE_DEFAULT ||
                                channel.sound == null ||
                                !channel.shouldVibrate()))
                )
                    warning
                else muted
            )
        }
    }

    private fun deliveryLog() {
        val rows =
            prefs.getString("delivery", "").orEmpty().lines().mapNotNull {
                val time = it.substringBefore('|').toLongOrNull() ?: return@mapNotNull null
                if (System.currentTimeMillis() - time !in 0L..Alerts.lifetime) null
                else stamp(time) + "  " + it.substringAfter('|')
            }
        AlertDialog.Builder(this)
            .setTitle("通知与断线记录")
            .setMessage(
                "本机保留 24 小时内最近 50 条。提交系统后，能否响铃仍由系统决定。\n\n" +
                    rows.joinToString("\n\n").ifBlank { "暂无记录" }
            )
            .setNeutralButton("清空") { _, _ -> prefs.edit().remove("delivery").apply() }
            .setPositiveButton("关闭", null)
            .present()
    }

    private fun scheduleSettings() {
        val box =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                setPadding(dp(22), dp(10), dp(22), dp(16))
            }
        fun choose(
            label: String,
            values: List<Int>,
            selected: Int,
            format: (Int) -> String,
        ): () -> Int {
            box.add(text(label, 14, muted), 10)
            val spinner = Spinner(this)
            spinner.adapter =
                ArrayAdapter(
                    this,
                    android.R.layout.simple_spinner_dropdown_item,
                    values.map(format),
                )
            spinner.setSelection(values.indexOf(selected).coerceAtLeast(0))
            box.add(spinner, 2, 48)
            return { values[spinner.selectedItemPosition] }
        }
        val count =
            choose("新审批和提问的重复次数", (0..5).toList(), prefs.getInt("repeats", 0)) {
                if (it == 0) "不重复" else "$it 次"
            }
        val interval =
            choose("间隔", listOf(1, 3, 5, 10, 15, 30, 60), prefs.getInt("interval", 5)) { "$it 分钟" }
        fun hour(label: String, key: String) =
            choose(label, (-1..23).toList(), prefs.getInt(key, -1)) {
                if (it < 0) "关闭" else "%02d:00".format(it)
            }
        val start = hour("免打扰开始", "quietStart")
        val end = hour("结束", "quietEnd")
        box.add(text("按手机本地时间计算，可跨午夜。免打扰期间仅保留记录。已解决的请求不会继续提醒。", 14, muted), 8)
        AlertDialog.Builder(this)
            .setTitle("重复提醒与免打扰")
            .setView(ScrollView(this).apply { addView(box) })
            .setNegativeButton("取消", null)
            .setPositiveButton("保存") { _, _ ->
                if ((start() < 0) != (end() < 0) || start() >= 0 && start() == end()) {
                    say("请同时选择不同的起止时间，或同时关闭")
                    return@setPositiveButton
                }
                prefs
                    .edit()
                    .putInt("repeats", count())
                    .putInt("interval", interval())
                    .putInt("quietStart", start())
                    .putInt("quietEnd", end())
                    .apply()
                profile
                    .recent()
                    .filter { it.channel == "requests" }
                    .forEach { e ->
                        profile.changeAlert(e.thread, e.at) {
                            ReminderSchedule.next(
                                it,
                                System.currentTimeMillis(),
                                interval(),
                                count(),
                            )
                        }
                    }
                if (prefs.getBoolean("enabled", false)) startMonitor(true)
            }
            .present()
    }

    private fun diagnose() {
        page().apply {
            add(text("连接诊断", 27, ink, true), 22)
            val info = card()
            label = text("", 17, accent, true).also { info.add(it) }
            status = text("", 14, muted).also { info.add(it, 8) }
            diagnostics = text("", 14, muted).also { info.add(it, 6) }
            addReconnect(info)
            add(
                button("应用信息与电池设置", true) {
                    runCatching {
                            startActivity(
                                Intent(
                                    Settings.ACTION_APPLICATION_DETAILS_SETTINGS,
                                    Uri.parse("package:$packageName"),
                                )
                            )
                        }
                        .onFailure { say("请在系统设置中打开 ThreadKite 的应用信息") }
                },
                14,
                48,
            )
            val hint =
                when (Build.MANUFACTURER.lowercase()) {
                    "oppo",
                    "realme",
                    "oneplus" -> "请检查「耗电管理」的后台活动和自启动。"
                    "xiaomi",
                    "redmi",
                    "poco" -> "请检查自启动、应用智能省电和锁屏清理。"
                    "huawei",
                    "honor" -> "请检查「应用启动管理」的自启动、关联启动和后台活动。"
                    "vivo",
                    "iqoo" -> "请检查「后台耗电管理」和自启动。"
                    else -> "请检查应用的电池用量和后台活动权限。"
                }
            add(text("${Build.MANUFACTURER} · $hint 系统强行停止应用后需手动打开。", 14, muted), 12)
            add(button("通知与断线记录") { deliveryLog() }, 10, 48)
            val system = card()
            system.add(text("系统通知类别", 16, ink, true))
            system.add(button("声音与振动") { sounds() }, 8, 48)
            system.add(text("点击一行调整声音、横幅或锁屏显示。", 13, muted), 5)
            for ((id, _) in channels) {
                val b = button("") { channelSettings(id) }
                b.textSize = 15f
                b.gravity = Gravity.START or Gravity.CENTER_VERTICAL
                channelButtons[id] = b
                system.add(b, 0, 48)
            }
            add(button("系统通知设置") { systemNotifications() }, 12, 48)
            add(button("返回连接设置") { settings() }, 10, 48)
        }
        refresh()
    }

    private fun refreshDiagnostics() {
        val pm = getSystemService(PowerManager::class.java)
        val restricted = getSystemService(ActivityManager::class.java).isBackgroundRestricted
        val lines = mutableListOf<String>()
        val offline = prefs.getLong("disconnectedAt", 0)
        val gap = prefs.getLong("gapAt", 0)
        if (prefs.getString("connection", "")?.endsWith("HTTPS") == true)
            lines.add("正在用 HTTPS 长轮询接收提醒，会自动重试 WebSocket。")
        if (offline > 0) {
            lines.add("最近断线  " + stamp(offline))
            prefs.getString("disconnectReason", null)?.let { lines.add("原因  " + it) }
            val elapsed = prefs.getLong("recoveryMs", -1)
            if (elapsed >= 0)
                lines.add("恢复用时  " + if (elapsed < 1000) "$elapsed ms" else "${elapsed / 1000} 秒")
        }
        val latency = prefs.getLong("latency", -1L)
        if (latency >= 0) {
            val quality = if (latency < 200) "良好" else if (latency < 700) "一般" else "偏慢"
            lines.add("最近连接往返  $latency ms · $quality")
        }
        if (gap > 0) lines.add("可能漏收  " + stamp(gap))
        lines.add("省电模式  " + if (pm.isPowerSaveMode) "开启" else "关闭")
        lines.add("系统后台限制  " + if (restricted) "已开启" else "未检测到")
        lines.add("电池优化  " + if (pm.isIgnoringBatteryOptimizations(packageName)) "已豁免" else "未豁免")
        diagnostics?.text = lines.joinToString("\n")
        for ((id, b) in channelButtons) {
            val level = reminders.current(id)?.importance
            val state =
                when {
                    !nm.areNotificationsEnabled() -> "系统未授权"
                    level == null -> "尚未启用"
                    level == NotificationManager.IMPORTANCE_NONE -> "系统已关闭"
                    level < NotificationManager.IMPORTANCE_DEFAULT -> "静默"
                    level >= NotificationManager.IMPORTANCE_HIGH -> "高优先级"
                    else -> "常规"
                }
            b.text = channels[id] + "  ·  " + state + "   ›"
            b.setTextColor(if (level == 0 || !nm.areNotificationsEnabled()) warning else accent)
        }
    }

    private fun settings() {
        pairingPage = false
        repairing = false
        val current = link ?: return
        page().apply {
            add(text("连接与通知", 27, ink, true), 24)
            val card = card()
            label = text("", 17, accent, true).also { card.add(it) }
            card.add(text(current.origin, 14, muted), 6)
            status = text("", 14, muted).also { card.add(it, 10) }
            if (prefs.getString("role", "") != "reader") addReconnect(card)
            add(button("打开会话", true) { workspace() }, 18, 52)
            add(button("电脑与站点") { sites() }, 10, 46)
            add(button("版本与更新") { updates(current) }, 8, 46)
            add(
                button("工作区字号  ·  ${displayPrefs.getInt("zoom",100)}%") {
                    val sizes = listOf(85, 100, 115, 130, 150)
                    AlertDialog.Builder(this@MainActivity)
                        .setTitle("工作区字号")
                        .setItems(sizes.map { "$it%" }.toTypedArray()) { _, i ->
                            displayPrefs.edit().putInt("zoom", sizes[i]).apply()
                            web?.settings?.textZoom = sizes[i]
                            settings()
                        }
                        .present()
                },
                8,
                46,
            )
            add(
                button("代码字号  ·  ${displayPrefs.getInt("codeSize",14)} sp") {
                    val sizes = listOf(12, 14, 16, 18, 20)
                    AlertDialog.Builder(this@MainActivity)
                        .setTitle("代码字号")
                        .setItems(sizes.map { "$it sp" }.toTypedArray()) { _, i ->
                            displayPrefs.edit().putInt("codeSize", sizes[i]).apply()
                            web?.let { styleCode(it) }
                            settings()
                        }
                        .present()
                },
                8,
                46,
            )
            add(
                button("应用锁  ·  " + if (lock.enabled) "已开启" else "未开启") {
                    lock.toggle {
                        privacy()
                        settings()
                    }
                },
                8,
                46,
            )
            if (prefs.getString("role", "") != "reader") {
                startButton =
                    button("") {
                            if (prefs.getBoolean("enabled", false)) stopMonitor()
                            else startMonitor()
                        }
                        .also { add(it, 10, 50) }
                val quick = LinearLayout(this@MainActivity)
                fun action(b: Button) {
                    quick.addView(b, LinearLayout.LayoutParams(0, dp(50), 1f))
                }
                action(button("最近提醒") { recent() })
                quick.addView(View(this@MainActivity), dp(10), 1)
                action(button("连接诊断") { diagnose() })
                add(quick, 10)
                add(button("声音与振动") { sounds() }, 10, 48)
                if (reminders.legacy.any { !reminders.selected(it) } && !reminders.configured)
                    add(text("升级后保留原通知设置。点「声音与振动」选择加强提醒。", 14, muted), 8)
                val test = card()
                testButton = button("测试原生推送", true) { probe(current) }.also { test.add(it, 0, 48) }
                testNote = text("", 14, ink).also { test.add(it, 10) }
                val events = card()
                events.add(text("任务提醒", 15, muted, true))

                val eventsForRole =
                    mutableListOf("requests" to "审批与提问", "errors" to "任务失败", "results" to "本轮结束")
                if (prefs.getString("role", "") == "owner")
                    eventsForRole.add("quota" to "接收已订阅的额度通知")
                for ((key, title) in eventsForRole) {
                    val toggle =
                        Switch(this@MainActivity).apply {
                            text = title
                            textSize = 16f
                            setTextColor(ink)
                            isChecked = prefs.getBoolean(key, true)
                            setOnCheckedChangeListener { _, v ->
                                prefs.edit().putBoolean(key, v).apply()
                                if (key == "requests" && prefs.getBoolean("enabled", false))
                                    startMonitor(true)
                            }
                        }
                    events.add(toggle, 0, 48)
                }
                add(button("重复提醒与免打扰") { scheduleSettings() }, 10, 48)
                add(text("各站点共用一条常驻通知。已开启的连接会在设备重启解锁或升级后尝试恢复。", 14, muted), 14)
            } else add(text("只读设备可查看会话，不接收任务通知。", 14, muted), 14)
            add(
                button("清除所有站点与本机数据") {
                    AlertDialog.Builder(this@MainActivity)
                        .setTitle("清除本机全部配对？")
                        .setMessage("本机缓存和草稿将清除。请在机主设备上撤销此设备的访问权限。")
                        .setNegativeButton("取消", null)
                        .setPositiveButton("清除") { _, _ ->
                            stopMonitor()
                            getSystemService(NotificationManager::class.java).cancelAll()
                            getSystemService(ActivityManager::class.java).clearApplicationUserData()
                        }
                        .present()
                },
                18,
                48,
            )
        }
        refresh()
    }

    private fun guarded(next: () -> Unit) {
        val view = web ?: return next()
        view.evaluateJavascript("window.threadKiteState?.dirty ?? true") { result ->
            if (isDestroyed || lock.locked || view !== web) return@evaluateJavascript
            if (result == "false") next()
            else
                AlertDialog.Builder(this)
                    .setTitle("离开当前会话？")
                    .setMessage("未发送的附件和截图不会保留，当前传输会中断。文字草稿已在此站点本地保存。")
                    .setNegativeButton("留在这里") { _, _ -> workspace() }
                    .setPositiveButton("继续") { _, _ -> if (view === web && !lock.locked) next() }
                    .present()
        }
    }

    private fun pinProject() {
        val site = link ?: return
        val shortcuts = getSystemService(android.content.pm.ShortcutManager::class.java)
        if (!shortcuts.isRequestPinShortcutSupported) {
            say("当前桌面不支持固定快捷方式")
            return
        }
        Thread {
                val choices =
                    runCatching {
                            val array =
                                site.call("home").getJSONObject("value").getJSONArray("projects")
                            List(array.length()) { array.getJSONObject(it) }
                                .filter {
                                    it.optString("id").matches(Regex("[a-zA-Z0-9_-]{1,128}"))
                                }
                        }
                        .getOrDefault(emptyList())
                runOnUiThread {
                    if (!resumed || lock.locked || isDestroyed || site !== link)
                        return@runOnUiThread
                    if (choices.isEmpty()) {
                        say("当前站点没有可固定的项目")
                        return@runOnUiThread
                    }
                    AlertDialog.Builder(this)
                        .setTitle("选择项目，名称将在桌面显示")
                        .setItems(choices.map { it.optString("name") }.toTypedArray()) { _, i ->
                            val item = choices[i]
                            val id = item.getString("id")
                            val intent =
                                Intent(this, MainActivity::class.java)
                                    .setAction("project")
                                    .putExtra("slot", profile.slot)
                                    .putExtra("device", site.id)
                                    .putExtra("project", id)
                            runCatching {
                                    val shortcut =
                                        android.content.pm.ShortcutInfo.Builder(
                                                this,
                                                profile.slot + "-" + id,
                                            )
                                            .setShortLabel(item.getString("name"))
                                            .setIcon(
                                                android.graphics.drawable.Icon.createWithResource(
                                                    this,
                                                    R.mipmap.ic_launcher,
                                                )
                                            )
                                            .setIntent(intent)
                                            .build()
                                    shortcuts.requestPinShortcut(shortcut, null)
                                }
                                .onFailure { say("无法固定项目，请检查桌面设置") }
                        }
                        .present()
                }
            }
            .start()
    }

    private fun sites() {
        val here = profile.slot
        val options =
            stations.saved().mapNotNull { slot ->
                val saved = Profile(this, slot)
                saved.read()?.let { saved to it }
            }
        val names =
            options.map { (saved, site) ->
                (if (saved.slot == here) "当前  " else "") +
                    site.origin +
                    "  ·  " +
                    site.id.takeLast(4) +
                    if (saved.slot in stations.enabled()) " · 后台已开启" else ""
            } + listOf("添加电脑或站点", "重新配对当前站点", "移除当前站点", "固定常用项目到桌面")
        AlertDialog.Builder(this)
            .setTitle("各站点可分别开启后台通知")
            .setItems(names.toTypedArray()) { _, i ->
                when (i) {
                    options.size + 3 -> pinProject()
                    options.size -> guarded { pairScreen() }
                    options.size + 1 -> guarded { pairScreen(true) }
                    options.size + 2 ->
                        AlertDialog.Builder(this)
                            .setTitle("移除本机的当前站点？")
                            .setMessage("会清除该站点的本机凭据。请同时在电脑端撤销此设备。")
                            .setNegativeButton("取消", null)
                            .setPositiveButton("移除") { _, _ ->
                                guarded {
                                    val other = options.firstOrNull { it.first.slot != here }
                                    if (other != null) changeSite(other.first, other.second, here)
                                    else {
                                        disconnectSite()
                                        stopMonitor()
                                        stations.remove(here)
                                        profile = Profile(this)
                                        link = null
                                        pairScreen()
                                    }
                                }
                            }
                            .present()
                    else -> {
                        val (saved, site) = options[i]
                        if (saved.slot == here) workspace()
                        else guarded { changeSite(saved, site, null) }
                    }
                }
            }
            .setNegativeButton("关闭", null)
            .present()
    }

    private fun disconnectSite() {
        incoming = null
        shareText = null
        picker?.onReceiveValue(null)
        picker = null
        documents.detach()
        web?.let {
            root.removeView(it)
            it.destroy()
        }
        web = null
    }

    private fun changeSite(saved: Profile, site: Link, replacing: String?) {
        val first = link == null
        if (!first) disconnectSite()
        if (replacing != null) stopMonitor()
        stations.activate(saved.slot, replacing)
        profile = saved
        link = site
        settings()
        Recovery.sync(this)
    }

    private fun updates(site: Link) {
        val installed =
            packageManager.getPackageInfo(packageName, PackageManager.GET_SIGNING_CERTIFICATES)
        val signer =
            installed.signingInfo?.apkContentsSigners?.singleOrNull()?.let {
                java.security.MessageDigest.getInstance("SHA-256")
                    .digest(it.toByteArray())
                    .joinToString("") { b -> "%02x".format(b) }
            }
        val title = "Android " + installed.versionName
        val owner = prefs.getString("role", "") == "owner"
        val note = text(if (owner) "正在检查电脑随附的版本…" else "请联系机主获取相同签名的安装包。")
        val content =
            LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                setPadding(dp(22), dp(14), dp(22), dp(10))
                add(note)
                add(text("本机签名 SHA-256\n" + (signer ?: "未报告"), 12, muted), 12)
            }
        val dialog =
            AlertDialog.Builder(this)
                .setTitle(title)
                .setView(ScrollView(this).apply { addView(content) })
                .setNegativeButton("关闭", null)
                .present()
        if (!owner || !dialog.isShowing) return
        Thread {
                val health =
                    runCatching { site.call("connection.health").getJSONObject("value") }
                        .getOrNull()
                runOnUiThread {
                    if (!dialog.isShowing || site !== link || isDestroyed || lock.locked)
                        return@runOnUiThread
                    val apk = health?.optString("android").orEmpty()
                    val matches = signer != null && signer == health?.optString("androidSigner")
                    val changes = health?.optString("androidChanges").orEmpty().take(500)
                    note.text =
                        when {
                            health == null -> "无法读取版本，请检查电脑连接。"
                            apk.isBlank() -> "电脑未提供可核对版本的正式 APK。"
                            !matches -> "随附 Android $apk。签名不同或无法确认，请保留原应用并核对安装来源。"
                            WorkspacePolicy.newer(apk, installed.versionName.orEmpty()) ->
                                "可升级至 $apk · 签名指纹一致\n$changes"
                            else -> "随附 Android $apk · 暂无更高版本\n$changes"
                        }
                    if (matches && WorkspacePolicy.newer(apk, installed.versionName.orEmpty())) {
                        if (health.has("androidSHA256") && health.has("androidBytes")) {
                            var verified: Uri? = null
                            lateinit var install: Button
                            install =
                                button("下载并校验安装包", true) {
                                    val uri = verified
                                    if (uri == null) {
                                        install.isEnabled = false
                                        val screen = this
                                        Thread {
                                                val result = runCatching {
                                                    UpdateProvider.download(
                                                        applicationContext,
                                                        site,
                                                        health,
                                                    ) { pct ->
                                                        runOnUiThread {
                                                            if (dialog.isShowing)
                                                                install.text = "正在校验下载  $pct%"
                                                        }
                                                    }
                                                }
                                                screen.runOnUiThread {
                                                    if (
                                                        dialog.isShowing &&
                                                            site === link &&
                                                            !isDestroyed &&
                                                            !lock.locked
                                                    ) {
                                                        verified = result.getOrNull()
                                                        install.isEnabled = true
                                                        install.text =
                                                            if (verified != null) "交给系统安装"
                                                            else "重新下载"
                                                        note.text =
                                                            if (verified != null)
                                                                "Android $apk 的文件摘要、签名、包名与版本已核对。请在系统界面确认覆盖安装。"
                                                            else "下载或校验失败。请检查连接和安装来源。"
                                                    }
                                                }
                                            }
                                            .start()
                                    } else if (!packageManager.canRequestPackageInstalls()) {
                                        runCatching {
                                                startActivity(
                                                    Intent(
                                                        Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                                                        Uri.parse("package:$packageName"),
                                                    )
                                                )
                                            }
                                            .onFailure { say("请在系统设置中允许来自此应用的安装") }
                                    } else {
                                        runCatching {
                                                startActivity(
                                                    Intent(Intent.ACTION_VIEW)
                                                        .setDataAndType(
                                                            uri,
                                                            "application/vnd.android.package-archive",
                                                        )
                                                        .addFlags(
                                                            Intent.FLAG_GRANT_READ_URI_PERMISSION
                                                        )
                                                )
                                            }
                                            .onFailure { say("未找到系统安装器，请从设备与通知下载") }
                                    }
                                }
                            content.add(install, 14, 48)
                        }
                        content.add(
                            button("打开设备与通知下载") {
                                dialog.dismiss()
                                workspace(devices = true)
                            },
                            14,
                            48,
                        )
                    }
                    val releases = health?.optString("releases").orEmpty()
                    if (
                        Regex("https://github\\.com/[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+/releases/latest")
                            .matches(releases)
                    ) {
                        val result = text("", 15, ink)
                        result.visibility = View.GONE
                        content.add(result, 12)
                        lateinit var check: Button
                        check =
                            button("检查 GitHub 上的 Android 版本") {
                                if (!check.isEnabled) return@button
                                check.isEnabled = false
                                check.alpha = .6f
                                result.visibility = View.VISIBLE
                                result.text = "电脑正在检查最新正式版…"
                                Thread {
                                        val version =
                                            runCatching {
                                                    site.call("release.android").getString("value")
                                                }
                                                .getOrNull()
                                        runOnUiThread {
                                            if (
                                                !dialog.isShowing ||
                                                    site !== link ||
                                                    isDestroyed ||
                                                    lock.locked
                                            )
                                                return@runOnUiThread
                                            check.isEnabled = true
                                            check.alpha = 1f
                                            result.text =
                                                WorkspacePolicy.releaseMessage(
                                                    version,
                                                    installed.versionName.orEmpty(),
                                                )
                                        }
                                    }
                                    .start()
                            }
                        content.add(check, 10, 48)
                        content.add(
                            button("查看更新说明") {
                                runCatching {
                                        startActivity(
                                            Intent(Intent.ACTION_VIEW, Uri.parse(releases))
                                        )
                                    }
                                    .onFailure { say("找不到浏览器") }
                            },
                            6,
                            44,
                        )
                    }
                }
            }
            .start()
    }

    // Accept temporary read grants only. Selection still requires a user gesture
    // in a writable conversation; no URI or invitation is passed to JavaScript.
    @Suppress("DEPRECATION")
    private fun acceptShare(intent: Intent) {
        // An invalid replacement must never offer the previous sender's data.
        incoming = null
        shareText = null
        val files =
            runCatching {
                    val items = linkedSetOf<Uri>()
                    if (intent.action == Intent.ACTION_SEND_MULTIPLE)
                        items.addAll(
                            intent.getParcelableArrayListExtra<Uri>(Intent.EXTRA_STREAM).orEmpty()
                        )
                    else intent.getParcelableExtra<Uri>(Intent.EXTRA_STREAM)?.let { items.add(it) }
                    intent.clipData?.let { clip ->
                        require(clip.itemCount <= WorkspacePolicy.maxFiles)
                        repeat(clip.itemCount) { clip.getItemAt(it).uri?.let(items::add) }
                    }
                    require(
                        items.size <= WorkspacePolicy.maxFiles &&
                            items.all { it.scheme == "content" && !it.authority.isNullOrEmpty() }
                    )
                    items.toList()
                }
                .getOrNull()
        if (files.isNullOrEmpty()) {
            val text =
                runCatching { intent.getCharSequenceExtra(Intent.EXTRA_TEXT)?.toString()?.trim() }
                    .getOrNull()
                    .orEmpty()
            if (
                files == null ||
                    text.isEmpty() ||
                    text.toByteArray().size > 32000 ||
                    Regex("[a-fA-F0-9]{32}\\.[a-fA-F0-9]{64}").containsMatchIn(text)
            ) {
                say("请选择不超过 8 个本机文件或一段普通文字")
                return
            }
            shareText = text
        } else {
            val clip = ClipData.newRawUri("shared", files.first())
            files.drop(1).forEach { clip.addItem(ClipData.Item(it)) }
            incoming = Intent().apply { clipData = clip }
        }
        say("选择目标会话后点「导入分享」，核对草稿后再发送")
    }

    private fun shareHint() {
        val count = incoming?.clipData?.itemCount ?: if (shareText != null) -1 else 0
        web?.evaluateJavascript(
            "window.dispatchEvent(new CustomEvent('threadkite-share',{detail:$count}))",
            null,
        )
    }

    private fun importText(view: WebView) {
        val value = shareText ?: return
        AlertDialog.Builder(this)
            .setTitle("添加到当前站点的草稿？")
            .setMessage(link?.origin + "\n\n" + value.take(160))
            .setNegativeButton("取消", null)
            .setPositiveButton("添加") { _, _ ->
                if (web === view && !lock.locked && shareText == value) {
                    view.evaluateJavascript(
                        "window.dispatchEvent(new CustomEvent('threadkite-text',{detail:" +
                            JSONObject.quote(value) +
                            "}))",
                        null,
                    )
                    shareText = null
                    shareHint()
                }
            }
            .present()
    }

    private fun styleCode(view: WebView) {
        val size = displayPrefs.getInt("codeSize", 14).coerceIn(12, 20)
        view.evaluateJavascript(
            "document.documentElement.style.setProperty('--tk-code-size','${size}px')",
            null,
        )
    }

    private fun workspace(
        thread: String? = null,
        usage: Boolean = false,
        devices: Boolean = false,
        reload: Boolean = false,
        project: String = "",
    ) {
        val existing = web
        if (existing != null && !reload && (!thread.isNullOrBlank() || usage || devices)) {
            val command = if (usage) "usage" else if (devices) "devices" else "thread"
            val id = JSONObject.quote(thread.orEmpty())
            existing.evaluateJavascript("window.threadKiteOpen?.('$command',$id) === true") { result
                ->
                if (existing !== web || isDestroyed || lock.locked) return@evaluateJavascript
                if (result == "true") workspace()
                else guarded { workspace(thread, usage, devices, true) }
            }
            return
        }
        pairingPage = false
        val current = link ?: return
        panel?.let { root.removeView(it) }
        panel = null
        main.removeCallbacks(tick)
        inbox = null
        diagnostics = null
        soundInfo = null
        soundRows.clear()
        if (web != null && !reload) {
            web?.visibility = View.VISIBLE
            shareHint()
            return
        }
        picker?.onReceiveValue(null)
        picker = null
        web?.let {
            root.removeView(it)
            it.destroy()
        }
        documents.detach()
        val view = WebView(this)
        web = view
        root.addView(view)
        view.settings.apply {
            textZoom = displayPrefs.getInt("zoom", 100)
            javaScriptEnabled = true
            domStorageEnabled = true
            allowFileAccess = false
            allowContentAccess = false
            mixedContentMode = WebSettings.MIXED_CONTENT_NEVER_ALLOW
            setSupportMultipleWindows(false)
            userAgentString +=
                " ThreadlineAndroid/5 ThreadKite/" +
                    packageManager.getPackageInfo(packageName, 0).versionName
        }
        view.webChromeClient =
            object : WebChromeClient() {
                override fun onShowFileChooser(
                    v: WebView,
                    callback: ValueCallback<Array<Uri>>,
                    params: FileChooserParams,
                ): Boolean {
                    val image =
                        params.mode == FileChooserParams.MODE_OPEN &&
                            params.acceptTypes
                                .flatMap { it.split(',') }
                                .any { it.trim() in WorkspacePolicy.imageTypes }
                    if (
                        v !== web ||
                            !v.isShown ||
                            !v.hasWindowFocus() ||
                            picker != null ||
                            (!image && params.mode != FileChooserParams.MODE_OPEN_MULTIPLE)
                    )
                        return false
                    picker = callback
                    screenshot = image
                    val shared = incoming
                    if (
                        !image &&
                            shared != null &&
                            params.acceptTypes.contains("application/x-threadkite-import")
                    ) {
                        var accepted = false
                        AlertDialog.Builder(this@MainActivity)
                            .setTitle("把分享文件添加到当前草稿？")
                            .setMessage(
                                current.origin + " · " + shared.clipData!!.itemCount + " 个文件"
                            )
                            .setPositiveButton("添加") { _, _ ->
                                if (
                                    v === web &&
                                        !lock.locked &&
                                        callback === picker &&
                                        shared === incoming
                                ) {
                                    accepted = true
                                    readPicker(callback, shared, false, shared = true)
                                } else if (callback === picker) {
                                    picker = null
                                    callback.onReceiveValue(null)
                                }
                            }
                            .setNegativeButton("取消", null)
                            .present {
                                if (!accepted && picker === callback) {
                                    picker = null
                                    callback.onReceiveValue(null)
                                }
                            }
                        return true
                    }
                    val pick =
                        Intent(Intent.ACTION_OPEN_DOCUMENT).apply {
                            addCategory(Intent.CATEGORY_OPENABLE)
                            type = if (image) "image/*" else "*/*"
                            putExtra(Intent.EXTRA_ALLOW_MULTIPLE, !image)
                            if (image) putExtra(Intent.EXTRA_MIME_TYPES, WorkspacePolicy.imageTypes)
                        }
                    runCatching { startActivityForResult(pick, 5) }
                        .onFailure {
                            picker = null
                            callback.onReceiveValue(null)
                            say("无法打开文件选择器")
                        }
                    return true
                }
            }
        view.webViewClient =
            object : WebViewClient() {
                override fun shouldOverrideUrlLoading(v: WebView, r: WebResourceRequest): Boolean {
                    if (!r.isForMainFrame) return false
                    if (
                        v === web &&
                            v.isShown &&
                            !lock.locked &&
                            r.hasGesture() &&
                            r.method == "GET"
                    ) {
                        when (r.url.toString()) {
                            current.origin + "/app/repair" -> {
                                guarded { pairScreen(true) }
                                return true
                            }
                            current.origin + "/app/retry",
                            current.origin + "/" -> {
                                guarded { workspace(reload = true) }
                                return true
                            }
                            current.origin + "/app/notifications" -> {
                                settings()
                                return true
                            }
                            current.origin + "/app/import-text" -> {
                                importText(v)
                                return true
                            }
                            current.origin + "/app/discard-share" -> {
                                shareText = null
                                incoming = null
                                shareHint()
                                return true
                            }
                        }
                    }
                    val url = r.url.toString()
                    if (
                        v === web &&
                            !lock.locked &&
                            v.isShown &&
                            r.method == "GET" &&
                            !r.isRedirect &&
                            WorkspacePolicy.external(current.origin, url, r.hasGesture())
                    ) {
                        runCatching {
                                startActivity(
                                    Intent(Intent.ACTION_VIEW, r.url)
                                        .addCategory(Intent.CATEGORY_BROWSABLE)
                                )
                            }
                            .onFailure { say("找不到可打开此链接的浏览器") }
                    } else if (r.hasGesture()) say("此链接无法在工作区打开")
                    return true
                }

                override fun onRenderProcessGone(
                    v: WebView,
                    detail: RenderProcessGoneDetail,
                ): Boolean {
                    if (v === web) {
                        web = null
                        picker = null
                        documents.detach()
                        dismissDialogs()
                        root.removeView(v)
                        v.destroy()
                        if (!isDestroyed && !isFinishing) {
                            settings()
                            say("工作区已被系统关闭，请重新打开会话并核对未发送的附件")
                        }
                    }
                    return true
                }

                private var delivered = false

                override fun onPageStarted(v: WebView, url: String, icon: Bitmap?) {
                    if (v !== web) return
                    picker?.onReceiveValue(null)
                    picker = null
                    delivered = false
                    documents.detach()
                }

                override fun onPageFinished(v: WebView, url: String) {
                    if (
                        v !== web ||
                            delivered ||
                            !url.startsWith(current.origin + "/") ||
                            Uri.parse(url).path != "/"
                    )
                        return
                    delivered = true
                    styleCode(v)
                    v.postWebMessage(
                        WebMessage("tl.device:" + current.token, arrayOf(documents.attach(v))),
                        Uri.parse(current.origin),
                    )
                    v.clearHistory()
                    shareHint()
                }

                override fun onReceivedError(
                    v: WebView,
                    r: WebResourceRequest,
                    e: WebResourceError,
                ) {
                    if (r.isForMainFrame) failure(v)
                }

                override fun onReceivedHttpError(
                    v: WebView,
                    r: WebResourceRequest,
                    res: WebResourceResponse,
                ) {
                    if (r.isForMainFrame) failure(v)
                }
            }
        val dest = Uri.parse(current.origin + "/").buildUpon()
        if (project.isNotEmpty()) dest.appendQueryParameter("project", project)
        if (devices) dest.appendQueryParameter("devices", "1")
        if (usage) dest.appendQueryParameter("usage", "1")
        if (!thread.isNullOrBlank()) dest.appendQueryParameter("thread", thread)
        view.loadUrl(dest.build().toString())
    }

    private fun failure(v: WebView) {
        if (web !== v) return
        main.post {
            if (web === v && !isDestroyed) {
                picker?.onReceiveValue(null)
                picker = null
                documents.detach()
                root.removeView(v)
                v.destroy()
                web = null
                settings()
                say("站点暂不可用，请确认网络、HTTPS 证书及电脑在线状态")
            }
        }
    }

    private fun back() {
        if (lock.locked) {
            moveTaskToBack(true)
            return
        }
        if (pairingPage && link != null) {
            if (!pairing) settings()
            return
        }
        if (
            inbox != null ||
                diagnostics != null ||
                soundInfo != null ||
                (panel == null && web != null)
        )
            settings()
        else moveTaskToBack(true)
    }

    @Deprecated("Legacy Android") override fun onBackPressed() = back()

    override fun onTrimMemory(level: Int) {
        super.onTrimMemory(level)
        if (
            level != TRIM_MEMORY_UI_HIDDEN &&
                level >= TRIM_MEMORY_RUNNING_LOW &&
                ::profile.isInitialized
        )
            profile.record("系统内存压力升高")
    }

    override fun onDestroy() {
        lock.close()
        dismissDialogs()
        pickerIO.shutdownNow()
        documents.destroy()
        main.removeCallbacksAndMessages(null)
        picker?.onReceiveValue(null)
        picker = null
        web?.let {
            root.removeView(it)
            it.destroy()
        }
        super.onDestroy()
    }
}
