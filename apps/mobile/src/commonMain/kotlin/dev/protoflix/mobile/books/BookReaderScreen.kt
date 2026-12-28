package dev.protoflix.mobile.books

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.asPaddingValues
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.pager.rememberPagerState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Book
import dev.protoflix.core.api.BookHit
import dev.protoflix.core.api.BookNote
import dev.protoflix.core.api.BookResource
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.bookSearch
import dev.protoflix.core.api.books
import dev.protoflix.core.books.BookClosed
import dev.protoflix.core.books.BookReading
import dev.protoflix.core.books.EpubListener
import dev.protoflix.core.books.EpubReader
import dev.protoflix.core.books.Look
import dev.protoflix.core.books.Paper
import dev.protoflix.core.books.Passage
import dev.protoflix.core.books.Places
import dev.protoflix.core.books.Screen
import dev.protoflix.core.books.Shown
import dev.protoflix.core.books.Target
import dev.protoflix.core.books.frameSettings
import dev.protoflix.core.books.pagePercent
import dev.protoflix.core.books.pageAt
import dev.protoflix.core.books.percentAt
import dev.protoflix.core.books.placeAt
import dev.protoflix.mobile.res.*
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Motion
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.errorMessage
import dev.protoflix.mobile.ui.errorText
import dev.protoflix.mobile.ui.press
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource

private const val LOOK = "books_look"
private const val TIP = "books_tip"

/** The screen stays lit this long after the last page turned: a book left open does not empty the battery. */
private const val AWAKE_MS = 6 * 60_000L

/** A book open, full screen. */
@Composable
fun BookReaderScreen(route: Route.BookReader) {
    val session = LocalSession.current
    val nav = LocalNav.current
    var attempt by remember { mutableIntStateOf(0) }
    var problem by remember { mutableStateOf<Throwable?>(null) }
    var reading by remember { mutableStateOf<BookReading?>(null) }
    var look by remember { mutableStateOf(Look.read(session.books.load(LOOK))) }
    // White on black, a page of a PDF is not left in the middle of a light paper.
    val paper = if (reading?.pdf == true && look.invert) Paper.night else look.paper
    val ink = remember(paper) { Ink(paper) }
    LaunchedEffect(attempt) {
        problem = null
        try {
            reading = BookReading.open(session.books, route.id, route.fileId, route.fresh)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (e is ApiError && e.status == 401) session.signedOut()
            problem = e
        }
    }
    val r = reading
    val ground by animateColorAsState(ink.paper, tween(Motion.Normal), label = "paper")
    Box(Modifier.fillMaxSize().background(ground)) {
        if (r != null) Reader(r, look, ink) { l -> look = l; session.books.save(LOOK, l.write()) }
        else {
            ReadingWindow(bars = true, dark = ink.dark, awake = false)
            Opening(ink, problem?.let { closedText(it) }, null, { nav.back() }) { attempt++ }
        }
    }
}

@Composable
private fun closedText(e: Throwable): String = when ((e as? BookClosed)?.why) {
    "locked" -> stringResource(Res.string.book_locked)
    null -> errorText(e)
    else -> stringResource(Res.string.book_unreadable)
}

/** The book on its way, or why it does not come. */
@Composable
private fun Opening(ink: Ink, problem: String?, share: Float?, onLeave: () -> Unit, onRetry: (() -> Unit)?) {
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(Tok.Sp4)) {
            if (problem == null) {
                Spinner(color = ink.dim)
                T(stringResource(Res.string.reader_opening) + (share?.let { " · " + percentText(it.toDouble()) } ?: ""), Type.Label, ink.dim)
            } else {
                Centered(problem, ink.ink)
                if (onRetry != null) InkButton(stringResource(Res.string.retry), ink, strong = true, onClick = onRetry)
            }
        }
        Tap(Icons.ArrowLeft, stringResource(Res.string.reader_leave), ink, Modifier.align(Alignment.TopStart).windowInsetsPadding(WindowInsets.statusBars).padding(Tok.Sp1), onClick = onLeave)
    }
}

private enum class Panel { Contents, Search, Look }

/** What a page asked to be shown, above everything. */
private class Asked {
    var passage by mutableStateOf<Passage?>(null)
    var note by mutableStateOf<BookNote?>(null)
    var footnote by mutableStateOf<Pair<String, Target>?>(null)
    var link by mutableStateOf<String?>(null)
    var picture by mutableStateOf<Pair<BookResource, String>?>(null)
    var end by mutableStateOf(false)
    var bars by mutableStateOf(false)
    /** Where one was before a jump. */
    var from by mutableStateOf<Target?>(null)
}

@Composable
private fun Reader(r: BookReading, look: Look, ink: Ink, onLook: (Look) -> Unit) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val clipboard = LocalClipboardManager.current
    val uri = LocalUriHandler.current
    val notice = remember { Notice() }
    val asked = remember { Asked() }
    val seeking = remember { Seeking() }
    var panel by remember { mutableStateOf<Panel?>(null) }
    val shown by r.shown.collectAsState()
    val elsewhere by r.elsewhere.collectAsState(null)
    val marks by r.marks.collectAsState(Places.Marked(r.key))
    val awake by produceState(true, shown) { value = true; delay(AWAKE_MS); value = false }
    val current by rememberUpdatedState(look)
    val setLook by rememberUpdatedState(onLook)
    val allNotes by rememberUpdatedState(marks.notes)

    // An EPUB.
    val epub = remember(r) {
        if (r.pdf) null
        else EpubReader(r.content, r.book.language, r.start, r.chapters(), scope, object : EpubListener {
            override fun onEnd() { asked.end = true; r.finish() }
            override fun onTap() { if (asked.passage == null) asked.bars = !asked.bars }
            override fun onSelection(p: Passage?) { asked.passage = p; if (p != null) asked.bars = false }
            override fun onNote(id: String, box: dev.protoflix.core.books.Box?) { asked.note = allNotes.firstOrNull { it.id == id } }
            override fun onPicture(picture: BookResource, alt: String) { asked.picture = picture to alt }
            override fun onFootnote(text: String, to: Target) { asked.footnote = text to to }
            override fun onLink() { asked.from = r.shown.value?.let { Target(it.place, it.offset) } }
            override fun onExternal(url: String) { asked.link = url }
            override fun onBright(by: Float) { setLook(current.copy(bright = (current.bright + by).coerceIn(Look.DIMMEST, 1f))) }
        })
    }
    // A PDF.
    var pdf by remember(r) { mutableStateOf<PdfFile?>(null) }
    var pdfProblem by remember(r) { mutableStateOf<String?>(null) }
    var fetched by remember(r) { mutableStateOf<Float?>(null) }
    var attempt by remember { mutableIntStateOf(0) }
    val pager = rememberPagerState { if (pdf == null) 0 else r.pages }

    fun go(to: Target) {
        if (epub != null) epub.go(to) else scope.launch { pager.scrollToPage(to.place.coerceIn(0, maxOf(0, r.pages - 1))) }
    }
    /** Farther than the next page: the way back stays at hand. */
    fun jump(to: Target) {
        asked.from = r.shown.value?.let { Target(it.place, it.offset) }
        go(to)
    }

    if (epub != null) {
        LaunchedEffect(epub) { epub.shown.collect { it?.let(r::shown) } }
        LaunchedEffect(epub, marks.notes) { epub.mark(marks.notes) }
    } else {
        LaunchedEffect(r, attempt) {
            pdfProblem = null
            var file: PdfFile? = null
            try {
                val size = r.file.size_bytes
                val path = r.pdfPath { done -> if (size > 0) fetched = (done.toFloat() / size).coerceIn(0f, 1f) }
                file = session.pdf(path)
                val n = file?.open() ?: 0
                if (n <= 0) {
                    pdfProblem = getString(if (n < 0) Res.string.reader_locked_pdf else Res.string.reader_broken_pdf)
                    file?.close()
                    return@LaunchedEffect
                }
                r.pages = n
                val at = r.start.place.coerceIn(0, n - 1)
                pdf = file
                pager.scrollToPage(at)
                r.shownPage(at)
                snapshotFlow { pager.settledPage }.collect { r.shownPage(it) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                file?.close()
                pdf = null
                pdfProblem = errorMessage(e)
            }
        }
        DisposableEffect(r) { onDispose { pdf?.close() } }
    }

    DisposableEffect(r) { onDispose { r.leave() } }
    LaunchedEffect(r) {
        var was = true
        snapshotFlow { session.foreground }.collect { front ->
            if (front && !was) r.back() else if (!front && was) r.leave()
            was = front
        }
    }
    LaunchedEffect(r) {
        if (session.books.load(TIP) == null) {
            session.books.save(TIP, "1")
            notice.show(getString(Res.string.reader_tip))
        }
    }
    LaunchedEffect(asked.from) { if (asked.from != null) { delay(9_000); asked.from = null } }

    ReadingWindow(bars = asked.bars || panel != null, dark = ink.dark, awake = awake)
    SystemBack(panel == null && asked.bars) { asked.bars = false }

    BoxWithConstraints(Modifier.fillMaxSize()) {
        val screen = if (minOf(maxWidth, maxHeight) >= 600.dp) Screen.Tablet else Screen.Phone
        val wide = maxWidth >= 640.dp
        Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.displayCutout)) {
            Box(Modifier.weight(1f).fillMaxWidth()) {
                if (epub != null) {
                    val next = stringResource(Res.string.reader_next_chapter)
                    BoxWithConstraints(Modifier.fillMaxSize()) {
                        val width = maxWidth.value.toInt()
                        LaunchedEffect(epub, look.copy(bright = 1f), width, screen, next) { epub.configure(frameSettings(look, width, screen, next, true)) }
                        EpubSurface(epub, ink.paper, Modifier.fillMaxSize()) { Opening(ink, stringResource(Res.string.reader_no_webview), null, { nav.back() }, null) }
                        val state by epub.state.collectAsState()
                        androidx.compose.animation.AnimatedVisibility(state != EpubReader.State.Shown, enter = fadeIn(tween(Motion.Fast)), exit = fadeOut(tween(Motion.Normal))) {
                            Box(Modifier.fillMaxSize().background(ink.paper)) {
                                Opening(ink, stringResource(Res.string.reader_failed).takeIf { state == EpubReader.State.Failed }, null, { nav.back() }) { epub.retry() }
                            }
                        }
                    }
                } else {
                    val file = pdf
                    if (file != null) PdfView(file, pager, ink, look.invert, look.oneHand, { asked.bars = !asked.bars }) { asked.end = true; r.finish() }
                    else Opening(ink, pdfProblem, fetched, { nav.back() }) { attempt++ }
                }
            }
            Foot(r, shown, ink)
        }
        // Dimmer than the phone goes by itself, over the page alone.
        if (look.bright < 1f) Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = (1f - look.bright) * 0.9f)))

        val here = shown?.let { r.marked(it, marks.bookmarks) }.orEmpty()
        Ribbon(here.isNotEmpty(), ink, Modifier.align(Alignment.TopEnd).windowInsetsPadding(WindowInsets.displayCutout).padding(end = 6.dp))

        Bar(asked.bars, top = true, ink, Modifier.align(Alignment.TopCenter)) {
            Row(Modifier.fillMaxWidth().padding(horizontal = Tok.Sp1), verticalAlignment = Alignment.CenterVertically) {
                Tap(Icons.ArrowLeft, stringResource(Res.string.reader_leave), ink) { nav.back() }
                Column(Modifier.weight(1f).padding(horizontal = Tok.Sp1)) {
                    T(r.book.title, Type.Label.copy(fontWeight = FontWeight.SemiBold), ink.ink, maxLines = 1)
                    T(authorsOf(r.book), Type.Caption, ink.dim, maxLines = 1)
                }
                if (!r.pdf) Tap(Icons.Search, stringResource(Res.string.reader_search), ink) { panel = Panel.Search }
                Tap(Icons.Bookmark, stringResource(if (here.isEmpty()) Res.string.reader_mark else Res.string.reader_unmark), ink, tint = if (here.isEmpty()) ink.ink else ink.accent) {
                    val put = r.toggleMark(marks.bookmarks)
                    scope.launch { notice.show(getString(if (put) Res.string.reader_marked else Res.string.reader_unmarked)) }
                }
            }
        }
        Bar(asked.bars, top = false, ink, Modifier.align(Alignment.BottomCenter)) {
            BottomBar(r, shown, marks, ink, onContents = { panel = Panel.Contents }, onLook = { panel = Panel.Look }) { p -> jump(if (r.pdf) Target(pageAt(p.toDouble(), r.pages)) else placeAt(r.content.lengths, p.toDouble())) }
        }

        // Asked until answered: nothing is told to the server meanwhile, and no place is lost.
        Column(Modifier.align(Alignment.BottomCenter).padding(bottom = if (asked.bars) 168.dp else 40.dp).windowInsetsPadding(WindowInsets.navigationBars).padding(horizontal = Tok.Sp4), horizontalAlignment = Alignment.CenterHorizontally) {
            Floating(elsewhere != null, ink) {
                val p = remember { elsewhere }
                if (p != null) Column(Modifier.padding(Tok.Sp4)) {
                    T(stringResource(Res.string.reader_elsewhere, percentText(p.percent)), Type.Label, ink.ink)
                    Row(Modifier.padding(top = Tok.Sp3), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                        InkButton(stringResource(Res.string.reader_stay), ink) { r.stay() }
                        InkButton(stringResource(Res.string.reader_go_there), ink, strong = true) { r.goThere()?.let(::jump) }
                    }
                }
            }
            Floating(elsewhere == null && asked.from != null, ink) {
                val from = remember { asked.from }
                Row(Modifier.padding(start = Tok.Sp4, end = Tok.Sp2, top = Tok.Sp2, bottom = Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
                    T(stringResource(Res.string.reader_jumped), Type.Small, ink.dim, Modifier.weight(1f, false).padding(end = Tok.Sp3))
                    InkButton(stringResource(Res.string.reader_go_back), ink) { asked.from = null; from?.let(::go) }
                }
            }
        }
        asked.passage?.let { p ->
            SelectionBar(p, ink, maxHeight.value, onColor = { r.highlight(p, it); epub?.unselect(); asked.passage = null }, onNote = {
                asked.note = r.highlight(p, "yellow")
                epub?.unselect()
                asked.passage = null
            }, onCopy = {
                clipboard.setText(AnnotatedString(p.text))
                epub?.unselect()
                asked.passage = null
                scope.launch { notice.show(getString(Res.string.reader_copied)) }
            })
        }
        // Over the bar and the questions, not over their buttons.
        notice.Host(Modifier.align(Alignment.BottomCenter).padding(bottom = (if (asked.bars) 136.dp else 0.dp) + (if (elsewhere != null) 128.dp else if (asked.from != null) 84.dp else 0.dp)).windowInsetsPadding(WindowInsets.navigationBars))

        /* ---------- panels ---------- */

        Sheet(panel == Panel.Contents, r.book.title, ink, { panel = null }) {
            ContentsPanel(r, shown, marks, ink, onGo = { panel = null; asked.bars = false; jump(it) }, onNote = { panel = null; asked.note = it })
        }
        Sheet(panel == Panel.Search, stringResource(Res.string.reader_search), ink, { panel = null; epub?.highlight(emptyList(), null) }) {
            SearchPanel(r, seeking, ink, onAsk = { ask(session, r, seeking, scope) }) { h: BookHit ->
                panel = null
                asked.bars = false
                asked.from = r.shown.value?.let { Target(it.place, it.offset) }
                epub?.highlight(seeking.hits.orEmpty(), h)
            }
        }
        // The page stays in sight: one sees what one changes.
        Sheet(panel == Panel.Look, stringResource(Res.string.reader_look), ink, { panel = null }, veil = 0f, tallest = 0.52f) {
            LookPanel(look, ink, r.pdf, r.content.fixed, wide, onLook)
        }
        Kept(asked.note) { n, on ->
            Sheet(on, stringResource(Res.string.reader_note), ink, { asked.note = null }) {
                n?.let { NotePanel(it, ink, onSave = { e -> r.edit(e); asked.note = null }) { r.removeNote(it.id); asked.note = null } }
            }
        }
        Kept(asked.footnote) { f, on ->
            Sheet(on, stringResource(Res.string.reader_footnote), ink, { asked.footnote = null }) {
                Column(Modifier.verticalScroll(rememberScrollState()).padding(start = Tok.Sp5, end = Tok.Sp5, bottom = Tok.Sp6)) {
                    T(f?.first.orEmpty(), Type.Body, ink.ink)
                    Spacer(Modifier.height(Tok.Sp4))
                    InkButton(stringResource(Res.string.reader_follow), ink) { asked.footnote = null; f?.second?.let(::jump) }
                }
            }
        }
        Kept(asked.link) { url, on ->
            Sheet(on, stringResource(Res.string.reader_link_title), ink, { asked.link = null }) {
                Column(Modifier.padding(start = Tok.Sp5, end = Tok.Sp5, bottom = Tok.Sp6)) {
                    T(url.orEmpty(), Type.Small, ink.dim, maxLines = 6)
                    Spacer(Modifier.height(Tok.Sp4))
                    InkButton(stringResource(Res.string.reader_link_open), ink, Modifier.fillMaxWidth(), strong = true) { asked.link = null; url?.let { runCatching { uri.openUri(it) } } }
                }
            }
        }
        Kept(asked.picture) { p, on -> Picture(on, p) { asked.picture = null } }
        TheEnd(asked.end, r.book, ink) { asked.end = false }
    }
}

private fun ask(session: dev.protoflix.mobile.Session, r: BookReading, q: Seeking, scope: kotlinx.coroutines.CoroutineScope) {
    val words = q.words.trim()
    val api = session.api
    if (words.isEmpty() || api == null) return
    q.busy = true
    scope.launch {
        try {
            val found = api.bookSearch(r.book.id, r.file.id, words)
            if (q.words.trim() == words) { q.hits = found.hits; q.problem = null }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (q.words.trim() == words) { q.hits = null; q.problem = if (e is Unreachable) getString(Res.string.reader_search_offline) else errorMessage(e) }
        } finally {
            if (q.words.trim() == words) q.busy = false
        }
    }
}

/** What a panel shows stays in it while it goes away. */
@Composable
private fun <V : Any> Kept(value: V?, content: @Composable (V?, Boolean) -> Unit) {
    var last by remember { mutableStateOf(value) }
    if (value != null && value != last) last = value
    content(value ?: last, value != null)
}

/** The line under the page: where one is, always in sight and never in the way. */
@Composable
private fun Foot(r: BookReading, s: Shown?, ink: Ink) {
    Row(Modifier.fillMaxWidth().height(28.dp).padding(horizontal = Tok.Sp5), verticalAlignment = Alignment.CenterVertically) {
        if (s != null) {
            val name = if (r.pdf) stringResource(Res.string.reader_page_of, s.place + 1, r.pages) else r.titleAt(s.place, s.offset).orEmpty()
            T(name, Type.Caption, ink.dim, Modifier.weight(1f), maxLines = 1)
            T(percentText(s.percent), Type.Caption, ink.dim, Modifier.padding(start = Tok.Sp3))
        }
    }
}

@Composable
private fun Bar(shown: Boolean, top: Boolean, ink: Ink, modifier: Modifier, content: @Composable ColumnScope.() -> Unit) {
    AnimatedVisibility(
        shown, modifier,
        enter = slideInVertically(tween(320, easing = Motion.Cine)) { if (top) -it else it } + fadeIn(tween(Motion.Fast)),
        exit = slideOutVertically(tween(Motion.Normal, easing = Motion.In)) { if (top) -it else it } + fadeOut(tween(Motion.Normal)),
    ) {
        Column(
            Modifier.fillMaxWidth().shadow(12.dp).background(ink.raise).pointerInput(Unit) { detectTapGestures { } }
                .windowInsetsPadding(if (top) WindowInsets.statusBars else WindowInsets.navigationBars),
            content = content,
        )
    }
}

@Composable
private fun BottomBar(r: BookReading, s: Shown?, marks: Places.Marked, ink: Ink, onContents: () -> Unit, onLook: () -> Unit, onSeek: (Float) -> Unit) {
    var aimed by remember { mutableStateOf<Float?>(null) }
    val at = aimed ?: s?.percent?.toFloat() ?: 0f
    Column(Modifier.padding(horizontal = Tok.Sp3).padding(top = Tok.Sp3)) {
        // Under the finger: where letting go leads.
        val name = if (r.pdf) stringResource(Res.string.reader_page_of, pageAt(at.toDouble(), r.pages) + 1, r.pages)
        else (aimed?.let { placeAt(r.content.lengths, it.toDouble()) } ?: s?.let { Target(it.place, it.offset) })?.let { r.titleAt(it.place, it.offset) }.orEmpty()
        val left = if (aimed == null) s?.let(r::left) else null
        Row(Modifier.padding(horizontal = Tok.Sp2)) {
            T(name, Type.Label, ink.ink, Modifier.weight(1f), maxLines = 1)
            T(percentText(at.toDouble()), Type.Label, ink.accent, Modifier.padding(start = Tok.Sp3))
        }
        if (left != null) T(
            stringResource(Res.string.reader_chapter_left, minutesText(left.first)) + " · " + stringResource(Res.string.reader_book_left, minutesText(left.second)),
            Type.Caption, ink.dim, Modifier.padding(horizontal = Tok.Sp2, vertical = 2.dp), maxLines = 1,
        ) else if (!r.pdf && s != null && aimed == null) {
            val more = s.pages - s.page - 1
            T(pluralStringResource(Res.plurals.reader_pages_left, more, more), Type.Caption, ink.dim, Modifier.padding(horizontal = Tok.Sp2, vertical = 2.dp), maxLines = 1)
        }
        val dots = remember(marks, r.pages) { marks.bookmarks.map { (if (r.pdf) pagePercent(it.place, r.pages) else percentAt(r.content.lengths, it.place, it.offset)).toFloat() } }
        Slide(at, stringResource(Res.string.reader_position), ink, marks = dots, onMove = { aimed = it }) { aimed = null; onSeek(it) }
        Row(Modifier.fillMaxWidth().padding(bottom = Tok.Sp1), horizontalArrangement = Arrangement.SpaceBetween) {
            Labelled(Icons.Contents, stringResource(Res.string.reader_contents), ink, onContents)
            Labelled(Icons.Letters, stringResource(Res.string.reader_look), ink, onLook)
        }
    }
}

@Composable
private fun Labelled(icon: androidx.compose.ui.graphics.vector.ImageVector, label: String, ink: Ink, onClick: () -> Unit) {
    Row(
        Modifier.height(48.dp).press(label, onClick = onClick).padding(horizontal = Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, size = 20.dp, tint = ink.ink)
        Spacer(Modifier.width(Tok.Sp2))
        T(label, Type.Label, ink.ink, maxLines = 1)
    }
}

/** The ribbon falls over the edge of a marked page. */
@Composable
private fun Ribbon(on: Boolean, ink: Ink, modifier: Modifier) {
    // It hangs under the camera: gone means above that too.
    val above = WindowInsets.displayCutout.asPaddingValues().calculateTopPadding()
    val down by animateDpAsState(if (on) 0.dp else -(46.dp + above), tween(420, easing = Motion.Cine), label = "ribbon")
    Box(modifier.offset { IntOffset(0, down.roundToPx()) }.size(12.dp, 34.dp).drawBehind {
        val p = Path().apply { lineTo(size.width, 0f); lineTo(size.width, size.height); lineTo(size.width / 2, size.height - 5.dp.toPx()); lineTo(0f, size.height); close() }
        drawPath(p, ink.accent)
    })
}

@Composable
private fun Floating(shown: Boolean, ink: Ink, content: @Composable () -> Unit) {
    AnimatedVisibility(shown, enter = slideInVertically(tween(380, easing = Motion.Cine)) { it / 2 } + fadeIn(), exit = fadeOut(tween(Motion.Fast))) {
        Box(Modifier.widthIn(max = 460.dp).shadow(16.dp, Tok.RXl).background(ink.raise, Tok.RXl)) { content() }
    }
}

/** What to do with the words chosen, above them, or under when there is no room. */
@Composable
private fun SelectionBar(p: Passage, ink: Ink, height: Float, onColor: (String) -> Unit, onNote: () -> Unit, onCopy: () -> Unit) {
    val b = p.box
    val y = when {
        b == null -> height - 140f
        b.top > 84f -> b.top - 72f
        // Under the handles of the selection.
        else -> minOf(b.top + b.height + 36f, height - 140f)
    }
    Box(Modifier.fillMaxWidth().windowInsetsPadding(WindowInsets.displayCutout).offset(y = y.dp), contentAlignment = Alignment.TopCenter) {
        Row(Modifier.shadow(16.dp, Tok.RPill).background(ink.raise, Tok.RPill).padding(horizontal = Tok.Sp2, vertical = Tok.Sp1), verticalAlignment = Alignment.CenterVertically) {
            Dots(null, onColor)
            Tap(Icons.Pen, stringResource(Res.string.reader_note), ink, onClick = onNote)
            Tap(Icons.Copy, stringResource(Res.string.reader_copy), ink, onClick = onCopy)
        }
    }
}

@Composable
private fun Picture(shown: Boolean, p: Pair<BookResource, String>?, onClose: () -> Unit) {
    SystemBack(shown, onClose)
    AnimatedVisibility(shown, enter = fadeIn(tween(Motion.Normal)), exit = fadeOut(tween(Motion.Normal))) {
        Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.94f)).pointerInput(Unit) { detectTapGestures { onClose() } }, contentAlignment = Alignment.Center) {
            if (p != null) AsyncImage(p.first.bytes, p.second.ifBlank { stringResource(Res.string.reader_picture) }, Modifier.fillMaxSize().padding(Tok.Sp3), contentScale = ContentScale.Fit)
        }
    }
}

/** The last page turned: the cover comes back, and the next of the series with it. */
@Composable
private fun TheEnd(shown: Boolean, book: Book, ink: Ink, onStay: () -> Unit) {
    val api = LocalSession.current.api
    val nav = LocalNav.current
    var next by remember { mutableStateOf<Book?>(null) }
    LaunchedEffect(shown) {
        val s = book.series
        val at = s?.index
        if (!shown || s == null || at == null || api == null) return@LaunchedEffect
        next = runCatching { api.books("series", series = s.key, limit = 200).items }.getOrNull()?.filter { (it.series?.index ?: 0.0) > at }?.minByOrNull { it.series?.index ?: 0.0 }
    }
    SystemBack(shown, onStay)
    AnimatedVisibility(shown, enter = fadeIn(tween(Motion.Enter)), exit = fadeOut(tween(Motion.Normal))) {
        Box(Modifier.fillMaxSize().background(ink.paper).pointerInput(Unit) { detectTapGestures { } }, contentAlignment = Alignment.Center) {
            Column(Modifier.widthIn(max = 420.dp).verticalScroll(rememberScrollState()).padding(Tok.Sp6), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
                Cover(book, Modifier.width(150.dp), depth = 22.dp)
                Spacer(Modifier.height(Tok.Sp3))
                T(stringResource(Res.string.reader_end), Type.Display, ink.ink)
                T(stringResource(Res.string.reader_end_text, book.title), Type.Body, ink.dim, align = TextAlign.Center)
                Spacer(Modifier.height(Tok.Sp3))
                next?.let { n -> InkButton(stringResource(Res.string.reader_end_next, n.title), ink, Modifier.fillMaxWidth(), strong = true) { nav.replace(Route.BookReader(n.id)) } }
                InkButton(stringResource(Res.string.reader_end_back), ink, Modifier.fillMaxWidth(), strong = next == null) { nav.back() }
                InkButton(stringResource(Res.string.reader_end_stay), ink, Modifier.fillMaxWidth(), onClick = onStay)
            }
        }
    }
}
