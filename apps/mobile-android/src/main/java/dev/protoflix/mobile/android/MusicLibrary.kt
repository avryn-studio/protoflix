package dev.protoflix.mobile.android

import android.content.Context
import android.os.Bundle
import androidx.annotation.OptIn
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.LibraryResult
import androidx.media3.session.MediaConstants
import androidx.media3.session.MediaLibraryService
import androidx.media3.session.MediaSession
import androidx.media3.session.SessionError
import com.google.common.collect.ImmutableList
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import com.google.common.util.concurrent.SettableFuture
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.MusicArtist
import dev.protoflix.core.api.MusicSearch
import dev.protoflix.core.api.Api
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.launch

/*
 * The music as Android Auto and the system's controls browse it (onConnect says who may: no other installed app).
 * The tree: what was heard lately, the account's playlists, every album; an album or a playlist lists its tracks.
 * A track chosen there plays through AndroidMusic, as one chosen in the app: one server session per track. Albums show
 * as a grid with their covers (CoverProvider); a search finds artists, albums and tracks, and a voice request ("play
 * … on ProtoFlix") plays what it best names.
 *
 * Ids: "recent", "playlists", "albums" (folders), "album:<id>", "playlist:<id>" (browsable and playable from their
 * start), "album:<id>#<index>", "playlist:<id>#<index>" (a track), "album:<id>@<track id>" (a track a search found),
 * "artist:<id>" (browsable: their albums).
 */
@OptIn(UnstableApi::class)
internal class MusicLibrary(private val context: Context, private val api: () -> Api?) : MediaLibraryService.MediaLibrarySession.Callback {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)

    /** A folder whose albums or playlists show as a grid of covers. */
    private fun folder(id: String, title: Int) = MediaItem.Builder().setMediaId(id).setMediaMetadata(
        MediaMetadata.Builder().setTitle(context.getString(title)).setIsBrowsable(true).setIsPlayable(false)
            .setMediaType(MediaMetadata.MEDIA_TYPE_FOLDER_MIXED).setExtras(grid()).build(),
    ).build()

    private fun grid() = Bundle().apply {
        putInt(MediaConstants.EXTRAS_KEY_CONTENT_STYLE_BROWSABLE, MediaConstants.EXTRAS_VALUE_CONTENT_STYLE_GRID_ITEM)
        putInt(MediaConstants.EXTRAS_KEY_CONTENT_STYLE_PLAYABLE, MediaConstants.EXTRAS_VALUE_CONTENT_STYLE_GRID_ITEM)
    }

    private fun albumItem(a: Album, playlist: Boolean, group: String? = null) = MediaItem.Builder().setMediaId((if (playlist) "playlist:" else "album:") + a.id).setMediaMetadata(
        MediaMetadata.Builder().setTitle(a.title).setArtist(a.artist.name.ifBlank { null }).setAlbumTitle(a.title)
            .setArtworkUri(CoverProvider.uriFor(context, a.cover_url)).setExtras(groupOf(group))
            .setIsBrowsable(true).setIsPlayable(true)
            .setMediaType(if (playlist) MediaMetadata.MEDIA_TYPE_PLAYLIST else MediaMetadata.MEDIA_TYPE_ALBUM).build(),
    ).build()

    private fun trackItems(a: Album, playlist: Boolean) = a.tracks.mapIndexedNotNull { i, t ->
        if (!t.available) return@mapIndexedNotNull null
        MediaItem.Builder().setMediaId((if (playlist) "playlist:" else "album:") + a.id + "#" + i).setMediaMetadata(
            MediaMetadata.Builder().setTitle(t.title).setArtist(t.artist).setAlbumTitle(t.album_title ?: a.title)
                .setArtworkUri(CoverProvider.uriFor(context, a.cover_url))
                .setTrackNumber(t.number.takeIf { it > 0 }).setDurationMs(t.duration_ms.takeIf { it > 0 })
                .setIsBrowsable(false).setIsPlayable(true).setMediaType(MediaMetadata.MEDIA_TYPE_MUSIC).build(),
        ).build()
    }

    private fun artistItem(a: MusicArtist, group: String?) = MediaItem.Builder().setMediaId("artist:" + a.id).setMediaMetadata(
        MediaMetadata.Builder().setTitle(a.name).setArtworkUri(CoverProvider.uriFor(context, a.cover_url)).setExtras(groupOf(group))
            .setIsBrowsable(true).setIsPlayable(false).setMediaType(MediaMetadata.MEDIA_TYPE_ARTIST).build(),
    ).build()

    private fun groupOf(group: String?): Bundle? = group?.let { Bundle().apply { putString(MediaConstants.EXTRAS_KEY_CONTENT_STYLE_GROUP_TITLE, it) } }

    /** What a search found, grouped as Android Auto shows them: artists, albums, then tracks. */
    private fun searchItems(r: MusicSearch): List<MediaItem> {
        val artists = context.getString(R.string.music_artists)
        val albums = context.getString(R.string.music_albums)
        val tracks = context.getString(R.string.music_tracks)
        return r.artists.map { artistItem(it, artists) } + r.albums.map { albumItem(it, false, albums) } +
            r.tracks.filter { it.available && it.album_id.isNotEmpty() }.map { t ->
                MediaItem.Builder().setMediaId("album:" + t.album_id + "@" + t.id).setMediaMetadata(
                    MediaMetadata.Builder().setTitle(t.title).setArtist(t.artist).setAlbumTitle(t.album_title)
                        .setDurationMs(t.duration_ms.takeIf { it > 0 }).setExtras(groupOf(tracks))
                        .setIsBrowsable(false).setIsPlayable(true).setMediaType(MediaMetadata.MEDIA_TYPE_MUSIC).build(),
                ).build()
            }
    }

    /** Lets the app that listed [items] read their covers: no other app may. */
    private fun granted(browser: MediaSession.ControllerInfo, items: List<MediaItem>): List<MediaItem> {
        items.forEach { CoverProvider.grant(context, browser.packageName, it.mediaMetadata.artworkUri) }
        return items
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
            // The search field, and grids by default (folders say it too, for the browsers that read only theirs).
            MediaLibraryService.LibraryParams.Builder().setExtras(
                grid().apply { putBoolean(SEARCH_SUPPORTED, true) },
            ).build(),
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
        val api = api() ?: return Futures.immediateFuture(LibraryResult.ofError(SessionError.ERROR_SESSION_AUTHENTICATION_EXPIRED))
        return read {
            val all = when {
                parentId == "recent" -> api.recentAlbums().map { albumItem(it, false) }
                parentId == "playlists" -> api.playlists().filter { it.track_count > 0 }.map { albumItem(it.asAlbum(), true) }
                parentId == "albums" -> api.allAlbums().map { albumItem(it, false) }
                parentId.startsWith("album:") -> trackItems(api.album(parentId.removePrefix("album:")), false)
                parentId.startsWith("playlist:") -> trackItems(api.playlist(parentId.removePrefix("playlist:")).asAlbum(), true)
                parentId.startsWith("artist:") -> api.artist(parentId.removePrefix("artist:")).albums.map { albumItem(it, false) }
                else -> emptyList()
            }.let { granted(browser, it) }
            // Pages as the browser asks for them.
            val from = (page.coerceAtLeast(0).toLong() * pageSize.coerceAtLeast(1)).coerceAtMost(all.size.toLong()).toInt()
            LibraryResult.ofItemList(all.subList(from, minOf(all.size, from + pageSize.coerceAtLeast(1))), params)
        }
    }

    override fun onGetItem(
        session: MediaLibraryService.MediaLibrarySession, browser: MediaSession.ControllerInfo, mediaId: String,
    ): ListenableFuture<LibraryResult<MediaItem>> {
        val api = api() ?: return Futures.immediateFuture(LibraryResult.ofError(SessionError.ERROR_SESSION_AUTHENTICATION_EXPIRED))
        val pick = parse(mediaId) ?: return Futures.immediateFuture(LibraryResult.ofError(SessionError.ERROR_BAD_VALUE))
        return read {
            val a = load(api, pick.id, pick.playlist)
            val index = pick.indexIn(a)
            val item = if (pick.isWhole) albumItem(a, pick.playlist) else trackItems(a, pick.playlist).firstOrNull { it.mediaId == "album:${a.id}#$index" }
            if (item != null) LibraryResult.ofItem(granted(browser, listOf(item)).first(), null) else LibraryResult.ofError(SessionError.ERROR_BAD_VALUE)
        }
    }

    /** The last search, kept for the browser that reads its results next. */
    @Volatile private var found: Pair<String, List<MediaItem>>? = null

    override fun onSearch(
        session: MediaLibraryService.MediaLibrarySession, browser: MediaSession.ControllerInfo, query: String, params: MediaLibraryService.LibraryParams?,
    ): ListenableFuture<LibraryResult<Void>> {
        val api = api() ?: return Futures.immediateFuture(LibraryResult.ofError(SessionError.ERROR_SESSION_AUTHENTICATION_EXPIRED))
        return read {
            val items = granted(browser, if (query.isBlank()) emptyList() else searchItems(api.musicSearch(query.trim())))
            found = query to items
            session.notifySearchResultChanged(browser, query, items.size, params)
            LibraryResult.ofVoid()
        }
    }

    override fun onGetSearchResult(
        session: MediaLibraryService.MediaLibrarySession, browser: MediaSession.ControllerInfo, query: String, page: Int, pageSize: Int,
        params: MediaLibraryService.LibraryParams?,
    ): ListenableFuture<LibraryResult<ImmutableList<MediaItem>>> {
        val all = found?.takeIf { it.first == query }?.second ?: emptyList()
        val from = (page.coerceAtLeast(0).toLong() * pageSize.coerceAtLeast(1)).coerceAtMost(all.size.toLong()).toInt()
        return Futures.immediateFuture(LibraryResult.ofItemList(all.subList(from, minOf(all.size, from + pageSize.coerceAtLeast(1))), params))
    }

    /**
     * What another app hands the session to play: our own ids stay as they are, [Player.setMediaItems] reads them
     * (AndroidMusic). A voice request ("play … on ProtoFlix") comes as words: it becomes what they best name in the
     * music; with no words, what was heard last. An address of the other app's own is never read.
     */
    override fun onAddMediaItems(
        session: MediaSession, controller: MediaSession.ControllerInfo, mediaItems: MutableList<MediaItem>,
    ): ListenableFuture<MutableList<MediaItem>> {
        val asked = mediaItems.firstOrNull()?.takeIf { parse(it.mediaId) == null }?.requestMetadata?.searchQuery
            ?: return Futures.immediateFuture(mediaItems)
        val api = api() ?: return Futures.immediateFuture(mediaItems)
        val f = SettableFuture.create<MutableList<MediaItem>>()
        scope.launch {
            val id = try {
                if (asked.isBlank()) api.recentAlbums().firstOrNull()?.let { "album:" + it.id }
                else bestMatch(asked, api.musicSearch(asked.trim()))?.let { m -> if (m.startsWith("artist:")) api.artist(m.removePrefix("artist:")).albums.firstOrNull()?.let { "album:" + it.id } else m }
            } catch (e: CancellationException) {
                f.cancel(false)
                throw e
            } catch (_: Exception) {
                null
            }
            f.set(if (id != null) mutableListOf(MediaItem.Builder().setMediaId(id).build()) else mutableListOf())
        }
        return f
    }

    private fun <T : Any> read(block: suspend () -> LibraryResult<T>): ListenableFuture<LibraryResult<T>> {
        val f = SettableFuture.create<LibraryResult<T>>()
        scope.launch {
            try {
                f.set(block())
            } catch (e: CancellationException) {
                f.cancel(false)
                throw e
            } catch (_: Exception) {
                f.set(LibraryResult.ofError<T>(SessionError.ERROR_IO))
            }
        }
        return f
    }

    companion object {
        const val ROOT = "root"
        /** Android Auto on the phone: accepted only as installed with the system (onConnect). */
        const val ANDROID_AUTO = "com.google.android.projection.gearhead"

        /** The root's word for "a search field", as Android Auto reads it. */
        const val SEARCH_SUPPORTED = "android.media.browse.SEARCH_SUPPORTED"

        /** An album or a playlist, and the track it names: by its place, or by its id for a track a search found. */
        data class Pick(val id: String, val playlist: Boolean, val index: Int? = null, val trackId: String? = null) {
            val isWhole: Boolean get() = index == null && trackId == null

            /** Where the track is in [a]: 0 for the whole album, null for a track no longer there. */
            fun indexIn(a: Album): Int? = when {
                index != null -> index
                trackId != null -> a.tracks.indexOfFirst { it.id == trackId }.takeIf { it >= 0 }
                else -> 0
            }
        }

        fun parse(mediaId: String): Pick? {
            val playlist = mediaId.startsWith("playlist:")
            if (!playlist && !mediaId.startsWith("album:")) return null
            val rest = mediaId.substringAfter(':')
            val id = rest.substringBefore('#').substringBefore('@').takeIf { it.isNotEmpty() } ?: return null
            return when {
                '#' in rest -> Pick(id, playlist, index = rest.substringAfter('#').toIntOrNull() ?: return null)
                '@' in rest && !playlist -> Pick(id, false, trackId = rest.substringAfter('@').takeIf { it.isNotEmpty() } ?: return null)
                '@' in rest -> null
                else -> Pick(id, playlist)
            }
        }

        /**
         * What spoken words best name: an album, an artist or a track of that very name first (in that order: "play
         * Abbey Road", "play Queen"), then the first track found, then the first album, then the first artist.
         */
        fun bestMatch(words: String, r: MusicSearch): String? {
            val w = words.trim()
            fun same(s: String) = s.trim().equals(w, ignoreCase = true)
            val track = r.tracks.filter { it.available && it.album_id.isNotEmpty() }
            r.albums.firstOrNull { same(it.title) }?.let { return "album:" + it.id }
            r.artists.firstOrNull { same(it.name) }?.let { return "artist:" + it.id }
            track.firstOrNull { same(it.title) }?.let { return "album:" + it.album_id + "@" + it.id }
            track.firstOrNull()?.let { return "album:" + it.album_id + "@" + it.id }
            r.albums.firstOrNull()?.let { return "album:" + it.id }
            return r.artists.firstOrNull()?.let { "artist:" + it.id }
        }

        suspend fun load(api: Api, id: String, playlist: Boolean): Album = if (playlist) api.playlist(id).asAlbum() else api.album(id)
    }
}
