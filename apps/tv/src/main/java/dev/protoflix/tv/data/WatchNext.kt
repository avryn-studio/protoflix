package dev.protoflix.tv.data

import android.content.ContentProvider
import android.content.ContentValues
import android.content.Context
import android.database.Cursor
import android.graphics.Bitmap
import android.media.tv.TvContract
import android.net.Uri
import android.os.ParcelFileDescriptor
import android.util.Log
import coil3.SingletonImageLoader
import coil3.request.ImageRequest
import coil3.request.allowHardware
import coil3.toBitmap
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ResumeEntry
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.artUrl
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import java.io.File
import java.net.URI
import java.net.URLDecoder
import java.net.URLEncoder

/*
 * "Reprendre" on the set's own home screen. The system's Watch Next row holds what the account is
 * watching; a program opens the app on it through a protoflix:// link. The launcher cannot send the
 * session's token, so images are copied to a small folder it reads through ArtProvider.
 */

private const val DEEP_LINK_HOST = "play"
private val SAFE_ID = Regex("^[A-Za-z0-9_-]{1,80}$")

/** The link a program opens. */
fun deepLinkTo(itemId: String, parentId: String?): String =
    "protoflix://$DEEP_LINK_HOST/${URLEncoder.encode(itemId, "UTF-8")}" + (parentId?.let { "?parent=${URLEncoder.encode(it, "UTF-8")}" } ?: "")

/**
 * Where a program of the row leads, once the server has said which episode of the series comes next. A program can
 * be older than what was watched since (the row was last written before an evening of episodes): for a series, the
 * server's next episode wins over the one the program names. Without an answer, the program's own episode.
 */
fun rowTarget(link: Screen.Player, seriesNext: String?): Screen.Player =
    if (link.parentId != null && seriesNext != null && seriesNext != link.itemId && SAFE_ID.matches(seriesNext)) link.copy(itemId = seriesNext)
    else link

/** The screen a link asks for. Any app can send one: nothing but a well-formed identifier gets through. */
fun screenOfDeepLink(link: String?): Screen.Player? {
    if (link == null) return null
    val uri = runCatching { URI(link) }.getOrNull() ?: return null
    if (uri.scheme != "protoflix" || uri.host != DEEP_LINK_HOST) return null
    val id = uri.path?.trim('/').orEmpty()
    if (!SAFE_ID.matches(id)) return null
    val parent = uri.rawQuery?.split('&')?.firstOrNull { it.startsWith("parent=") }?.substringAfter('=')
        ?.let { runCatching { URLDecoder.decode(it, "UTF-8") }.getOrNull() }
    if (parent != null && !SAFE_ID.matches(parent)) return null
    return Screen.Player(id, parent)
}

object WatchNext {
    private const val TAG = "ProtoFlix"
    private const val MAX = 10
    private const val ART_WAIT_MS = 4_000L
    private val lock = Mutex()
    private val programs: Uri get() = TvContract.WatchNextPrograms.CONTENT_URI

    private fun artFolder(context: Context) = File(context.cacheDir, "watchnext").apply { mkdirs() }

    /** Makes the row say what the server says. On a set without the row, it does nothing. */
    suspend fun sync(context: Context, api: Api, base: String) = lock.withLock {
        try {
            // The row shows on the TV's home, to the whole room: the private space stays in the app (audit V1, zone 7).
            val entries = api.resume(MAX * 2).filterNot { it.private }.take(MAX)
            withContext(Dispatchers.IO) { write(context, entries, base) }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Log.w(TAG, "watch next not updated", e)
        }
    }

    /** Nothing of an account stays on the home screen once it has left. */
    suspend fun clear(context: Context) = lock.withLock {
        withContext(Dispatchers.IO) {
            runCatching {
                known(context).values.forEach { context.contentResolver.delete(TvContract.buildWatchNextProgramUri(it), null, null) }
                artFolder(context).listFiles()?.forEach { it.delete() }
            }.onFailure { Log.w(TAG, "watch next not cleared", it) }
        }
    }

    private fun known(context: Context): MutableMap<String, Long> {
        val out = HashMap<String, Long>()
        context.contentResolver.query(programs, arrayOf(TvContract.WatchNextPrograms._ID, TvContract.WatchNextPrograms.COLUMN_INTERNAL_PROVIDER_ID), null, null, null)?.use { c ->
            while (c.moveToNext()) c.getString(1)?.let { out[it] = c.getLong(0) }
        }
        return out
    }

    private suspend fun write(context: Context, entries: List<ResumeEntry>, base: String) {
        val resolver = context.contentResolver
        val before = known(context)
        val kept = HashSet<String>()
        entries.forEachIndexed { i, e ->
            // A picture that does not come (the TV going to sleep, the server's key not proved again yet) must not
            // keep the row on what was watched before: the program is written without it.
            val art = try {
                withTimeoutOrNull(ART_WAIT_MS) { saveArt(context, base, e) }
            } catch (x: CancellationException) {
                throw x
            } catch (x: Exception) {
                Log.w(TAG, "watch next picture not saved", x)
                null
            }
            if (art != null) kept += art
            val values = valuesOf(context, e, art, System.currentTimeMillis() - i * 60_000L)
            val id = before.remove(e.item.id)
            if (id != null) resolver.update(TvContract.buildWatchNextProgramUri(id), values, null, null)
            else resolver.insert(programs, values)
        }
        before.values.forEach { resolver.delete(TvContract.buildWatchNextProgramUri(it), null, null) }
        artFolder(context).listFiles()?.forEach { if (it.name !in kept) it.delete() }
    }

    private fun valuesOf(context: Context, e: ResumeEntry, art: String?, engaged: Long) = ContentValues().apply {
        val episode = e.item.kind == "episode"
        put(TvContract.WatchNextPrograms.COLUMN_INTERNAL_PROVIDER_ID, e.item.id)
        put(TvContract.WatchNextPrograms.COLUMN_TYPE, if (episode) TvContract.WatchNextPrograms.TYPE_TV_EPISODE else TvContract.WatchNextPrograms.TYPE_MOVIE)
        put(TvContract.WatchNextPrograms.COLUMN_WATCH_NEXT_TYPE, if (e.up_next) TvContract.WatchNextPrograms.WATCH_NEXT_TYPE_NEXT else TvContract.WatchNextPrograms.WATCH_NEXT_TYPE_CONTINUE)
        put(TvContract.WatchNextPrograms.COLUMN_LAST_ENGAGEMENT_TIME_UTC_MILLIS, engaged)
        put(TvContract.WatchNextPrograms.COLUMN_TITLE, e.parent_title ?: e.item.title)
        if (episode) {
            if (!e.item.untitled) put(TvContract.WatchNextPrograms.COLUMN_EPISODE_TITLE, e.item.title)
            e.season_number?.let { put(TvContract.WatchNextPrograms.COLUMN_SEASON_DISPLAY_NUMBER, it.toString()) }
            e.item.index_number?.let { put(TvContract.WatchNextPrograms.COLUMN_EPISODE_DISPLAY_NUMBER, it.toString()) }
        }
        if (e.duration_ms > 0) {
            put(TvContract.WatchNextPrograms.COLUMN_DURATION_MILLIS, e.duration_ms.coerceAtMost(Int.MAX_VALUE.toLong()))
            if (!e.up_next) put(TvContract.WatchNextPrograms.COLUMN_LAST_PLAYBACK_POSITION_MILLIS, e.position_ms.coerceAtMost(Int.MAX_VALUE.toLong()))
        }
        if (art != null) {
            put(TvContract.WatchNextPrograms.COLUMN_POSTER_ART_URI, "content://${context.packageName}.art/$art")
            put(TvContract.WatchNextPrograms.COLUMN_POSTER_ART_ASPECT_RATIO, TvContract.WatchNextPrograms.ASPECT_RATIO_16_9)
        }
        put(TvContract.WatchNextPrograms.COLUMN_INTENT_URI, deepLinkTo(e.item.id, e.parent_id))
    }

    private suspend fun saveArt(context: Context, base: String, e: ResumeEntry): String? {
        val src = artUrl(base, e.item.backdrop?.url ?: e.item.poster?.url, ArtWidth.Medium) ?: return null
        val name = Integer.toHexString(src.hashCode()) + ".jpg"
        val file = File(artFolder(context), name)
        if (file.exists()) return name
        val request = ImageRequest.Builder(context).data(src).allowHardware(false).build()
        val image = SingletonImageLoader.get(context).execute(request).image ?: return null
        val temp = File(artFolder(context), "$name.part")
        temp.outputStream().use { image.toBitmap().compress(Bitmap.CompressFormat.JPEG, 85, it) }
        return if (temp.renameTo(file)) name else null
    }
}

/** Hands the launcher the row's images, read-only, and nothing else of the app's files. */
class ArtProvider : ContentProvider() {
    private val allowed = Regex("^[0-9a-f]{1,8}\\.jpg$")

    override fun onCreate() = true

    override fun openFile(uri: Uri, mode: String): ParcelFileDescriptor? {
        if (mode != "r") return null
        val name = uri.lastPathSegment ?: return null
        if (!allowed.matches(name)) return null
        val file = File(File(context!!.cacheDir, "watchnext"), name)
        return if (file.isFile) ParcelFileDescriptor.open(file, ParcelFileDescriptor.MODE_READ_ONLY) else null
    }

    override fun getType(uri: Uri) = "image/jpeg"
    override fun query(uri: Uri, projection: Array<out String>?, selection: String?, selectionArgs: Array<out String>?, sortOrder: String?): Cursor? = null
    override fun insert(uri: Uri, values: ContentValues?): Uri? = null
    override fun delete(uri: Uri, selection: String?, selectionArgs: Array<out String>?) = 0
    override fun update(uri: Uri, values: ContentValues?, selection: String?, selectionArgs: Array<out String>?) = 0
}
