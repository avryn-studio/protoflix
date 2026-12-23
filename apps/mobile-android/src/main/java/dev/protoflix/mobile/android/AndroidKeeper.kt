package dev.protoflix.mobile.android

import android.app.DownloadManager
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.Context
import android.net.ConnectivityManager
import android.net.Uri
import android.os.Build
import android.os.Environment
import androidx.core.content.FileProvider
import dev.protoflix.core.offline.Fetch
import dev.protoflix.core.offline.Keeper
import java.io.File

/**
 * Offline copies fetched by the system's download manager: it resumes after a cut, goes on while the app is closed,
 * and shows its progress in the notifications. Files go in the app's own folder, gone with the app. A finished copy
 * leaves the download manager: its record held the request's token, and on Android 8 and 9 its folder can be read by
 * any app with the storage permission.
 */
class AndroidKeeper(
    private val context: Context,
    /** Read at each fetch: the person's « Wi-Fi only », for the copies asked from then on. */
    private val wifiOnly: () -> Boolean = { false },
) : Keeper {
    private val manager = context.getSystemService(DownloadManager::class.java)

    override fun fetch(url: String, token: String?, name: String, title: String): Long {
        context.getExternalFilesDir(Environment.DIRECTORY_MOVIES)?.let { File(it, name).delete() }
        val request = DownloadManager.Request(Uri.parse(url))
            .setTitle(title)
            .setNotificationVisibility(DownloadManager.Request.VISIBILITY_VISIBLE)
            .setDestinationInExternalFilesDir(context, Environment.DIRECTORY_MOVIES, name)
        token?.let { request.addRequestHeader("Authorization", "Bearer $it") }
        // Wi-Fi only: the download manager waits for a network that is not metered, and says so (PAUSED_QUEUED_FOR_WIFI).
        if (wifiOnly()) request.setAllowedOverMetered(false).setAllowedOverRoaming(false)
        return manager.enqueue(request)
    }

    override fun status(fetch: Long): Fetch {
        manager.query(DownloadManager.Query().setFilterById(fetch)).use { c ->
            if (!c.moveToFirst()) return Fetch.Gone
            fun long(col: String) = c.getLong(c.getColumnIndexOrThrow(col))
            return when (c.getInt(c.getColumnIndexOrThrow(DownloadManager.COLUMN_STATUS))) {
                DownloadManager.STATUS_SUCCESSFUL -> {
                    val uri = c.getString(c.getColumnIndexOrThrow(DownloadManager.COLUMN_LOCAL_URI))
                    val kept = Uri.parse(uri).path?.let { keep(File(it)) } ?: return Fetch.Failed
                    // The file is out of its place: removing the record (and its headers) no longer touches it.
                    manager.remove(fetch)
                    Fetch.Done(kept.path)
                }
                DownloadManager.STATUS_FAILED -> Fetch.Failed
                else -> {
                    val status = c.getInt(c.getColumnIndexOrThrow(DownloadManager.COLUMN_STATUS))
                    val waiting = when {
                        // Held back from mobile data, the download manager leaves it pending rather than paused for
                        // Wi-Fi (Android 9 on): say why when the network is metered and the person asked for Wi-Fi only.
                        status == DownloadManager.STATUS_PENDING -> if (wifiOnly() && metered()) "wifi_only" else "queued"
                        status != DownloadManager.STATUS_PAUSED -> null
                        else -> when (c.getInt(c.getColumnIndexOrThrow(DownloadManager.COLUMN_REASON))) {
                            DownloadManager.PAUSED_QUEUED_FOR_WIFI -> "wifi"
                            DownloadManager.PAUSED_WAITING_FOR_NETWORK -> "network"
                            DownloadManager.PAUSED_WAITING_TO_RETRY -> "retry"
                            else -> "queued"
                        }
                    }
                    Fetch.Running(long(DownloadManager.COLUMN_BYTES_DOWNLOADED_SO_FAR), long(DownloadManager.COLUMN_TOTAL_SIZE_BYTES).coerceAtLeast(0), waiting)
                }
            }
        }
    }

    private fun metered(): Boolean = context.getSystemService(ConnectivityManager::class.java)?.isActiveNetworkMetered ?: false

    /**
     * Moves a finished copy where only the app reads it: the app's private files before Android 10 (the shared
     * folder is readable there), a new name in the same folder after (scoped storage protects it; the name keeps it
     * from the download manager, which deletes the file it recorded).
     */
    private fun keep(file: File): File? {
        val target = if (Build.VERSION.SDK_INT < 29) File(context.filesDir, "offline").apply { mkdirs() }.resolve(file.name)
        else File(file.parentFile, KEPT + file.name)
        if (file.renameTo(target)) return target
        return runCatching {
            file.copyTo(target, overwrite = true)
            file.delete()
            target
        }.getOrNull()
    }

    override fun cancel(fetch: Long) {
        manager.remove(fetch)
    }

    override fun delete(path: String) {
        File(path).delete()
    }

    override fun playable(path: String): String = Uri.fromFile(File(path)).toString()

    /**
     * Android's own "Open with": the chosen app reads this one file, for as long as it has it open, through the app's
     * file provider (res/xml/kept_files.xml). Nothing else of the app's folder is shown, and nothing is made public.
     */
    override fun openWith(path: String, title: String): Boolean {
        val file = File(path)
        if (!file.isFile) return false
        val uri = runCatching { FileProvider.getUriForFile(context, context.packageName + ".files", file) }.getOrNull() ?: return false
        val type = when (file.extension.lowercase()) {
            "mp4", "m4v" -> "video/mp4"
            "mkv" -> "video/x-matroska"
            "webm" -> "video/webm"
            else -> "video/*"
        }
        val view = Intent(Intent.ACTION_VIEW).setDataAndType(uri, type).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        return try {
            context.startActivity(Intent.createChooser(view, title).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK))
            true
        } catch (_: ActivityNotFoundException) {
            false
        }
    }

    private companion object {
        const val KEPT = "kept-"
    }
}
