package dev.protoflix.tv.ui.screens



import dev.protoflix.core.api.MusicArtist
import dev.protoflix.core.api.likedSongs
import dev.protoflix.tv.ui.design.Choice
import kotlinx.coroutines.launch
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
import androidx.compose.ui.focus.focusProperties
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
import dev.protoflix.tv.ui.MUSIC_NOW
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
import dev.protoflix.tv.ui.design.IconButton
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

/**
 * What plays, kept at the top of the music page while it scrolls: the song, whose OK opens the player, then its keys.
 * Pause is where the page opens; before, this row scrolled away and only led to the player (2026-12-23).
 */
@Composable
private fun NowPlayingBar(a: Album) {
    val nav = LocalNav.current
    val c = MusicPlayback.controller ?: return
    val t = c.current
    // Between two songs nothing sounds for an instant: the key does not flicker.
    val on = c.playing || c.waiting
    Row(
        Modifier.fillMaxWidth().padding(start = Tok.PageStart, end = 64.dp, top = 40.dp, bottom = 12.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(20.dp),
    ) {
        Row(
            Modifier
                .weight(1f)
                .tvPress("music:now:open", radius = 14.dp, grow = 1.01f) { nav.push(Screen.MusicPlayer(a.id, -1, MusicPlayback.fromPlaylist)) }
                .clip(Tok.RMd)
                .background(Tok.Surface2)
                .padding(horizontal = 20.dp, vertical = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            Box(Modifier.size(72.dp).clip(Tok.RSm).background(Tok.Surface3)) { Artwork(a.cover_url, a.id, ArtWidth.Large, Modifier.fillMaxSize()) }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
                T(stringResource(if (on) R.string.music_now else R.string.music_paused), Type.Small, Tok.TextMuted, maxLines = 1)
                T(listOfNotNull(t?.title, t?.artist).filter { it.isNotBlank() }.joinToString(" · "), Type.Label, maxLines = 1)
                val total = c.duration
                Box(Modifier.padding(top = 8.dp).fillMaxWidth().height(4.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.14f))) {
                    Box(Modifier.fillMaxSize().graphicsLayer { scaleX = if (total > 0) (c.position.toFloat() / total).coerceIn(0f, 1f) else 0f; transformOrigin = TransformOrigin(0f, 0.5f) }.background(LocalTone.current.mark))
                }
            }
        }
        IconButton(Icons.SkipBack, key = "music:now:previous") { c.previous() }
        IconButton(if (on) SolidIcons.Pause else SolidIcons.Play, size = 80.dp, key = MUSIC_NOW, default = true, on = true) { c.toggle() }
        IconButton(Icons.SkipForward, key = "music:now:next") { c.next() }
    }
}

/** What the music page shows: a bit of everything, or one kind whole. */
private enum class MusicSection(val label: Int) { ForYou(R.string.music_for_you), Albums(R.string.music_albums), Artists(R.string.music_artists_found), Lists(R.string.music_playlists) }

/** An artist's disc and name. */
@Composable
internal fun ArtistDisc(id: String, name: String, cover: String?, key: String, modifier: Modifier = Modifier, onHold: (() -> Unit)? = null, onClick: () -> Unit) {
    Column(modifier.liftFocus(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(
            Modifier.tvPress(key, radius = 130.dp, onHold = onHold, onClick = onClick).fillMaxWidth().aspectRatio(1f).clip(androidx.compose.foundation.shape.CircleShape).background(Tok.Surface2),
            contentAlignment = Alignment.Center,
        ) { if (cover != null) Artwork(cover, id, ArtWidth.Large, Modifier.fillMaxSize()) else Icon(Icons.User, 64.dp, Tok.TextMuted) }
        T(name, Type.Label, maxLines = 1)
    }
}

/** Any list the server gives in pages, kept with the page it is on. */
private class Paged<T : Any>(private val id: (T) -> String, private val fetch: suspend (String?) -> Pair<List<T>, String?>) {
    val items = mutableStateListOf<T>()
    var done by mutableStateOf(false)
        private set
    var failed by mutableStateOf<Throwable?>(null)
        private set
    private var cursor: String? = null
    private var loading = false

    suspend fun more() {
        if (loading || done) return
        loading = true
        try {
            val (page, next) = fetch(cursor)
            val have = items.mapTo(HashSet()) { id(it) }
            items.addAll(page.filterNot { id(it) in have })
            cursor = next
            done = next == null
            failed = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failed = e
        } finally {
            loading = false
        }
    }

    /** What was added since, put first. */
    suspend fun refresh() {
        val page = runCatching { fetch(null).first }.getOrNull() ?: return
        val have = items.mapTo(HashSet()) { id(it) }
        if (items.isNotEmpty()) items.addAll(0, page.filterNot { id(it) in have })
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
    val act = rememberMusicActions()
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
                    // All of it at once, without choosing an album first.
                    Row(Modifier.padding(top = 20.dp, bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                        Button(stringResource(R.string.music_shuffle_play), icon = Icons.Shuffle, kind = ButtonKind.Contrast, key = "artist:shuffle", default = true) { act.start("artist", args.id, shuffle = true) }
                        Button(stringResource(R.string.music_artist_radio), icon = Icons.Radio, key = "artist:radio") { act.start("radio", args.id) }
                    }
                }
            }
            items(artist.albums, key = { it.id }) { a ->
                AlbumCard(a, "artist-album:${a.id}") { nav.push(Screen.Album(a.id)) }
            }
        }
    }
}

/** An album, or a playlist made to look like one. */
internal suspend fun dev.protoflix.core.api.Api.albumOrPlaylist(id: String, playlist: Boolean): Album =
    if (playlist) playlist(id).asAlbum() else album(id)

/**
 * An album's cover, square, with its title and artist under it. OK opens it; OK held offers the rest (shuffle, play
 * next…), and the remote's play key plays it at once, as on a film. [more] false: a card that is no album (a mix).
 */
@Composable
internal fun AlbumCard(a: Album, key: String, default: Boolean = false, playlist: Boolean = false, more: Boolean = true, onClick: () -> Unit) {
    val act = rememberMusicActions()
    Column(Modifier.fillMaxWidth().liftFocus(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(
            Modifier
                .tvPress(
                    key, default, radius = 12.dp,
                    onHold = if (more) ({ act.albumMenu(a, playlist) }) else null,
                    onPlay = if (more) ({ act.play(a, playlist) }) else null,
                    onClick = onClick,
                )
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
 * Musique. Under what plays, a line of sections, the search and YouTube Music, then what the section holds: « Pour
 * vous » (the day's mixes, what was heard last, the lists, the latest albums), or every album, artist or list. Back
 * from far down goes up to that line first. The entry shows only on a server that serves music and has some for this
 * account.
 */
@Composable
fun MusicScreen() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    val api = session.api!!
    val act = rememberMusicActions()
    var section by remember { mutableStateOf(entry.keep("section") { MusicSection.ForYou }) }
    val grid = remember(section) { entry.keep("grid:$section") { LazyGridState() } }
    // The music has stopped since: its keys are gone, the page opens on its first album.
    remember(entry) { entry.also { if (MusicPlayback.controller == null && it.focus.key?.startsWith(MUSIC_NOW) == true) it.focus.key = null } }
    val recent by rememberLoad("music:recent", TITLES_REFRESH_MS) { api.recentAlbums() }
    val lists by rememberLoad("music:playlists", TITLES_REFRESH_MS) { api.playlists() }
    // The songs the account likes, played as a list; an older server has none.
    val liked by rememberLoad("music:liked", TITLES_REFRESH_MS) { runCatching { api.likedSongs(4) }.getOrDefault(emptyList()) }
    // The mixes of the day (lot 6), changing at the TV's midnight: minutes east of UTC.
    val mixLoad by rememberLoad("music:mixes", TITLES_REFRESH_MS) {
        api.dailyMixes(java.util.TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 60_000)
    }
    val mixes = (mixLoad as? Load.Ready)?.value.orEmpty()
    val latest = remember { entry.keep("latest") { Paged<Album>({ it.id }) { c -> api.albums(c).let { it.items to it.next_cursor } } } }
    val byName = remember { entry.keep("byName") { Paged<Album>({ it.id }) { c -> api.albums(c, sort = "title").let { it.items to it.next_cursor } } } }
    val artists = remember { entry.keep("artists") { Paged<MusicArtist>({ it.id }) { c -> api.artists(c).let { it.items to it.next_cursor } } } }
    val paged: Paged<*>? = when (section) { MusicSection.Albums -> byName; MusicSection.Artists -> artists; else -> null }
    LaunchedEffect(Unit) { if (latest.items.isEmpty()) latest.more() }
    LaunchedEffect(paged) { if (paged != null && paged.items.isEmpty()) paged.more() }
    // Albums added since come first, as new films do in their grid.
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(Unit) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                delay(TITLES_REFRESH_MS)
                latest.refresh()
            }
        }
    }
    LaunchedEffect(grid, paged) {
        if (paged == null) return@LaunchedEffect
        snapshotFlow { (grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) to grid.layoutInfo.totalItemsCount }.collect { (last, all) ->
            if (all > 0 && last >= all - 12 && paged.items.isNotEmpty()) paged.more()
        }
    }
    val heard = (recent as? Load.Ready)?.value.orEmpty()
    val playlists = (lists as? Load.Ready)?.value.orEmpty().filter { it.track_count > 0 }
    val likes = (liked as? Load.Ready)?.value.orEmpty()
    val yt = youTubeShown()
    // The albums YouTube Music brought in (ADR 0051): the downloads say which, by what each became.
    val fromYt by rememberLoad("music:youtube:$yt", TITLES_REFRESH_MS) {
        if (!yt) emptyList() else kotlinx.coroutines.coroutineScope {
            api.downloads().filter { it.origin == "youtube" && it.state == "completed" }.mapNotNull { w -> w.work?.takeIf { !it.gone }?.item_id }.distinct().take(24)
                .map { id -> async { runCatching { api.album(id) }.getOrNull() } }.mapNotNull { it.await() }
        }
    }
    val youtubeAlbums = (fromYt as? Load.Ready)?.value.orEmpty()
    val error = latest.failed
    if (error != null && latest.items.isEmpty()) return ErrorPage(error)
    if (latest.done && latest.items.isEmpty()) {
        return EmptyState(Icons.Music, stringResource(R.string.music_empty), null, Modifier.padding(start = Tok.PageStart), action = if (yt) ({ YouTubeEntry() }) else null)
    }
    val scope = rememberCoroutineScope()
    val playing = MusicPlayback.album?.takeIf { MusicPlayback.controller != null }
    Column(
        Modifier.fillMaxSize().background(Tok.Bg).onPreviewKeyEvent { e ->
            // Far down the page, Back first goes up to the sections, in one press instead of twenty.
            if (e.nativeKeyEvent.keyCode != NativeKey.KEYCODE_BACK || grid.firstVisibleItemIndex < 3) return@onPreviewKeyEvent false
            if (e.type == KeyEventType.KeyDown) scope.launch {
                grid.scrollToItem(0)
                androidx.compose.runtime.withFrameNanos { }
                entry.focus.requesters["music:section:$section"]?.let { runCatching { it.requestFocus() } }
            }
            true
        },
    ) {
        if (playing != null) NowPlayingBar(playing)
        LazyVerticalGrid(
            GridCells.Fixed(6),
            Modifier.fillMaxWidth().weight(1f).fadeEdges(top = 40.dp, showTop = { grid.canScrollBackward }),
            state = grid,
            contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = if (playing != null) 20.dp else 56.dp, bottom = 64.dp),
            horizontalArrangement = Arrangement.spacedBy(28.dp),
            verticalArrangement = Arrangement.spacedBy(28.dp),
        ) {
            val whole: androidx.compose.foundation.lazy.grid.LazyGridItemSpanScope.() -> GridItemSpan = { GridItemSpan(maxLineSpan) }
            item(key = "head", span = whole) {
                Row(
                    // Up from the covers or down from what plays, the line opens on the section shown, not on what stands nearest.
                    Modifier.liftFocus().focusProperties {
                        onEnter = {
                            if (requestedFocusDirection == androidx.compose.ui.focus.FocusDirection.Up || requestedFocusDirection == androidx.compose.ui.focus.FocusDirection.Down) {
                                entry.focus.requesters["music:section:$section"]?.requestFocus()
                            }
                        }
                    }.focusGroup(),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    T(stringResource(R.string.nav_music), Type.H1, modifier = Modifier.padding(end = 24.dp), maxLines = 1)
                    MusicSection.entries.forEach { s ->
                        Choice(section == s, stringResource(s.label), key = "music:section:$s") { section = s; entry.memo["section"] = s }
                    }
                    Box(Modifier.weight(1f))
                    Button(stringResource(R.string.nav_search), icon = Icons.Search, key = "music:search") { nav.push(Screen.MusicSearch) }
                    if (yt) YouTubeEntry()
                }
            }
            // Nothing plays here: what the account's other devices play, to take it up on this TV (ADR 0057).
            if (section == MusicSection.ForYou && MusicPlayback.controller == null) item(key = "devices", span = whole) {
                MusicDevices(api, here = false) { MusicPlayback.album?.id?.let { nav.push(Screen.MusicPlayer(it, -1)) } }
            }
            val row = @Composable { content: androidx.compose.foundation.lazy.LazyListScope.() -> Unit ->
                LazyRow(
                    Modifier.bleed(start = 16.dp, end = 64.dp), contentPadding = PaddingValues(start = 16.dp, end = 64.dp, top = Tok.RingRoom, bottom = 12.dp),
                    horizontalArrangement = Arrangement.spacedBy(28.dp), content = content,
                )
            }
            val listCard = @Composable { p: dev.protoflix.core.api.Playlist ->
                val count = LocalContext.current.resources.getQuantityString(R.plurals.music_tracks, p.track_count, p.track_count)
                AlbumCard(p.asAlbum().copy(artist = AlbumArtist(name = count)), "list:${p.id}", playlist = true) { nav.push(Screen.Album(p.id, playlist = true)) }
            }
            val likedCard = @Composable { LikedCard(likes) { act.start("liked", "") } }
            when (section) {
                MusicSection.ForYou -> {
                    if (mixes.isNotEmpty()) {
                        item(key = "mixes-title", span = whole) { T(stringResource(R.string.music_mixes), Type.Title, maxLines = 1) }
                        item(key = "mixes", span = whole) {
                            row {
                                items(mixes, key = { "mix:" + it.artist.id }) { m ->
                                    // The radio « mêmes goûts » of the artist, on the server's queue; the card shows one of their albums.
                                    val shown = m.album.copy(title = stringResource(R.string.music_mix_name, m.n), artist = AlbumArtist(name = stringResource(R.string.music_mix_seed, m.artist.name)))
                                    Box(Modifier.width(232.dp)) { AlbumCard(shown, "mix:${m.artist.id}", more = false) { act.start("radio", m.artist.id) } }
                                }
                            }
                        }
                    }
                    if (heard.isNotEmpty()) {
                        item(key = "recent-title", span = whole) { T(stringResource(R.string.music_recent), Type.Title, maxLines = 1) }
                        item(key = "recent", span = whole) {
                            row {
                                items(heard, key = { it.id }) { a ->
                                    // The page opens on what plays, else on the first album heard, else on the first album:
                                    // never on the rail, which cost a press each time (2026-11-11).
                                    val first = MusicPlayback.album == null && a.id == heard.first().id
                                    Box(Modifier.width(232.dp)) { AlbumCard(a, "recent:${a.id}", default = first) { nav.push(Screen.Album(a.id)) } }
                                }
                            }
                        }
                    }
                    if (playlists.isNotEmpty() || likes.isNotEmpty()) {
                        item(key = "lists-title", span = whole) { T(stringResource(R.string.music_playlists), Type.Title, maxLines = 1) }
                        item(key = "lists", span = whole) {
                            row {
                                if (likes.isNotEmpty()) item(key = "liked") { Box(Modifier.width(232.dp)) { likedCard() } }
                                items(playlists, key = { it.id }) { p -> Box(Modifier.width(232.dp)) { listCard(p) } }
                            }
                        }
                    }
                    if (youtubeAlbums.isNotEmpty()) {
                        item(key = "yt-title", span = whole) { T(stringResource(R.string.yt_from), Type.Title, maxLines = 1) }
                        item(key = "yt", span = whole) {
                            row { items(youtubeAlbums, key = { it.id }) { a -> Box(Modifier.width(232.dp)) { AlbumCard(a, "yt:${a.id}") { nav.push(Screen.Album(a.id)) } } } }
                        }
                    }
                    item(key = "all-title", span = whole) { T(stringResource(R.string.music_latest), Type.Title, maxLines = 1) }
                    // Three lines of the latest; every album has its own section.
                    items(latest.items.take(18), key = { it.id }, contentType = { "album" }) { a ->
                        AlbumCard(a, "album:${a.id}", default = MusicPlayback.album == null && heard.isEmpty() && a.id == latest.items.firstOrNull()?.id) { nav.push(Screen.Album(a.id)) }
                    }
                }
                MusicSection.Albums -> items(byName.items, key = { it.id }, contentType = { "album" }) { a -> AlbumCard(a, "album:${a.id}") { nav.push(Screen.Album(a.id)) } }
                MusicSection.Artists -> items(artists.items, key = { it.id }, contentType = { "artist" }) { a ->
                    ArtistDisc(a.id, a.name, a.cover_url, "artist:${a.id}") { nav.push(Screen.Artist(a.id, a.name)) }
                }
                MusicSection.Lists -> {
                    if (likes.isNotEmpty()) item(key = "liked") { likedCard() }
                    items(playlists, key = { it.id }, contentType = { "album" }) { p -> listCard(p) }
                    if (likes.isEmpty() && playlists.isEmpty()) item(key = "none", span = whole) { T(stringResource(R.string.music_no_lists), Type.Body, Tok.TextMuted) }
                }
            }
            paged?.failed?.takeIf { paged.items.isEmpty() }?.let { item(key = "failed", span = whole) { T(stringResource(R.string.music_list_failed), Type.Body, Tok.Warning) } }
        }
    }
}

/** « Titres aimés »: a heart over the cover of the last song liked; OK plays them all. */
@Composable
private fun LikedCard(songs: List<dev.protoflix.core.api.PlayQueueItem>, onClick: () -> Unit) {
    Column(Modifier.fillMaxWidth().liftFocus(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(
            Modifier.tvPress("list:liked", radius = 12.dp, onPlay = onClick, onClick = onClick).fillMaxWidth().aspectRatio(1f).clip(Tok.RMd).background(Tok.Surface2),
            contentAlignment = Alignment.Center,
        ) {
            songs.firstOrNull()?.let { Artwork(it.cover_url, it.album_id ?: it.id, ArtWidth.Large, Modifier.fillMaxSize()) }
            Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.5f)))
            Icon(Icons.Heart, 72.dp)
        }
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(stringResource(R.string.music_liked_songs), Type.Label, maxLines = 1)
            T(stringResource(R.string.music_liked_line), Type.Small, Tok.TextMuted, maxLines = 1)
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
    val act = rememberMusicActions()
    // The song that plays now, marked in its album: the page says where the music is.
    val player = MusicPlayback.controller
    val nowId = player?.current?.id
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
                    // Room at the sides for the ring of a key and of a song: it was cut at the left (2026-12-23).
                    Modifier.fillMaxSize().bleed(start = Tok.RingRoom, end = Tok.RingRoom).offset(y = -Tok.RingRoom).fadeEdges(top = 40.dp, showTop = { list.canScrollBackward }),
                    state = list,
                    verticalArrangement = Arrangement.spacedBy(6.dp),
                    contentPadding = PaddingValues(start = Tok.RingRoom, end = Tok.RingRoom, top = Tok.RingRoom, bottom = 64.dp),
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
                                if (a.tracks.size > 1) Button(stringResource(R.string.music_shuffle), icon = Icons.Shuffle, key = "album:shuffle") { act.play(a, args.playlist, shuffle = true) }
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
                                .tvPress(
                                    "track:${t.id}", radius = 12.dp, grow = 1.01f, enabled = t.available,
                                    onHold = { act.songMenu(t, t.cover_url ?: a.cover_url.takeIf { !args.playlist }) { nav.push(Screen.MusicPlayer(a.id, i, args.playlist)) } },
                                ) {
                                    // The song playing already opens the player, without starting again.
                                    val playing = MusicPlayback.album?.takeIf { t.id == nowId }
                                    nav.push(if (playing != null) Screen.MusicPlayer(playing.id, -1, MusicPlayback.fromPlaylist) else Screen.MusicPlayer(a.id, i, args.playlist))
                                }
                                .clip(Tok.RMd)
                                .padding(horizontal = 20.dp, vertical = 14.dp),
                            verticalAlignment = Alignment.CenterVertically,
                        ) {
                            Column(Modifier.weight(1f)) {
                                T(trackLabel(t, discs), Type.Label, if (t.id == nowId) tone.mark else if (t.available) Tok.Text else Tok.TextMuted, maxLines = 1)
                                if (a.compilation || t.artist != a.artist.name) T(listOfNotNull(t.artist, t.album_title).filter { it.isNotBlank() }.joinToString(" · "), Type.Small, Tok.TextMuted, maxLines = 1)
                            }
                            if (t.id == nowId) Box(Modifier.padding(end = 20.dp)) { Bars(player?.playing == true, tone.mark) }
                            T(clock(t.duration_ms), Type.Numbers, Tok.TextMuted, maxLines = 1)
                        }
                    }
                }
            }
        }
    }
}

/** Three bars that dance while the music plays and rest when it stops: what plays, seen from across the room. */
@Composable
internal fun Bars(on: Boolean, colour: Color) {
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
