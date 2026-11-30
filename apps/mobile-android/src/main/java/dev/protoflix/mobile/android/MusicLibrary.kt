package dev.protoflix.mobile.android

import android.content.Context
import androidx.annotation.OptIn
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.LibraryResult
import androidx.media3.session.MediaLibraryService
import androidx.media3.session.MediaSession
import com.google.common.collect.ImmutableList
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import com.google.common.util.concurrent.SettableFuture
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.Api
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/*
 * The music as Android Auto and the system's controls browse it (onConnect says who may: no other installed app).
 * The tree: what was heard lately, the account's playlists, every album; an album or a playlist lists its tracks.
 * A track chosen there plays through AndroidMusic, as one chosen in the app: one server session per track.
 *
 * Ids: "recent", "playlists", "albums" (folders), "album:<id>", "playlist:<id>" (browsable and playable from their
 * start), "album:<id>#<index>", "playlist:<id>#<index>" (a track).
 */
@OptIn(UnstableApi::class)
internal class MusicLibrary(private val context: Context, private val api: () -> Api?) : MediaLibraryService.MediaLibrarySession.Callback {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    private fun folder(id: String, title: Int) = MediaItem.Builder().setMediaId(id).setMediaMetadata(
        MediaMetadata.Builder().setTitle(context.getString(title)).setIsBrowsable(true).setIsPlayable(false)
            .setMediaType(MediaMetadata.MEDIA_TYPE_FOLDER_MIXED).build(),
    ).build()

    private fun albumItem(a: Album, playlist: Boolean) = MediaItem.Builder().setMediaId((if (playlist) "playlist:" else "album:") + a.id).setMediaMetadata(
        MediaMetadata.Builder().setTitle(a.title).setArtist(a.artist.name.ifBlank { null }).setAlbumTitle(a.title)
            .setIsBrowsable(true).setIsPlayable(true)
            .setMediaType(if (playlist) MediaMetadata.MEDIA_TYPE_PLAYLIST else MediaMetadata.MEDIA_TYPE_ALBUM).build(),
    ).build()

    private fun trackItems(a: Album, playlist: Boolean) = a.tracks.mapIndexedNotNull { i, t ->
        if (!t.available) return@mapIndexedNotNull null
        MediaItem.Builder().setMediaId((if (playlist) "playlist:" else "album:") + a.id + "#" + i).setMediaMetadata(
            MediaMetadata.Builder().setTitle(t.title).setArtist(t.artist).setAlbumTitle(t.album_title ?: a.title)
                .setTrackNumber(t.number.takeIf { it > 0 }).setDurationMs(t.duration_ms.takeIf { it > 0 })
                .setIsBrowsable(false).setIsPlayable(true).setMediaType(MediaMetadata.MEDIA_TYPE_MUSIC).build(),
        ).build()
    }

    /**
     * Who may hold the session (audit V1, zone 7): the service is exported for Android Auto and the system's controls,
     * so without this any installed app, with no permission at all, could list what was heard, the playlists (the
     * private space's included) and the albums, and drive the playback. Accepted: this app, the system's own
     * controllers (notification, lock screen, Bluetooth and the other trusted ones Media3 knows), and Android Auto as
     * installed with the system. Any other is refused.
     */
    override fun onConnect(session: MediaSession, controller: MediaSession.ControllerInfo): MediaSession.ConnectionResult {
        val ok = controller.packageName == context.packageName && ownUid(controller.uid) ||
            session.isMediaNotificationController(controller) ||
            session.isAutoCompanionController(controller) ||
            session.isAutomotiveController(controller) ||
            controller.isTrusted ||
            controller.packageName == ANDROID_AUTO && systemPackage(controller.packageName, controller.uid)
        return if (ok) super.onConnect(session, controller) else MediaSession.ConnectionResult.reject()
    }

    private fun ownUid(uid: Int) = uid == android.os.Process.myUid()

    /** A package of the system image (updated or not), running under [uid]: another app cannot take its name. */
    private fun systemPackage(pkg: String, uid: Int): Boolean = runCatching {
        val pm = context.packageManager
        if (pm.getPackagesForUid(uid)?.contains(pkg) != true) return false
        val flags = pm.getApplicationInfo(pkg, 0).flags
        flags and (android.content.pm.ApplicationInfo.FLAG_SYSTEM or android.content.pm.ApplicationInfo.FLAG_UPDATED_SYSTEM_APP) != 0
    }.getOrDefault(false)

    override fun onGetLibraryRoot(
        session: MediaLibraryService.MediaLibrarySession, browser: MediaSession.ControllerInfo, params: MediaLibraryService.LibraryParams?,
    ): ListenableFuture<LibraryResult<MediaItem>> = Futures.immediateFuture(
        LibraryResult.ofItem(
            MediaItem.Builder().setMediaId(ROOT).setMediaMetadata(
                MediaMetadata.Builder().setTitle("ProtoFlix").setIsBrowsable(true).setIsPlayable(false)
                    .setMediaType(MediaMetadata.MEDIA_TYPE_FOLDER_MIXED).build(),
            ).build(),
            params,
        ),
    )

    override fun onGetChildren(
        session: MediaLibraryService.MediaLibrarySession, browser: MediaSession.ControllerInfo, parentId: String, page: Int, pageSize: Int,
        params: MediaLibraryService.LibraryParams?,
    ): ListenableFuture<LibraryResult<ImmutableList<MediaItem>>> {
        if (parentId == ROOT) {
            return Futures.immediateFuture(
                LibraryResult.ofItemList(
                    listOf(folder("recent", R.string.music_recent), folder("playlists", R.string.music_playlists), folder("albums", R.string.music_albums)),
                    params,
                ),
            )
        }
        val api = api() ?: return Futures.immediateFuture(LibraryResult.ofError(LibraryResult.RESULT_ERROR_SESSION_AUTHENTICATION_EXPIRED))
        return read {
            val all = when {
                parentId == "recent" -> api.recentAlbums().map { albumItem(it, false) }
                parentId == "playlists" -> api.playlists().filter { it.track_count > 0 }.map { albumItem(it.asAlbum(), true) }
                parentId == "albums" -> api.allAlbums().map { albumItem(it, false) }
                parentId.startsWith("album:") -> trackItems(api.album(parentId.removePrefix("album:")), false)
                parentId.startsWith("playlist:") -> trackItems(api.playlist(parentId.removePrefix("playlist:")).asAlbum(), true)
                else -> emptyList()
            }
            // Pages as the browser asks for them.
            val from = (page.coerceAtLeast(0).toLong() * pageSize.coerceAtLeast(1)).coerceAtMost(all.size.toLong()).toInt()
            LibraryResult.ofItemList(all.subList(from, minOf(all.size, from + pageSize.coerceAtLeast(1))), params)
        }
    }

    override fun onGetItem(
        session: MediaLibraryService.MediaLibrarySession, browser: MediaSession.ControllerInfo, mediaId: String,
    ): ListenableFuture<LibraryResult<MediaItem>> {
        val api = api() ?: return Futures.immediateFuture(LibraryResult.ofError(LibraryResult.RESULT_ERROR_SESSION_AUTHENTICATION_EXPIRED))
        val (album, playlist, index) = parse(mediaId) ?: return Futures.immediateFuture(LibraryResult.ofError(LibraryResult.RESULT_ERROR_BAD_VALUE))
        return read {
            val a = load(api, album, playlist)
            val item = if (index == null) albumItem(a, playlist) else trackItems(a, playlist).firstOrNull { it.mediaId == mediaId }
            if (item != null) LibraryResult.ofItem(item, null) else LibraryResult.ofError(LibraryResult.RESULT_ERROR_BAD_VALUE)
        }
    }

    /** What another app hands the session to play stays as it is: [Player.setMediaItems] reads our ids (AndroidMusic). */
    override fun onAddMediaItems(
        session: MediaSession, controller: MediaSession.ControllerInfo, mediaItems: MutableList<MediaItem>,
    ): ListenableFuture<MutableList<MediaItem>> = Futures.immediateFuture(mediaItems)

    private fun <T : Any> read(block: suspend () -> LibraryResult<T>): ListenableFuture<LibraryResult<T>> {
        val f = SettableFuture.create<LibraryResult<T>>()
        scope.launch {
            try {
                f.set(block())
            } catch (e: CancellationException) {
                f.cancel(false)
                throw e
            } catch (_: Exception) {
                f.set(LibraryResult.ofError<T>(LibraryResult.RESULT_ERROR_IO))
            }
        }
        return f
    }

    companion object {
        const val ROOT = "root"
        /** Android Auto on the phone: accepted only as installed with the system (onConnect). */
        const val ANDROID_AUTO = "com.google.android.projection.gearhead"

        /** An album's or a playlist's id, and the track's index when the id names one. */
        fun parse(mediaId: String): Triple<String, Boolean, Int?>? {
            val playlist = mediaId.startsWith("playlist:")
            if (!playlist && !mediaId.startsWith("album:")) return null
            val rest = mediaId.substringAfter(':')
            val id = rest.substringBefore('#').takeIf { it.isNotEmpty() } ?: return null
            val index = if ('#' in rest) rest.substringAfter('#').toIntOrNull() ?: return null else null
            return Triple(id, playlist, index)
        }

        suspend fun load(api: Api, id: String, playlist: Boolean): Album = if (playlist) api.playlist(id).asAlbum() else api.album(id)
    }
}
