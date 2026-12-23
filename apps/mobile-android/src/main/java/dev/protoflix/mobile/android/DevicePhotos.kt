package dev.protoflix.mobile.android

import android.Manifest
import android.content.ContentUris
import android.content.Context
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.ParcelFileDescriptor
import android.provider.MediaStore
import dev.protoflix.core.backup.DeviceAlbum
import dev.protoflix.core.backup.PhotoFile
import dev.protoflix.core.backup.PhotoSource
import dev.protoflix.core.backup.Shot
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.io.FileInputStream
import java.io.IOException
import java.nio.ByteBuffer

/**
 * The phone's photos through Android's MediaStore. Read only: files are opened with "r", and nothing here writes,
 * renames or deletes. Photos still being written and those in the bin are left out by Android itself.
 */
class DevicePhotos(private val context: Context) : PhotoSource {
    private val images: Uri =
        if (Build.VERSION.SDK_INT >= 29) MediaStore.Images.Media.getContentUri(MediaStore.VOLUME_EXTERNAL) else MediaStore.Images.Media.EXTERNAL_CONTENT_URI

    override suspend fun albums(): List<DeviceAlbum> = withContext(Dispatchers.IO) {
        val names = mutableMapOf<String, String>()
        val counts = mutableMapOf<String, Int>()
        context.contentResolver.query(images, arrayOf(BUCKET, BUCKET_NAME), null, null, null)?.use { c ->
            while (c.moveToNext()) {
                val id = c.getString(0) ?: continue
                names.getOrPut(id) { c.getString(1).orEmpty() }
                counts[id] = (counts[id] ?: 0) + 1
            }
        }
        names.map { (id, name) -> DeviceAlbum(id, name, counts[id] ?: 0, camera = name.equals("Camera", ignoreCase = true)) }
            .sortedWith(compareBy({ !it.camera }, { -it.count }, { it.name }))
    }

    override suspend fun shots(albums: Set<String>): List<Shot> = withContext(Dispatchers.IO) {
        val out = mutableListOf<Shot>()
        val columns = arrayOf(
            MediaStore.Images.Media._ID, BUCKET, MediaStore.Images.Media.DISPLAY_NAME, MediaStore.Images.Media.MIME_TYPE,
            MediaStore.Images.Media.SIZE, MediaStore.Images.Media.DATE_MODIFIED, MediaStore.Images.Media.DATE_ADDED,
        )
        context.contentResolver.query(images, columns, null, null, null)?.use { c ->
            while (c.moveToNext()) {
                val album = c.getString(1) ?: continue
                if (album !in albums) continue
                out += Shot(c.getLong(0).toString(), album, c.getString(2).orEmpty(), c.getString(3).orEmpty(), c.getLong(4), c.getLong(5), c.getLong(6))
            }
        }
        out
    }

    override suspend fun open(shot: Shot): PhotoFile? = withContext(Dispatchers.IO) {
        val uri = ContentUris.withAppendedId(images, shot.id.toLong())
        val whole = Build.VERSION.SDK_INT >= 29 &&
            context.checkSelfPermission(Manifest.permission.ACCESS_MEDIA_LOCATION) == PackageManager.PERMISSION_GRANTED
        // The original, its place included; as Android gives it when it will not.
        ((if (whole) descriptor(MediaStore.setRequireOriginal(uri)) else null) ?: descriptor(uri))?.let(::Opened)
    }

    private fun descriptor(uri: Uri): ParcelFileDescriptor? = try {
        context.contentResolver.openFileDescriptor(uri, "r")
    } catch (_: IOException) {
        null
    } catch (_: SecurityException) {
        null
    } catch (_: UnsupportedOperationException) {
        null
    } catch (_: IllegalArgumentException) {
        null
    }

    private class Opened(descriptor: ParcelFileDescriptor) : PhotoFile {
        private val stream: FileInputStream = ParcelFileDescriptor.AutoCloseInputStream(descriptor)
        override val size: Long = runCatching { stream.channel.size() }.getOrDefault(0)

        override suspend fun read(offset: Long, length: Int): ByteArray = withContext(Dispatchers.IO) {
            val buffer = ByteBuffer.allocate(length)
            try {
                while (buffer.hasRemaining()) if (stream.channel.read(buffer, offset + buffer.position()) < 0) break
            } catch (_: IOException) {
                // What was read: shorter than asked, the caller sees it.
            }
            if (buffer.position() == length) buffer.array() else buffer.array().copyOf(buffer.position())
        }

        override fun close() {
            runCatching { stream.close() }
        }
    }

    private companion object {
        const val BUCKET = MediaStore.Images.Media.BUCKET_ID
        const val BUCKET_NAME = MediaStore.Images.Media.BUCKET_DISPLAY_NAME
    }
}
