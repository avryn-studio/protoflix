package dev.protoflix.core.books

import android.app.Service
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.ServiceConnection
import android.graphics.Bitmap
import android.graphics.Color
import android.graphics.pdf.PdfRenderer
import android.os.Binder
import android.os.IBinder
import android.os.Parcel
import android.os.ParcelFileDescriptor
import android.os.RemoteException
import java.io.File
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/*
 * PDF pages, drawn by Android's own PdfRenderer. A PDF is a stranger's file read by a large library in C++: it is opened
 * in a process of its own, isolated by Android, which gets the open file and gives pictures back. A trapped file finds
 * there no storage, no network and no rights.
 */

/** The isolated side. One file at a time, one page at a time: the library allows no more. */
class PdfService : Service() {
    private var renderer: PdfRenderer? = null

    override fun onBind(intent: Intent): IBinder = object : Binder() {
        override fun onTransact(code: Int, data: Parcel, reply: Parcel?, flags: Int): Boolean = when (code) {
            OPEN -> {
                reply!!.writeInt(open(ParcelFileDescriptor.CREATOR.createFromParcel(data)))
                true
            }
            DRAW -> {
                val picture = draw(data.readInt(), data.readInt(), data.readInt())
                reply!!.writeInt(if (picture == null) 0 else 1)
                picture?.writeToParcel(reply, 0)
                picture?.recycle()
                true
            }
            else -> super.onTransact(code, data, reply, flags)
        }
    }

    @Synchronized
    private fun open(file: ParcelFileDescriptor): Int {
        renderer?.let { runCatching { it.close() } }
        renderer = null
        return try {
            PdfRenderer(file).also { renderer = it }.pageCount
        } catch (_: SecurityException) {
            runCatching { file.close() }
            LOCKED
        } catch (_: Exception) {
            runCatching { file.close() }
            BROKEN
        }
    }

    @Synchronized
    private fun draw(page: Int, width: Int, height: Int): Bitmap? = try {
        renderer?.takeIf { page in 0 until it.pageCount }?.openPage(page)?.use { p ->
            val scale = minOf(width.toFloat() / p.width, height.toFloat() / p.height)
            // A page can claim any shape: its picture stays within reason.
            val w = (p.width * scale).toInt().coerceIn(1, MOST)
            val h = (p.height * scale).toInt().coerceIn(1, MOST)
            Bitmap.createBitmap(w, h, Bitmap.Config.ARGB_8888).also {
                it.eraseColor(Color.WHITE)
                p.render(it, null, null, PdfRenderer.Page.RENDER_MODE_FOR_DISPLAY)
            }
        }
    } catch (_: Exception) {
        null
    } catch (_: OutOfMemoryError) {
        null
    }

    internal companion object {
        const val OPEN = IBinder.FIRST_CALL_TRANSACTION
        const val DRAW = IBinder.FIRST_CALL_TRANSACTION + 1
        const val LOCKED = -1
        const val BROKEN = -2
        const val MOST = 4096
    }
}

/** The app's side: an open PDF. [close] ends its process. */
class PdfPages(private val context: Context, private val path: String) {
    private val lock = Mutex()
    private var link: Link? = null
    private var deaths = 0

    private class Link : ServiceConnection {
        val binder = CompletableDeferred<IBinder?>()
        override fun onServiceConnected(name: ComponentName, service: IBinder) { binder.complete(service) }
        override fun onServiceDisconnected(name: ComponentName) {}
        override fun onNullBinding(name: ComponentName) { binder.complete(null) }
    }

    sealed interface Opened {
        data class Pages(val count: Int) : Opened
        /** Behind a password. */
        data object Locked : Opened
        data object Broken : Opened
    }

    suspend fun open(): Opened = lock.withLock { connect() }

    private suspend fun connect(): Opened {
        drop()
        val l = Link()
        val bound = withContext(Dispatchers.Main) { context.bindService(Intent(context, PdfService::class.java), l, Context.BIND_AUTO_CREATE) }
        link = l
        val binder = if (bound) withTimeoutOrNull(START_MS) { l.binder.await() } else null
        if (binder == null) {
            drop()
            return Opened.Broken
        }
        return withContext(Dispatchers.IO) {
            val data = Parcel.obtain()
            val reply = Parcel.obtain()
            try {
                ParcelFileDescriptor.open(File(path), ParcelFileDescriptor.MODE_READ_ONLY).use { fd ->
                    fd.writeToParcel(data, 0)
                    binder.transact(PdfService.OPEN, data, reply, 0)
                }
                when (val n = reply.readInt()) {
                    PdfService.LOCKED -> Opened.Locked
                    in 1..Int.MAX_VALUE -> Opened.Pages(n)
                    else -> Opened.Broken
                }
            } catch (_: Exception) {
                Opened.Broken
            } finally {
                data.recycle()
                reply.recycle()
            }
        }
    }

    /** Page [page] (from 0), as large as fits in [width] by [height]; null when it cannot be drawn. */
    suspend fun draw(page: Int, width: Int, height: Int): Bitmap? = lock.withLock {
        val picture = runCatching { ask(page, width, height) }
        if (picture.exceptionOrNull() !is RemoteException) return@withLock picture.getOrNull()
        // Its process ended on this page, or the system took it: once more in a new one, not for ever.
        if (++deaths > MOST_DEATHS || connect() !is Opened.Pages) null else runCatching { ask(page, width, height) }.getOrNull()
    }

    private suspend fun ask(page: Int, width: Int, height: Int): Bitmap? {
        val binder = link?.binder?.await() ?: return null
        return withContext(Dispatchers.IO) {
            val data = Parcel.obtain()
            val reply = Parcel.obtain()
            try {
                data.writeInt(page)
                data.writeInt(width.coerceIn(1, PdfService.MOST))
                data.writeInt(height.coerceIn(1, PdfService.MOST))
                binder.transact(PdfService.DRAW, data, reply, 0)
                if (reply.readInt() == 1) Bitmap.CREATOR.createFromParcel(reply) else null
            } finally {
                data.recycle()
                reply.recycle()
            }
        }
    }

    fun close() = drop()

    private fun drop() {
        link?.let { runCatching { context.unbindService(it) } }
        link = null
    }

    private companion object {
        const val START_MS = 10_000L
        const val MOST_DEATHS = 3
    }
}
