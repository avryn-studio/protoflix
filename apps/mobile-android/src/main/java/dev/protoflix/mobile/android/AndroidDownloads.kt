package dev.protoflix.mobile.android

import androidx.annotation.RequiresApi
import android.app.DownloadManager
import android.content.ContentValues
import android.content.Context
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import dev.protoflix.mobile.SavedFile
import java.io.File
import java.io.OutputStream

/**
 * A file the person asked to keep (the account's archive, audit V1 7.6), in the shared Downloads where their file
 * manager shows it, written by the app itself: the session's token never leaves it. Android 10 and later: through
 * MediaStore, hidden until finished, with no permission. Android 8 and 9, where the shared folder asks for one: the
 * app's own Downloads folder, listed in the Downloads app once finished.
 */
fun newDownload(context: Context, name: String, mime: String): SavedFile? = runCatching {
    if (Build.VERSION.SDK_INT >= 29) mediaStore(context, name, mime) else ownFolder(context, name, mime)
}.getOrNull()

/** Downloads through MediaStore, Android 10 and later: [newDownload] calls it only there. */
@RequiresApi(29)
private fun mediaStore(context: Context, name: String, mime: String): SavedFile {
    val resolver = context.contentResolver
    val values = ContentValues().apply {
        put(MediaStore.MediaColumns.DISPLAY_NAME, name)
        put(MediaStore.MediaColumns.MIME_TYPE, mime)
        put(MediaStore.MediaColumns.RELATIVE_PATH, Environment.DIRECTORY_DOWNLOADS)
        put(MediaStore.MediaColumns.IS_PENDING, 1)
    }
    val uri: Uri = resolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: error("no row")
    val out: OutputStream = resolver.openOutputStream(uri) ?: run { resolver.delete(uri, null, null); error("no stream") }
    return object : SavedFile {
        override fun write(bytes: ByteArray, count: Int) = out.write(bytes, 0, count)

        override fun done(): String {
            out.close()
            resolver.update(uri, ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }, null, null)
            return resolver.query(uri, arrayOf(MediaStore.MediaColumns.DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst()) c.getString(0) else null
            } ?: name
        }

        override fun drop() {
            runCatching { out.close() }
            resolver.delete(uri, null, null)
        }
    }
}

private fun ownFolder(context: Context, name: String, mime: String): SavedFile {
    val dir = context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS) ?: error("no folder")
    val file = File(dir, name)
    val out = file.outputStream()
    return object : SavedFile {
        override fun write(bytes: ByteArray, count: Int) = out.write(bytes, 0, count)

        override fun done(): String {
            out.close()
            @Suppress("DEPRECATION")
            context.getSystemService(DownloadManager::class.java)
                .addCompletedDownload(name, name, true, mime, file.path, file.length(), true)
            return name
        }

        override fun drop() {
            runCatching { out.close() }
            file.delete()
        }
    }
}
