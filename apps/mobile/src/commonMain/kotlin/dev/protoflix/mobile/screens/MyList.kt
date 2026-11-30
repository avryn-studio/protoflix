package dev.protoflix.mobile.screens

import androidx.compose.animation.animateColorAsState
import androidx.compose.foundation.background
import androidx.compose.foundation.border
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
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Item
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.cancel
import dev.protoflix.mobile.res.home_list
import dev.protoflix.mobile.res.mylist_all
import dev.protoflix.mobile.res.mylist_by_title
import dev.protoflix.mobile.res.mylist_count
import dev.protoflix.mobile.res.mylist_empty
import dev.protoflix.mobile.res.mylist_empty_filtered
import dev.protoflix.mobile.res.mylist_empty_text
import dev.protoflix.mobile.res.mylist_films
import dev.protoflix.mobile.res.mylist_recent
import dev.protoflix.mobile.res.mylist_remove
import dev.protoflix.mobile.res.mylist_removed
import dev.protoflix.mobile.res.mylist_series
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.errorMessage
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.rise
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource

/*
 * The account's list, as the web's /ma-liste: the same on every device, the latest added first or by title, films or
 * series only. A title taken out can be put back from the line that says so.
 */

private enum class Kind { All, Movie, Series }

private fun Kind.has(item: Item) = when (this) {
    Kind.All -> true
    Kind.Movie -> item.kind == "movie"
    Kind.Series -> item.kind == "series"
}

@Composable
fun MyListScreen() {
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val notice = remember { Notice() }
    var rows by remember(session.account?.id) { mutableStateOf<List<Item>?>(null) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    var attempt by remember { mutableStateOf(0) }
    var kind by remember { mutableStateOf(Kind.All) }
    var byTitle by remember { mutableStateOf(false) }

    LaunchedEffect(attempt) {
        error = null
        try {
            rows = api.myList().items.filter { it.title.isNotBlank() }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (rows == null) error = e
        }
    }

    // Out at once, back in its place if the server refuses; the line offers to put it back.
    fun remove(item: Item) {
        val before = rows ?: return
        val at = before.indexOfFirst { it.id == item.id }
        rows = before - item
        scope.launch {
            val ok = runCatching { api.removeFromList(item.id) }
            if (ok.isFailure) {
                rows = rows.orEmpty().toMutableList().apply { add(at.coerceIn(0, size), item) }
                notice.show(errorMessage(ok.exceptionOrNull()!!))
                return@launch
            }
            notice.show(getString(Res.string.mylist_removed, item.title), getString(Res.string.cancel)) {
                rows = rows.orEmpty().filter { it.id != item.id }.toMutableList().apply { add(at.coerceIn(0, size), item) }
                scope.launch { runCatching { api.addToList(item.id) }.onFailure { e -> rows = rows.orEmpty() - item; notice.show(errorMessage(e)) } }
            }
        }
    }

    Box(Modifier.fillMaxSize()) {
        val all = rows
        LazyVerticalGrid(
            GridCells.Adaptive(104.dp),
            Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars),
            contentPadding = PaddingValues(start = Tok.Gutter, end = Tok.Gutter, bottom = Tok.Sp10 + Tok.Sp10),
            horizontalArrangement = Arrangement.spacedBy(Tok.Sp3),
            verticalArrangement = Arrangement.spacedBy(Tok.Sp5),
        ) {
            item(key = "head", span = { GridItemSpan(maxLineSpan) }) {
                Column(Modifier.fillMaxWidth().padding(top = 56.dp, bottom = Tok.Sp2)) {
                    T(stringResource(Res.string.home_list), Type.Display)
                    if (all != null) Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                        T(pluralStringResource(Res.plurals.mylist_count, all.size, all.size), Type.Body, Tok.TextMuted, Modifier.weight(1f))
                        // The order, beside the count: the chips keep the width for the kinds.
                        if (all.size > 1) Sort(stringResource(if (byTitle) Res.string.mylist_by_title else Res.string.mylist_recent)) { byTitle = !byTitle }
                    }
                    if (!all.isNullOrEmpty()) {
                        Spacer(Modifier.height(Tok.Sp4))
                        Row(Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                            Kind.entries.forEach { k ->
                                val n = all.count { k.has(it) }
                                val label = stringResource(when (k) { Kind.All -> Res.string.mylist_all; Kind.Movie -> Res.string.mylist_films; Kind.Series -> Res.string.mylist_series })
                                Chip("$label · $n", kind == k) { kind = k }
                            }
                        }
                    }
                }
            }
            when {
                all == null && error != null -> item(key = "failed", span = { GridItemSpan(maxLineSpan) }) { Failure(error!!, { attempt++ }) }
                all == null -> item(key = "wait", span = { GridItemSpan(maxLineSpan) }) { Box(Modifier.fillMaxWidth().height(200.dp)) { CenteredSpinner() } }
                else -> {
                    val shown = all.filter { kind.has(it) }.let { l -> if (byTitle) l.sortedBy { it.title.lowercase() } else l }
                    if (shown.isEmpty()) item(key = "none", span = { GridItemSpan(maxLineSpan) }) { Empty(all.isNotEmpty()) }
                    else itemsIndexed(shown, key = { _, it -> it.id }) { i, it ->
                        Box(Modifier.animateItem().rise(i % 12)) {
                            PosterCard(it, subtitle = it.year?.toString())
                            // Over the poster's corner, a way out of the list; the other corner says whose a shared title is.
                            val remove = stringResource(Res.string.mylist_remove)
                            Box(
                                Modifier.align(Alignment.TopStart).padding(6.dp).size(30.dp).clip(Tok.RPill)
                                    .background(Color.Black.copy(alpha = 0.62f)).press("$remove : ${it.title}") { remove(it) },
                                contentAlignment = Alignment.Center,
                            ) { Icon(Icons.X, size = 16.dp, tint = Color.White) }
                        }
                    }
                }
            }
        }
        IconButton(
            Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() },
            Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(Tok.Sp2), ground = Tok.Bg.copy(alpha = 0.55f),
        )
        notice.Host(Modifier.align(Alignment.BottomCenter))
    }
}

@Composable
private fun Chip(label: String, on: Boolean, onClick: () -> Unit) {
    val ground by animateColorAsState(if (on) Tok.Text else Color.Transparent, label = "chip")
    T(
        label, Type.Label, if (on) Tok.OnContrast else Tok.TextSecondary,
        Modifier.clip(Tok.RPill).background(ground).border(1.dp, if (on) Color.Transparent else Tok.Border, Tok.RPill)
            .press(label, role = Role.Tab, onClick = onClick)
            .padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
        maxLines = 1,
    )
}

/** The order the list is in; a touch turns to the other one. */
@Composable
private fun Sort(label: String, onClick: () -> Unit) {
    Row(
        Modifier.clip(Tok.RSm).press(label, onClick = onClick).padding(horizontal = Tok.Sp2, vertical = Tok.Sp1),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.ArrowUpDown, size = 15.dp, tint = Tok.TextSecondary)
        Spacer(Modifier.width(Tok.Sp1 + 2.dp))
        T(label, Type.Label, Tok.TextSecondary, maxLines = 1)
    }
}

@Composable
private fun Empty(filtered: Boolean) {
    Column(Modifier.fillMaxWidth().padding(vertical = Tok.Sp10), horizontalAlignment = Alignment.CenterHorizontally) {
        Box(Modifier.size(64.dp).clip(Tok.RPill).background(Tok.Surface2), contentAlignment = Alignment.Center) {
            Icon(Icons.Bookmark, size = 26.dp, tint = Tok.TextMuted)
        }
        Spacer(Modifier.height(Tok.Sp4))
        T(stringResource(if (filtered) Res.string.mylist_empty_filtered else Res.string.mylist_empty), Type.Heading, align = TextAlign.Center)
        if (!filtered) T(stringResource(Res.string.mylist_empty_text), Type.Body, Tok.TextMuted, align = TextAlign.Center, modifier = Modifier.padding(top = Tok.Sp2, start = Tok.Sp6, end = Tok.Sp6))
    }
}
