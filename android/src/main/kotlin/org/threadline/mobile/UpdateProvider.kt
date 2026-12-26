package org.threadline.mobile

import android.content.*
import android.content.pm.PackageManager
import android.database.Cursor
import android.database.MatrixCursor
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.provider.OpenableColumns
import android.util.Base64
import java.io.File
import java.security.MessageDigest
import org.json.JSONObject

// One read-only, hash-addressed file. The user still confirms installation
// in Android's package installer. No filesystem paths are accepted from a URI.
class UpdateProvider : ContentProvider() {
    override fun onCreate() = true

    override fun getType(uri: Uri) = "application/vnd.android.package-archive"

    override fun insert(uri: Uri, values: ContentValues?): Uri? = null

    override fun update(
        uri: Uri,
        values: ContentValues?,
        where: String?,
        args: Array<out String>?,
    ) = 0

    override fun delete(uri: Uri, where: String?, args: Array<out String>?) = 0

    private fun apk(uri: Uri): File {
        val hash = uri.lastPathSegment.orEmpty()
        require(hash.matches(Regex("[a-f0-9]{64}")) && uri == address(hash))
        return File(requireNotNull(context).cacheDir, "upgrade-$hash.apk")
    }

    override fun query(
        uri: Uri,
        projection: Array<out String>?,
        where: String?,
        args: Array<out String>?,
        sort: String?,
    ): Cursor {
        val file = apk(uri)
        val names =
            listOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE).filter {
                projection == null || it in projection
            }
        return MatrixCursor(names.toTypedArray()).apply {
            addRow(
                names.map { if (it == OpenableColumns.SIZE) file.length() else "ThreadKite.apk" }
            )
        }
    }

    override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor {
        require(mode == "r")
        return ParcelFileDescriptor.open(apk(uri), ParcelFileDescriptor.MODE_READ_ONLY)
    }

    companion object {
        fun address(hash: String) = Uri.parse("content://org.threadline.mobile.update/$hash")

        @Synchronized
        fun download(
            context: Context,
            link: Link,
            health: JSONObject,
            progress: (Int) -> Unit,
        ): Uri {
            val hash = health.getString("androidSHA256")
            val size = health.getInt("androidBytes")
            require(hash.matches(Regex("[a-f0-9]{64}")) && size in 1..(32 shl 20))
            val tmp = File.createTempFile("download-", ".apk", context.cacheDir)
            try {
                val digest = MessageDigest.getInstance("SHA-256")
                tmp.outputStream().use { output ->
                    var offset = 0
                    while (offset < size) {
                        progress(offset * 100 / size)
                        val body = JSONObject().put("hash", hash).put("offset", offset)
                        val bytes =
                            Base64.decode(
                                link.call("android.chunk", body).getString("value"),
                                Base64.NO_WRAP,
                            )
                        require(bytes.size == minOf(192 * 1024, size - offset))
                        output.write(bytes)
                        digest.update(bytes)
                        offset += bytes.size
                    }
                }
                require(digest.digest().joinToString("") { "%02x".format(it) } == hash)
                val pm = context.packageManager
                val flags = PackageManager.GET_SIGNING_CERTIFICATES
                val here = pm.getPackageInfo(context.packageName, flags)
                val next = requireNotNull(pm.getPackageArchiveInfo(tmp.path, flags))
                val signer = requireNotNull(here.signingInfo?.apkContentsSigners?.singleOrNull())
                require(next.signingInfo?.apkContentsSigners?.singleOrNull() == signer)
                require(
                    next.packageName == here.packageName &&
                        next.longVersionCode > here.longVersionCode
                )
                require(
                    next.versionName == health.getString("android") &&
                        WorkspacePolicy.newer(
                            next.versionName.orEmpty(),
                            here.versionName.orEmpty(),
                        )
                )
                require(
                    (requireNotNull(next.applicationInfo).flags and
                        android.content.pm.ApplicationInfo.FLAG_DEBUGGABLE) == 0
                )
                progress(100)
                val target = File(context.cacheDir, "upgrade-$hash.apk")
                check(tmp.renameTo(target))
                context.cacheDir
                    .listFiles()
                    ?.filter {
                        it != target && it.name.matches(Regex("upgrade-[a-f0-9]{64}[.]apk"))
                    }
                    ?.forEach { it.delete() }
                return address(hash)
            } finally {
                tmp.delete()
            }
        }
    }
}
