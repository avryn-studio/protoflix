package dev.protoflix.tv.ui.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import dev.protoflix.core.api.Item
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
import dev.protoflix.tv.ui.design.BadgeRow
import dev.protoflix.tv.ui.design.Choice
import dev.protoflix.tv.ui.design.EmptyState
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalTone
import dev.protoflix.tv.ui.design.MetaLine
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Tone
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.rememberTitleColor
import dev.protoflix.tv.ui.rememberLoad
import kotlinx.coroutines.delay

/**
 * The top of a grid page: the focused title's image, fading into the ground, with what a poster
 * cannot say. It keeps the same height whatever is focused, so the grid never moves under the remote.
 */
@Composable
fun FocusBanner(item: Item?, modifier: Modifier = Modifier) {
    val fx = LocalEffects.current
    var settled by remember { mutableStateOf(item) }
    LaunchedEffect(item?.id) { delay(160); settled = item }
    val art = settled?.backdrop
    val colour = rememberTitleColor(settled?.id, art)
    val tone = if (fx.ambient && settled != null) Tone.of(colour) else Tone.Neutral
    val context = LocalContext.current
    Box(modifier.fillMaxWidth().height(340.dp)) {
        if (settled != null) {
            Scene(SceneImage(settled!!.id, art?.url), tone.ground, BannerShade, Modifier.fillMaxSize(), settleMs = 0)
            // The scene fades into the title's colour, the page under it is the plain ground: their meeting would be a line.
            Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(120.dp).background(Brush.verticalGradient(0f to Color.Transparent, 1f to Tok.Bg)))
        }
        Column(Modifier.align(Alignment.BottomStart).padding(start = Tok.PageStart, bottom = 18.dp).width(1200.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
            if (item != null) {
                val logo = item.logo
                if (logo != null) Artwork(logo.url, item.id, ArtWidth.Logo, Modifier.height(96.dp).width(440.dp), scale = ContentScale.Fit, alignment = Alignment.BottomStart, drawnBehind = false)
                else T(item.title, Type.H1, maxLines = 1)
                MetaLine(listOfNotNull(item.year?.toString(), item.genres.take(2).joinToString(", "), extent(item, context)))
                BadgeRow(item.badges)
            }
        }
    }
}

private val BannerShade = Shade(leftStop = 0.8f, bottom = 0.7f, aspect = 1920f / 340f)

private const val BROWSE_PAGE = 42

private class BrowsePlace(val grid: LazyGridState = LazyGridState()) {
    var genre by mutableStateOf<String?>(null)
    var sort by mutableStateOf("added_desc")
    val items = mutableStateListOf<Item>()
    var cursor: String? = null
    var total by mutableStateOf<Int?>(null)
    var loading by mutableStateOf(false)
    var error by mutableStateOf<Throwable?>(null)
    var loadedFor: String? = null
    var focused by mutableStateOf<Item?>(null)
}

@Composable
fun BrowseScreen(kind: String) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    val place = remember { entry.keep("browse") { BrowsePlace() } }
    val api = session.api!!
    val facets by rememberLoad("facets:$kind") { api.facets(kind) }
    val filter = "${place.genre}|${place.sort}"

    suspend fun more() {
        if (place.loading) return
        place.loading = true
        try {
            val page = api.items(kind = kind, genre = place.genre, sort = place.sort, cursor = place.cursor, limit = BROWSE_PAGE)
            // A refresh may have moved titles between pages: each appears once.
            val have = place.items.mapTo(HashSet()) { it.id }
            place.items.addAll(page.items.filterNot { it.id in have })
            place.cursor = page.next_cursor
            page.total?.let { place.total = it }
            place.error = null
        } catch (e: Exception) {
            place.error = e
        }
        place.loading = false
    }

    LaunchedEffect(filter) {
        if (place.loadedFor != filter) {
            place.loadedFor = filter
            place.items.clear(); place.cursor = null; place.total = null
            more()
            place.grid.scrollToItem(0)
        }
    }
    // New titles appear on their own: the first page is read again, what the remote has reached beyond it stays.
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    LaunchedEffect(Unit) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            while (true) {
                val asked = "${place.genre}|${place.sort}"
                val page = if (place.loading) null else runCatching { api.items(kind = kind, genre = place.genre, sort = place.sort, limit = BROWSE_PAGE) }.getOrNull()
                if (page != null && !place.loading && place.loadedFor == asked && "${place.genre}|${place.sort}" == asked) {
                    val fresh = page.items.mapTo(HashSet()) { it.id }
                    val merged = page.items + place.items.drop(BROWSE_PAGE).filterNot { it.id in fresh }
                    if (merged != place.items.toList()) {
                        if (place.items.size <= BROWSE_PAGE) place.cursor = page.next_cursor
                        place.items.clear()
                        place.items.addAll(merged)
                        page.total?.let { place.total = it }
                    }
                }
                delay(TITLES_REFRESH_MS)
            }
        }
    }
    // Pages by the row, ahead of the remote.
    LaunchedEffect(place.grid) {
        snapshotFlow { place.grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }.collect { last ->
            if (place.cursor != null && last >= place.items.size - 12) more()
        }
    }

    CompositionLocalProvider(LocalTone provides Tone.Neutral) {
        Box(Modifier.fillMaxSize().background(Tok.Bg)) {
            Column(Modifier.fillMaxSize()) {
                FocusBanner(place.focused ?: place.items.firstOrNull())
                val genres = (facets as? Load.Ready)?.value?.genres.orEmpty()
                val chips = rememberLazyListState()
                LazyRow(
                    Modifier.fillMaxWidth().fadeEdges(end = 96.dp, showEnd = { chips.canScrollForward }),
                    state = chips,
                    contentPadding = PaddingValues(start = Tok.PageStart, end = Tok.SafeX, top = Tok.RingRoom, bottom = 14.dp),
                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                ) {
                    item { Choice(place.genre == null, stringResource(R.string.browse_all), key = "genre:all") { place.genre = null } }
                    items(genres, key = { it.value }) { g ->
                        Choice(place.genre == g.value, g.value, key = "genre:${g.value}") { place.genre = g.value }
                    }
                    item { Spacer(Modifier.width(24.dp)) }
                    item { Choice(place.sort == "added_desc", stringResource(R.string.sort_recent), key = "sort:added") { place.sort = "added_desc" } }
                    item { Choice(place.sort == "title_asc", stringResource(R.string.sort_title), key = "sort:title") { place.sort = "title_asc" } }
                    item { Choice(place.sort == "year_desc", stringResource(R.string.sort_year), key = "sort:year") { place.sort = "year_desc" } }
                }
                val error = place.error
                when {
                    error != null && place.items.isEmpty() -> ErrorPage(error)
                    place.items.isEmpty() && !place.loading -> EmptyState(Icons.Film, stringResource(R.string.browse_empty), null, Modifier.padding(start = Tok.PageStart))
                    else -> LazyVerticalGrid(
                        GridCells.Fixed(6),
                        Modifier.fillMaxSize().fadeEdges(top = 40.dp, showTop = { place.grid.canScrollBackward }),
                        state = place.grid,
                        contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 16.dp, bottom = 64.dp),
                        horizontalArrangement = Arrangement.spacedBy(28.dp),
                        verticalArrangement = Arrangement.spacedBy(24.dp),
                    ) {
                        itemsIndexed(place.items, key = { _, it -> it.id }, contentType = { _, _ -> "poster" }) { i, item ->
                            PosterCard(item, "item:${item.id}", default = i == 0, onFocus = { place.focused = item }) { nav.push(Screen.Title(item.id)) }
                        }
                    }
                }
            }
        }
    }
}

/** What someone is credited on, among what this account can see. */
@Composable
fun PersonScreen(args: Screen.Person) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val loaded by rememberLoad("person:${args.id}") { session.api!!.items(person = args.id, sort = "year_desc", limit = 60).items }
    Column(Modifier.fillMaxSize().background(Tok.Bg).padding(start = Tok.PageStart, top = 56.dp)) {
        T(args.name, Type.H1, maxLines = 1)
        when (val l = loaded) {
            Load.Loading -> Unit
            is Load.Failed -> ErrorPage(l.error)
            is Load.Ready -> LazyVerticalGrid(
                GridCells.Fixed(6),
                Modifier.fillMaxSize(),
                contentPadding = PaddingValues(end = 64.dp, top = 32.dp, bottom = 64.dp),
                horizontalArrangement = Arrangement.spacedBy(28.dp),
                verticalArrangement = Arrangement.spacedBy(24.dp),
            ) {
                itemsIndexed(l.value, key = { _, it -> it.id }, contentType = { _, _ -> "poster" }) { i, item ->
                    PosterCard(item, "item:${item.id}", default = i == 0, onFocus = {}) { nav.push(Screen.Title(item.id)) }
                }
            }
        }
    }
}

/** Ma liste, and beside it what was watched to the end: the same page, two tabs. */
@Composable
fun MyListScreen() {
    val entry = LocalEntry.current
    var tab by remember { mutableStateOf(entry.memo["tab"] as? String ?: "list") }
    Column(Modifier.fillMaxSize().background(Tok.Bg)) {
        Row(Modifier.padding(start = Tok.PageStart, top = 40.dp, bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            Choice(tab == "list", stringResource(R.string.nav_my_list), key = "mylist:list") { tab = "list"; entry.memo["tab"] = "list" }
            Choice(tab == "history", stringResource(R.string.history_title), key = "mylist:history") { tab = "history"; entry.memo["tab"] = "history" }
        }
        Box(Modifier.fillMaxSize()) { if (tab == "history") HistoryGrid() else MyListGrid() }
    }
}

/** Watched to the end, the latest first; a film seen twice shows twice. OK opens its page, a series' for an episode. */
@Composable
private fun HistoryGrid() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val context = LocalContext.current
    val locale = context.resources.configuration.locales[0]
    val loaded by rememberLoad("history", TITLES_REFRESH_MS) { session.api!!.history().items }
    when (val l = loaded) {
        Load.Loading -> Unit
        is Load.Failed -> ErrorPage(l.error)
        is Load.Ready -> if (l.value.isEmpty()) {
            EmptyState(Icons.History, stringResource(R.string.history_empty), null, Modifier.padding(start = Tok.PageStart))
        } else {
        // One card per title and day: an episode started five times that evening is one line of history, not five.
        val rows = remember(l.value) { l.value.distinctBy { it.item.id + "@" + it.watched_at?.let { w -> historyDay(w, locale) } } }
        LazyVerticalGrid(
            GridCells.Fixed(4),
            Modifier.fillMaxSize(),
            contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 24.dp, bottom = 64.dp),
            horizontalArrangement = Arrangement.spacedBy(24.dp),
            verticalArrangement = Arrangement.spacedBy(24.dp),
        ) {
            itemsIndexed(rows, key = { i, e -> "${e.item.id}:${e.watched_at}:$i" }) { i, e ->
                val numbers = listOfNotNull(e.season_number?.let { "S$it" }, e.item.index_number?.takeIf { e.parent_title != null }?.let { "É$it" }).joinToString(" ")
                val when_ = e.watched_at?.let { historyDay(it, locale) }?.let { stringResource(R.string.history_watched, it) }
                StillCard(
                    e.item.backdrop?.url, e.item.id,
                    e.parent_title ?: e.item.title,
                    listOfNotNull(numbers.takeIf { it.isNotBlank() }?.let { if (e.item.untitled) it else "$it · ${e.item.title}" }, when_).joinToString(" · "),
                    key = "history:$i",
                    default = i == 0,
                    width = 400.dp,
                ) { nav.push(Screen.Title(e.parent_id ?: e.item.id)) }
            }
        }
        }
    }
}

/** "7 nov." in the viewer's language, from the server's instant. */
internal fun historyDay(instant: String, locale: java.util.Locale): String? =
    runCatching {
        java.time.Instant.parse(instant).atZone(java.time.ZoneId.systemDefault())
            .format(java.time.format.DateTimeFormatter.ofPattern("d MMM", locale))
    }.getOrNull()

@Composable
private fun MyListGrid() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    val grid = remember { entry.keep("grid") { LazyGridState() } }
    val loaded by rememberLoad("my-list") { session.api!!.myList().items }
    var focused by remember { mutableStateOf<Item?>(null) }
    when (val l = loaded) {
        Load.Loading -> Box(Modifier.fillMaxSize().background(Tok.Bg))
        is Load.Failed -> ErrorPage(l.error)
        is Load.Ready -> if (l.value.isEmpty()) {
            EmptyState(Icons.Bookmark, stringResource(R.string.list_empty_title), stringResource(R.string.list_empty_text), Modifier.padding(start = Tok.PageStart))
        } else Column(Modifier.fillMaxSize().background(Tok.Bg)) {
            FocusBanner(focused ?: l.value.first())
            LazyVerticalGrid(
                GridCells.Fixed(6),
                Modifier.fillMaxSize(),
                state = grid,
                contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 24.dp, bottom = 64.dp),
                horizontalArrangement = Arrangement.spacedBy(28.dp),
                verticalArrangement = Arrangement.spacedBy(24.dp),
            ) {
                itemsIndexed(l.value, key = { _, it -> it.id }) { i, item ->
                    PosterCard(item, "item:${item.id}", default = i == 0, onFocus = { focused = item }) { nav.push(Screen.Title(item.id)) }
                }
            }
        }
    }
}
