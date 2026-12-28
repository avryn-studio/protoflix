package dev.protoflix.mobile.books

import androidx.compose.animation.core.tween
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.pager.HorizontalPager
import androidx.compose.foundation.pager.PageSize
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Book
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.books
import dev.protoflix.core.api.booksReading
import dev.protoflix.core.books.KeptBook
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.book_percent
import dev.protoflix.mobile.res.book_resume
import dev.protoflix.mobile.res.books_all
import dev.protoflix.mobile.res.books_count
import dev.protoflix.mobile.res.books_empty
import dev.protoflix.mobile.res.books_kept
import dev.protoflix.mobile.res.books_kept_offline
import dev.protoflix.mobile.res.books_none
import dev.protoflix.mobile.res.books_search
import dev.protoflix.mobile.res.books_search_clear
import dev.protoflix.mobile.res.books_sort_added
import dev.protoflix.mobile.res.books_sort_author
import dev.protoflix.mobile.res.books_sort_title
import dev.protoflix.mobile.res.books_state_all
import dev.protoflix.mobile.res.books_state_finished
import dev.protoflix.mobile.res.books_state_reading
import dev.protoflix.mobile.res.books_state_unread
import dev.protoflix.mobile.res.books_title
import dev.protoflix.mobile.screens.Segment
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.rememberTone
import dev.protoflix.mobile.ui.rise
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource
import kotlin.math.absoluteValue

private val States = listOf("" to Res.string.books_state_all, "reading" to Res.string.books_state_reading, "unread" to Res.string.books_state_unread, "finished" to Res.string.books_state_finished)
private val Sorts = listOf("added" to Res.string.books_sort_added, "title" to Res.string.books_sort_title, "author" to Res.string.books_sort_author)

/** The books this account keeps on the device. */
@Composable
internal fun keptBooks(): List<KeptBook> {
    val session = LocalSession.current
    val all by session.books.shelf.items.collectAsState()
    return all.filter { it.key.server == session.server && it.key.account == session.accountId }
}

/** The books: those being read, in the colour of the first one's cover, then the shelves. */
@Composable
fun BooksScreen() {
    val session = LocalSession.current
    val api = session.api ?: return
    var query by rememberSaveable { mutableStateOf("") }
    var asked by rememberSaveable { mutableStateOf("") }
    var state by rememberSaveable { mutableStateOf("") }
    var sort by rememberSaveable { mutableStateOf("added") }
    var reading by remember { mutableStateOf<List<Book>>(emptyList()) }
    var items by remember { mutableStateOf<List<Book>?>(null) }
    var cursor by remember { mutableStateOf<String?>(null) }
    var total by remember { mutableStateOf(0) }
    var failure by remember { mutableStateOf<Throwable?>(null) }
    var attempt by remember { mutableStateOf(0) }
    val grid = rememberLazyGridState()
    val kept = keptBooks()

    LaunchedEffect(query) {
        if (query != asked) delay(300)
        asked = query.trim()
    }
    // Read again each time the page comes back, and when the app does: a book goes on elsewhere.
    LaunchedEffect(session.foreground, attempt) {
        if (session.foreground) try {
            reading = api.booksReading()
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
        }
    }
    LaunchedEffect(asked, state, sort, attempt) {
        try {
            val p = api.books(sort, state, asked)
            items = p.items
            cursor = p.next_cursor
            total = p.total
            failure = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failure = e
        }
    }
    val more = rememberCoroutineScope()
    LaunchedEffect(grid, asked, state, sort) {
        snapshotFlow { ((grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index ?: 0) >= grid.layoutInfo.totalItemsCount - 12) to cursor }.distinctUntilChanged().collect { (near, c) ->
            if (!near || c == null) return@collect
            more.launch {
                runCatching { api.books(sort, state, asked, cursor = c) }.onSuccess { p ->
                    if (cursor != c) return@onSuccess // another list meanwhile
                    items = items.orEmpty() + p.items.filter { new -> items.orEmpty().none { it.id == new.id } }
                    cursor = p.next_cursor
                }
            }
        }
    }

    val f = failure
    val all = items
    Box(Modifier.fillMaxSize()) {
        when {
            all == null && f is Unreachable && kept.isNotEmpty() -> Offline(kept)
            all == null && f != null -> Failure(f, { attempt++ }, Modifier.align(Alignment.Center))
            all == null -> CenteredSpinner()
            else -> LazyVerticalGrid(
                GridCells.Adaptive(104.dp), Modifier.fillMaxSize(), grid, contentPadding = PaddingValues(start = Tok.Gutter, end = Tok.Gutter, bottom = 88.dp),
                horizontalArrangement = Arrangement.spacedBy(Tok.Sp3), verticalArrangement = Arrangement.spacedBy(Tok.Sp5),
            ) {
                item(span = { GridItemSpan(maxLineSpan) }, key = "room") { Bleed { ReadingNow(reading) } }
                item(span = { GridItemSpan(maxLineSpan) }, key = "tools") {
                    Column {
                        T(stringResource(Res.string.books_all), Type.Section)
                        T(pluralStringResource(Res.plurals.books_count, total, total), Type.Small, Tok.TextMuted)
                        Spacer(Modifier.height(Tok.Sp3))
                        Field("", query, { query = it }, placeholder = stringResource(Res.string.books_search), ime = ImeAction.Search, leading = Icons.Search, onClear = { query = "" }, clearLabel = stringResource(Res.string.books_search_clear))
                        Spacer(Modifier.height(Tok.Sp3))
                        Bleed {
                            Row(Modifier.horizontalScroll(rememberScrollState()).padding(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                                for ((v, label) in States) Segment(stringResource(label), state == v) { state = v }
                                Spacer(Modifier.width(Tok.Sp2))
                                for ((v, label) in Sorts) Segment(stringResource(label), sort == v) { sort = v }
                            }
                        }
                    }
                }
                if (all.isEmpty()) item(span = { GridItemSpan(maxLineSpan) }, key = "none") {
                    T(stringResource(if (asked.isEmpty() && state.isEmpty()) Res.string.books_empty else Res.string.books_none), Type.Body, Tok.TextMuted, Modifier.fillMaxWidth().padding(vertical = Tok.Sp8), align = TextAlign.Center)
                }
                itemsIndexed(all, key = { _, b -> b.id }) { i, b -> BookCard(b, Modifier.animateItem(placementSpec = tween(240)).rise(i % 12)) }
                if (cursor != null) item(span = { GridItemSpan(maxLineSpan) }, key = "more") { Box(Modifier.fillMaxWidth().padding(Tok.Sp4), contentAlignment = Alignment.Center) { Spinner() } }
            }
        }
    }
}

/** Out of the grid's margins, to the edges of the screen. */
@Composable
private fun Bleed(content: @Composable () -> Unit) = androidx.compose.ui.layout.Layout(content) { measurables, constraints ->
    val edge = Tok.Gutter.roundToPx()
    val placeable = measurables.single().measure(constraints.copy(minWidth = 0, maxWidth = constraints.maxWidth + 2 * edge))
    layout(constraints.maxWidth, placeable.height) { placeable.place(-edge, 0) }
}

/** The books being read, thumbed through like a pile held in the hand; the room takes the colour of the one in front. */
@Composable
private fun ReadingNow(books: List<Book>) {
    val nav = LocalNav.current
    val base = LocalSession.current.server.orEmpty()
    if (books.isEmpty()) {
        T(stringResource(Res.string.books_title), Type.Hero, modifier = Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(start = Tok.Gutter + 2.dp, top = Tok.Sp6))
        return
    }
    val pager = rememberPagerState { books.size }
    val front = books[pager.currentPage.coerceIn(books.indices)]
    val tone by rememberTone(artUrl(base, front.cover_url, ArtWidth.Small), front.id)
    Column(
        Modifier.fillMaxWidth().drawBehind {
            drawRect(Brush.verticalGradient(0f to tone, 0.6f to tone.copy(alpha = 0.5f), 1f to Tok.Bg))
            drawRect(Brush.radialGradient(listOf(Color.White.copy(alpha = 0.12f), Color.Transparent), center = center.copy(y = 0f), radius = size.width * 0.8f))
        }.windowInsetsPadding(WindowInsets.statusBars).padding(top = Tok.Sp6, bottom = Tok.Sp6),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        T(stringResource(Res.string.books_title), Type.Hero, modifier = Modifier.fillMaxWidth().padding(start = Tok.Gutter + 2.dp))
        Spacer(Modifier.height(Tok.Sp5))
        androidx.compose.foundation.layout.BoxWithConstraints(Modifier.fillMaxWidth()) {
            val width = 172.dp
            HorizontalPager(pager, contentPadding = PaddingValues(horizontal = (maxWidth - width) / 2), pageSize = PageSize.Fixed(width), pageSpacing = 4.dp, key = { books[it].id }) { i ->
                val b = books[i]
                Box(
                    Modifier.padding(vertical = Tok.Sp3).graphicsLayer {
                        // Those beside turn away and step back.
                        val off = ((pager.currentPage - i) + pager.currentPageOffsetFraction).coerceIn(-1.5f, 1.5f)
                        val away = off.absoluteValue.coerceAtMost(1f)
                        rotationY = off * 32f
                        scaleX = 1f - 0.18f * away
                        scaleY = 1f - 0.18f * away
                        alpha = 1f - 0.35f * away
                        cameraDistance = 14f * density
                    }.press(b.title) { nav.open(Route.Book(b.id)) },
                ) { Cover(b, Modifier.fillMaxWidth(), ArtWidth.Small, 22.dp) }
            }
        }
        Spacer(Modifier.height(Tok.Sp3))
        T(front.title, Type.Heading.copy(fontWeight = FontWeight.Bold), modifier = Modifier.padding(horizontal = Tok.Sp8), maxLines = 2, align = TextAlign.Center)
        T(listOfNotNull(authorsOf(front), front.progress?.let { stringResource(Res.string.book_percent, percentText(it.percent)) }).joinToString(" · "), Type.Small, Color.White.copy(alpha = 0.8f), Modifier.padding(horizontal = Tok.Sp8), maxLines = 1)
        Spacer(Modifier.height(Tok.Sp4))
        Button(stringResource(Res.string.book_resume), { nav.open(Route.BookReader(front.id)) }, Modifier.width(220.dp), ButtonKind.Contrast, Icons.BookOpen)
    }
}

/** Without a network: the books of the device are all there is to read. */
@Composable
private fun Offline(kept: List<KeptBook>) {
    LazyVerticalGrid(
        GridCells.Adaptive(104.dp), Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars), contentPadding = PaddingValues(Tok.Gutter),
        horizontalArrangement = Arrangement.spacedBy(Tok.Sp3), verticalArrangement = Arrangement.spacedBy(Tok.Sp5),
    ) {
        item(span = { GridItemSpan(maxLineSpan) }) {
            Column {
                T(stringResource(Res.string.books_kept), Type.Hero)
                Spacer(Modifier.height(Tok.Sp2))
                T(stringResource(Res.string.books_kept_offline), Type.Body, Tok.TextSecondary)
            }
        }
        itemsIndexed(kept.filter { it.state == KeptBook.KEPT }, key = { _, k -> k.key.book + k.file.id }) { i, k -> BookCard(k.book, Modifier.rise(i)) }
    }
}
