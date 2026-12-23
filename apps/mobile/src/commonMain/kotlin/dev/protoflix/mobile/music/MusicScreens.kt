package dev.protoflix.mobile.music

import dev.protoflix.mobile.res.music_mix_failed
import dev.protoflix.mobile.res.music_mix_play
import dev.protoflix.mobile.res.music_mix_seed
import dev.protoflix.mobile.res.music_mix_badge
import dev.protoflix.mobile.res.music_mix_name
import dev.protoflix.mobile.res.music_mixes
import dev.protoflix.core.api.dailyMixes
import dev.protoflix.core.api.DailyMix
import dev.protoflix.core.api.Api
import dev.protoflix.mobile.res.lyrics_title
import dev.protoflix.mobile.res.queue_title
import dev.protoflix.mobile.res.music_sleep_off
import dev.protoflix.mobile.res.music_sleep_left
import dev.protoflix.mobile.res.music_sleep_song_set
import dev.protoflix.mobile.res.music_sleep_song
import dev.protoflix.mobile.res.music_sleep_minutes
import dev.protoflix.mobile.res.music_sleep
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.MusicSearch
import dev.protoflix.core.api.MusicTrack
import dev.protoflix.core.api.trackLabel
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.music_albums
import dev.protoflix.mobile.res.music_empty
import dev.protoflix.mobile.res.music_failed
import dev.protoflix.mobile.res.music_next
import dev.protoflix.mobile.res.music_now
import dev.protoflix.mobile.res.music_paused
import dev.protoflix.mobile.res.music_play
import dev.protoflix.mobile.res.music_playlists
import dev.protoflix.mobile.res.music_previous
import dev.protoflix.mobile.res.music_recent
import dev.protoflix.mobile.res.music_stop
import dev.protoflix.mobile.res.music_like
import dev.protoflix.mobile.res.music_not_this
import dev.protoflix.mobile.res.music_unlike
import dev.protoflix.mobile.res.music_tracks
import dev.protoflix.mobile.res.player_pause
import dev.protoflix.mobile.res.player_play
import dev.protoflix.mobile.res.tab_music
import dev.protoflix.mobile.screens.SeekBar
import dev.protoflix.mobile.screens.clock
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.duration
import dev.protoflix.mobile.ui.rememberLoad
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.compositeOver
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import dev.protoflix.mobile.ui.rememberTone
import dev.protoflix.mobile.ui.press

/*
 * Music on the phone (ADR 0033): the server's albums, artists and the account's playlists, as on the web and the TV.
 * What plays goes on in the background; a bar above the tabs says it, and opens the whole player.
 */

private class MusicHomeData(val recent: List<Album>, val playlists: List<Album>, val albums: List<Album>, val mixes: List<DailyMix> = emptyList())

private const val COVER = 320

@Composable
private fun cover(url: String?): String? = artUrl(LocalSession.current.server.orEmpty(), url, COVER)

/** What plays: a song only passing from YouTube Music shows its YouTube image, loaded as its pages load it (ADR 0051). */
@Composable
private fun art(a: Album): String? = if (a.id.startsWith(YT_SONG) || a.cover_url?.startsWith("https://") == true) a.cover_url else cover(a.cover_url)

/** The tab: what was heard lately, the account's playlists, then every album. */
@Composable
fun MusicScreen() {
    val api = LocalSession.current.api ?: return
    // YouTube Music beside the library, for administrators while its module is on (ADR 0051).
    val yt = ytOffered()
    if (yt && YtGetting.open) {
        YouTubeView()
        return
    }
    val platform = LocalPlatform.current
    val load = rememberLoad("music:home") {
        coroutineScope {
            val recent = async { runCatching { api.recentAlbums() }.getOrDefault(emptyList()) }
            // Minutes east of UTC: the mixes change at the listener's own midnight.
            val offset = platform.utcOffsetMinutes()
            val mixes = async { runCatching { api.dailyMixes(offset) }.getOrDefault(emptyList()) }
            val lists = async { runCatching { api.playlists() }.getOrDefault(emptyList()) }
            val all = api.albums(null, limit = 120).items
            MusicHomeData(recent.await(), lists.await().filter { it.track_count > 0 }.map { it.asAlbum() }, all, mixes.await())
        }
    }
    val nav = LocalNav.current
    when (val s = load.state) {
        Load.Loading -> CenteredSpinner()
        is Load.Failed -> Box(Modifier.fillMaxSize()) { Failure(s.error, load.retry, Modifier.align(Alignment.Center)) }
        is Load.Ready -> {
            val last = s.value.recent.firstOrNull() ?: s.value.albums.firstOrNull()
            val tone by rememberTone(cover(last?.cover_url), last?.id ?: "music")
            LazyVerticalGrid(
            GridCells.Adaptive(150.dp),
            Modifier
                .fillMaxSize()
                .drawBehind {
                    val reach = 420.dp.toPx()
                    drawRect(Brush.verticalGradient(listOf(tone, Tok.Bg), 0f, reach), size = size.copy(height = reach))
                }
                .windowInsetsPadding(WindowInsets.statusBars),
            contentPadding = PaddingValues(start = Tok.Gutter, end = Tok.Gutter, top = Tok.Sp5, bottom = Tok.Sp10),
            horizontalArrangement = Arrangement.spacedBy(Tok.Sp3),
            verticalArrangement = Arrangement.spacedBy(Tok.Sp4),
        ) {
            item(key = "title", span = { GridItemSpan(maxLineSpan) }) {
                Column {
                    T(stringResource(Res.string.tab_music), Type.Hero, modifier = Modifier.padding(top = Tok.Sp4, bottom = Tok.Sp3))
                    if (yt) MusicSwitch(Modifier.padding(bottom = Tok.Sp2))
                    // Nothing plays here: another device's music can be taken up (lot 3).
                    val playingHere by (LocalPlatform.current.music?.now ?: remember { kotlinx.coroutines.flow.MutableStateFlow<NowPlaying?>(null) }).collectAsState()
                    if (playingHere == null) Devices()
                }
            }
            val d = s.value
            if (d.mixes.isNotEmpty()) item(key = "mixes", span = { GridItemSpan(maxLineSpan) }) { MixRow(api, d.mixes) }
            if (d.recent.isNotEmpty()) item(key = "recent", span = { GridItemSpan(maxLineSpan) }) {
                AlbumRow(stringResource(Res.string.music_recent), d.recent) { nav.open(Route.Album(it.id, playlist = false)) }
            }
            if (d.playlists.isNotEmpty()) item(key = "lists", span = { GridItemSpan(maxLineSpan) }) {
                AlbumRow(stringResource(Res.string.music_playlists), d.playlists) { nav.open(Route.Album(it.id, playlist = true)) }
            }
            item(key = "all", span = { GridItemSpan(maxLineSpan) }) {
                T(stringResource(Res.string.music_albums), Type.Section, modifier = Modifier.padding(top = Tok.Sp5))
            }
            if (d.albums.isEmpty()) item(key = "empty", span = { GridItemSpan(maxLineSpan) }) {
                T(stringResource(Res.string.music_empty), Type.Body, Tok.TextMuted)
            }
            items(d.albums, key = { it.id }) { a -> AlbumTile(a, Modifier.fillMaxWidth()) { nav.open(Route.Album(a.id, playlist = false)) } }
        }
        }
    }
}

/** « Mixes du jour » (lot 6): the radio of an artist listened to lately, one per mix, drawn by the server each day. */
@Composable
private fun MixRow(api: Api, mixes: List<DailyMix>) {
    val session = LocalSession.current
    val music = LocalPlatform.current.music
    var failed by remember { mutableStateOf(false) }
    Column {
        T(stringResource(Res.string.music_mixes), Type.Section)
        Spacer(Modifier.height(Tok.Sp3))
        LazyRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
            items(mixes, key = { "mix:" + it.artist.id }) { m ->
                val name = stringResource(Res.string.music_mix_name, m.n)
                Column(Modifier.width(132.dp).press(stringResource(Res.string.music_mix_play, m.n, m.artist.name)) {
                    failed = false
                    if (music != null) ServerMusic.start(api, music, "${session.server}|${session.account?.id}", "radio", m.artist.id, fallback = { failed = true })
                }) {
                    Box(Modifier.fillMaxWidth().aspectRatio(1f).shadow(10.dp, Tok.RCard).clip(Tok.RCard)) {
                        Art(cover(m.album.cover_url), Modifier.fillMaxSize(), key = "mix:" + m.album.id)
                        T(stringResource(Res.string.music_mix_badge, m.n), Type.Label, Tok.Text,
                            Modifier.align(Alignment.BottomStart).padding(Tok.Sp2).clip(Tok.RCard).background(Tok.Bg.copy(alpha = 0.72f)).padding(horizontal = Tok.Sp2, vertical = Tok.Sp1), maxLines = 1)
                    }
                    Spacer(Modifier.height(Tok.Sp2))
                    T(name, Type.Label, Tok.Text, maxLines = 1)
                    T(stringResource(Res.string.music_mix_seed, m.artist.name), Type.Caption, Tok.TextMuted, maxLines = 1)
                }
            }
        }
        if (failed) T(stringResource(Res.string.music_mix_failed), Type.Caption, Tok.Warning, Modifier.padding(top = Tok.Sp2))
    }
}

@Composable
private fun AlbumRow(title: String, albums: List<Album>, open: (Album) -> Unit) {
    Column {
        T(title, Type.Section)
        Spacer(Modifier.height(Tok.Sp3))
        LazyRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
            items(albums, key = { it.id }) { a -> AlbumTile(a, Modifier.width(132.dp)) { open(a) } }
        }
    }
}

@Composable
private fun AlbumTile(a: Album, modifier: Modifier, open: () -> Unit) {
    Column(modifier.press(a.title, onClick = open)) {
        Art(cover(a.cover_url), Modifier.fillMaxWidth().aspectRatio(1f).shadow(10.dp, Tok.RCard).clip(Tok.RCard), key = a.id)
        Spacer(Modifier.height(Tok.Sp2))
        T(a.title, Type.Label, Tok.Text, maxLines = 1)
        a.artist.name.takeIf { it.isNotBlank() }?.let { T(it, Type.Caption, Tok.TextMuted, maxLines = 1) }
    }
}

/** An album, or a playlist shown as one: its cover, what it is, its tracks; a touch plays from that track. */
@Composable
fun AlbumScreen(id: String, playlist: Boolean) {
    val session = LocalSession.current
    val api = session.api ?: return
    val key = "${session.server}|${session.account?.id}"
    val nav = LocalNav.current
    val music = LocalPlatform.current.music
    val load = rememberLoad(if (playlist) "playlist:$id" else "album:$id") { if (playlist) api.playlist(id).asAlbum() else api.album(id) }
    val now by (music?.now ?: remember { kotlinx.coroutines.flow.MutableStateFlow<NowPlaying?>(null) }).collectAsState()
    Box(Modifier.fillMaxSize()) {
        when (val s = load.state) {
            Load.Loading -> CenteredSpinner()
            is Load.Failed -> Failure(s.error, load.retry, Modifier.align(Alignment.Center))
            is Load.Ready -> {
                val a = s.value
                val discs = a.tracks.maxOfOrNull { it.disc } ?: 1
                val tone by rememberTone(cover(a.cover_url), a.id)
                LazyColumn(
                    Modifier
                        .fillMaxSize()
                        .drawBehind {
                            val end = 640.dp.toPx()
                            drawRect(Brush.verticalGradient(listOf(tone, Tok.Bg), 0f, end), size = size.copy(height = end))
                        }
                        .windowInsetsPadding(WindowInsets.statusBars),
                    contentPadding = PaddingValues(bottom = Tok.Sp10),
                ) {
                    item(key = "head") {
                        Column(Modifier.fillMaxWidth().padding(horizontal = Tok.Gutter).padding(top = 56.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                            Art(cover(a.cover_url), Modifier.widthIn(max = 280.dp).fillMaxWidth(0.7f).aspectRatio(1f).shadow(28.dp, Tok.RLg).clip(Tok.RLg), key = a.id)
                            Spacer(Modifier.height(Tok.Sp5))
                            T(a.title, Type.Display, align = TextAlign.Center, maxLines = 3)
                            if (!playlist && a.artist.name.isNotBlank()) {
                                T(
                                    a.artist.name, Type.Body, Tok.TextSecondary,
                                    Modifier.clip(Tok.RSm).clickable(enabled = a.artist.id.isNotBlank() && !a.compilation, role = Role.Button) {
                                        nav.open(Route.Artist(a.artist.id))
                                    }.padding(Tok.Sp1),
                                    maxLines = 1,
                                )
                            }
                            val facts = listOfNotNull(
                                a.year?.toString(),
                                pluralStringResource(Res.plurals.music_tracks, a.tracks.size, a.tracks.size),
                                a.duration_ms.takeIf { it > 0 }?.let { duration(it) },
                                a.format?.label(','),
                            )
                            T(facts.joinToString(" · "), Type.Small, Tok.TextMuted, align = TextAlign.Center)
                            Spacer(Modifier.height(Tok.Sp4))
                            if (music != null && a.tracks.any { it.available }) {
                                Button(
                                    stringResource(Res.string.music_play), { ServerMusic.startAlbum(api, music, key, a, 0, playlist) },
                                    Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.Play,
                                )
                            }
                            if (a.tracks.any { it.available }) {
                                Spacer(Modifier.height(Tok.Sp3))
                                dev.protoflix.mobile.remote.CastButton({ dev.protoflix.core.remote.RemoteCommand.music(listOf(a.id)) }, Modifier.fillMaxWidth())
                            }
                            Spacer(Modifier.height(Tok.Sp3))
                        }
                    }
                    a.tracks.forEachIndexed { i, t ->
                        item(key = "t$i") {
                            // The track playing: in this album, or the song of the server's queue that is this track.
                            val here = now?.let { (it.album.id == a.id && it.index == i) || (it.album.id.startsWith(QUEUE) && it.track?.id == t.id) } == true
                            TrackRow(t, trackLabel(t, discs), here, playlist) { music?.let { m -> ServerMusic.startAlbum(api, m, key, a, i, playlist) } }
                        }
                    }
                }
            }
        }
        IconButton(
            Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() },
            Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(Tok.Sp2), ground = Tok.Bg.copy(alpha = 0.55f),
        )
    }
}

@Composable
private fun TrackRow(t: MusicTrack, label: String, here: Boolean, playlist: Boolean, play: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 52.dp).clickable(enabled = t.available, role = Role.Button, onClickLabel = t.title, onClick = play)
            .padding(horizontal = Tok.Gutter, vertical = Tok.Sp2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            // The track playing stands out in weight and white, not in red: red is the brand's alone.
            T(label, if (here) Type.Body.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.Bold) else Type.Body, if (here) Tok.Text else if (t.available) Tok.TextSecondary else Tok.TextDim, maxLines = 2)
            val under = if (playlist) listOf(t.artist, t.album_title.orEmpty()) else listOf(t.artist.takeIf { it.isNotBlank() }.orEmpty())
            under.filter { it.isNotBlank() }.takeIf { it.isNotEmpty() }?.let { T(it.joinToString(" · "), Type.Caption, Tok.TextMuted, maxLines = 1) }
        }
        if (t.duration_ms > 0) T(clock(t.duration_ms), Type.Small, Tok.TextMuted)
    }
}

/** An artist and their albums, the latest first. */
@Composable
fun ArtistScreen(id: String) {
    val api = LocalSession.current.api ?: return
    val nav = LocalNav.current
    val load = rememberLoad("artist:$id") { api.artist(id) }
    Box(Modifier.fillMaxSize()) {
        when (val s = load.state) {
            Load.Loading -> CenteredSpinner()
            is Load.Failed -> Failure(s.error, load.retry, Modifier.align(Alignment.Center))
            is Load.Ready -> LazyVerticalGrid(
                GridCells.Adaptive(150.dp),
                Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars),
                contentPadding = PaddingValues(start = Tok.Gutter, end = Tok.Gutter, top = 56.dp, bottom = Tok.Sp10),
                horizontalArrangement = Arrangement.spacedBy(Tok.Sp3),
                verticalArrangement = Arrangement.spacedBy(Tok.Sp4),
            ) {
                item(key = "name", span = { GridItemSpan(maxLineSpan) }) { T(s.value.name, Type.Title, maxLines = 2) }
                items(s.value.albums, key = { it.id }) { a -> AlbumTile(a, Modifier.fillMaxWidth()) { nav.open(Route.Album(a.id, playlist = false)) } }
            }
        }
        IconButton(
            Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() },
            Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(Tok.Sp2), ground = Tok.Bg.copy(alpha = 0.55f),
        )
    }
}

/** The bar above the tabs while music plays or waits in pause; a touch opens the whole player. */
@Composable
fun MiniPlayer(music: MusicPlayer, open: () -> Unit) {
    val now by music.now.collectAsState()
    val n = now ?: return
    val t = n.track ?: return
    Row(
        Modifier.fillMaxWidth().background(Tok.Surface2).clickable(role = Role.Button, onClick = open).padding(horizontal = Tok.Sp3, vertical = Tok.Sp2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Art(art(n.album), Modifier.size(40.dp).clip(Tok.RSm), key = n.album.id)
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(t.title, Type.Label, maxLines = 1)
            T(
                if (n.failed) stringResource(Res.string.music_failed) else listOf(t.artist, n.album.title).filter { it.isNotBlank() }.joinToString(" · "),
                Type.Caption, if (n.failed) Tok.Danger else Tok.TextMuted, maxLines = 1,
            )
        }
        if (n.waiting && !n.playing) Box(Modifier.size(44.dp), contentAlignment = Alignment.Center) { Spinner(Modifier.size(20.dp)) }
        else IconButton(if (n.playing) Icons.Pause else Icons.Play, stringResource(if (n.playing) Res.string.player_pause else Res.string.player_play), { music.toggle() })
        IconButton(Icons.SkipForward, stringResource(Res.string.music_next), { music.next() })
    }
}

/** The whole player, over the page: the cover large, where it is in the track, and the buttons. */
@Composable
fun NowPlayingSheet(music: MusicPlayer, close: () -> Unit) {
    val now by music.now.collectAsState()
    val n = now
    if (n == null) {
        LaunchedEffect(Unit) { close() }
        return
    }
    SystemBack(enabled = true, onBack = close)
    val nav = LocalNav.current
    var position by remember { mutableLongStateOf(music.positionMs()) }
    var length by remember { mutableLongStateOf(music.durationMs()) }
    LaunchedEffect(music) {
        while (true) {
            position = music.positionMs()
            length = music.durationMs()
            delay(500)
        }
    }
    val tone by rememberTone(art(n.album), n.album.id)
    var choosingSleep by remember { mutableStateOf(false) }
    var showingQueue by remember { mutableStateOf(false) }
    var showingLyrics by remember { mutableStateOf(false) }
    Box(Modifier.fillMaxSize()) {
    Box(
        Modifier
            .fillMaxSize()
            .background(Brush.verticalGradient(0f to tone, 0.62f to Color.Black.copy(alpha = 0.92f).compositeOver(tone), 1f to Tok.Bg))
            .clickable(remember { MutableInteractionSource() }, null) {}
            .windowInsetsPadding(WindowInsets.safeDrawing),
    ) {
        Column(Modifier.fillMaxSize().padding(Tok.Gutter), horizontalAlignment = Alignment.CenterHorizontally) {
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                IconButton(Icons.ArrowLeft, stringResource(Res.string.back), close)
                Spacer(Modifier.weight(1f))
                val sleep by music.sleep.collectAsState()
                Column(horizontalAlignment = Alignment.CenterHorizontally) {
                    T(stringResource(if (n.playing) Res.string.music_now else Res.string.music_paused), Type.Caption, Tok.TextMuted)
                    sleep?.let { s -> T(sleepLine(s, position), Type.Caption, Tok.TextDim) }
                }
                Spacer(Modifier.weight(1f))
                // A song of the library may have lyrics beside it; a song only passing has none.
                if (n.track?.id != null) IconButton(Icons.MicVocal, stringResource(Res.string.lyrics_title), { showingLyrics = true })
                if (ServerMusic.state.collectAsState().value != null) IconButton(Icons.ListMusic, stringResource(Res.string.queue_title), { showingQueue = true })
                IconButton(Icons.Moon, stringResource(Res.string.music_sleep), { choosingSleep = true }, ground = if (sleep != null) Tok.Text.copy(alpha = 0.2f) else Color.Transparent)
                IconButton(Icons.X, stringResource(Res.string.music_stop), { music.stop(); close() })
            }
            Spacer(Modifier.weight(0.5f))
            // The cover breathes with the music: full size while it plays, a step back when paused.
            val breath by animateFloatAsState(if (n.playing) 1f else 0.9f, spring(dampingRatio = 0.7f, stiffness = 220f), label = "cover")
            Art(
                art(n.album),
                Modifier.widthIn(max = 360.dp).fillMaxWidth().aspectRatio(1f).graphicsLayer { scaleX = breath; scaleY = breath }.shadow(32.dp, Tok.RLg).clip(Tok.RLg),
                key = n.album.id,
            )
            Spacer(Modifier.height(Tok.Sp8))
            val t = n.track
            T(t?.title.orEmpty(), Type.Title.copy(fontWeight = androidx.compose.ui.text.font.FontWeight.Bold), align = TextAlign.Center, maxLines = 2)
            T(
                listOfNotNull(t?.artist?.takeIf { it.isNotBlank() }, t?.album_title ?: n.album.title).joinToString(" · "),
                Type.Body, Tok.TextSecondary,
                Modifier.clip(Tok.RSm).clickable(role = Role.Button) {
                    // A song of the server's queue opens the album it belongs to; a song only passing has none.
                    val albumId = if (n.album.id.startsWith(QUEUE)) t?.album_id?.takeIf { it.isNotBlank() } else n.album.id
                    if (albumId != null) { close(); nav.open(Route.Album(albumId, n.fromPlaylist)) }
                }.padding(Tok.Sp1),
                align = TextAlign.Center, maxLines = 2,
            )
            if (n.failed) T(stringResource(Res.string.music_failed), Type.Small, Tok.Danger)
            // A song of the server's queue: why the radio chose it, « J'aime » and « Pas ce titre ».
            val queue by ServerMusic.state.collectAsState()
            val cur = queue?.current?.takeIf { n.album.id == QUEUE + it.id }
            if (cur != null) {
                Spacer(Modifier.height(Tok.Sp2))
                cur.reason?.text?.takeIf { it.isNotBlank() }?.let { T(it, Type.Caption, Tok.TextMuted, align = TextAlign.Center, maxLines = 2) }
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Tok.Sp4)) {
                    IconButton(
                        Icons.Heart, stringResource(if (cur.liked) Res.string.music_unlike else Res.string.music_like), { ServerMusic.like() },
                        ground = if (cur.liked) Tok.Text.copy(alpha = 0.2f) else Color.Transparent,
                    )
                    if (cur.part == "auto") IconButton(Icons.ThumbsDown, stringResource(Res.string.music_not_this), { ServerMusic.notThis() })
                }
            }
            Spacer(Modifier.height(Tok.Sp5))
            SeekBar(position, length, onSeek = { music.seekTo(it); position = it }, onScrub = {})
            Row(Modifier.fillMaxWidth()) {
                T(clock(position), Type.Caption, Tok.TextSecondary)
                Spacer(Modifier.weight(1f))
                T(clock(length), Type.Caption, Tok.TextSecondary)
            }
            Spacer(Modifier.height(Tok.Sp4))
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Tok.Sp8)) {
                IconButton(Icons.SkipBack, stringResource(Res.string.music_previous), { music.previous() })
                Box(
                    Modifier.size(72.dp).background(Tok.Text, Tok.RPill)
                        .clickable(role = Role.Button, onClickLabel = stringResource(if (n.playing) Res.string.player_pause else Res.string.player_play)) { music.toggle() },
                    contentAlignment = Alignment.Center,
                ) {
                    if (n.waiting && !n.playing) Spinner(Modifier.size(32.dp), Tok.OnContrast)
                    else Icon(if (n.playing) Icons.Pause else Icons.Play, size = 30.dp, tint = Tok.OnContrast)
                }
                IconButton(Icons.SkipForward, stringResource(Res.string.music_next), { music.next() })
            }
            Spacer(Modifier.weight(1f))
        }
    }
    if (choosingSleep) SleepSheet(music) { choosingSleep = false }
    if (showingQueue) QueueSheet { showingQueue = false }
    val lyricsApi = LocalSession.current.api
    val lyricsOf = n.track?.id
    if (showingLyrics && lyricsApi != null && lyricsOf != null) LyricsSheet(lyricsApi, music, lyricsOf) { showingLyrics = false }
    }
}

/** What the timer says under « En cours »; [position] changes twice a second, so the minutes count down with it. */
@Suppress("UNUSED_PARAMETER")
@Composable
private fun sleepLine(s: Sleep, position: Long): String = when (s) {
    Sleep.EndOfSong -> stringResource(Res.string.music_sleep_song_set)
    is Sleep.At -> {
        val left = ((s.epochMs - kotlin.time.Clock.System.now().toEpochMilliseconds()) / 60_000 + 1).coerceAtLeast(1).toInt()
        stringResource(Res.string.music_sleep_left, left)
    }
}

/** The sleep timer's choices (lot 5): 15, 30 or 60 minutes, the end of the song, or off. */
@Composable
private fun SleepSheet(music: MusicPlayer, close: () -> Unit) {
    val now = { kotlin.time.Clock.System.now().toEpochMilliseconds() }
    dev.protoflix.mobile.screens.BottomSheet(close) {
        T(stringResource(Res.string.music_sleep), Type.Heading)
        Spacer(Modifier.height(Tok.Sp4))
        for (min in listOf(15, 30, 60)) {
            dev.protoflix.mobile.ui.Button(stringResource(Res.string.music_sleep_minutes, min), { music.setSleep(Sleep.At(now() + min * 60_000L)); close() },
                Modifier.fillMaxWidth(), kind = dev.protoflix.mobile.ui.ButtonKind.Secondary)
            Spacer(Modifier.height(Tok.Sp2))
        }
        dev.protoflix.mobile.ui.Button(stringResource(Res.string.music_sleep_song), { music.setSleep(Sleep.EndOfSong); close() },
            Modifier.fillMaxWidth(), kind = dev.protoflix.mobile.ui.ButtonKind.Secondary)
        if (music.sleep.value != null) {
            Spacer(Modifier.height(Tok.Sp2))
            dev.protoflix.mobile.ui.Button(stringResource(Res.string.music_sleep_off), { music.setSleep(null); close() },
                Modifier.fillMaxWidth(), kind = dev.protoflix.mobile.ui.ButtonKind.Ghost)
        }
    }
}

/** What the search finds in the music: artists, albums, tracks; a track opens its album, where it plays from. */
@Composable
fun MusicResults(m: MusicSearch) {
    if (m.isEmpty) return
    val nav = LocalNav.current
    Column(Modifier.fillMaxWidth()) {
        T(stringResource(Res.string.tab_music), Type.Large)
        Spacer(Modifier.height(Tok.Sp3))
        if (m.artists.isNotEmpty()) {
            LazyRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                items(m.artists, key = { it.id }) { a ->
                    T(
                        a.name, Type.Label, Tok.TextSecondary,
                        Modifier.clip(Tok.RPill).background(Tok.Surface2).clickable(role = Role.Button) { nav.open(Route.Artist(a.id)) }
                            .padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
                        maxLines = 1,
                    )
                }
            }
            Spacer(Modifier.height(Tok.Sp3))
        }
        if (m.albums.isNotEmpty()) {
            LazyRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
                items(m.albums, key = { it.id }) { a -> AlbumTile(a, Modifier.width(120.dp)) { nav.open(Route.Album(a.id, playlist = false)) } }
            }
            Spacer(Modifier.height(Tok.Sp3))
        }
        m.tracks.take(10).forEach { t ->
            Row(
                Modifier.fillMaxWidth().heightIn(min = 52.dp).clickable(enabled = t.album_id.isNotBlank(), role = Role.Button) {
                    nav.open(Route.Album(t.album_id, playlist = false))
                }.padding(vertical = Tok.Sp1),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Art(cover(t.cover_url), Modifier.size(40.dp).clip(Tok.RSm), key = t.id)
                Spacer(Modifier.width(Tok.Sp3))
                Column(Modifier.weight(1f)) {
                    T(t.title, Type.Body, maxLines = 1)
                    T(listOfNotNull(t.artist.takeIf { it.isNotBlank() }, t.album_title).joinToString(" · "), Type.Caption, Tok.TextMuted, maxLines = 1)
                }
                if (t.duration_ms > 0) T(clock(t.duration_ms), Type.Small, Tok.TextMuted)
            }
        }
        Spacer(Modifier.height(Tok.Sp4))
    }
}
