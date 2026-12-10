package dev.protoflix.mobile.music

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.AlbumArtist
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.PlaySong
import dev.protoflix.core.api.MusicTrack
import dev.protoflix.core.api.ytPass
import dev.protoflix.core.api.ytPassing
import dev.protoflix.core.api.ytPassingAudio
import dev.protoflix.core.api.NoMusicLibrary
import dev.protoflix.core.api.YtGet
import dev.protoflix.core.api.YtItem
import dev.protoflix.core.api.YtKind
import dev.protoflix.core.api.YtShelf
import dev.protoflix.core.api.ytGet
import dev.protoflix.core.api.ytHidden
import dev.protoflix.core.api.ytHome
import dev.protoflix.core.api.ytPage
import dev.protoflix.core.api.ytSearch
import dev.protoflix.core.api.ytTrackIndex
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.Settings
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.retry
import dev.protoflix.mobile.res.tab_music
import dev.protoflix.mobile.res.yt_account
import dev.protoflix.mobile.res.yt_add
import dev.protoflix.mobile.res.yt_add_all
import dev.protoflix.mobile.res.yt_arriving
import dev.protoflix.mobile.res.yt_top_songs
import dev.protoflix.mobile.res.yt_tracks
import org.jetbrains.compose.resources.pluralStringResource
import dev.protoflix.mobile.res.yt_added
import dev.protoflix.mobile.res.yt_adding
import dev.protoflix.mobile.res.yt_clear
import dev.protoflix.mobile.res.yt_connect
import dev.protoflix.mobile.res.yt_failed
import dev.protoflix.mobile.res.yt_get_failed
import dev.protoflix.mobile.res.yt_getting
import dev.protoflix.mobile.res.yt_getting_short
import dev.protoflix.mobile.res.yt_intro
import dev.protoflix.mobile.res.yt_intro_guest
import dev.protoflix.mobile.res.yt_kind_album
import dev.protoflix.mobile.res.yt_kind_artist
import dev.protoflix.mobile.res.yt_kind_ep
import dev.protoflix.mobile.res.yt_kind_single
import dev.protoflix.mobile.res.yt_kind_playlist
import dev.protoflix.mobile.res.yt_kind_track
import dev.protoflix.mobile.res.yt_listen
import dev.protoflix.mobile.res.yt_loading
import dev.protoflix.mobile.res.yt_no_account
import dev.protoflix.mobile.res.yt_no_library
import dev.protoflix.mobile.res.yt_no_result
import dev.protoflix.mobile.res.yt_play
import dev.protoflix.mobile.res.yt_ready
import dev.protoflix.mobile.res.yt_refresh
import dev.protoflix.mobile.res.yt_search_hint
import dev.protoflix.mobile.res.yt_searching
import dev.protoflix.mobile.res.yt_tab
import dev.protoflix.mobile.res.yt_tab_library
import dev.protoflix.mobile.screens.clock
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.rememberLoad
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.stringResource

/*
 * YouTube Music in the music tab (ADR 0051), as the web and the TV draw it: suggestions drawn from what the module's
 * account listens to, a search, and the pages of albums, artists and playlists. Administrators only, while the module
 * is on. Showing them downloads nothing: a song is downloaded when it is played or added, then plays from the
 * library, as the album it became (the core's ytGet).
 */

/** The module, whose sign-in page (its surface `account`) is reached from here rather than from a tab of its own. */
const val YT_MODULE = "downloads.ytmusic"

/** The id of a song only passing, as the player holds it: "yt:" and its YouTube id. */
const val YT_SONG = "yt:"

/** What is being brought from YouTube, and the one line said about it; for the whole run of the app. */
object YtGetting {
    /** The music tab shows YouTube Music rather than the library. */
    var open by mutableStateOf(false)

    /** The search typed, kept while a page found by it is open: back there, the results are still there. */
    var query by mutableStateOf("")

    /** The server said the section is not for this account (module off, not an administrator): hidden until restart. */
    var hidden by mutableStateOf(false)

    /** The home is drawn again on its next read: the "new suggestions" button. */
    var fresh by mutableIntStateOf(0)
    private var freshRead = 0

    /** Where each link stands. */
    val states = mutableStateMapOf<String, YtGet>()

    enum class Kind { Getting, Adding, Ready, Failed, NoLibrary }

    data class Notice(val kind: Kind, val title: String, val progress: Float? = null)

    /** The last thing a get has to say, at the foot of the YouTube pages. */
    var notice by mutableStateOf<Notice?>(null)

    private val scope = MainScope()

    fun takeFresh(): Boolean = (fresh > freshRead).also { freshRead = fresh }

    fun busy(link: String?): Boolean = link != null && states[link].let { it is YtGet.Asking || it is YtGet.Coming }

    fun progress(link: String?): Float? = (states[link] as? YtGet.Coming)?.progress?.toFloat()

    fun got(link: String?): Boolean = states[link] is YtGet.Ready

    /**
     * Downloads [item] into the music library (once: the album a link became is kept on this device, for each
     * [account]), then plays it if the page that asked is [stillHere], or only says it arrived when [add]. A song plays
     * as its track of the album it became. It goes on when the page is left.
     */
    fun get(
        api: Api, settings: Settings, music: MusicPlayer?, account: String, item: YtItem, add: Boolean, stillHere: () -> Boolean = { true },
        queue: YtQueue? = null, at: String? = null,
    ) {
        val link = item.link ?: return
        if (busy(link)) return
        val key = "$KEPT$account|$link"
        scope.launch {
            try {
                val album = api.ytGet(link, settings[key]) { s ->
                    states[link] = s
                    if (s is YtGet.Asking || s is YtGet.Coming) {
                        notice = Notice(if (add) Kind.Adding else Kind.Getting, item.title, (s as? YtGet.Coming)?.progress?.toFloat())
                    }
                }
                settings[key] = album.id
                // Played only where it was asked: left meanwhile, it is only said to be there.
                if (add || music == null || !stillHere()) {
                    say(Notice(Kind.Ready, item.title))
                } else {
                    notice = null
                    val index = (at ?: item.title.takeIf { item.kind == YtKind.TRACK })?.let { ytTrackIndex(album, it) } ?: 0
                    music.play(api, album, index, false, queue)
                    queue?.playing()
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: NoMusicLibrary) {
                states.remove(link)
                say(Notice(Kind.NoLibrary, item.title))
            } catch (_: Exception) {
                states.remove(link)
                say(Notice(Kind.Failed, item.title))
                // A song of a queue that cannot be had is passed over.
                if (!add && queue != null && queue.hasNext()) queue.next()
            }
        }
    }

    /** Whether [item] is already in the library, as this device knows: then it plays from there. */
    fun kept(settings: Settings, account: String, item: YtItem): Boolean =
        got(item.link) || item.link?.let { settings["$KEPT$account|$it"] } != null

    /**
     * A queue's next song, only passing (ADR 0051): brought by the server outside every library, then read straight
     * from it; it goes into no library unless added. One already in the library plays from there.
     */
    fun pass(api: Api, settings: Settings, music: MusicPlayer, account: String, item: YtItem, queue: YtQueue) {
        val link = item.link ?: return
        if (kept(settings, account, item)) return get(api, settings, music, account, item, add = false, queue = queue)
        if (busy(link)) return
        scope.launch {
            try {
                states[link] = YtGet.Coming(0.0)
                api.ytPass(item.id) { states[link] = YtGet.Coming(it) }
                states.remove(link)
                val track = MusicTrack(
                    id = "yt:" + item.id, title = item.title, artist = item.artist.orEmpty(),
                    duration_ms = (item.seconds ?: 0) * 1000L, album_title = item.album,
                )
                val song = Album(
                    YT_SONG + item.id, title = item.album ?: item.title, artist = AlbumArtist(name = item.artist.orEmpty()),
                    tracks = listOf(track), cover_url = item.image,
                )
                music.playPassing(api, song, api.ytPassingAudio(item.id), queue)
                queue.playing()
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                states.remove(link)
                if (queue.hasNext()) queue.next()
            }
        }
    }

    /** The queue's next song, asked ahead (once): the server brings it while this one plays. */
    fun prepare(api: Api, settings: Settings, account: String, item: YtItem) {
        if (item.link == null || kept(settings, account, item)) return
        scope.launch { runCatching { api.ytPassing(item.id) } }
    }

    /** A line that goes by itself after a few seconds. */
    private suspend fun say(n: Notice) {
        notice = n
        delay(5_000)
        if (notice == n) notice = null
    }

    private const val KEPT = "yt.album:"
}

/**
 * Songs played one after the other (ADR 0051, "L'enchaînement"): the row or the page a song was played from. The
 * song chosen goes into the library; the ones after it only pass (YtGetting.pass), unless already there. While one
 * plays only the next is prepared, never more, to spare YouTube. One that cannot be had is passed over; the queue
 * stops at its end.
 */
class YtQueue(
    private val api: Api, private val settings: Settings, private val music: MusicPlayer, private val account: String,
    private val songs: List<YtItem>, private var at: Int,
) : MusicQueue {
    override fun hasNext(): Boolean = at < songs.lastIndex

    override fun next() {
        if (!hasNext()) return
        at++
        YtGetting.pass(api, settings, music, account, songs[at], this)
    }

    /** The song at [at] plays: the next one is prepared on the server, only that one. */
    fun playing() {
        songs.getOrNull(at + 1)?.let { YtGetting.prepare(api, settings, account, it) }
    }
}

/** Whether the music tab offers YouTube Music: to administrators, while the module shows its page here. */
@Composable
fun ytOffered(): Boolean {
    val s = LocalSession.current
    val api = s.api ?: return false
    // Administrators, and adults allowed to download (ADR 0051): those are guests, without a YouTube account.
    val a = s.account ?: return false
    if (!(a.isAdmin || (a.role == "adult" && a.policy?.downloads_allowed == true)) || YtGetting.hidden) return false
    val modules = rememberLoad("server:modules") { api.modules() }
    return (modules.state as? Load.Ready)?.value?.contains(YT_MODULE) == true
}

/**
 * A get from a page: the account's own memory of links, and the page still in front when it comes. Played, a song
 * of [songs] (the row or the page it was in) is followed by the next ones of that list; [at] plays a track of the
 * item's album rather than its first.
 */
private class Getter(val get: (item: YtItem, add: Boolean, songs: List<YtItem>?, at: String?) -> Unit) {
    operator fun invoke(item: YtItem, add: Boolean, songs: List<YtItem>? = null, at: String? = null) = get(item, add, songs, at)
}

@Composable
private fun rememberGet(): Getter {
    val session = LocalSession.current
    val platform = LocalPlatform.current
    val nav = LocalNav.current
    val api = session.api
    val account = session.account?.id.orEmpty()
    return Getter { item, add, songs, at ->
        val here = nav.top
        val tab = YtGetting.open
        val music = platform.music
        if (api != null) {
            val list = songs?.filter { it.kind == YtKind.TRACK && it.link != null }
            val queue = if (!add && music != null && list != null && item in list) YtQueue(api, platform.settings, music, account, list, list.indexOf(item)) else null
            val before = { YtGetting.get(api, platform.settings, music, account, item, add, { nav.top == here && YtGetting.open == tab }, queue, at) }
            if (!add && music != null && item.kind == YtKind.TRACK && at == null) {
                // With the server's queue (ADR 0057): the song passes, and its radio « mêmes goûts » follows it; with an
                // older server, the song comes into the library and the songs of its row follow (ADR 0051).
                val song = PlaySong(item.id, item.title, item.artist ?: item.subtitle.orEmpty(), item.album, item.seconds?.let { it * 1000L }, item.image)
                ServerMusic.start(api, music, "${session.server}|$account", "track", item.id, song = song, fallback = before)
            } else before()
        }
    }
}

/** "Ma musique" or "YouTube Music", over the music tab. */
@Composable
fun MusicSwitch(modifier: Modifier = Modifier) {
    Row(modifier, horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        listOf(false to stringResource(Res.string.yt_tab_library), true to stringResource(Res.string.yt_tab)).forEach { (yt, label) ->
            val on = YtGetting.open == yt
            Box(
                Modifier.heightIn(min = 40.dp).clip(Tok.RPill).background(if (on) Color.White else Color.White.copy(alpha = 0.1f))
                    .clickable(role = Role.Tab, onClickLabel = label) { YtGetting.open = yt }.padding(horizontal = Tok.Sp4),
                contentAlignment = Alignment.Center,
            ) { T(label, Type.Label, if (on) Color.Black else Tok.Text, maxLines = 1) }
        }
    }
}

/** The YouTube side of the music tab: its search, then its suggestions or what was found. */
@Composable
fun YouTubeView() {
    val session = LocalSession.current
    val api = session.api ?: return
    var query by YtGetting::query
    var settled by remember { mutableStateOf(YtGetting.query.trim()) }
    LaunchedEffect(query) {
        if (query.trim() == settled) return@LaunchedEffect
        delay(450)
        settled = query.trim()
    }
    Box(Modifier.fillMaxSize()) {
        LazyColumn(
            Modifier.fillMaxSize().drawBehind {
                val reach = 420.dp.toPx()
                drawRect(Brush.verticalGradient(listOf(Color(0xFF3A0B0B), Tok.Bg), 0f, reach), size = size.copy(height = reach))
            }.windowInsetsPadding(WindowInsets.statusBars),
            contentPadding = PaddingValues(top = Tok.Sp5, bottom = 120.dp),
        ) {
            item(key = "head") {
                Column(Modifier.padding(horizontal = Tok.Gutter)) {
                    T(stringResource(Res.string.tab_music), Type.Hero, modifier = Modifier.padding(top = Tok.Sp4, bottom = Tok.Sp3))
                    MusicSwitch()
                    Spacer(Modifier.height(Tok.Sp4))
                    Field(
                        "", query, { query = it }, placeholder = stringResource(Res.string.yt_search_hint), ime = ImeAction.Search,
                        leading = Icons.Search, onClear = { query = "" }, clearLabel = stringResource(Res.string.yt_clear),
                    )
                    Spacer(Modifier.height(Tok.Sp4))
                }
            }
            if (settled.length >= 2) item(key = "found:$settled") { Found(api, settled) }
            else item(key = "home") { Suggestions(api) }
        }
        Notice(Modifier.align(Alignment.BottomCenter))
    }
}

@Composable
private fun Suggestions(api: Api) {
    val nav = LocalNav.current
    val load = rememberLoad("yt:home:${YtGetting.fresh}") { api.ytHome(fresh = YtGetting.takeFresh()) }
    when (val s = load.state) {
        Load.Loading -> Column {
            Waiting(stringResource(Res.string.yt_loading))
            repeat(2) {
                Row(Modifier.padding(horizontal = Tok.Gutter, vertical = Tok.Sp3), horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
                    repeat(3) { Box(Modifier.size(140.dp).clip(Tok.RCard).background(Tok.Surface2)) }
                }
            }
        }
        is Load.Failed -> {
            LaunchedEffect(s.error) { if (ytHidden(s.error)) YtGetting.hidden = true }
            Refusal { load.retry() }
        }
        is Load.Ready -> Column {
            // Drawn from a YouTube account only for its own: the account's linked one, or the module's for the
            // administrator it belongs to (ADR 0059); else from what the account hears here.
            val admin = LocalSession.current.account?.isAdmin == true
            T(stringResource(if (s.value.account) Res.string.yt_intro else Res.string.yt_intro_guest), Type.Small, Tok.TextMuted, Modifier.padding(horizontal = Tok.Gutter))
            val account = {
                nav.open(Route.Surface(YT_MODULE, "account", "YouTube Music", emptyMap(), null))
            }
            OwnAccount(api, admin, s.value.account, account)
            s.value.shelves.forEach { Shelf(it) }
            Spacer(Modifier.height(Tok.Sp6))
            if (s.value.account || !admin) Row(Modifier.padding(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                Button(stringResource(Res.string.yt_refresh), { YtGetting.fresh++ }, icon = Icons.RefreshCw)
                if (admin) Button(stringResource(Res.string.yt_account), account, kind = ButtonKind.Ghost, icon = Icons.User)
            }
        }
    }
}

@Composable
private fun Found(api: Api, q: String) {
    val load = rememberLoad("yt:search:$q") { api.ytSearch(q) }
    when (val s = load.state) {
        Load.Loading -> Waiting(stringResource(Res.string.yt_searching))
        is Load.Failed -> {
            LaunchedEffect(s.error) { if (ytHidden(s.error)) YtGetting.hidden = true }
            Refusal { load.retry() }
        }
        is Load.Ready -> {
            val shelves = s.value.filter { it.items.isNotEmpty() }
            if (shelves.isEmpty()) T(stringResource(Res.string.yt_no_result, q), Type.Body, Tok.TextMuted, Modifier.padding(horizontal = Tok.Gutter))
            else Column { shelves.forEach { Shelf(it) } }
        }
    }
}

@Composable
private fun Waiting(text: String) {
    Row(Modifier.fillMaxWidth().padding(horizontal = Tok.Gutter, vertical = Tok.Sp6), verticalAlignment = Alignment.CenterVertically) {
        Spinner(Modifier.size(22.dp))
        Spacer(Modifier.width(Tok.Sp3))
        T(text, Type.Body, Tok.TextSecondary)
    }
}

@Composable
private fun Refusal(retry: () -> Unit) {
    Column(Modifier.fillMaxWidth().padding(Tok.Sp6), horizontalAlignment = Alignment.CenterHorizontally) {
        T(stringResource(Res.string.yt_failed), Type.Body, Tok.TextSecondary, align = TextAlign.Center)
        Spacer(Modifier.height(Tok.Sp4))
        Button(stringResource(Res.string.retry), retry, icon = Icons.RotateCw)
    }
}

/** A row: its title, what it was drawn from, its items side by side. */
@Composable
private fun Shelf(shelf: YtShelf) {
    if (shelf.items.isEmpty()) return
    Column(Modifier.padding(top = Tok.Sp6)) {
        T(shelf.title, Type.Section, modifier = Modifier.padding(horizontal = Tok.Gutter))
        shelf.why?.let { T(it, Type.Caption, Tok.TextMuted, Modifier.padding(horizontal = Tok.Gutter), maxLines = 1) }
        Spacer(Modifier.height(Tok.Sp3))
        LazyRow(contentPadding = PaddingValues(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
            items(shelf.items, key = { it.kind + it.id }) { Tile(it, shelf.items) }
        }
    }
}

@Composable
private fun kindLabel(kind: String): String = when (kind) {
    YtKind.ALBUM -> stringResource(Res.string.yt_kind_album)
    YtKind.ARTIST -> stringResource(Res.string.yt_kind_artist)
    YtKind.PLAYLIST -> stringResource(Res.string.yt_kind_playlist)
    else -> stringResource(Res.string.yt_kind_track)
}

/** What a row or a page writes under an item: its artist, its year, or what it is. */
@Composable
private fun under(it: YtItem): String {
    val who = it.subtitle ?: it.artist
    // The server's subtitle may already carry the year ("Daft Punk · 2001"): never twice.
    val year = it.year?.takeUnless { y -> who?.contains(y) == true }
    return listOfNotNull(who, year).filter { s -> s.isNotBlank() }.joinToString(" · ").ifEmpty { kindLabel(it.kind) }
}

/** A song plays (downloaded first); an album, an artist or a playlist opens its page. */
@Composable
private fun Tile(it: YtItem, row: List<YtItem>) {
    val nav = LocalNav.current
    val get = rememberGet()
    val round = it.kind == YtKind.ARTIST
    val shape = if (round) CircleShape else Tok.RCard
    Column(
        Modifier.width(140.dp).press(it.title) {
            if (it.kind == YtKind.TRACK) get(it, false, row)
            else nav.open(Route.YouTube(it.id))
        },
        horizontalAlignment = if (round) Alignment.CenterHorizontally else Alignment.Start,
    ) {
        Box(Modifier.fillMaxWidth().aspectRatio(1f).shadow(10.dp, shape).clip(shape)) {
            Art(it.image, Modifier.fillMaxSize(), key = it.id)
            if (YtGetting.busy(it.link)) Arriving(YtGetting.progress(it.link), Modifier.align(Alignment.BottomCenter))
            else if (YtGetting.got(it.link)) Box(Modifier.align(Alignment.TopEnd).padding(Tok.Sp2).size(26.dp).background(Color.Black.copy(alpha = 0.6f), CircleShape), contentAlignment = Alignment.Center) {
                Icon(Icons.Check, size = 16.dp, tint = Color.White)
            }
        }
        Spacer(Modifier.height(Tok.Sp2))
        T(it.title, Type.Label, Tok.Text, maxLines = 1, align = if (round) TextAlign.Center else TextAlign.Start)
        T(under(it), Type.Caption, Tok.TextMuted, maxLines = 1, align = if (round) TextAlign.Center else TextAlign.Start)
    }
}

/** Over a picture whose song is being brought: "Arrive…" and how far. */
@Composable
private fun Arriving(progress: Float?, modifier: Modifier) {
    Column(modifier.fillMaxWidth().background(Color.Black.copy(alpha = 0.62f))) {
        Row(Modifier.padding(horizontal = Tok.Sp2, vertical = Tok.Sp1), verticalAlignment = Alignment.CenterVertically) {
            Spinner(Modifier.size(12.dp), Color.White)
            Spacer(Modifier.width(Tok.Sp1))
            T(progress?.let { stringResource(Res.string.yt_arriving, (it * 100).toInt()) } ?: stringResource(Res.string.yt_getting_short), Type.Caption, Color.White, maxLines = 1)
        }
        ProgressLine(progress ?: 0f)
    }
}

/** An album, an artist or a playlist of YouTube Music: what it is, a way to play or keep it, its songs and rows. */
@Composable
fun YouTubePage(id: String) {
    val api = LocalSession.current.api ?: return
    val nav = LocalNav.current
    val get = rememberGet()
    val load = rememberLoad("yt:page:$id") { api.ytPage(id) }
    Box(Modifier.fillMaxSize()) {
        when (val s = load.state) {
            Load.Loading -> Box(Modifier.fillMaxSize()) { Spinner(Modifier.align(Alignment.Center).size(28.dp)) }
            is Load.Failed -> Box(Modifier.fillMaxSize()) {
                LaunchedEffect(s.error) {
                    if (ytHidden(s.error)) {
                        YtGetting.hidden = true
                        nav.back()
                    }
                }
                Box(Modifier.align(Alignment.Center)) { Refusal { load.retry() } }
            }
            is Load.Ready -> {
                val p = s.value
                val item = p.item
                val round = p.kind == YtKind.ARTIST
                val shape = if (round) CircleShape else Tok.RLg
                LazyColumn(
                    Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars),
                    contentPadding = PaddingValues(bottom = 120.dp),
                ) {
                    item(key = "head") {
                        Column(Modifier.fillMaxWidth().padding(horizontal = Tok.Gutter).padding(top = 56.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                            Art(p.image, Modifier.widthIn(max = 280.dp).fillMaxWidth(0.66f).aspectRatio(1f).shadow(28.dp, shape).clip(shape), key = p.id)
                            Spacer(Modifier.height(Tok.Sp5))
                            T(p.title, Type.Display, align = TextAlign.Center, maxLines = 3)
                            (p.artist ?: p.subtitle)?.takeIf { it.isNotBlank() && !round }?.let { T(it, Type.Body, Tok.TextSecondary, align = TextAlign.Center, maxLines = 2) }
                            // "Single · 1987 · 1 titre", as on the web and the TV: what the release is, when YouTube says.
                            val facts = listOfNotNull(
                                when {
                                    round -> null
                                    p.kind == YtKind.PLAYLIST -> stringResource(Res.string.yt_kind_playlist)
                                    p.release == "single" -> stringResource(Res.string.yt_kind_single)
                                    p.release == "ep" -> stringResource(Res.string.yt_kind_ep)
                                    else -> stringResource(Res.string.yt_kind_album)
                                },
                                p.year,
                                p.tracks.size.takeIf { it > 0 && !round }?.let { pluralStringResource(Res.plurals.yt_tracks, it, it) },
                            )
                            if (facts.isNotEmpty()) T(facts.joinToString(" · "), Type.Small, Tok.TextMuted, align = TextAlign.Center)
                            Spacer(Modifier.height(Tok.Sp4))
                            if (p.link != null) {
                                val busy = YtGetting.busy(p.link)
                                Button(
                                    stringResource(Res.string.yt_listen), {
                                        val first = p.tracks.firstOrNull { it.link != null }
                                        if (p.kind == YtKind.PLAYLIST && first != null) get(first, false, p.tracks) else get(item, false)
                                    },
                                    Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.Play, busy = busy,
                                )
                                Spacer(Modifier.height(Tok.Sp2))
                                val got = YtGetting.got(p.link)
                                Button(
                                    stringResource(if (got) Res.string.yt_added else Res.string.yt_add_all),
                                    { get(item, true) },
                                    Modifier.fillMaxWidth(), icon = if (got) Icons.Check else Icons.Plus, enabled = !got && !busy,
                                )
                                if (busy) {
                                    Spacer(Modifier.height(Tok.Sp3))
                                    ProgressLine(YtGetting.progress(p.link) ?: 0f, Modifier.clip(Tok.RPill))
                                }
                            }
                            Spacer(Modifier.height(Tok.Sp3))
                        }
                    }
                    if (round && p.tracks.isNotEmpty()) item(key = "top") {
                        T(stringResource(Res.string.yt_top_songs), Type.Section, modifier = Modifier.padding(horizontal = Tok.Gutter, vertical = Tok.Sp3))
                    }
                    // In an album, a song plays inside the album it became, with no queue; elsewhere, the page's songs follow it.
                    items(p.tracks, key = { "t" + it.id }) { t -> Song(t, if (p.kind == YtKind.ALBUM && p.link != null) item else null, p.tracks) }
                    p.shelves.forEach { sh -> item(key = "s" + sh.id) { Shelf(sh) } }
                }
            }
        }
        IconButton(
            Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() },
            Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(Tok.Sp2), ground = Tok.Bg.copy(alpha = 0.55f),
        )
        Notice(Modifier.align(Alignment.BottomCenter))
    }
}

/** A song of a page: a touch brings it and plays it. */
@Composable
private fun Song(t: YtItem, album: YtItem?, songs: List<YtItem>) {
    val get = rememberGet()
    val busy = YtGetting.busy(t.link)
    Row(
        Modifier.fillMaxWidth().heightIn(min = 56.dp)
            .clickable(enabled = t.link != null, role = Role.Button, onClickLabel = stringResource(Res.string.yt_play, t.title)) { if (album != null) get(album, false, at = t.title) else get(t, false, songs) }
            .padding(start = Tok.Gutter, end = Tok.Sp2, top = Tok.Sp2, bottom = Tok.Sp2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            T(t.title, Type.Body, Tok.Text, maxLines = 2)
            val line = listOfNotNull(t.artist, t.album).filter { it.isNotBlank() }.joinToString(" · ")
            if (line.isNotEmpty()) T(line, Type.Caption, Tok.TextMuted, maxLines = 1)
            if (busy) {
                Spacer(Modifier.height(Tok.Sp1))
                ProgressLine(YtGetting.progress(t.link) ?: 0f, Modifier.clip(Tok.RPill))
            }
        }
        Spacer(Modifier.width(Tok.Sp3))
        t.seconds?.takeIf { it > 0 }?.let { T(clock(it * 1000L), Type.Small, Tok.TextMuted) }
        // Added without being played: a plus, then a tick.
        Box(Modifier.size(44.dp), contentAlignment = Alignment.Center) {
            when {
                busy -> Spinner(Modifier.size(18.dp))
                YtGetting.got(t.link) -> Icon(Icons.Check, size = 18.dp, tint = Tok.TextSecondary)
                t.link != null -> IconButton(Icons.Plus, stringResource(Res.string.yt_add), { get(t, true) })
            }
        }
    }
}

/** The line a get says: coming (and how far), arrived, or failed. */
@Composable
private fun Notice(modifier: Modifier) {
    val n = YtGetting.notice
    AnimatedVisibility(n != null, modifier, enter = fadeIn() + slideInVertically { it / 2 }, exit = fadeOut() + slideOutVertically { it / 2 }) {
        val last = remember { mutableStateOf(n) }
        if (n != null) last.value = n
        val m = last.value ?: return@AnimatedVisibility
        val text = when (m.kind) {
            YtGetting.Kind.Getting -> stringResource(Res.string.yt_getting, m.title)
            YtGetting.Kind.Adding -> stringResource(Res.string.yt_adding, m.title)
            YtGetting.Kind.Ready -> stringResource(Res.string.yt_ready, m.title)
            YtGetting.Kind.Failed -> stringResource(Res.string.yt_get_failed, m.title)
            YtGetting.Kind.NoLibrary -> stringResource(Res.string.yt_no_library)
        }
        Column(
            Modifier.padding(Tok.Sp4).widthIn(max = 520.dp).fillMaxWidth().clip(Tok.RLg).background(Tok.FloatBg.copy(alpha = 0.96f)),
        ) {
            Row(Modifier.padding(horizontal = Tok.Sp4, vertical = Tok.Sp3), verticalAlignment = Alignment.CenterVertically) {
                when (m.kind) {
                    YtGetting.Kind.Getting, YtGetting.Kind.Adding -> Spinner(Modifier.size(18.dp))
                    YtGetting.Kind.Ready -> Icon(Icons.Check, size = 18.dp)
                    else -> Icon(Icons.TriangleAlert, size = 18.dp, tint = Tok.TextSecondary)
                }
                Spacer(Modifier.width(Tok.Sp3))
                T(text, Type.Label, Tok.Text, Modifier.weight(1f), maxLines = 2)
            }
            if (m.kind == YtGetting.Kind.Getting || m.kind == YtGetting.Kind.Adding) ProgressLine(m.progress ?: 0f)
        }
    }
}
