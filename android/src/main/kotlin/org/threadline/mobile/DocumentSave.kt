package org.threadline.mobile

import android.app.Activity
import android.content.Intent
import android.net.Uri
import android.os.Handler
import android.os.Looper
import android.provider.DocumentsContract
import android.util.Base64
import android.webkit.MimeTypeMap
import android.webkit.WebMessage
import android.webkit.WebMessagePort
import android.webkit.WebView
import java.io.OutputStream
import java.util.concurrent.Executors

// The only destination is the system document picker. The paired workspace
// sends bytes, never a URL, a local destination, or credentials for a downloader.
internal class DocumentSave(private val host: Activity) {
    private val main = Handler(Looper.getMainLooper())
    private val io = Executors.newSingleThreadExecutor()
    private var port: WebMessagePort? = null
    private var active: Job? = null
    private var choosing: Job? = null

    private class Job(val id: String, val size: Long) {
        var uri: Uri? = null
        var busy = false
        // Only accessed on the serial IO executor.
        var output: OutputStream? = null
        var written = 0L
    }

    fun attach(view: WebView): WebMessagePort {
        detach()
        val pair = view.createWebMessageChannel()
        port = pair[0]
        pair[0].setWebMessageCallback(object : WebMessagePort.WebMessageCallback() {
            override fun onMessage(channel: WebMessagePort, message: WebMessage) {
                if (pair[0] !== port) return
                val data = message.data ?: return
                val id = data.substringBefore(':')
                if (id.length !in 1..12 || id.any { it !in '0'..'9' }) return
                val command = data.substringAfter(':', "")
                if (command.startsWith("open:")) {
                    if (active != null || choosing != null || !view.isShown || !view.hasWindowFocus()) {
                        reply(id, "error")
                        return
                    }
                    val args = command.split(':', limit = 3)
                    val size = args.getOrNull(1)?.toLongOrNull()
                    val name = args.getOrNull(2).orEmpty()
                    if (size == null || size !in 0L..(2L shl 30) || !validName(name)) {
                        reply(id, "error")
                        return
                    }
                    choose(Job(id, size), name)
                    return
                }
                val job = active ?: return
                if (id != job.id) return
                when {
                    command == "abort" || job.busy || choosing != null -> discard(job)
                    command == "finish" -> write(job, null)
                    command.startsWith("data:") && command.length in 6..(5 + 4 * ((524288 + 2) / 3)) ->
                        write(job, command.substring(5))
                    else -> discard(job)
                }
            }
        })
        return pair[1]
    }

    private fun validName(name: String) =
        name.isNotBlank() && name != "." && name != ".." && name.toByteArray().size <= 255 &&
            name.none { it == '/' || it == '\\' || it.isISOControl() ||
                it in '\u202a'..'\u202e' || it in '\u2066'..'\u2069' }

    private fun choose(job: Job, name: String) {
        val ext = name.substringAfterLast('.', "").lowercase()
        val pick = Intent(Intent.ACTION_CREATE_DOCUMENT).apply {
            addCategory(Intent.CATEGORY_OPENABLE)
            type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext)
                ?: "application/octet-stream"
            putExtra(Intent.EXTRA_TITLE, name)
        }
        active = job
        choosing = job
        runCatching { host.startActivityForResult(pick, REQUEST) }.onFailure {
            choosing = null
            discard(job)
        }
    }

    fun selected(result: Int, data: Intent?) {
        val job = choosing ?: return
        choosing = null
        if (result != Activity.RESULT_OK) {
            if (job === active) discard(job, "cancel")
            return
        }
        val uri = data?.data
        if (uri == null || uri.scheme != "content" || data.flags and Intent.FLAG_GRANT_WRITE_URI_PERMISSION == 0) {
            if (job === active) discard(job)
            return
        }
        job.uri = uri
        if (job !== active) {
            cleanup(job)
            return
        }
        write(job, "")
    }

    // At most one 512 KiB chunk is outstanding. Acknowledge only after the
    // write succeeds. Empty string opens the file, null commits and closes it.
    private fun write(job: Job, part: String?) {
        job.busy = true
        io.execute {
            val ok = runCatching {
                when (part) {
                    "" -> job.output = checkNotNull(host.contentResolver.openOutputStream(job.uri!!, "w"))
                    null -> {
                        check(job.written == job.size)
                        job.output!!.close()
                        job.output = null
                    }
                    else -> {
                        val bytes = Base64.decode(part, Base64.NO_WRAP)
                        check(bytes.size in 1..524288 && job.written + bytes.size <= job.size)
                        job.output!!.write(bytes)
                        job.written += bytes.size
                    }
                }
            }.isSuccess
            main.post {
                if (job !== active) return@post
                job.busy = false
                if (!ok) discard(job)
                else if (part == null) {
                    active = null
                    reply(job.id, "done")
                } else reply(job.id, job.written.toString())
            }
        }
    }

    private fun reply(id: String, value: String) {
        port?.postMessage(WebMessage("$id:$value"))
    }

    private fun discard(job: Job, reason: String = "error") {
        active = null
        if (job.uri != null) cleanup(job)
        reply(job.id, reason)
    }

    private fun cleanup(job: Job) {
        io.execute {
            runCatching { job.output?.close() }
            runCatching { DocumentsContract.deleteDocument(host.contentResolver, job.uri!!) }
        }
    }

    fun detach() {
        port?.close()
        port = null
        active?.let { discard(it) }
    }

    fun destroy() {
        detach()
        io.shutdown()
    }

    companion object {
        const val REQUEST = 6
    }
}
