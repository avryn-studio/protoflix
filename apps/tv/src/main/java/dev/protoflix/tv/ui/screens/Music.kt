package dev.protoflix.tv.ui.screens



import dev.protoflix.core.api.dailyMixes
import androidx.compose.foundation.horizontalScroll
import androidx.compose.animation.core.animateFloat
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.animation.core.tween
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.draw.drawBehind
import androidx.compose.foundation.layout.offset
import android.view.KeyEvent as NativeKey
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.foundation.focusGroup
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.AlbumArtist
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.trackLabel
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalEntry
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.TITLES_REFRESH_MS
import dev.protoflix.tv.ui.design.fadeEdges
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.EmptyState
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalTone
import dev.protoflix.tv.ui.design.SolidIcons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Tone
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.rememberTitleColor
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.design.liftFocus
import dev.protoflix.tv.ui.design.bleed
import dev.protoflix.tv.ui.player.MusicController
import dev.protoflix.tv.ui.player.MusicPlayback
import dev.protoflix.tv.ui.player.clock
import dev.protoflix.tv.ui.rememberLoad
import dev.protoflix.core.api.downloads
import kotlinx.coroutines.async
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay

/** The separator String.format used here before the label moved to core: the device's, for 44,1 kHz in French. */
private val Decimal = java.text.DecimalFormatSymbols.getInstance().decimalSeparator

/** What plays, at the top of the music page: OK goes back to it. */
@Composable
private fun NowPlayingRow(a: Album) {
    val nav = LocalNav.current
    val c = MusicPlayback.controller ?: return
    val t = c.current
    Row(
        Modifier
            .fillMaxWidth()
            .tvPress("music:now", default = true, radius = 14.dp, grow = 1.01f) { nav.push(Screen.MusicPlayer(a.id, -1, MusicPlayback.fromPlaylist)) }
            .clip(Tok.RMd)
            .background(Tok.Surface2)
            .padding(horizontal = 20.dp, vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        Box(Modifier.size(72.dp).clip(Tok.RSm).background(Tok.Surface3)) { Artwork(a.cover_url, a.id, ArtWidth.Large, Modifier.fillMaxSize()) }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            T(stringResource(if (c.playing) R.string.music_now else R.string.music_paused), Type.Small, Tok.TextMuted, maxLines = 1)
            T(listOfNotNull(t?.title, t?.artist).filter { it.isNotBlank() }.joinToString(" · "), Type.Label, maxLines = 1)
        }
        Icon(if (c.playing) SolidIcons.Pause else SolidIcons.Play, 28.dp, Tok.TextSecondary)
    }
}

/** The way to YouTube Music, beside the page's title (ADR 0051). */
@Composable
private fun YouTubeEntry() {
    val nav = LocalNav.current
    Button(stringResource(R.string.yt_tab), icon = Icons.Search, key = "music:youtube") { nav.push(Screen.YouTube) }
}

/** An artist and their albums, the latest first. */
@Composable
fun ArtistScreen(args: Screen.Artist) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val loaded by rememberLoad("artist:${args.id}") { session.api!!.artist(args.id) }
    val artist = (loaded as? Load.Ready)?.value
    when {
        loaded is Load.Failed -> ErrorPage((loaded as Load.Failed).error)
        artist == null -> Box(Modifier.fillMaxSize().background(Tok.Bg))
        else -> LazyVerticalGrid(
            GridCells.Fixed(6),
            Modifier.fillMaxSize().background(Tok.Bg),
            contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 56.dp, bottom = 64.dp),
            horizontalArrangement = Arrangement.spacedBy(28.dp),
            verticalArrangement = Arrangement.spacedBy(28.dp),
        ) {
            item(key = "head", span = { GridItemSpan(maxLineSpan) }) {
                Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
                    T(artist.name.ifBlank { args.name }, Type.H1, maxLines = 1)
                    T(LocalContext.current.resources.getQuantityString(R.plurals.music_albums_count, artist.albums.size, artist.albums.size), Type.Small, Tok.TextMuted, maxLines = 1)
                }
            }
            items(artist.albums, key = { it.id }) { a ->
                AlbumCard(a, "artist-album:${a.id}", default = a.id == artist.albums.firstOrNull()?.id) { nav.push(Screen.Album(a.id)) }
            }
        }
    }
}

/** An album, or a playlist made to look like one. */
private suspend fun dev.protoflix.core.api.Api.albumOrPlaylist(id: String, playlist: Boolean): Album =
    if (playlist) playlist(id).asAlbum() else album(id)

/** An album's cover, square, with its title and artist under it. */
@Composable
internal fun AlbumCard(a: Album, key: String, default: Boolean = false, onClick: () -> Unit) {
    Column(Modifier.fillMaxWidth().liftFocus(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(
            Modifier
                .tvPress(key, default, radius = 12.dp, onClick = onClick)
                .fillMaxWidth()
                .aspectRatio(1f)
                .clip(Tok.RMd)
                .background(Tok.Surface2),
        ) { Artwork(a.cover_url, a.id, ArtWidth.Large, Modifier.fillMaxSize()) }
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(a.title, Type.Label, maxLines = 1)
            T(a.artist.name, Type.Small, Tok.TextMuted, maxLines = 1)
        }
    }
}

/**
 * Musique: what was listened to last, then every album, newest first. The entry shows only on a server that serves
 * music and has some for this account.
 */
@Composable
fun MusicScreen() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    val api = session.api!!
    val grid = remember { entry.keep("grid") { LazyGridState() } }
    val recent by rememberLoad("music:recent", TITLES_REFRESH_MS) { api.recentAlbums() }
    val lists by rememberLoad("music:playlists", TITLES_REFRESH_MS) { api.playlists() }
    // The mixes of the day (lot 6), changing at the TV's midnight: minutes east of UTC.
    val mixLoad by rememberLoad("music:mixes", TITLES_REFRESH_MS) {
        api.dailyMixes(java.util.TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60_000)
    }
    val mixes = (mixLoad as? Load.Ready)?.value.orEmpty()
    val mixContext = LocalContext.current
    val albums = remember { entry.keep("albums") { mutableStateListOf<Album>() } }
    var cursor by remember { mutableStateOf(entry.memo["cursor"] as? String) }
    var done by remember { mutableStateOf(entry.memo["done"] == true) }
    var failed by remember { mutableStateOf<Throwable?>(null) }
    var loading by remember { mutableStateOf(false) }

    suspend fun more() {
        if (loading || done) return
        loading = true
        try {
            val page = api.albums(cursor)
            val have = albums.mapTo(HashSet()) { it.id }
            albums.addAll(page.items.filterNot { it.id in have })
            cursor = page.next_cursor
            done = page.next_cursor == null
            entry.memo["cursor"] = cursor
            entry.memo["done"] = done
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failed = e
        } finally {
            loading = false
        }
    }
    LaunchedEffect(Unit) { if (albums.isEmpty()) more() }
    // Albums added since come first, as new films do in their grid.
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(Unit) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                delay(TITLES_REFRESH_MS)
                val page = runCatching { api.albums(null) }.getOrNull() ?: continue
                val have = albums.mapTo(HashSet()) { it.id }
                val fresh = page.items.filterNot { it.id in have }
                if (fresh.isNotEmpty() && albums.isNotEmpty()) albums.addAll(0, fresh)
            }
        }
    }
    LaunchedEffect(grid) {
        snapshotFlow { grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }.collect { last ->
            if (last >= grid.layoutInfo.totalItemsCount - 12) more()
        }
    }
    val heard = (recent as? Load.Ready)?.value.orEmpty()
    val yt = youTubeShown()
    // The albums YouTube Music brought in (ADR 0051): the downloads say which, by what each became.
    val fromYt by rememberLoad("music:youtube:$yt", TITLES_REFRESH_MS) {
        if (!yt) emptyList() else kotlinx.coroutines.coroutineScope {
            api.downloads().filter { it.origin == "youtube" && it.state == "completed" }.mapNotNull { w -> w.work?.takeIf { !it.gone }?.item_id }.distinct().take(24)
                .map { id -> async { runCatching { api.album(id) }.getOrNull() } }.mapNotNull { it.await() }
        }
    }
    val youtubeAlbums = (fromYt as? Load.Ready)?.value.orEmpty()
    val error = failed
    when {
        error != null && albums.isEmpty() -> ErrorPage(error)
        done && albums.isEmpty() -> EmptyState(Icons.Music, stringResource(R.string.music_empty), null, Modifier.padding(start = Tok.PageStart), action = if (yt) ({ YouTubeEntry() }) else null)
        else -> LazyVerticalGrid(
            GridCells.Fixed(6),
            Modifier.fillMaxSize().background(Tok.Bg).fadeEdges(top = 40.dp, showTop = { grid.canScrollBackward }),
            state = grid,
            contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 56.dp, bottom = 64.dp),
            horizontalArrangement = Arrangement.spacedBy(28.dp),
            verticalArrangement = Arrangement.spacedBy(28.dp),
        ) {
            item(key = "head", span = { GridItemSpan(maxLineSpan) }) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(32.dp)) {
                    T(stringResource(R.string.nav_music), Type.H1, maxLines = 1)
                    if (yt) YouTubeEntry()
                }
            }
            MusicPlayback.album?.let { playing ->
                item(key = "now", span = { GridItemSpan(maxLineSpan) }) { NowPlayingRow(playing) }
            }
            // Nothing plays here: what the account's other devices play, to take it up on this TV (ADR 0057).
            if (MusicPlayback.controller == null) item(key = "devices", span = { GridItemSpan(maxLineSpan) }) {
                MusicDevices(api, here = false) { MusicPlayback.album?.id?.let { nav.push(Screen.MusicPlayer(it, -1)) } }
            }
            if (mixes.isNotEmpty()) {
                item(key = "mixes-title", span = { GridItemSpan(maxLineSpan) }) { T(stringResource(R.string.music_mixes), Type.Title, maxLines = 1) }
                item(key = "mixes", span = { GridItemSpan(maxLineSpan) }) {
                    LazyRow(Modifier.bleed(start = 16.dp, end = 64.dp), contentPadding = PaddingValues(start = 16.dp, end = 64.dp, top = Tok.RingRoom, bottom = 12.dp), horizontalArrangement = Arrangement.spacedBy(28.dp)) {
                        items(mixes, key = { "mix:" + it.artist.id }) { m ->
                            // The radio « mêmes goûts » of the artist, on the server's queue; the card shows one of their albums.
                            val shown = m.album.copy(title = stringResource(R.string.music_mix_name, m.n), artist = AlbumArtist(name = stringResource(R.string.music_mix_seed, m.artist.name)))
                            Box(Modifier.width(232.dp)) {
                                AlbumCard(shown, "mix:${m.artist.id}") {
                                    MusicPlayback.startServer(
                                        mixContext, api, "${session.server}|${session.account?.id}", "radio", m.artist.id,
                                        onStart = { screen -> nav.push(Screen.MusicPlayer(screen, -1)) }, fallback = {},
                                    )
                                }
                            }
                        }
                    }
                }
            }
            if (heard.isNotEmpty()) {
                item(key = "recent-title", span = { GridItemSpan(maxLineSpan) }) { T(stringResource(R.string.music_recent), Type.Title, maxLines = 1) }
                item(key = "recent", span = { GridItemSpan(maxLineSpan) }) {
                    LazyRow(Modifier.bleed(start = 16.dp, end = 64.dp), contentPadding = PaddingValues(start = 16.dp, end = 64.dp, top = Tok.RingRoom, bottom = 12.dp), horizontalArrangement = Arrangement.spacedBy(28.dp)) {
                        items(heard, key = { it.id }) { a ->
                            // The page opens on what plays, else on the first album heard, else on the first album:
                            // never on the rail, which cost a press each time (2026-11-11).
                            val first = MusicPlayback.album == null && a.id == heard.first().id
                            Box(Modifier.width(232.dp)) { AlbumCard(a, "recent:${a.id}", default = first) { nav.push(Screen.Album(a.id)) } }
                        }
                    }
                }
            }
            if (youtubeAlbums.isNotEmpty()) {
                item(key = "yt-title", span = { GridItemSpan(maxLineSpan) }) { T(stringResource(R.string.yt_from), Type.Title, maxLines = 1) }
                item(key = "yt", span = { GridItemSpan(maxLineSpan) }) {
                    LazyRow(Modifier.bleed(start = 16.dp, end = 64.dp), contentPadding = PaddingValues(start = 16.dp, end = 64.dp, top = Tok.RingRoom, bottom = 12.dp), horizontalArrangement = Arrangement.spacedBy(28.dp)) {
                        items(youtubeAlbums, key = { it.id }) { a ->
                            Box(Modifier.width(232.dp)) { AlbumCard(a, "yt:${a.id}") { nav.push(Screen.Album(a.id)) } }
                        }
                    }
                }
            }
            val playlists = (lists as? Load.Ready)?.value.orEmpty().filter { it.track_count > 0 }
            if (playlists.isNotEmpty()) {
                item(key = "lists-title", span = { GridItemSpan(maxLineSpan) }) { T(stringResource(R.string.music_playlists), Type.Title, maxLines = 1) }
                item(key = "lists", span = { GridItemSpan(maxLineSpan) }) {
                    LazyRow(Modifier.bleed(start = 16.dp, end = 64.dp), contentPadding = PaddingValues(start = 16.dp, end = 64.dp, top = Tok.RingRoom, bottom = 12.dp), horizontalArrangement = Arrangement.spacedBy(28.dp)) {
                        items(playlists, key = { it.id }) { p ->
                            Box(Modifier.width(232.dp)) {
                                AlbumCard(p.asAlbum().copy(artist = AlbumArtist(name = LocalContext.current.resources.getQuantityString(R.plurals.music_tracks, p.track_count, p.track_count))), "list:${p.id}") {
                                    nav.push(Screen.Album(p.id, playlist = true))
                                }
                            }
                        }
                    }
                }
            }
            item(key = "all-title", span = { GridItemSpan(maxLineSpan) }) { T(stringResource(R.string.music_albums), Type.Title, maxLines = 1) }
            items(albums, key = { it.id }, contentType = { "album" }) { a ->
                AlbumCard(a, "album:${a.id}", default = MusicPlayback.album == null && heard.isEmpty() && a.id == albums.firstOrNull()?.id) { nav.push(Screen.Album(a.id)) }
            }
        }
    }
}

/** An album: its cover large, what it is, and its tracks; OK on a track plays the album from there. */
@Composable
fun AlbumScreen(args: Screen.Album) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val fx = LocalEffects.current
    val context = LocalContext.current
    val loaded by rememberLoad(if (args.playlist) "playlist:${args.id}" else "album:${args.id}") { session.api!!.albumOrPlaylist(args.id, args.playlist) }
    val a = (loaded as? Load.Ready)?.value
    if (a == null) {
        (loaded as? Load.Failed)?.let { ErrorPage(it.error) } ?: Box(Modifier.fillMaxSize().background(Tok.Bg))
        return
    }
    val colour = rememberTitleColor(a.id, null)
    val tone = if (fx.ambient) Tone.of(colour) else Tone.Neutral
    val discs = a.tracks.maxOfOrNull { it.disc } ?: 1
    CompositionLocalProvider(LocalTone provides tone) {
        Box(Modifier.fillMaxSize().background(Tok.Bg)) {
            Scene(SceneImage(a.id, a.cover_url), tone.ground, Shade(leftStop = 0.9f, bottom = 0.9f), Modifier.fillMaxSize().graphicsLayer { alpha = 0.35f }, settleMs = 0)
            // The cover holds the left; the album speaks on the right, its name large, its buttons, then its tracks.
            Row(Modifier.fillMaxSize().padding(start = Tok.PageStart, top = 96.dp, end = 64.dp), horizontalArrangement = Arrangement.spacedBy(72.dp)) {
                Box(
                    Modifier.size(500.dp)
                        .drawBehind { val c = Offset(size.width / 2, size.height * 0.62f); drawCircle(androidx.compose.ui.graphics.Brush.radialGradient(0f to tone.mark.copy(alpha = 0.3f), 1f to Color.Transparent, center = c, radius = size.width * 0.85f), radius = size.width * 0.85f, center = c) }
                        .clip(Tok.RLg).background(Tok.Surface2),
                ) { Artwork(a.cover_url, a.id, ArtWidth.Large, Modifier.fillMaxSize()) }
                val list = androidx.compose.foundation.lazy.rememberLazyListState()
                LazyColumn(
                    Modifier.fillMaxSize().offset(y = -Tok.RingRoom).fadeEdges(top = 40.dp, showTop = { list.canScrollBackward }),
                    state = list,
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                    contentPadding = PaddingValues(top = Tok.RingRoom, bottom = 64.dp),
                ) {
                    item(key = "head") {
                        Column(Modifier.padding(bottom = 28.dp)) {
                            T(stringResource(if (args.playlist) R.string.yt_kind_playlist else R.string.yt_kind_album).uppercase(), Type.Small.copy(letterSpacing = 2.sp, fontWeight = FontWeight.SemiBold), if (fx.flourish) tone.mark else Tok.TextMuted, maxLines = 1)
                            T(a.title, Type.Display, modifier = Modifier.padding(top = 6.dp), maxLines = 2)
                            T(a.artist.name, Type.H2, Tok.TextSecondary, Modifier.padding(top = 6.dp), maxLines = 1)
                            T(
                                listOfNotNull(
                                    a.year?.toString(),
                                    context.resources.getQuantityString(R.plurals.music_tracks, a.tracks.size, a.tracks.size),
                                    a.duration_ms.takeIf { it > 0 }?.let { formatDuration(context, it) },
                                    a.format?.label(Decimal),
                                ).joinToString(" · "),
                                Type.Small, Tok.TextMuted, Modifier.padding(top = 14.dp), maxLines = 1,
                            )
                            Row(Modifier.padding(top = 28.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                                Button(stringResource(R.string.action_play), icon = SolidIcons.Play, kind = ButtonKind.Primary, key = "album:play", default = true) {
                                    nav.push(Screen.MusicPlayer(a.id, 0, args.playlist))
                                }
                                if (!args.playlist && !a.compilation && a.artist.id.isNotBlank()) {
                                    Button(stringResource(R.string.music_artist_more, a.artist.name), icon = Icons.User, key = "album:artist") { nav.push(Screen.Artist(a.artist.id, a.artist.name)) }
                                }
                            }
                        }
                    }
                    itemsIndexed(a.tracks, key = { _, t -> t.id }) { i, t ->
                        Row(
                            Modifier
                                .fillMaxWidth()
                                .tvPress("track:${t.id}", radius = 12.dp, grow = 1.01f, enabled = t.available) { nav.push(Screen.MusicPlayer(a.id, i, args.playlist)) }
                                .clip(Tok.RMd)
                                .padding(horizontal = 20.dp, vertical = 14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                T(trackLabel(t, discs), Type.Label, if (t.available) Tok.Text else Tok.TextMuted, maxLines = 1)
                                if (a.compilation || t.artist != a.artist.name) T(listOfNotNull(t.artist, t.album_title).filter { it.isNotBlank() }.joinToString(" · "), Type.Small, Tok.TextMuted, maxLines = 1)
                            }
                            T(clock(t.duration_ms), Type.Numbers, Tok.TextMuted, maxLines = 1)
                        }
                    }
                }
            }
        }
    }
}

/**
 * Now playing: the cover, the track and its album, how far it is. OK pauses, left and right go to the track before
 * or after, the remote's rewind and forward move within it. The screen stays on while music plays; Back stops it.
 */
@Composable
fun MusicPlayerScreen(args: Screen.MusicPlayer) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val context = LocalContext.current
    val view = LocalView.current
    val fx = LocalEffects.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val scope = rememberCoroutineScope()
    val entry = LocalEntry.current
    // The server's queue (ADR 0057) shows the song it plays now, whichever it is: nothing to load.
    val ofQueue = args.albumId.startsWith(MusicPlayback.QUEUE)
    val loaded by rememberLoad(if (args.playlist) "playlist:${args.albumId}" else "album:${args.albumId}") {
        // A song that only passes is in no library: what plays says what it is.
        if (ofQueue) Unit
        else if (args.albumId.startsWith(MusicPlayback.PASSING)) MusicPlayback.album?.takeIf { it.id == args.albumId } ?: error("passed")
        else session.api!!.albumOrPlaylist(args.albumId, args.playlist)
    }
    val shown = remember { booleanArrayOf(false) }
    val a = if (ofQueue) MusicPlayback.album?.takeIf { it.id.startsWith(MusicPlayback.QUEUE) } else (loaded as? Load.Ready)?.value as? Album
    if (a == null) {
        if (ofQueue) {
            if (shown[0]) LaunchedEffect(Unit) { nav.back() }
            Box(Modifier.fillMaxSize().background(Color.Black))
        } else (loaded as? Load.Failed)?.let { ErrorPage(it.error) } ?: Box(Modifier.fillMaxSize().background(Color.Black))
        return
    }
    // The music belongs to the app: this screen starts it or shows it, and leaving it lets it play on. With the
    // server's queue, an album, a playlist or a song alone starts there, and the radio follows as the server says.
    LaunchedEffect(a.id, args.index, args.trackId) {
        if (ofQueue) return@LaunchedEffect
        val api = session.api!!
        val from = args.trackId?.let { id -> a.tracks.indexOfFirst { it.id == id }.takeIf { it >= 0 } } ?: args.index
        if (from >= 0 || MusicPlayback.album?.id != a.id) {
            val at = from.coerceAtLeast(0)
            val before = { MusicPlayback.play(context, api, a, at, args.playlist) }
            val start = a.tracks.getOrNull(at)
            if (start == null || a.id.startsWith(MusicPlayback.PASSING)) before()
            else {
                val (kind, id) = when {
                    args.trackId != null -> "track" to start.id
                    args.playlist -> "playlist" to a.id
                    else -> "album" to a.id
                }
                MusicPlayback.startServer(
                    context, api, "${session.server}|${session.account?.id}", kind, id, start = if (kind == "track") null else start.id,
                    onStart = { screen -> if (nav.current === entry) nav.replace(Screen.MusicPlayer(screen, -1)) },
                    fallback = before,
                )
            }
        }
    }
    // Chained YouTube songs land in albums of their own: the screen follows the one that plays now.
    val playingId = MusicPlayback.album?.id
    LaunchedEffect(playingId) {
        if (playingId != null && playingId != a.id && MusicPlayback.queue != null) nav.replace(Screen.MusicPlayer(playingId, -1))
    }
    val c = MusicPlayback.controller?.takeIf { MusicPlayback.album?.id == a.id }
    // Once it has played here, music stopped (a quarter of an hour in pause, a film started elsewhere) leaves nothing to
    // show: the screen goes back to where the viewer came from, instead of standing black (2026-11-29, seen behind the
    // screen saver).
    if (c != null) shown[0] = true
    // No keepScreenOn: the music goes on behind the screen saver, which shows what plays (ADR 0043).
    if (c == null) {
        // Only once nothing plays at all: a queue moving on to its next song is followed above instead.
        if (shown[0] && MusicPlayback.controller == null) LaunchedEffect(Unit) { nav.back() }
        Box(Modifier.fillMaxSize().background(Color.Black))
        return
    }
    val colour = rememberTitleColor(a.id, null)
    val tone = if (fx.ambient) Tone.of(colour) else Tone.Neutral
    val focus = remember { FocusRequester() }
    val options = remember { FocusRequester() }
    var inOptions by remember { mutableStateOf(false) }
    // The queue or the lyrics, over the right of the screen (ADR 0057, lots 3 and 6).
    var panel by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    val t = c.current
    val q = MusicPlayback.server?.takeIf { ofQueue }
    CompositionLocalProvider(LocalTone provides tone) {
        Box(
            Modifier
                .fillMaxSize()
                .background(Color.Black)
                .focusRequester(focus)
                .onPreviewKeyEvent { e ->
                    if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    // A panel open: its arrows and OK, Back closing it; the media keys still drive the music.
                    if (panel != null) return@onPreviewKeyEvent when (e.nativeKeyEvent.keyCode) {
                        NativeKey.KEYCODE_BACK -> { panel = null; runCatching { options.requestFocus() }; true }
                        NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> { c.toggle(); true }
                        NativeKey.KEYCODE_MEDIA_NEXT -> { c.next(); true }
                        NativeKey.KEYCODE_MEDIA_PREVIOUS -> { c.previous(); true }
                        else -> false
                    }
                    // In the row of options, the arrows and OK are theirs; the remote's media keys still drive the music.
                    if (inOptions) return@onPreviewKeyEvent when (e.nativeKeyEvent.keyCode) {
                        NativeKey.KEYCODE_DPAD_UP -> { runCatching { focus.requestFocus() }; true }
                        NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> { c.toggle(); true }
                        NativeKey.KEYCODE_MEDIA_NEXT -> { c.next(); true }
                        NativeKey.KEYCODE_MEDIA_PREVIOUS -> { c.previous(); true }
                        else -> false
                    }
                    when (e.nativeKeyEvent.keyCode) {
                        NativeKey.KEYCODE_DPAD_DOWN -> {
                            if (q != null) runCatching { options.requestFocus() } else { MusicPlayback.stop(); nav.back() }
                            true
                        }
                        NativeKey.KEYCODE_DPAD_CENTER, NativeKey.KEYCODE_ENTER, NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> { c.toggle(); true }
                        NativeKey.KEYCODE_MEDIA_PLAY -> { c.player.play(); true }
                        NativeKey.KEYCODE_MEDIA_PAUSE -> { c.player.pause(); true }
                        NativeKey.KEYCODE_DPAD_RIGHT, NativeKey.KEYCODE_MEDIA_NEXT -> { c.next(); true }
                        NativeKey.KEYCODE_DPAD_LEFT, NativeKey.KEYCODE_MEDIA_PREVIOUS -> { c.previous(); true }
                        NativeKey.KEYCODE_MEDIA_FAST_FORWARD -> { c.seekBy(15_000); true }
                        NativeKey.KEYCODE_MEDIA_REWIND -> { c.seekBy(-15_000); true }
                        NativeKey.KEYCODE_MEDIA_STOP -> { MusicPlayback.stop(); nav.back(); true }
                        else -> false
                    }
                }
                .focusable(),
        ) {
            Scene(SceneImage(a.id, a.cover_url), tone.ground, Shade(leftStop = 0.9f, bottom = 0.9f), Modifier.fillMaxSize().graphicsLayer { alpha = 0.45f }, settleMs = 0)
            Column(Modifier.align(Alignment.Center).padding(horizontal = Tok.SafeX), horizontalAlignment = Alignment.CenterHorizontally) {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(72.dp)) {
                // The cover in a soft light of its own colour, a little larger while it plays.
                val breath by animateFloatAsState(if (c.playing && fx.focusMotion) 1f else 0.96f, tween(fx.dur(700), easing = Tok.EaseCine), label = "cover")
                Box(
                    Modifier.size(500.dp)
                        .drawBehind {
                            val o = Offset(size.width / 2, size.height * 0.6f)
                            drawCircle(androidx.compose.ui.graphics.Brush.radialGradient(0f to tone.mark.copy(alpha = 0.34f), 1f to Color.Transparent, center = o, radius = size.width * 0.9f), radius = size.width * 0.9f, center = o)
                        }
                        .graphicsLayer { scaleX = breath; scaleY = breath }
                        .clip(Tok.RLg).background(Tok.Surface2),
                ) { Artwork(a.cover_url, a.id, ArtWidth.Large, Modifier.fillMaxSize()) }
                Column(Modifier.width(820.dp)) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                        Bars(c.playing && !c.waiting, if (fx.flourish) tone.mark else Tok.TextSecondary)
                        T(stringResource(if (c.playing) R.string.music_now else R.string.music_paused).uppercase(), Type.Small.copy(letterSpacing = 2.sp, fontWeight = FontWeight.SemiBold), if (fx.flourish) tone.mark else Tok.TextMuted, maxLines = 1)
                    }
                    T(t?.title.orEmpty(), Type.Display, modifier = Modifier.padding(top = 10.dp), maxLines = 2)
                    T(listOf(t?.artist ?: a.artist.name, t?.album_title ?: a.title).filter { it.isNotBlank() }.joinToString(" · "), Type.H2, Tok.TextSecondary, Modifier.padding(top = 8.dp), maxLines = 1)
                    // Why the radio chose it, said as the server words it.
                    q?.current?.reason?.takeIf { it.text.isNotBlank() && it.code != "seed" }?.text?.let { why ->
                        Row(Modifier.padding(top = 14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                            Icon(Icons.Sparkles, 18.dp, if (fx.flourish) tone.mark else Tok.TextMuted)
                            T(why, Type.Small, Tok.TextSecondary, maxLines = 1)
                        }
                    }
                    val total = c.duration
                    val done = if (total > 0) (c.position.toFloat() / total).coerceIn(0f, 1f) else 0f
                    Box(Modifier.padding(top = 40.dp).fillMaxWidth().height(5.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.18f))) {
                        Box(Modifier.fillMaxSize().graphicsLayer { scaleX = done; transformOrigin = TransformOrigin(0f, 0.5f) }.background(tone.mark))
                    }
                    Row(Modifier.fillMaxWidth().padding(top = 8.dp, bottom = 14.dp), horizontalArrangement = Arrangement.SpaceBetween) {
                        T(clock(c.position), Type.Numbers.copy(fontWeight = FontWeight.SemiBold), Tok.Text, maxLines = 1)
                        T("−" + clock((total - c.position).coerceAtLeast(0)), Type.Numbers, Tok.TextSecondary, maxLines = 1)
                    }
                    T(
                        when {
                            c.failed -> stringResource(R.string.music_failed)
                            c.waiting -> stringResource(R.string.player_loading)
                            q != null -> listOfNotNull(
                                q.next?.let { n -> stringResource(R.string.music_up_next, listOf(n.title, n.artist).filter { it.isNotBlank() }.joinToString(" · ")) }
                                    ?: stringResource(R.string.music_queue_end),
                                t?.format?.label(Decimal),
                                if (!c.playing) stringResource(R.string.music_paused) else null,
                            ).joinToString(" · ")
                            else -> listOfNotNull(
                                stringResource(R.string.music_position, c.index + 1, c.tracks.size),
                                t?.format?.label(Decimal),
                                if (!c.playing) stringResource(R.string.music_paused) else null,
                            ).joinToString(" · ")
                        },
                        Type.Small, if (c.failed) Tok.Warning else Tok.TextMuted, maxLines = 1,
                    )
                    T(stringResource(if (q != null) R.string.music_hint_queue else R.string.music_hint), Type.Small, Tok.TextDim, Modifier.padding(top = 18.dp), maxLines = 2)
                }
            }
            if (q != null) {
                // Under the cover and the song, across the screen: every option in sight, none cut by the edge.
                QueueOptions(
                    q, Modifier.padding(top = 48.dp).focusRequester(options).onFocusChanged { inOptions = it.hasFocus },
                    onQueue = { panel = "queue" },
                    onLyrics = if (q.current?.let { it.track_id ?: it.video_id } != null) ({ panel = "lyrics" }) else null,
                ) {
                    MusicPlayback.stop()
                    nav.back()
                }
            }
            }
            val api = session.api
            if (panel != null && api != null) Box(Modifier.align(Alignment.CenterEnd)) {
                when (panel) {
                    "queue" -> QueuePanel(api) { panel = null; runCatching { options.requestFocus() } }
                    // A song only passing has YouTube Music's lyrics (module 1.0.11).
                    else -> q?.current?.let { if (it.passing) it.video_id?.let { v -> MusicPlayback.PASSING + v } else it.track_id }
                        ?.let { LyricsPanel(api, it) } ?: LaunchedEffect(Unit) { panel = null }
                }
            }
        }
    }
}

/**
 * What the viewer decides about the listening (ADR 0057): autoplay, shuffle, repeat, « J'aime », « Pas ce titre », and
 * stopping. A setting on is drawn filled; each is kept by the server, and becomes the account's (repeat one song aside).
 */
@Composable
private fun QueueOptions(q: dev.protoflix.core.api.PlayQueue, modifier: Modifier, onQueue: () -> Unit, onLyrics: (() -> Unit)?, onStop: () -> Unit) {
    val s = q.settings
    val liked = q.current?.liked == true
    // The sleep timer (lot 5): each press goes on to the next, off → 15 → 30 → 60 min → end of the song → off.
    val sleepAt = MusicPlayback.sleepAt
    val sleepEnd = MusicPlayback.sleepAtEnd
    var chosen by remember { mutableStateOf(0) }
    if (sleepAt == null && !sleepEnd) chosen = 0
    val now by androidx.compose.runtime.produceState(System.currentTimeMillis(), sleepAt) {
        while (true) { value = System.currentTimeMillis(); delay(15_000) }
    }
    val sleepLabel = when {
        sleepEnd -> stringResource(R.string.music_sleep_song_set)
        sleepAt != null -> stringResource(R.string.music_sleep_left, ((sleepAt - now + 59_999) / 60_000).toInt().coerceAtLeast(1))
        else -> stringResource(R.string.music_sleep)
    }
    Row(modifier.focusGroup().horizontalScroll(androidx.compose.foundation.rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(14.dp), verticalAlignment = Alignment.CenterVertically) {
        Button(stringResource(R.string.music_autoplay), icon = Icons.Infinity, kind = if (s.autoplay) ButtonKind.Contrast else ButtonKind.Glass, key = "mq:autoplay") {
            MusicPlayback.serverSet(autoplay = !s.autoplay)
        }
        Button(stringResource(R.string.music_shuffle), icon = Icons.Shuffle, kind = if (s.shuffle) ButtonKind.Contrast else ButtonKind.Glass, key = "mq:shuffle") {
            MusicPlayback.serverSet(shuffle = !s.shuffle)
        }
        Button(
            stringResource(when (s.repeat) { "all" -> R.string.music_repeat_all; "one" -> R.string.music_repeat_one; else -> R.string.music_repeat_off }),
            icon = if (s.repeat == "one") Icons.Repeat1 else Icons.Repeat,
            kind = if (s.repeat != "off") ButtonKind.Contrast else ButtonKind.Glass, key = "mq:repeat",
        ) { MusicPlayback.serverSet(repeat = when (s.repeat) { "off" -> "all"; "all" -> "one"; else -> "off" }) }
        Button(stringResource(if (liked) R.string.music_liked else R.string.music_like), icon = Icons.Heart, kind = if (liked) ButtonKind.Contrast else ButtonKind.Glass, key = "mq:like") {
            MusicPlayback.serverLike()
        }
        Button(stringResource(R.string.music_not_this), icon = Icons.ThumbsDown, kind = ButtonKind.Glass, key = "mq:notthis") { MusicPlayback.serverNotThis() }
        Button(stringResource(R.string.queue_title), icon = Icons.ListMusic, kind = ButtonKind.Glass, key = "mq:queue", onClick = onQueue)
        if (onLyrics != null) Button(stringResource(R.string.lyrics_title), icon = Icons.MicVocal, kind = ButtonKind.Glass, key = "mq:lyrics", onClick = onLyrics)
        Button(sleepLabel, icon = Icons.Moon, kind = if (sleepAt != null || sleepEnd) ButtonKind.Contrast else ButtonKind.Glass, key = "mq:sleep") {
            chosen = (chosen + 1) % 5
            when (chosen) {
                1 -> MusicPlayback.setSleep(15)
                2 -> MusicPlayback.setSleep(30)
                3 -> MusicPlayback.setSleep(60)
                4 -> MusicPlayback.setSleep(atEnd = true)
                else -> MusicPlayback.setSleep()
            }
        }
        Button(stringResource(R.string.music_stop), icon = Icons.Square, kind = ButtonKind.Glass, key = "mq:stop", onClick = onStop)
    }
}

/** Three bars that dance while the music plays and rest when it stops: what plays, seen from across the room. */
@Composable
private fun Bars(on: Boolean, colour: Color) {
    val fx = LocalEffects.current
    val beat = androidx.compose.animation.core.rememberInfiniteTransition(label = "bars")
    val phases = listOf(0, 180, 360).map { delayMs ->
        beat.animateFloat(
            0.3f, 1f,
            androidx.compose.animation.core.infiniteRepeatable(tween(520, delayMillis = delayMs, easing = Tok.EaseCine), androidx.compose.animation.core.RepeatMode.Reverse),
            label = "bar",
        )
    }
    Row(Modifier.height(18.dp), verticalAlignment = Alignment.Bottom, horizontalArrangement = Arrangement.spacedBy(3.dp)) {
        phases.forEach { p ->
            val h = if (on && fx.focusMotion) p.value else 0.35f
            Box(Modifier.width(4.dp).fillMaxHeight(h).clip(Tok.RPill).background(colour))
        }
    }
}
