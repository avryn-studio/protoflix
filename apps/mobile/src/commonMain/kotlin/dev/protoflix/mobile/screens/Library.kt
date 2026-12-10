package dev.protoflix.mobile.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Item
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.library_count
import dev.protoflix.mobile.res.library_empty
import dev.protoflix.mobile.res.tab_movies
import dev.protoflix.mobile.res.tab_series
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.filter
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import dev.protoflix.mobile.ui.rise
import androidx.compose.foundation.lazy.grid.itemsIndexed

/** Every film, or every series (of one [genre], from the search), newest first, read a page at a time as the grid nears its end. */
@Composable
fun LibraryScreen(kind: String, genre: String? = null) {
    val api = LocalSession.current.api ?: return
    val items = remember(kind, genre) { mutableStateListOf<Item>() }
    var cursor by remember(kind, genre) { mutableStateOf<String?>(null) }
    var total by remember(kind, genre) { mutableStateOf<Int?>(null) }
    var done by remember(kind, genre) { mutableStateOf(false) }
    var failure by remember(kind, genre) { mutableStateOf<Throwable?>(null) }
    var asked by remember(kind, genre) { mutableStateOf(0) }
    val grid = rememberLazyGridState()

    LaunchedEffect(kind, asked) {
        if (done) return@LaunchedEffect
        try {
            val page = api.items(kind = kind, genre = genre, sort = "added_desc", cursor = cursor, limit = 60)
            items.addAll(page.items.filter { new -> items.none { it.id == new.id } })
            cursor = page.next_cursor
            total = page.total ?: total
            done = page.next_cursor == null
            failure = null
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failure = e
        }
    }
    val nearEnd by remember { derivedStateOf { grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index?.let { it >= items.size - 18 } ?: false } }
    LaunchedEffect(grid) {
        // Asked again whenever the list grew and its end is still in sight: a short page must not stop the paging.
        snapshotFlow { if (nearEnd) items.size else -1 }.distinctUntilChanged().filter { it >= 0 }.collect {
            if (!done && failure == null && items.isNotEmpty()) asked++
        }
    }

    // Each kind of content has its colour (DESIGN.md): it washes the top of its library, and falls to the ground.
    val hue = if (kind == "movie") Tok.HueMovies else Tok.HueSeries
    Column(
        Modifier
            .fillMaxSize()
            .drawBehind {
                val reach = 320.dp.toPx()
                drawRect(Brush.verticalGradient(listOf(hue.copy(alpha = 0.26f), Color.Transparent), 0f, reach), size = size.copy(height = reach))
            }
            .windowInsetsPadding(WindowInsets.statusBars),
    ) {
        Column(Modifier.padding(start = Tok.Gutter + 2.dp, end = Tok.Gutter, top = Tok.Sp6, bottom = Tok.Sp4)) {
            val shelf = stringResource(if (kind == "movie") Res.string.tab_movies else Res.string.tab_series)
            T(genre ?: shelf, Type.Hero)
            if (genre != null) T(shelf, Type.Label, Tok.TextMuted)
            total?.let { T(pluralStringResource(Res.plurals.library_count, it, it), Type.Body, Tok.TextMuted) }
        }
        val f = failure
        val gone = deletedTitles()
        when {
            items.isEmpty() && f != null -> Failure(f, { failure = null; asked++ })
            items.isEmpty() && !done -> CenteredSpinner()
            items.isEmpty() -> T(stringResource(Res.string.library_empty), Type.Body, Tok.TextMuted, Modifier.padding(Tok.Gutter))
            else -> LazyVerticalGrid(
                GridCells.Adaptive(104.dp),
                Modifier.fillMaxSize(),
                grid,
                contentPadding = PaddingValues(start = Tok.Gutter, end = Tok.Gutter, bottom = Tok.Sp8),
                horizontalArrangement = Arrangement.spacedBy(Tok.Sp3),
                verticalArrangement = Arrangement.spacedBy(Tok.Sp5),
            ) {
                itemsIndexed(items.without(gone), key = { _, it -> it.id }) { i, it -> PosterCard(it, Modifier.rise(i % 12), subtitle = it.year?.toString()) }
                if (!done || f != null) item(span = { GridItemSpan(maxLineSpan) }, key = "more") {
                    Box(Modifier.fillMaxWidth().padding(Tok.Sp4), contentAlignment = Alignment.Center) {
                        if (f != null) Failure(f, { failure = null; asked++ }) else Spinner()
                    }
                }
            }
        }
    }
}
