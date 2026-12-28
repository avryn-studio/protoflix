package dev.protoflix.mobile.books

import androidx.compose.animation.animateContentSize
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Book
import dev.protoflix.core.api.BookFile
import dev.protoflix.core.api.BookProgress
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.book
import dev.protoflix.core.api.books
import dev.protoflix.core.api.clearBookProgress
import dev.protoflix.core.api.saveBookProgress
import dev.protoflix.core.books.KeptBook
import dev.protoflix.mobile.res.*
import dev.protoflix.mobile.screens.Shelf
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Confirm
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.errorMessage
import dev.protoflix.mobile.ui.rememberLoad
import dev.protoflix.mobile.ui.rememberTone
import dev.protoflix.mobile.ui.rise
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

/** A book's page: its cover in its own light, where one stands, and what it is about. */
@Composable
fun BookScreen(id: String) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val api = session.api ?: return
    val notice = remember { Notice() }
    val scope = rememberCoroutineScope()
    var changed by remember { mutableStateOf(0) }
    // Read again as the page comes back: the reader moved it.
    val load = rememberLoad("book:$id") { api.book(id) }
    LaunchedEffect(changed) { if (changed > 0) load.retry() }
    val kept = keptBooks().firstOrNull { it.key.book == id }
    var asking by remember { mutableStateOf(false) }

    val failed = (load.state as? Load.Failed)?.error
    val book = (load.state as? Load.Ready)?.value ?: kept?.book?.takeIf { failed is Unreachable }
    Box(Modifier.fillMaxSize()) {
        when {
            book != null -> Page(book, kept, offline = failed is Unreachable, onKeep = {
                when (kept?.state) {
                    null, KeptBook.FAILED -> {
                        val file = book.toRead
                        val key = session.books.key(id)
                        if (file != null && key != null) {
                            session.books.shelf.want(key, book, file)
                            session.books.sync()
                        }
                    }
                    else -> asking = true
                }
            }, onMark = { done ->
                scope.launch {
                    val p = book.progress
                    val told = runCatching {
                        if (done) api.saveBookProgress(id, BookProgress(p?.file_id ?: book.toRead?.id, p?.place ?: 0, p?.offset ?: 0, 1.0, true), p?.updated_at.orEmpty()) else api.clearBookProgress(id)
                    }
                    notice.show(told.exceptionOrNull()?.let { errorMessage(it) } ?: getString(if (done) Res.string.book_marked else Res.string.book_unmarked))
                    changed++
                }
            })
            failed != null -> Failure(failed, load.retry, Modifier.align(Alignment.Center))
            else -> CenteredSpinner()
        }
        IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() }, Modifier.windowInsetsPadding(WindowInsets.statusBars).padding(Tok.Sp1), Color.Black.copy(alpha = 0.28f))
        notice.Host(Modifier.align(Alignment.BottomCenter))
        if (asking) Confirm(
            stringResource(Res.string.book_unkeep_title), stringResource(Res.string.book_unkeep_text), stringResource(Res.string.book_unkeep),
            onConfirm = { session.books.key(id)?.let(session.books.shelf::remove) }, onDismiss = { asking = false },
        )
    }
}

@Composable
private fun Page(book: Book, kept: KeptBook?, offline: Boolean, onKeep: () -> Unit, onMark: (Boolean) -> Unit) {
    val nav = LocalNav.current
    val session = LocalSession.current
    val scroll = rememberScrollState()
    val tone by rememberTone(artUrl(session.server.orEmpty(), book.cover_url, ArtWidth.Small), book.id)
    val p = book.progress
    val file = book.toRead
    Column(
        Modifier.fillMaxSize().verticalScroll(scroll).drawBehind {
            val reach = 560.dp.toPx()
            drawRect(Brush.verticalGradient(listOf(tone, tone.copy(alpha = 0.45f), Color.Transparent), 0f, reach), size = size.copy(height = reach))
            drawRect(Brush.radialGradient(listOf(Color.White.copy(alpha = 0.14f), Color.Transparent), center = center.copy(y = 200.dp.toPx()), radius = 260.dp.toPx()), size = size.copy(height = reach))
        }.windowInsetsPadding(WindowInsets.statusBars).padding(bottom = 96.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Spacer(Modifier.height(Tok.Sp10))
        Box(Modifier.rise().graphicsLayer {
            // The page goes up faster than the book.
            translationY = scroll.value * 0.28f
            alpha = 1f - (scroll.value / 900f).coerceIn(0f, 0.7f)
        }) { Cover(book, Modifier.width(204.dp), ArtWidth.Medium, 28.dp) }
        Spacer(Modifier.height(Tok.Sp6))
        Column(Modifier.widthIn(max = 640.dp).fillMaxWidth().padding(horizontal = Tok.Gutter).rise(1), horizontalAlignment = Alignment.CenterHorizontally) {
            T(book.title, Type.Display, align = TextAlign.Center)
            Spacer(Modifier.height(Tok.Sp2))
            T(authorsOf(book), Type.Large, Color.White.copy(alpha = 0.86f), align = TextAlign.Center)
            val series = book.series?.let { s -> s.index?.let { "${s.name}, " + stringResource(Res.string.book_volume, numberText(it)) } ?: s.name }
            val facts = listOfNotNull(series, book.year?.toString(), book.publisher.ifBlank { null })
            if (facts.isNotEmpty()) T(facts.joinToString(" · "), Type.Small, Tok.TextMuted, align = TextAlign.Center)
            Spacer(Modifier.height(Tok.Sp5))
            when {
                file == null -> T(stringResource(if (book.files.any { it.state == "protected" }) Res.string.book_locked else Res.string.book_unreadable), Type.Body, Tok.TextSecondary, align = TextAlign.Center)
                else -> {
                    val begun = p != null && !p.finished && p.percent > 0
                    if (begun && p != null) {
                        ProgressLine(p.percent.toFloat(), Modifier.width(220.dp))
                        Spacer(Modifier.height(Tok.Sp2))
                        T(stringResource(Res.string.book_percent, percentText(p.percent)), Type.Small, Tok.TextSecondary)
                        Spacer(Modifier.height(Tok.Sp4))
                    }
                    Button(
                        stringResource(if (begun) Res.string.book_resume else if (p?.finished == true) Res.string.book_again else Res.string.book_read),
                        { nav.open(Route.BookReader(book.id)) }, Modifier.fillMaxWidth(), ButtonKind.Contrast, Icons.BookOpen,
                    )
                    Spacer(Modifier.height(Tok.Sp2))
                    if (kept != null || !offline) Keep(kept, onKeep)
                    if (!offline) {
                        if (begun) Quiet(stringResource(Res.string.book_restart)) { nav.open(Route.BookReader(book.id, fresh = true)) }
                        for (f in book.readable) if (f.id != file.id && f.format != file.format) {
                            Quiet(stringResource(if (f.format == BookFile.PDF) Res.string.book_other_pdf else Res.string.book_other_epub)) { nav.open(Route.BookReader(book.id, f.id)) }
                        }
                        Quiet(stringResource(if (p?.finished == true) Res.string.book_mark_unread else Res.string.book_mark_read)) { onMark(p?.finished != true) }
                    }
                }
            }
        }
        if (book.synopsis.isNotBlank()) About(book.synopsis)
        if (!offline) Series(book)
    }
}

internal fun numberText(n: Double): String = if (n == n.toLong().toDouble()) n.toLong().toString() else n.toString()

@Composable
private fun Quiet(label: String, onClick: () -> Unit) = Button(label, onClick, Modifier.fillMaxWidth(), ButtonKind.Ghost)

@Composable
private fun Keep(k: KeptBook?, onClick: () -> Unit) = when (k?.state) {
    null -> Button(stringResource(Res.string.book_keep), onClick, Modifier.fillMaxWidth(), icon = Icons.Download)
    KeptBook.KEPT -> Button(stringResource(Res.string.book_kept), onClick, Modifier.fillMaxWidth(), icon = Icons.Check)
    KeptBook.FAILED -> Button(stringResource(Res.string.book_keep_failed), onClick, Modifier.fillMaxWidth(), icon = Icons.RotateCw)
    // A touch takes it off, on its way too.
    else -> Button(stringResource(Res.string.book_keeping, percentText(k.done.toDouble())), onClick, Modifier.fillMaxWidth(), icon = Icons.Download)
}

@Composable
private fun About(text: String) {
    var whole by rememberSaveable { mutableStateOf(false) }
    val long = text.length > 320
    Column(
        Modifier.widthIn(max = 640.dp).fillMaxWidth().padding(horizontal = Tok.Gutter).padding(top = Tok.Sp8).animateContentSize()
            .clickable(remember { MutableInteractionSource() }, null, enabled = long, role = Role.Button) { whole = !whole },
    ) {
        T(stringResource(Res.string.book_about), Type.Section)
        Spacer(Modifier.height(Tok.Sp2))
        T(text, Type.Body, Tok.TextSecondary, maxLines = if (whole || !long) Int.MAX_VALUE else 6)
        if (long) T(stringResource(if (whole) Res.string.book_less else Res.string.book_more), Type.Label, Tok.Text, Modifier.padding(top = Tok.Sp2))
    }
}

/** The other books of the series, in their order. */
@Composable
private fun Series(book: Book) {
    val s = book.series ?: return
    val api = LocalSession.current.api ?: return
    val load = rememberLoad("series:${s.key}") { api.books("series", series = s.key, limit = 200).items }
    val others = (load.state as? Load.Ready)?.value.orEmpty().filter { it.id != book.id }
    if (others.isEmpty()) return
    Shelf(stringResource(Res.string.book_series, s.name)) {
        LazyRow(contentPadding = PaddingValues(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
            items(others, key = { it.id }) { b -> BookCard(b, Modifier.width(112.dp), line = b.series?.index?.let { stringResource(Res.string.book_volume, numberText(it)) }) }
        }
    }
}
