package dev.protoflix.tv.ui.screens

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.platform.LocalContext
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.MusicTrack
import dev.protoflix.tv.R
import dev.protoflix.tv.data.Session
import dev.protoflix.tv.ui.Entry
import dev.protoflix.tv.ui.LocalEntry
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Nav
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.Menu
import dev.protoflix.tv.ui.design.MenuItem
import dev.protoflix.tv.ui.design.SolidIcons
import dev.protoflix.tv.ui.player.MusicPlayback
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch

/**
 * What can be done with an album, a playlist, an artist or a song from any page of the music: play, shuffle, put after
 * the song playing, open. The player opens only if the page that asked is still in front.
 */
internal class MusicActions(private val context: Context, private val session: Session, private val nav: Nav, private val entry: Entry, private val scope: CoroutineScope) {
    private val key get() = "${session.server}|${session.account?.id}"

    private fun open(screen: Screen) {
        if (nav.current === entry) nav.push(screen)
    }

    private fun failed() = Menu.say(context.getString(R.string.music_start_failed))

    /** Starts [kind] [id] on the server's queue; [older] is what a server without queues does, null when it cannot. */
    fun start(kind: String, id: String, shuffle: Boolean? = null, older: (() -> Unit)? = null) {
        val api = session.api ?: return
        MusicPlayback.startServer(context, api, key, kind, id, shuffle = shuffle, onStart = { open(Screen.MusicPlayer(it, -1)) }, fallback = older ?: ::failed)
    }

    fun play(a: Album, playlist: Boolean = false, shuffle: Boolean = false) =
        start(if (playlist) "playlist" else "album", a.id, shuffle = shuffle) { open(Screen.MusicPlayer(a.id, 0, playlist, shuffle = shuffle)) }

    /** After the song playing ([next]) or at the end of what was added; with nothing playing, they start instead. */
    private fun add(next: Boolean, instead: () -> Unit, songs: suspend () -> List<String>) {
        if (MusicPlayback.server == null) return instead()
        scope.launch {
            val ids = try { songs() } catch (e: CancellationException) { throw e } catch (_: Exception) { emptyList() }
            if (ids.isEmpty()) return@launch failed()
            MusicPlayback.serverAdd(ids, next) { ok ->
                if (ok) Menu.say(context.getString(if (next) R.string.music_added_next else R.string.music_added_last)) else failed()
            }
        }
    }

    private suspend fun songsOf(a: Album, playlist: Boolean): List<String> {
        val api = session.api ?: return emptyList()
        val full = if (a.tracks.isNotEmpty()) a else if (playlist) api.playlist(a.id).asAlbum() else api.album(a.id)
        return full.tracks.filter { it.available }.map { it.id }
    }

    /** OK held on an album or a playlist. */
    fun albumMenu(a: Album, playlist: Boolean = false) = Menu.show(a.title, a.artist.name, a.cover_url to a.id, listOfNotNull(
        MenuItem(context.getString(R.string.action_play), SolidIcons.Play) { play(a, playlist) },
        MenuItem(context.getString(R.string.music_shuffle_play), Icons.Shuffle) { play(a, playlist, shuffle = true) },
        MenuItem(context.getString(R.string.music_play_next), Icons.SkipForward) { add(true, { play(a, playlist) }) { songsOf(a, playlist) } },
        MenuItem(context.getString(R.string.music_play_last), Icons.Plus) { add(false, { play(a, playlist) }) { songsOf(a, playlist) } },
        MenuItem(context.getString(if (playlist) R.string.music_see_playlist else R.string.music_see_album), Icons.Music) { open(Screen.Album(a.id, playlist)) }
            .takeIf { (entry.screen as? Screen.Album)?.id != a.id },
        MenuItem(context.getString(R.string.music_see_artist), Icons.User) { open(Screen.Artist(a.artist.id, a.artist.name)) }
            .takeIf { !playlist && !a.compilation && a.artist.id.isNotBlank() && (entry.screen as? Screen.Artist)?.id != a.artist.id },
    ))

    /** OK held on a song of an album, a playlist or a search. */
    fun songMenu(t: MusicTrack, cover: String?, play: () -> Unit) = Menu.show(t.title, t.artist, cover to t.album_id, listOfNotNull(
        MenuItem(context.getString(R.string.action_play), SolidIcons.Play, run = play),
        MenuItem(context.getString(R.string.music_play_next), Icons.SkipForward) { add(true, play) { listOf(t.id) } },
        MenuItem(context.getString(R.string.music_play_last), Icons.Plus) { add(false, play) { listOf(t.id) } },
        MenuItem(context.getString(R.string.music_song_radio), Icons.Radio) { start("radio", t.id, older = play) },
        MenuItem(context.getString(R.string.music_see_album), Icons.Music) { open(Screen.Album(t.album_id)) }
            .takeIf { t.album_id.isNotBlank() && (entry.screen as? Screen.Album)?.id != t.album_id },
    ))
}

@Composable
internal fun rememberMusicActions(): MusicActions {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    return remember(session, nav, entry) { MusicActions(context, session, nav, entry, scope) }
}
