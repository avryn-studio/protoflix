package dev.protoflix.tv.ui.books

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridState
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Art
import dev.protoflix.core.api.Book
import dev.protoflix.core.api.BookFile
import dev.protoflix.core.api.BookProgress
import dev.protoflix.core.api.book
import dev.protoflix.core.api.books
import dev.protoflix.core.api.booksReading
import dev.protoflix.core.api.clearBookProgress
import dev.protoflix.core.api.saveBookProgress
import dev.protoflix.core.books.percentShown
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.LocalEntry
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.Reload
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.TITLES_REFRESH_MS
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Choice
import dev.protoflix.tv.ui.design.EmptyState
import dev.protoflix.tv.ui.design.LocalFocusMemory
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.MetaLine
import dev.protoflix.tv.ui.design.ProgressFoot
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.fadeEdges
import dev.protoflix.tv.ui.design.liftFocus
import dev.protoflix.tv.ui.design.lucide
import dev.protoflix.tv.ui.design.rememberTitleColor
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.rememberLoad
import dev.protoflix.tv.ui.screens.ErrorPage
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

internal object BookIcons {
    val Library by lazy { lucide("m16 6 4 14M12 6v14M8 8v12M4 4v16") }
    val BookOpen by lazy { lucide("M12 7v14M3 18a1 1 0 0 1-1-1V4a1 1 0 0 1 1-1h5a4 4 0 0 1 4 4 4 4 0 0 1 4-4h5a1 1 0 0 1 1 1v13a1 1 0 0 1-1 1h-6a3 3 0 0 0-3 3 3 3 0 0 0-3-3z") }
    val Contents by lazy { lucide("M3 6h.01M3 12h.01M3 18h.01M8 6h13M8 12h13M8 18h13") }
    val Letters by lazy { lucide("M4 7V4h16v3M9 20h6M12 4v16") }
}

/** « 43 % », as the account's language writes it. */
@Composable
internal fun percentText(p: Double): String = percentShown(p).let { if (LocalConfiguration.current.locales[0].language == "fr") "$it\u00A0%" else "$it%" }

@Composable
internal fun authorsOf(b: Book): String =
    if (b.authors.isEmpty()) stringResource(R.string.book_unknown_author) else b.authors.take(3).joinToString(", ") { it.name } + if (b.authors.size > 3) "…" else ""

private val BookShape = RoundedCornerShape(topStart = 4.dp, bottomStart = 4.dp, topEnd = 12.dp, bottomEnd = 12.dp)

/** A book's cover with its spine, or a drawn one with its title. */
@Composable
internal fun Cover(b: Book, modifier: Modifier = Modifier, width: Int = ArtWidth.Small, depth: Dp = 0.dp) {
    Box(modifier.aspectRatio(2f / 3f).shadow(depth, BookShape).clip(BookShape)) {
        Artwork(b.cover_url, b.id, width, Modifier.fillMaxSize())
        if (b.cover_url == null) Column(Modifier.fillMaxSize().padding(start = 28.dp, end = 18.dp, top = 28.dp, bottom = 20.dp)) {
            T(b.title, Type.Title, modifier = Modifier.weight(1f), maxLines = 5)
            T(authorsOf(b), Type.Small, Color.White.copy(alpha = 0.8f), maxLines = 2)
        }
        Box(
            Modifier.fillMaxHeight().width(20.dp).background(
                Brush.horizontalGradient(0f to Color.Black.copy(alpha = 0.28f), 0.35f to Color.White.copy(alpha = 0.16f), 0.6f to Color.Black.copy(alpha = 0.16f), 1f to Color.Transparent),
            ),
        )
    }
}

@Composable
internal fun BookCard(b: Book, key: String, default: Boolean = false, modifier: Modifier = Modifier, line: String? = null, onFocus: () -> Unit = {}, onClick: () -> Unit) {
    Column(modifier.liftFocus(), verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Box(Modifier.tvPress(key, default, radius = 14.dp, onFocus = onFocus, onClick = onClick)) {
            Cover(b, Modifier.fillMaxWidth())
            val p = b.progress
            if (p?.finished == true) Box(Modifier.align(Alignment.TopEnd).padding(12.dp).size(40.dp).background(Color.Black.copy(alpha = 0.7f), Tok.RPill), contentAlignment = Alignment.Center) { Icon(Icons.Check, 24.dp) }
            else if (p != null && p.percent > 0) ProgressFoot(p.percent.toFloat().coerceAtLeast(0.02f), Modifier.align(Alignment.BottomStart).clip(BookShape))
        }
        T(line ?: b.title, Type.Small, Tok.TextSecondary, maxLines = 1)
    }
}

private class Shelves(val grid: LazyGridState = LazyGridState()) {
    var state by mutableStateOf("")
    var sort by mutableStateOf("added")
    val items = mutableStateListOf<Book>()
    var cursor: String? = null
    var total by mutableStateOf<Int?>(null)
    var error by mutableStateOf<Throwable?>(null)
    var loadedFor: String? = null
    var loading = false
    var focused by mutableStateOf<Book?>(null)
}

private const val PAGE = 42

/** The books: the one in focus lends its colour to the top of the page and says what it is. */
@Composable
fun BooksScreen() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    val place = remember { entry.keep("books") { Shelves() } }
    val api = session.api!!
    val filter = "${place.state}|${place.sort}|${Reload.gen}"

    suspend fun more() {
        if (place.loading) return
        place.loading = true
        try {
            val page = api.books(place.sort, place.state, cursor = place.cursor, limit = PAGE)
            val have = place.items.mapTo(HashSet()) { it.id }
            place.items.addAll(page.items.filterNot { it.id in have })
            place.cursor = page.next_cursor
            place.total = page.total
            place.error = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (e is ApiError && e.status == 401) session.signedOut() else place.error = e
        } finally {
            place.loading = false
        }
    }
    LaunchedEffect(filter) {
        if (place.loadedFor != filter) {
            place.items.clear(); place.cursor = null; place.total = null
            more()
            place.loadedFor = filter
            place.grid.scrollToItem(0)
        } else {
            // Back from a book: what was read shows on its card.
            runCatching { api.books(place.sort, place.state, limit = PAGE).items }.getOrNull()?.associateBy { it.id }?.let { fresh ->
                for (i in place.items.indices) fresh[place.items[i].id]?.let { if (it != place.items[i]) place.items[i] = it }
            }
        }
    }
    LaunchedEffect(place.grid) {
        snapshotFlow { place.grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0 }.collect { last -> if (place.cursor != null && last >= place.items.size - 10) more() }
    }
    val readingLoad by rememberLoad("books:reading", TITLES_REFRESH_MS) { api.booksReading() }
    val reading = (readingLoad as? Load.Ready)?.value.orEmpty()
    // A book just finished leaves its row, and the focus would fall into the menu: the next one takes it.
    val memory = LocalFocusMemory.current
    LaunchedEffect(readingLoad) {
        val was = memory.key ?: return@LaunchedEffect
        if (readingLoad !is Load.Ready || !was.startsWith("reading:") || reading.any { was == "reading:${it.id}" }) return@LaunchedEffect
        val next = reading.firstOrNull()?.let { "reading:${it.id}" } ?: "state:"
        repeat(30) {
            withFrameNanos { }
            if (runCatching { memory.requesters[next]?.requestFocus(FocusDirection.Enter) }.getOrNull() == true) return@LaunchedEffect
        }
    }

    Column(Modifier.fillMaxSize().background(Tok.Bg)) {
        Banner(place.focused ?: reading.firstOrNull() ?: place.items.firstOrNull())
        val error = place.error
        when {
            error != null && place.items.isEmpty() -> ErrorPage(error)
            place.total == 0 && place.state.isEmpty() -> EmptyState(BookIcons.Library, stringResource(R.string.books_empty), null, Modifier.padding(start = Tok.PageStart))
            // Known first: the book being read takes the focus, not the filters that would push it off the top.
            readingLoad is Load.Loading -> Unit
            else -> LazyVerticalGrid(
                GridCells.Fixed(7), Modifier.fillMaxSize().fadeEdges(top = 40.dp, showTop = { place.grid.canScrollBackward }), state = place.grid,
                contentPadding = PaddingValues(start = Tok.PageStart, end = 64.dp, top = 16.dp, bottom = 64.dp),
                horizontalArrangement = Arrangement.spacedBy(28.dp), verticalArrangement = Arrangement.spacedBy(24.dp),
            ) {
                if (reading.isNotEmpty()) item(key = "reading", span = { GridItemSpan(maxLineSpan) }) {
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        T(stringResource(R.string.books_reading), Type.H2)
                        LazyRow(contentPadding = PaddingValues(horizontal = Tok.RingRoom, vertical = Tok.RingRoom), horizontalArrangement = Arrangement.spacedBy(28.dp)) {
                            itemsIndexed(reading, key = { _, b -> b.id }) { i, b ->
                                BookCard(b, "reading:${b.id}", default = i == 0, Modifier.width(210.dp), line = b.progress?.let { stringResource(R.string.book_percent, percentText(it.percent)) }, onFocus = { place.focused = b }) { nav.push(Screen.Book(b.id)) }
                            }
                        }
                    }
                }
                item(key = "tools", span = { GridItemSpan(maxLineSpan) }) {
                    Row(Modifier.padding(vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.CenterVertically) {
                        for ((v, label) in listOf("" to R.string.books_state_all, "reading" to R.string.books_state_reading, "unread" to R.string.books_state_unread, "finished" to R.string.books_state_finished)) {
                            Choice(place.state == v, stringResource(label), key = "state:$v", default = reading.isEmpty() && v.isEmpty()) { place.state = v }
                        }
                        Spacer(Modifier.width(24.dp))
                        for ((v, label) in listOf("added" to R.string.books_sort_added, "title" to R.string.books_sort_title, "author" to R.string.books_sort_author)) {
                            Choice(place.sort == v, stringResource(label), key = "sort:$v") { place.sort = v }
                        }
                        place.total?.let { T(pluralStringResource(R.plurals.books_count, it, it), Type.Small, Tok.TextMuted, Modifier.padding(start = 12.dp), maxLines = 1) }
                    }
                }
                if (place.total == 0) item(key = "none", span = { GridItemSpan(maxLineSpan) }) { T(stringResource(R.string.books_none), Type.Body, Tok.TextMuted) }
                itemsIndexed(place.items, key = { _, b -> b.id }) { _, b -> BookCard(b, "book:${b.id}", modifier = Modifier.animateItem(), onFocus = { place.focused = b }) { nav.push(Screen.Book(b.id)) } }
            }
        }
    }
}

@Composable
private fun Banner(b: Book?) {
    var settled by remember { mutableStateOf(b) }
    LaunchedEffect(b?.id) { delay(160); settled = b }
    val tone by androidx.compose.animation.animateColorAsState(rememberTitleColor(settled?.id, settled?.cover_url?.let { Art("poster", it) }), androidx.compose.animation.core.tween(Tok.DurEnter), label = "tone")
    Box(
        Modifier.fillMaxWidth().height(230.dp).drawBehind {
            drawRect(Brush.horizontalGradient(listOf(tone, tone.copy(alpha = 0.35f))))
            drawRect(Brush.verticalGradient(0.2f to Color.Transparent, 1f to Tok.Bg))
        },
    ) {
        Column(Modifier.align(Alignment.BottomStart).padding(start = Tok.PageStart, bottom = 14.dp).widthIn(max = 1300.dp), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            if (b == null) T(stringResource(R.string.books_title), Type.H1)
            else {
                T(b.title, Type.H1, maxLines = 1)
                MetaLine(listOfNotNull(authorsOf(b), b.series?.name, b.year?.toString(), b.progress?.takeIf { !it.finished && it.percent > 0 }?.let { stringResource(R.string.book_percent, percentText(it.percent)) }))
            }
        }
    }
}

/** A book's page. */
@Composable
fun BookScreen(id: String) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val api = session.api!!
    val scope = rememberCoroutineScope()
    // Read again at each return: the reader moved it.
    val load by rememberLoad("book:$id", TITLES_REFRESH_MS) { api.book(id) }
    var told by remember { mutableStateOf<Pair<Book, BookProgress?>?>(null) }
    when (val l = load) {
        Load.Loading -> Box(Modifier.fillMaxSize().background(Tok.Bg))
        is Load.Failed -> ErrorPage(l.error)
        is Load.Ready -> {
            val b = told?.takeIf { it.first === l.value }?.let { l.value.copy(progress = it.second) } ?: l.value
            Page(b) { done ->
                scope.launch {
                    val p = b.progress
                    runCatching {
                        if (done) api.saveBookProgress(id, BookProgress(p?.file_id ?: b.toRead?.id, p?.place ?: 0, p?.offset ?: 0, 1.0, true), p?.updated_at.orEmpty()) else { api.clearBookProgress(id); null }
                    }.onSuccess { told = l.value to it }
                }
            }
        }
    }
}

@Composable
private fun Page(b: Book, onMark: (Boolean) -> Unit) {
    val nav = LocalNav.current
    val tone = rememberTitleColor(b.id, b.cover_url?.let { Art("poster", it) })
    val p = b.progress
    val file = b.toRead
    Row(
        Modifier.fillMaxSize().background(Tok.Bg).drawBehind {
            drawRect(Brush.horizontalGradient(listOf(tone, tone.copy(alpha = 0.3f))))
            drawRect(Brush.radialGradient(listOf(Color.White.copy(alpha = 0.12f), Color.Transparent), Offset(size.width * 0.2f, size.height * 0.4f), size.width * 0.34f))
            drawRect(Brush.verticalGradient(0.3f to Color.Transparent, 1f to Tok.Bg))
        }.padding(start = Tok.PageStart, end = Tok.SafeX, top = 90.dp),
        horizontalArrangement = Arrangement.spacedBy(80.dp),
    ) {
        Cover(b, Modifier.width(420.dp), ArtWidth.Medium, 40.dp)
        Column(Modifier.weight(1f)) {
            T(b.title, Type.H1.copy(fontSize = androidx.compose.ui.unit.TextUnit(58f, androidx.compose.ui.unit.TextUnitType.Sp), lineHeight = androidx.compose.ui.unit.TextUnit(64f, androidx.compose.ui.unit.TextUnitType.Sp)), maxLines = 3)
            Spacer(Modifier.height(10.dp))
            T(authorsOf(b), Type.H2, Tok.TextSecondary, maxLines = 2)
            Spacer(Modifier.height(10.dp))
            val series = b.series?.let { s -> s.index?.let { "${s.name}, " + stringResource(R.string.book_volume, number(it)) } ?: s.name }
            MetaLine(listOfNotNull(series, b.year?.toString(), b.publisher))
            Spacer(Modifier.height(28.dp))
            if (file == null) T(stringResource(if (b.files.any { it.state == "protected" }) R.string.book_locked else R.string.book_unreadable), Type.Body, Tok.TextSecondary)
            else {
                val begun = p != null && !p.finished && p.percent > 0
                if (begun && p != null) {
                    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                        Box(Modifier.width(360.dp).clip(Tok.RPill)) { ProgressFoot(p.percent.toFloat()) }
                        T(stringResource(R.string.book_percent, percentText(p.percent)), Type.Label, Tok.TextSecondary)
                    }
                    Spacer(Modifier.height(24.dp))
                }
                Row(horizontalArrangement = Arrangement.spacedBy(18.dp)) {
                    Button(stringResource(if (begun) R.string.book_resume else if (p?.finished == true) R.string.book_again else R.string.book_read), icon = BookIcons.BookOpen, kind = ButtonKind.Contrast, key = "read", default = true) { nav.push(Screen.BookReader(b.id)) }
                    if (begun) Button(stringResource(R.string.book_restart), icon = Icons.RotateCcw, key = "restart") { nav.push(Screen.BookReader(b.id, fresh = true)) }
                    for (f in b.readable) if (f.id != file.id && f.format != file.format) Button(stringResource(if (f.format == BookFile.PDF) R.string.book_other_pdf else R.string.book_other_epub), key = "other:${f.id}") { nav.push(Screen.BookReader(b.id, f.id)) }
                    Button(stringResource(if (p?.finished == true) R.string.book_mark_unread else R.string.book_mark_read), icon = Icons.Check, key = "mark") { onMark(p?.finished != true) }
                }
            }
            Spacer(Modifier.height(32.dp))
            T(b.synopsis, Type.Body, Tok.TextSecondary, maxLines = if (b.series != null) 5 else 11)
            Spacer(Modifier.height(24.dp))
            Series(b)
        }
    }
}

private fun number(n: Double) = if (n == n.toLong().toDouble()) n.toLong().toString() else n.toString()

@Composable
private fun Series(b: Book) {
    val s = b.series ?: return
    val nav = LocalNav.current
    val api = LocalSession.current.api!!
    val load by rememberLoad("series:${s.key}") { api.books("series", series = s.key, limit = 200).items }
    val others = (load as? Load.Ready)?.value.orEmpty().filter { it.id != b.id }
    if (others.isEmpty()) return
    T(stringResource(R.string.book_series, s.name), Type.Title, maxLines = 1)
    LazyRow(contentPadding = PaddingValues(Tok.RingRoom), horizontalArrangement = Arrangement.spacedBy(22.dp)) {
        itemsIndexed(others, key = { _, o -> o.id }) { _, o -> BookCard(o, "series:${o.id}", modifier = Modifier.width(150.dp), line = o.series?.index?.let { stringResource(R.string.book_volume, number(it)) }) { nav.push(Screen.Book(o.id)) } }
    }
}
