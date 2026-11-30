package dev.protoflix.tv.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.NoMusicLibrary
import dev.protoflix.core.api.YtGet
import dev.protoflix.core.api.YtHome
import dev.protoflix.core.api.YtItem
import dev.protoflix.core.api.YtKind
import dev.protoflix.core.api.YtPage
import dev.protoflix.core.api.YtShelf
import dev.protoflix.core.api.ytHidden
import dev.protoflix.core.api.ytHome
import dev.protoflix.core.api.ytPage
import dev.protoflix.core.api.ytSearch
import dev.protoflix.core.api.ytTrackIndex
import dev.protoflix.tv.R
import dev.protoflix.tv.data.ServerModules
import dev.protoflix.tv.data.YtGets
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalEntry
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Replies
import dev.protoflix.tv.ui.Screen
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
import dev.protoflix.tv.ui.player.MusicPlayback
import dev.protoflix.tv.ui.rememberLoad
import kotlinx.coroutines.CancellationException
import dev.protoflix.core.api.PlaySong
import kotlinx.coroutines.delay

/*
 * YouTube Music in the music page (ADR 0051), drawn as the web draws it (web/src/features/music/youtube): the
 * suggestions of the module's account, a search, and the pages of albums, artists and playlists. Administrators only.
 * Nothing is downloaded until a song is played or added; it then plays from the library, as the album it became.
 */

/** The entry shows for an administrator on a server whose YouTube Music module is on. */
@Composable
/** Administrators, and adults allowed to download (a guest there: nothing of the YouTube account, ADR 0051). */
fun youTubeShown(): Boolean {
    val a = LocalSession.current.account ?: return false
    return (a.isAdmin || (a.role == "adult" && a.policy?.downloads_allowed == true)) && ServerModules.has("downloads.ytmusic") == true
}

/**
 * What OK does with YouTube Music: a song plays with the songs of its row after it, chained (ADR 0051, « L'enchaînement »);
 * an album plays inside the library album it becomes, without a queue; « Ajouter » only fetches. Music starts on the
 * player only if the page that asked is still the one in front: it never jumps in later.
 */
private class YtActions(private val context: android.content.Context, private val session: dev.protoflix.tv.data.Session, private val nav: dev.protoflix.tv.ui.Nav, private val entry: dev.protoflix.tv.ui.Entry) {
    private fun open(albumId: String, from: Int) {
        if (nav.current === entry) nav.push(Screen.MusicPlayer(albumId, from))
    }

    /**
     * A song: with the server's queue (ADR 0057), its radio « mêmes goûts » follows, or the rest of [playlist] when it
     * is one; with an older server, the songs of its list after it.
     */
    fun song(it: YtItem, queue: List<YtItem>, playlist: String? = null) {
        val api = session.api ?: return
        if (it.link == null) return
        val songs = queue.filter { s -> s.kind == YtKind.TRACK }.ifEmpty { listOf(it) }
        val from = songs.indexOfFirst { s -> s.id == it.id }.coerceAtLeast(0)
        val before = { MusicPlayback.playQueue(context, api, session.account?.id, songs, from) { album -> open(album.id, ytTrackIndex(album, songs[from].title)) } }
        val key = "${session.server}|${session.account?.id}"
        val meta = PlaySong(it.id, it.title, it.artist ?: it.subtitle.orEmpty(), it.album, it.seconds?.let { s -> s * 1000L }, it.image)
        if (playlist != null) MusicPlayback.startServer(context, api, key, "playlist", playlist, start = it.id, onStart = { screen -> open(screen, -1) }, fallback = before)
        else MusicPlayback.startServer(context, api, key, "track", it.id, song = meta, onStart = { screen -> open(screen, -1) }, fallback = before)
    }

    /** An album, from its first track or from the track called [title]. */
    fun album(it: YtItem, title: String? = null) {
        val api = session.api ?: return
        val link = it.link ?: return
        YtGets.get(context, api, session.account?.id, link) { album ->
            if (album.tracks.isNotEmpty()) open(album.id, title?.let { t -> ytTrackIndex(album, t) } ?: 0)
        }
    }

    /** Into the library, nothing played. */
    fun add(it: YtItem) {
        val api = session.api ?: return
        val link = it.link ?: return
        YtGets.get(context, api, session.account?.id, link)
    }
}

@Composable
private fun rememberYtActions(): YtActions {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    val context = LocalContext.current
    return remember(session, nav, entry) { YtActions(context, session, nav, entry) }
}

@Composable
private fun ytState(link: String?): YtGet? {
    val session = LocalSession.current
    val context = LocalContext.current
    // Read from the map, so the page is drawn again as a song arrives.
    val live = link?.let { YtGets.states[it] }
    return live ?: YtGets.state(context, session.account?.id, link)
}

private val YtGet?.coming get() = this is YtGet.Asking || this is YtGet.Coming

@Composable
private fun comingLabel(s: YtGet?): String {
    val pct = ((s as? YtGet.Coming)?.progress ?: 0.0).times(100).toInt().coerceIn(0, 100)
    return if (pct > 0) stringResource(R.string.yt_coming_pct, pct) else stringResource(R.string.yt_coming)
}

@Composable
private fun failedLabel(title: String, s: YtGet.Failed): String =
    if (s.error is NoMusicLibrary) stringResource(R.string.yt_no_library) else stringResource(R.string.yt_get_failed, title)

private fun clockOf(seconds: Int?): String = seconds?.takeIf { it > 0 }?.let { "${it / 60}:${(it % 60).toString().padStart(2, '0')}" }.orEmpty()

/** A bar filling at the foot of a cover while its song arrives. */
@Composable
private fun ArrivingBar(s: YtGet?, modifier: Modifier = Modifier) {
    val done = ((s as? YtGet.Coming)?.progress ?: 0.0).toFloat().coerceIn(0.04f, 1f)
    Box(modifier.fillMaxWidth().height(6.dp).background(Color.White.copy(alpha = 0.18f))) {
        Box(Modifier.fillMaxSize().graphicsLayer { scaleX = done; transformOrigin = TransformOrigin(0f, 0.5f) }.background(LocalTone.current.mark))
    }
}

/** A song, an album or a playlist as a square cover; an artist as a disc. OK plays a song, opens the others. */
@Composable
private fun YtCard(it: YtItem, key: String, default: Boolean = false, row: List<YtItem> = emptyList()) {
    val nav = LocalNav.current
    val act = rememberYtActions()
    if (it.kind == YtKind.ARTIST) {
        Column(Modifier.width(200.dp).liftFocus(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Box(
                Modifier
                    .tvPress(key, default, radius = 100.dp) { nav.push(Screen.YouTubePage(it.id, it.title)) }
                    .size(200.dp)
                    .clip(CircleShape)
                    .background(Tok.Surface2),
            ) { Artwork(it.image, it.id, ArtWidth.Large, Modifier.fillMaxSize()) }
            T(it.title, Type.Label, maxLines = 1)
            it.subtitle?.let { s -> T(s, Type.Small, Tok.TextMuted, maxLines = 1) }
        }
        return
    }
    val s = ytState(it.link)
    val song = it.kind == YtKind.TRACK
    Column(Modifier.width(232.dp).liftFocus(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(
            Modifier
                .tvPress(key, default, radius = 12.dp, enabled = !song || it.link != null) {
                    if (song) act.song(it, row) else nav.push(Screen.YouTubePage(it.id, it.title))
                }
                .size(232.dp)
                .clip(Tok.RMd)
                .background(Tok.Surface2),
        ) {
            // A video's picture from YouTube (i.ytimg.com) is 4:3 with the film between black bands: brought in until the
            // bands leave the square, instead of two dark stripes across the tile.
            val banded = it.image?.contains("ytimg.com") == true
            Artwork(it.image, it.id, ArtWidth.Large, Modifier.fillMaxSize().then(if (banded) Modifier.graphicsLayer { scaleX = 1.34f; scaleY = 1.34f } else Modifier))
            if (s.coming) {
                Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.45f)))
                ArrivingBar(s, Modifier.align(Alignment.BottomStart))
            } else if (s is YtGet.Ready) {
                Box(Modifier.align(Alignment.TopEnd).padding(10.dp).size(36.dp).clip(CircleShape).background(Color.Black.copy(alpha = 0.6f)), contentAlignment = Alignment.Center) {
                    Icon(Icons.Check, 22.dp, Tok.Text)
                }
            }
        }
        Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(it.title, Type.Label, maxLines = 1)
            when {
                s.coming -> T(comingLabel(s), Type.Small, Tok.TextSecondary, maxLines = 1)
                s is YtGet.Failed -> T(failedLabel(it.title, s), Type.Small, Tok.Warning, maxLines = 1)
                else -> (it.subtitle ?: it.artist)?.let { sub -> T(sub, Type.Small, Tok.TextMuted, maxLines = 1) }
            }
        }
    }
}

/** A row of the page: its title, what it was drawn from, its covers. */
@Composable
private fun YtShelfRow(s: YtShelf, keyPrefix: String, defaultFirst: Boolean) {
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        T(s.title, Type.Title, maxLines = 1)
        s.why?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 1) }
        LazyRow(
            Modifier.bleed(start = 16.dp, end = 64.dp),
            contentPadding = PaddingValues(start = 16.dp, end = 64.dp, top = Tok.RingRoom, bottom = 12.dp),
            horizontalArrangement = Arrangement.spacedBy(28.dp),
        ) {
            itemsIndexed(s.items, key = { _, it -> "${it.kind}:${it.id}" }) { i, it ->
                YtCard(it, "$keyPrefix:${s.id}:${it.kind}:${it.id}", default = defaultFirst && i == 0, row = s.items)
            }
        }
    }
}

/** Shelves drawn while the module draws its suggestions (about 10 s the first time). */
@Composable
private fun Ghosts() {
    Row(horizontalArrangement = Arrangement.spacedBy(28.dp), modifier = Modifier.padding(top = 12.dp)) {
        repeat(6) { Box(Modifier.size(232.dp).clip(Tok.RMd).background(Tok.Surface2)) }
    }
}

/** The YouTube Music page: a search, the suggestions, and new ones on request. */
@Composable
fun YouTubeScreen() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    val api = session.api!!
    var home by remember { mutableStateOf(entry.keep<YtHome?>("home") { Replies.get("yt:home") as? YtHome }) }
    var failed by remember { mutableStateOf<Throwable?>(null) }
    var asks by remember { mutableIntStateOf(0) }
    var refreshing by remember { mutableStateOf(false) }
    // Linked or unlinked: drawn again from the account it now has.
    var seenLink by remember { mutableIntStateOf(YtLinkChanges.count) }
    LaunchedEffect(YtLinkChanges.count) {
        if (YtLinkChanges.count != seenLink) {
            seenLink = YtLinkChanges.count
            asks++
        }
    }
    LaunchedEffect(asks) {
        if (asks == 0 && home != null) return@LaunchedEffect
        refreshing = true
        try {
            val h = api.ytHome(fresh = asks > 0 && home != null)
            home = h
            entry.memo["home"] = h
            Replies.put("yt:home", h)
            failed = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (ytHidden(e)) { nav.back(); return@LaunchedEffect }
            failed = e
        } finally {
            refreshing = false
        }
    }
    val h = home
    val list = androidx.compose.foundation.lazy.rememberLazyListState()
    LazyColumn(
        Modifier.fillMaxSize().background(Tok.Bg).fadeEdges(top = 40.dp, showTop = { list.canScrollBackward }),
        state = list,
        contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 56.dp, bottom = 64.dp),
        verticalArrangement = Arrangement.spacedBy(28.dp),
    ) {
        item(key = "head") {
            Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                T(stringResource(R.string.yt_tab), Type.H1, maxLines = 1)
                Row(horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
                    Button(stringResource(R.string.yt_search), icon = Icons.Search, kind = ButtonKind.Primary, key = "yt:search", default = h == null || h.shelves.isEmpty()) {
                        nav.push(Screen.YouTubeSearch)
                    }
                    if (h != null && h.account) {
                        Button(stringResource(R.string.yt_refresh), icon = Icons.RefreshCw, key = "yt:refresh") { if (!refreshing) asks++ }
                    }
                    YtLinkButton(api) // the account's own YouTube account (ADR 0059)
                }
                when {
                    h != null -> T(stringResource(if (h.account) R.string.yt_intro else R.string.yt_intro_guest), Type.Small, Tok.TextMuted, Modifier.width(1100.dp))
                    failed == null -> T(stringResource(R.string.yt_loading), Type.Small, Tok.TextMuted, maxLines = 1)
                    else -> {}
                }
            }
        }
        val error = failed
        when {
            h != null -> itemsIndexed(h.shelves, key = { _, s -> "shelf:${s.id}" }) { i, s -> YtShelfRow(s, "yt:home", defaultFirst = i == 0) }
            error != null -> item(key = "failed") {
                Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
                    T(stringResource(R.string.yt_failed), Type.Title, maxLines = 2)
                    Button(stringResource(R.string.yt_retry), icon = Icons.RotateCw, key = "yt:retry") { failed = null; asks++ }
                }
            }
            else -> item(key = "ghosts") { Ghosts() }
        }
    }
}

/** Searching YouTube Music with the remote: the keyboard on the left, the rows beside it as letters come. */
@Composable
fun YouTubeSearchScreen() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    var query by remember { mutableStateOf(entry.keep("query") { "" }) }
    var shelves by remember { mutableStateOf(entry.keep<List<YtShelf>?>("shelves") { null }) }
    var failed by remember { mutableStateOf(false) }
    var searching by remember { mutableStateOf(false) }
    LaunchedEffect(query) {
        entry.memo["query"] = query
        val q = query.trim()
        if (q.length < 2) { shelves = null; failed = false; return@LaunchedEffect }
        delay(450)
        searching = true
        try {
            shelves = session.api!!.ytSearch(q).filter { it.items.isNotEmpty() }
            entry.memo["shelves"] = shelves
            failed = false
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (ytHidden(e)) { nav.back(); return@LaunchedEffect }
            failed = true
        } finally {
            searching = false
        }
    }
    Row(Modifier.fillMaxSize().background(Tok.Bg).padding(start = Tok.PageStart, top = 56.dp)) {
        Column(Modifier.width(500.dp)) {
            Row(
                Modifier.width(500.dp).height(72.dp).clip(Tok.RMd).background(Tok.Surface2).padding(horizontal = 22.dp),
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                Icon(Icons.Search, 28.dp, Tok.TextMuted)
                if (query.isEmpty()) T(stringResource(R.string.yt_search_hint), Type.Title, Tok.TextDim, maxLines = 1)
                else T(query, Type.Title, maxLines = 1)
            }
            Box(Modifier.height(28.dp))
            RemoteKeyboard(query) { query = it }
        }
        Box(Modifier.padding(start = 48.dp).fillMaxHeight()) {
            val found = shelves
            when {
                failed -> T(stringResource(R.string.yt_failed), Type.Title, Tok.TextSecondary, maxLines = 2)
                found != null && found.isEmpty() && !searching -> EmptyState(Icons.Search, stringResource(R.string.yt_no_result, query.trim()))
                found != null -> LazyColumn(
                    contentPadding = PaddingValues(end = 64.dp, top = Tok.RingRoom, bottom = 64.dp),
                    verticalArrangement = Arrangement.spacedBy(20.dp),
                ) {
                    items(found, key = { "shelf:${it.id}" }) { s -> YtShelfRow(s, "yt:found", defaultFirst = false) }
                }
                searching -> T(stringResource(R.string.yt_searching), Type.Title, Tok.TextMuted, maxLines = 1)
                else -> T(stringResource(R.string.yt_tab), Type.Title, Tok.TextDim, maxLines = 1)
            }
        }
    }
}

/** A song in a page's list: OK plays it; the + beside it adds it without playing. */
@Composable
private fun YtTrackRow(it: YtItem, n: Int?, keyPrefix: String, play: (YtItem) -> Unit) {
    val act = rememberYtActions()
    val s = ytState(it.link)
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Row(
            Modifier
                .weight(1f)
                .tvPress("$keyPrefix:${it.id}", radius = 12.dp, grow = 1.01f, enabled = it.link != null) { play(it) }
                .clip(Tok.RMd)
                .padding(horizontal = 20.dp, vertical = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(18.dp),
        ) {
            if (n != null) T(n.toString(), Type.Numbers, Tok.TextMuted, Modifier.width(40.dp), maxLines = 1)
            else Box(Modifier.size(56.dp).clip(Tok.RSm).background(Tok.Surface2)) { Artwork(it.image, it.id, ArtWidth.Large, Modifier.fillMaxSize()) }
            Column(Modifier.weight(1f)) {
                T(it.title, Type.Label, maxLines = 1)
                val sub = when {
                    s.coming -> comingLabel(s)
                    s is YtGet.Failed -> failedLabel(it.title, s)
                    else -> listOfNotNull(it.artist ?: it.subtitle, it.album).filter { x -> x.isNotBlank() }.joinToString(" · ")
                }
                if (sub.isNotEmpty()) T(sub, Type.Small, if (s is YtGet.Failed) Tok.Warning else Tok.TextMuted, maxLines = 1)
            }
            T(clockOf(it.seconds), Type.Numbers, Tok.TextMuted, maxLines = 1)
        }
        Box(
            Modifier
                .tvPress("$keyPrefix:${it.id}:add", radius = 28.dp, enabled = it.link != null && s !is YtGet.Ready && !s.coming) { act.add(it) }
                .size(56.dp)
                .clip(CircleShape)
                .background(Tok.Surface2),
            contentAlignment = Alignment.Center,
        ) { Icon(if (s is YtGet.Ready) Icons.Check else Icons.Plus, 26.dp, if (s is YtGet.Ready) Tok.Success else Tok.TextSecondary) }
    }
}

/** An album, an artist or a playlist of YouTube Music. */
@Composable
fun YouTubePageScreen(args: Screen.YouTubePage) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val loaded by rememberLoad("yt:page:${args.id}") { session.api!!.ytPage(args.id) }
    val p = (loaded as? Load.Ready)?.value
    if (p == null) {
        val failed = loaded as? Load.Failed
        when {
            failed != null && ytHidden(failed.error) -> LaunchedEffect(Unit) { nav.back() }
            failed != null -> EmptyState(Icons.WifiOff, stringResource(R.string.yt_failed), null, Modifier.padding(start = Tok.PageStart))
            else -> Box(Modifier.fillMaxSize().background(Tok.Bg))
        }
        return
    }
    if (p.kind == YtKind.ARTIST) YtArtistPage(p) else YtAlbumPage(p)
}

@Composable
private fun YtArtistPage(p: YtPage) {
    val act = rememberYtActions()
    val list = androidx.compose.foundation.lazy.rememberLazyListState()
    LazyColumn(
        Modifier.fillMaxSize().background(Tok.Bg).fadeEdges(top = 40.dp, showTop = { list.canScrollBackward }),
        state = list,
        contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 56.dp, bottom = 64.dp),
        verticalArrangement = Arrangement.spacedBy(24.dp),
    ) {
        item(key = "head") {
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(36.dp)) {
                Box(Modifier.size(200.dp).clip(CircleShape).background(Tok.Surface2)) { Artwork(p.image, p.id, ArtWidth.Large, Modifier.fillMaxSize()) }
                Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    T(p.title, Type.H1, maxLines = 1)
                    p.subtitle?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 2) }
                }
            }
        }
        if (p.tracks.isNotEmpty()) {
            item(key = "top") { T(stringResource(R.string.yt_top_songs), Type.Title, maxLines = 1) }
            val top = p.tracks.take(10)
            items(top, key = { "t:${it.id}" }) { YtTrackRow(it, null, "yt:artist:top") { t -> act.song(t, top) } }
        }
        items(p.shelves.filter { it.items.isNotEmpty() }, key = { "shelf:${it.id}" }) { s -> YtShelfRow(s, "yt:artist", defaultFirst = false) }
    }
}

@Composable
private fun YtAlbumPage(p: YtPage) {
    val context = LocalContext.current
    val fx = LocalEffects.current
    val act = rememberYtActions()
    val s = ytState(p.link)
    val colour = rememberTitleColor(p.id, null)
    val tone = if (fx.ambient) Tone.of(colour) else Tone.Neutral
    val playlist = p.kind == YtKind.PLAYLIST
    CompositionLocalProvider(LocalTone provides tone) {
        Box(Modifier.fillMaxSize().background(Tok.Bg)) {
            Scene(SceneImage(p.id, p.image), tone.ground, Shade(leftStop = 0.9f, bottom = 0.9f), Modifier.fillMaxSize().graphicsLayer { alpha = 0.35f }, settleMs = 0)
            Row(Modifier.fillMaxSize().padding(start = Tok.PageStart, top = 96.dp, end = 64.dp), horizontalArrangement = Arrangement.spacedBy(64.dp)) {
                Column(Modifier.width(520.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
                    Box(Modifier.size(520.dp).clip(Tok.RLg).background(Tok.Surface2)) {
                        Artwork(p.image, p.id, ArtWidth.Large, Modifier.fillMaxSize())
                        if (s.coming) ArrivingBar(s, Modifier.align(Alignment.BottomStart))
                    }
                    T(p.title, Type.H2, maxLines = 2)
                    (p.artist ?: p.subtitle)?.let { T(it, Type.Title, Tok.TextSecondary, maxLines = 1) }
                    T(
                        listOfNotNull(
                            stringResource(when { playlist -> R.string.yt_kind_playlist; p.release == "single" -> R.string.yt_kind_single; p.release == "ep" -> R.string.yt_kind_ep; else -> R.string.yt_kind_album }),
                            p.year,
                            p.tracks.size.takeIf { it > 0 }?.let { context.resources.getQuantityString(R.plurals.music_tracks, it, it) },
                        ).joinToString(" · "),
                        Type.Small, Tok.TextMuted, maxLines = 1,
                    )
                    when {
                        s.coming -> T(comingLabel(s), Type.Small, Tok.TextSecondary, maxLines = 1)
                        s is YtGet.Failed -> T(failedLabel(p.title, s), Type.Small, Tok.Warning, maxLines = 2)
                    }
                }
                LazyColumn(Modifier.fillMaxSize().offset(y = -Tok.RingRoom), verticalArrangement = Arrangement.spacedBy(6.dp), contentPadding = PaddingValues(top = Tok.RingRoom, bottom = 64.dp)) {
                    if (p.link != null) {
                        item(key = "actions") {
                            Row(Modifier.padding(bottom = 16.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                                Button(stringResource(R.string.yt_listen), icon = SolidIcons.Play, kind = ButtonKind.Primary, key = "yt:page:play", default = true) {
                                    if (playlist) p.tracks.firstOrNull { t -> t.link != null }?.let { t -> act.song(t, p.tracks, p.id) } else if (!s.coming) act.album(p.item)
                                }
                                Button(
                                    stringResource(if (s is YtGet.Ready) R.string.yt_added else R.string.yt_add_all),
                                    icon = if (s is YtGet.Ready) Icons.Check else Icons.Plus,
                                    key = "yt:page:add",
                                ) { if (!s.coming && s !is YtGet.Ready) act.add(p.item) }
                            }
                        }
                    }
                    itemsIndexed(p.tracks, key = { _, t -> "t:${t.id}" }) { i, t -> YtTrackRow(t, if (playlist) null else i + 1, "yt:page:track") { x -> if (playlist) act.song(x, p.tracks, p.id) else act.album(p.item, x.title) } }
                }
            }
        }
    }
}
