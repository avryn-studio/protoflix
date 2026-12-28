package dev.protoflix.tv.ui.books

import android.view.KeyEvent
import androidx.activity.compose.BackHandler
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.slideOutVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.wrapContentSize
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Book
import dev.protoflix.core.api.books
import dev.protoflix.core.books.BookClosed
import dev.protoflix.core.books.BookReading
import dev.protoflix.core.books.EpubListener
import dev.protoflix.core.books.EpubPage
import dev.protoflix.core.books.EpubReader
import dev.protoflix.core.books.Look
import dev.protoflix.core.books.Paper
import dev.protoflix.core.books.PdfPages
import dev.protoflix.core.books.Places
import dev.protoflix.core.books.Shown
import dev.protoflix.core.books.Target
import dev.protoflix.core.books.alongPage
import dev.protoflix.core.books.entryAt
import dev.protoflix.core.books.frameSettings
import dev.protoflix.core.books.pageAt
import dev.protoflix.core.books.placeAt
import dev.protoflix.tv.R
import dev.protoflix.tv.app
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Choice
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.SettingRow
import dev.protoflix.tv.ui.design.Switch
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.focusRing
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.screens.SidePanel
import dev.protoflix.tv.ui.screens.errorText
import dev.protoflix.tv.ui.screens.formatDuration
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.roundToInt
import dev.protoflix.core.books.Screen as ReadOn

private const val LOOK = "books_look"
private const val TIP = "books_tip"

/** Whether someone reads: the screen saver waits. A book forgotten open lets it come. */
object Reading {
    @Volatile var awake = false
}

private const val AWAKE_MS = 10 * 60_000L

/** A key held down turns this often, no faster. */
private const val REPEAT_MS = 260L

private class Ink(p: Paper) {
    val paper = Color(p.paper)
    val ink = Color(p.ink)
    val dim = Color(p.dim)
    val accent = Color(p.accent)
}

/** A book open on the television: left and right turn its pages, OK brings the rest. */
@Composable
fun BookReaderScreen(s: Screen.BookReader) {
    val session = LocalSession.current
    val room = LocalContext.current.app.books
    var attempt by remember { mutableIntStateOf(0) }
    var problem by remember { mutableStateOf<Throwable?>(null) }
    var reading by remember { mutableStateOf<BookReading?>(null) }
    var look by remember { mutableStateOf(Look.read(room.load(LOOK))) }
    // White on black, a page of a PDF is not left in the middle of a light paper.
    val paper = if (reading?.pdf == true && look.invert) Paper.night else look.paper
    val ink = remember(paper) { Ink(paper) }
    LaunchedEffect(attempt) {
        problem = null
        try {
            reading = BookReading.open(room, s.id, s.fileId, s.fresh)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            if (e is ApiError && e.status == 401) session.signedOut()
            problem = e
        }
    }
    Box(Modifier.fillMaxSize().background(ink.paper)) {
        val r = reading
        if (r != null) Reader(r, look, ink) { look = it; room.save(LOOK, it.write()) }
        else Opening(ink, problem?.let {
            when ((it as? BookClosed)?.why) {
                null -> errorText(it)
                "locked" -> stringResource(R.string.book_locked)
                else -> stringResource(R.string.book_unreadable)
            }
        }) { attempt++ }
    }
}

@Composable
private fun Opening(ink: Ink, problem: String?, share: Float? = null, onRetry: (() -> Unit)?) {
    Column(Modifier.fillMaxSize(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
        T(problem ?: (stringResource(R.string.reader_opening) + (share?.let { " · " + percentText(it.toDouble()) } ?: "…")), Type.H2.copy(textAlign = TextAlign.Center), if (problem == null) ink.dim else ink.ink, Modifier.widthIn(max = 1000.dp))
        if (problem != null && onRetry != null) {
            Spacer(Modifier.height(32.dp))
            val focus = remember { FocusRequester() }
            TakeFocus(focus)
            Button(stringResource(R.string.action_retry), Modifier.background(Tok.FloatBg, Tok.RPill).focusRequester(focus), Icons.RotateCw, onClick = onRetry)
        }
    }
}

/** What opens may not be laid out yet, and what closes may still hold the focus: it is given a few frames. */
private suspend fun take(focus: FocusRequester) {
    repeat(30) {
        withFrameNanos { }
        if (runCatching { focus.requestFocus(FocusDirection.Enter) }.getOrDefault(false)) return
    }
}

@Composable
private fun TakeFocus(focus: FocusRequester) = LaunchedEffect(Unit) { take(focus) }

private enum class Panel { Contents, Marks, Look }

@Composable
private fun Reader(r: BookReading, look: Look, ink: Ink, onLook: (Look) -> Unit) {
    val context = LocalContext.current
    val view = LocalView.current
    val room = context.app.books
    val scope = rememberCoroutineScope()
    var bar by remember { mutableStateOf(false) }
    var panel by remember { mutableStateOf<Panel?>(null) }
    var end by remember { mutableStateOf(false) }
    var tip by remember { mutableStateOf(room.load(TIP) == null) }
    val shown by r.shown.collectAsState()
    val elsewhere by r.elsewhere.collectAsState(null)
    val marks by r.marks.collectAsState(Places.Marked(r.key))
    val page = remember { FocusRequester() }
    fun ended() { end = true; r.finish() }

    val epub = remember(r) {
        if (r.pdf) null else EpubReader(r.content, r.book.language, r.start, r.chapters(), scope, object : EpubListener { override fun onEnd() = ended() })
    }
    val pdf = remember(r) { if (r.pdf) PdfReader(r, ::ended) else null }
    val state = epub?.state?.collectAsState()?.value
    val failed = state == EpubReader.State.Failed || pdf?.problem != null

    fun go(to: Target) { epub?.go(to) ?: pdf?.go(to.place) }

    LaunchedEffect(epub) { epub?.shown?.collect { it?.let(r::shown) } }
    LaunchedEffect(epub, marks.notes) { epub?.mark(marks.notes) }
    LaunchedEffect(shown) {
        Reading.awake = true
        view.keepScreenOn = true
        delay(AWAKE_MS)
        Reading.awake = false
        view.keepScreenOn = false
    }
    DisposableEffect(r) { onDispose { r.leave(); Reading.awake = false; view.keepScreenOn = false } }
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { r.leave() }
    LifecycleEventEffect(Lifecycle.Event.ON_START) { r.back() }
    LaunchedEffect(Unit) { if (tip) { room.save(TIP, "1"); delay(7000); tip = false } }

    val asking = elsewhere != null
    val alone = !bar && panel == null && !end && !asking && !failed
    // The page takes the keys whenever nothing is over it.
    LaunchedEffect(alone) { if (alone) take(page) }
    val shut = {
        when {
            end -> end = false
            // Leaving the question is staying where one reads.
            asking -> r.stay()
            panel != null -> panel = null
            else -> bar = false
        }
    }
    BackHandler(!alone && !failed) { shut() }
    var turned by remember { mutableStateOf(0L) }
    fun turn(right: Boolean) {
        val by = if (right != r.content.rtl) 1 else -1
        epub?.step(by, line = look.ruler) ?: pdf?.let { p -> scope.launch { p.turn(by) } }
    }

    Box(
        Modifier.fillMaxSize().focusRequester(page).onPreviewKeyEvent { e ->
            // Taken here: the application's own Back (AppRoot) hears the key before any BackHandler, and left the book.
            if (!alone && !failed && e.nativeKeyEvent.keyCode == KeyEvent.KEYCODE_BACK) {
                if (e.type == KeyEventType.KeyDown && e.nativeKeyEvent.repeatCount == 0) shut()
                return@onPreviewKeyEvent true
            }
            if (!alone || e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
            val k = e.nativeKeyEvent
            when (k.keyCode) {
                KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_DPAD_RIGHT, KeyEvent.KEYCODE_PAGE_UP, KeyEvent.KEYCODE_PAGE_DOWN -> {
                    if (k.repeatCount == 0 || k.eventTime - turned >= REPEAT_MS) {
                        turned = k.eventTime
                        turn(k.keyCode == KeyEvent.KEYCODE_DPAD_RIGHT || k.keyCode == KeyEvent.KEYCODE_PAGE_DOWN)
                    }
                    true
                }
                KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_NUMPAD_ENTER, KeyEvent.KEYCODE_DPAD_DOWN, KeyEvent.KEYCODE_DPAD_UP, KeyEvent.KEYCODE_MENU -> {
                    if (k.repeatCount == 0) { bar = true; tip = false }
                    true
                }
                else -> false
            }
        }.focusable(),
    ) {
        Column(Modifier.fillMaxSize()) {
            BoxWithConstraints(Modifier.weight(1f).fillMaxWidth()) {
                if (epub != null) {
                    // The page counts in the television's own dp, not in this app's units.
                    val width = with(LocalDensity.current) { maxWidth.toPx() / context.resources.displayMetrics.density }.roundToInt()
                    val next = stringResource(R.string.reader_next_chapter)
                    LaunchedEffect(epub, look, width, next) { epub.configure(frameSettings(look.copy(scroll = false, oneHand = false), width, ReadOn.Tv, next, true)) }
                    EpubView(epub, ink)
                    if (state != EpubReader.State.Shown) Box(Modifier.fillMaxSize().background(ink.paper)) {
                        Opening(ink, stringResource(R.string.reader_failed).takeIf { state == EpubReader.State.Failed }) { epub.retry() }
                    }
                } else if (pdf != null) PdfView(pdf, look, ink)
            }
            Foot(r, shown, ink)
        }
        Ribbon(shown?.let { r.marked(it, marks.bookmarks).isNotEmpty() } == true, ink, Modifier.align(Alignment.TopEnd).padding(end = 70.dp))
        AnimatedVisibility(tip && alone, Modifier.align(Alignment.BottomCenter).padding(bottom = 6.dp), enter = fadeIn(), exit = fadeOut()) {
            T(stringResource(R.string.reader_tv_tip), Type.Label, modifier = Modifier.background(Tok.FloatBg, Tok.RPill).padding(horizontal = 32.dp, vertical = 8.dp))
        }
        AnimatedVisibility(
            bar && panel == null && !end && !asking, Modifier.align(Alignment.BottomCenter),
            enter = slideInVertically(tween(360, easing = Tok.EaseCine)) { it } + fadeIn(), exit = slideOutVertically(tween(Tok.Dur, easing = Tok.EaseIn)) { it } + fadeOut(),
        ) { Bar(r, shown, marks, onPanel = { panel = it }) { p -> bar = false; go(if (r.pdf) Target(pageAt(p.toDouble(), r.pages)) else placeAt(r.content.lengths, p.toDouble())) } }

        when (panel) {
            Panel.Contents -> SidePanel { Contents(r, shown) { panel = null; bar = false; go(it) } }
            Panel.Marks -> SidePanel { Marks(r, marks) { panel = null; bar = false; go(it) } }
            // Barely dimmed: one sees the page change.
            Panel.Look -> SidePanel(dim = 0f) { LookPanel(look, r.pdf, r.content.fixed, onLook) }
            null -> Unit
        }
        elsewhere?.takeIf { !end }?.let { p ->
            Asked(stringResource(R.string.reader_elsewhere, percentText(p.percent)), { r.stay() }) { r.goThere()?.let(::go) }
        }
        AnimatedVisibility(end, enter = fadeIn(tween(Tok.DurEnter)), exit = fadeOut(tween(Tok.Dur))) { TheEnd(r.book, ink) { end = false } }
    }
    if (pdf != null) {
        LaunchedEffect(pdf, pdf.attempt) { pdf.open(context) }
        DisposableEffect(pdf) { onDispose { pdf.close() } }
    }
}

@Composable
private fun EpubView(reader: EpubReader, ink: Ink) {
    val context = LocalContext.current
    var life by remember(reader) { mutableIntStateOf(0) }
    key(reader, life) {
        val page = remember { EpubPage.open(context, reader, touch = false) { life++ } }
        // No early return here: out of an inlined composable, it makes a class Android cannot take.
        if (page == null) {
            Opening(ink, stringResource(R.string.reader_no_webview), onRetry = null)
        } else {
            DisposableEffect(Unit) { onDispose { page.close() } }
            AndroidView({ page }, Modifier.fillMaxSize().focusProperties { canFocus = false }, update = { it.setBackgroundColor(ink.paper.toArgb()) })
        }
    }
}

/* ---------- a PDF ---------- */

/** The pages of a PDF, gone through with two keys. */
private class PdfReader(private val r: BookReading, private val onEnd: () -> Unit) {
    var page by mutableIntStateOf(0)
        private set
    var ready by mutableStateOf(false)
        private set
    /** The words to say when it does not open. */
    var problem by mutableStateOf<Any?>(null)
        private set
    var fetched by mutableStateOf<Float?>(null)
        private set
    var attempt by mutableIntStateOf(0)
    /** How far down the page is shown, in pixels, and what of it there is. */
    val top = Animatable(0f)
    var height = 0f
    var room = 0f
    var across = 1
    /** The page before is entered by its foot. */
    var fromEnd = false
        private set
    var forward = true
        private set
    private var pages: PdfPages? = null
    val count: Int get() = r.pages

    suspend fun open(context: android.content.Context) {
        if (ready) return
        problem = null
        try {
            val size = r.file.size_bytes
            val path = r.pdfPath { if (size > 0) fetched = (it.toFloat() / size).coerceIn(0f, 1f) }
            val p = PdfPages(context.applicationContext, path)
            pages = p
            when (val o = p.open()) {
                is PdfPages.Opened.Pages -> {
                    r.pages = o.count
                    page = r.start.place.coerceIn(0, maxOf(0, o.count - 1))
                    ready = true
                    r.shownPage(page)
                }
                PdfPages.Opened.Locked -> problem = R.string.reader_locked_pdf
                PdfPages.Opened.Broken -> problem = R.string.reader_broken_pdf
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            problem = e
        }
        if (!ready) close()
    }

    suspend fun draw(n: Int, w: Int, h: Int): ImageBitmap? = pages?.draw(n, w, h)?.asImageBitmap()

    fun close() { pages?.close(); pages = null }

    suspend fun turn(by: Int) {
        if (!ready) return
        val along = alongPage(top.targetValue, height, room, by)
        if (along != null) {
            top.animateTo(along, tween(420, easing = Tok.EaseCine))
            return
        }
        val to = page + by * across
        if (to >= r.pages) return onEnd()
        if (page == 0 && by < 0) return
        show(maxOf(0, to), by > 0)
    }

    fun go(to: Int) = show(to.coerceIn(0, r.pages - 1), to >= page)

    private fun show(to: Int, onward: Boolean) {
        if (to == page) return
        forward = onward
        fromEnd = !onward && to == page - 1
        page = to
        r.shownPage(to)
    }
}

private val Inverted = ColorFilter.colorMatrix(
    ColorMatrix(floatArrayOf(-0.92f, 0f, 0f, 0f, 235f, 0f, -0.92f, 0f, 0f, 235f, 0f, 0f, -0.92f, 0f, 235f, 0f, 0f, 0f, 1f, 0f)),
)

@Composable
private fun PdfView(pdf: PdfReader, look: Look, ink: Ink) {
    val fx = LocalEffects.current
    val why = pdf.problem
    if (!pdf.ready) return Opening(ink, why?.let { if (it is Int) stringResource(it) else errorText(it as Throwable) }, pdf.fetched) { pdf.attempt++ }
    BoxWithConstraints(Modifier.fillMaxSize().clipToBounds()) {
        val (w, h) = with(LocalDensity.current) { maxWidth.roundToPx() to maxHeight.roundToPx() }
        val two = look.fit == Look.Fit.two
        pdf.across = if (two) 2 else 1
        AnimatedContent(
            pdf.page, transitionSpec = {
                val side = if (pdf.forward) 1 else -1
                if (!fx.focusMotion) fadeIn(tween(120)) togetherWith fadeOut(tween(120))
                else (slideInHorizontally(tween(420, easing = Tok.EaseCine)) { it / 5 * side } + fadeIn(tween(260))) togetherWith (slideOutHorizontally(tween(320, easing = Tok.EaseCine)) { -it / 5 * side } + fadeOut(tween(200)))
            }, label = "page",
        ) { n ->
            // Two pages meet in the middle, as in an open book.
            Row(Modifier.fillMaxSize(), horizontalArrangement = if (two) Arrangement.spacedBy(4.dp) else Arrangement.Center) {
                Sheet(pdf, n, if (two) w / 2 else if (look.fit == Look.Fit.width) (w * 0.78f).toInt() else w, if (look.fit == Look.Fit.width) w * 3 else h, h, n == pdf.page, look, ink, if (two) Modifier.weight(1f) else Modifier, if (two && n + 1 < pdf.count) Alignment.CenterEnd else Alignment.Center)
                if (two && n + 1 < pdf.count) Sheet(pdf, n + 1, w / 2, h, h, false, look, ink, Modifier.weight(1f), Alignment.CenterStart)
            }
        }
    }
}

@Composable
private fun Sheet(pdf: PdfReader, n: Int, w: Int, h: Int, room: Int, leads: Boolean, look: Look, ink: Ink, modifier: Modifier, side: Alignment) {
    var picture by remember(n, look.fit) { mutableStateOf<ImageBitmap?>(null) }
    var broken by remember(n, look.fit) { mutableStateOf(false) }
    LaunchedEffect(n, w, h) {
        val drawn = pdf.draw(n, w, h)
        broken = drawn == null
        if (leads) {
            pdf.room = room.toFloat()
            pdf.height = drawn?.height?.toFloat() ?: 0f
            pdf.top.snapTo(if (pdf.fromEnd) maxOf(0f, pdf.height - pdf.room) else 0f)
        }
        picture = drawn
    }
    val p = picture
    Box(modifier.height(with(LocalDensity.current) { room.toDp() }), contentAlignment = if (p != null && p.height > room) Alignment.TopCenter else side) {
        if (broken) T(stringResource(R.string.reader_broken_pdf), Type.Body, ink.dim)
        if (p != null) with(LocalDensity.current) {
            Image(
                p, null, Modifier.offset { IntOffset(0, if (leads) -pdf.top.value.roundToInt() else 0) }.wrapContentSize(Alignment.TopCenter, unbounded = true).size(p.width.toDp(), p.height.toDp()),
                contentScale = ContentScale.FillBounds, colorFilter = if (look.invert) Inverted else null,
            )
        }
    }
}

@Composable
private fun Foot(r: BookReading, s: Shown?, ink: Ink) {
    Row(Modifier.fillMaxWidth().height(52.dp).padding(horizontal = Tok.SafeX), verticalAlignment = Alignment.Top) {
        if (s != null) {
            T(if (r.pdf) stringResource(R.string.reader_page_of, s.place + 1, r.pages) else r.titleAt(s.place, s.offset).orEmpty(), Type.Small, ink.dim, Modifier.weight(1f), maxLines = 1)
            T(percentText(s.percent), Type.Small, ink.dim)
        }
    }
}

@Composable
private fun Ribbon(on: Boolean, ink: Ink, modifier: Modifier) {
    val down by animateDpAsState(if (on) 0.dp else (-80).dp, tween(420, easing = Tok.EaseCine), label = "ribbon")
    Box(modifier.offset { IntOffset(0, down.roundToPx()) }.size(28.dp, 68.dp).drawBehind {
        drawPath(Path().apply { lineTo(size.width, 0f); lineTo(size.width, size.height); lineTo(size.width / 2, size.height - 12.dp.toPx()); lineTo(0f, size.height); close() }, ink.accent)
    })
}

@Composable
private fun Bar(r: BookReading, s: Shown?, marks: Places.Marked, onPanel: (Panel) -> Unit, onSeek: (Float) -> Unit) {
    val context = LocalContext.current
    val focus = remember { FocusRequester() }
    TakeFocus(focus)
    var aimed by remember { mutableStateOf<Float?>(null) }
    val at = aimed ?: s?.percent?.toFloat() ?: 0f
    Column(
        Modifier.fillMaxWidth().background(Tok.FloatBg.copy(alpha = 0.97f)).padding(horizontal = Tok.SafeX).padding(top = 28.dp, bottom = Tok.SafeY)
            // The keys stay in the bar; a panel that opens takes the focus from it.
            .focusProperties { onExit = { if (requestedFocusDirection != FocusDirection.Enter) cancelFocusChange() } }.focusGroup(),
        verticalArrangement = Arrangement.spacedBy(18.dp),
    ) {
        Row(verticalAlignment = Alignment.Bottom) {
            Column(Modifier.weight(1f)) {
                T(r.book.title, Type.Title, maxLines = 1)
                val name = if (r.pdf) stringResource(R.string.reader_page_of, pageAt(at.toDouble(), r.pages) + 1, r.pages)
                else (aimed?.let { placeAt(r.content.lengths, it.toDouble()) } ?: s?.let { Target(it.place, it.offset) })?.let { r.titleAt(it.place, it.offset) }.orEmpty()
                val left = if (aimed == null) s?.let(r::left) else null
                T(
                    listOfNotNull(name.ifBlank { null }, left?.let { stringResource(R.string.reader_chapter_left, formatDuration(context, maxOf(1, it.first) * 60_000L)) }, left?.let { stringResource(R.string.reader_book_left, formatDuration(context, maxOf(1, it.second) * 60_000L)) }).joinToString("  ·  "),
                    Type.Small, Tok.TextMuted, maxLines = 1,
                )
            }
            T(percentText(at.toDouble()), Type.H2)
        }
        val step = if (r.pdf) maxOf(0.01f, 1f / maxOf(1, r.pages - 1)) else 0.01f
        Seek(at, onMove = { aimed = (at + it * step).coerceIn(0f, 1f) }, onLeave = { aimed = null }) { aimed?.let(onSeek) }
        Row(horizontalArrangement = Arrangement.spacedBy(18.dp)) {
            if (!r.pdf) Button(stringResource(R.string.reader_contents), Modifier.focusRequester(focus), BookIcons.Contents) { onPanel(Panel.Contents) }
            val on = s != null && r.marked(s, marks.bookmarks).isNotEmpty()
            Button(stringResource(if (on) R.string.reader_unmark else R.string.reader_mark), if (r.pdf) Modifier.focusRequester(focus) else Modifier, Icons.Bookmark) { r.toggleMark(marks.bookmarks) }
            Button(stringResource(R.string.reader_marks), icon = Icons.Layers) { onPanel(Panel.Marks) }
            Button(stringResource(R.string.reader_look), icon = BookIcons.Letters) { onPanel(Panel.Look) }
        }
    }
}

/** Left and right aim along the book, OK goes there. */
@Composable
private fun Seek(value: Float, onMove: (Int) -> Unit, onLeave: () -> Unit, onDone: () -> Unit) {
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    LaunchedEffect(focused) { if (!focused) onLeave() }
    val label = stringResource(R.string.reader_position)
    Box(
        Modifier.fillMaxWidth().height(36.dp).focusRing({ focused }, 18.dp).onPreviewKeyEvent { e ->
            if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
            val k = e.nativeKeyEvent
            // Held, it goes faster.
            val by = if (k.repeatCount > 20) 4 else if (k.repeatCount > 6) 2 else 1
            when (k.keyCode) {
                KeyEvent.KEYCODE_DPAD_LEFT -> { onMove(-by); true }
                KeyEvent.KEYCODE_DPAD_RIGHT -> { onMove(by); true }
                KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_NUMPAD_ENTER -> { if (k.repeatCount == 0) onDone(); true }
                else -> false
            }
        }.focusable(interactionSource = interaction).drawBehind {
            val pad = 18.dp.toPx()
            val h = 8.dp.toPx()
            val room = size.width - 2 * pad
            drawRoundRect(Color.White.copy(alpha = 0.18f), Offset(pad, center.y - h / 2), Size(room, h), CornerRadius(h))
            drawRoundRect(Tok.Text, Offset(pad, center.y - h / 2), Size(room * value, h), CornerRadius(h))
            drawCircle(Tok.Text, 12.dp.toPx(), Offset(pad + room * value, center.y))
        }.semantics { contentDescription = label },
    )
}

@Composable
private fun Line(title: String, detail: String?, depth: Int, on: Boolean, modifier: Modifier, onClick: () -> Unit) {
    Row(
        modifier.fillMaxWidth().tvPress(radius = 12.dp, grow = 1.01f, onClick = onClick).background(if (on) Color.White.copy(alpha = 0.14f) else Color.Transparent, Tok.RMd).padding(start = 20.dp + 26.dp * minOf(depth, 4), end = 20.dp, top = 14.dp, bottom = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        T(title, Type.Label, if (depth == 0 || on) Tok.Text else Tok.TextSecondary, Modifier.weight(1f), maxLines = 2)
        detail?.let { T(it, Type.Small, Tok.TextMuted, Modifier.padding(start = 16.dp)) }
        if (on) Icon(BookIcons.BookOpen, 24.dp, Tok.Text, Modifier.padding(start = 12.dp))
    }
}

@Composable
private fun Contents(r: BookReading, s: Shown?, onGo: (Target) -> Unit) {
    val here = remember { maxOf(0, if (s == null) 0 else entryAt(r.lines, s.place, s.offset)) }
    val focus = remember { FocusRequester() }
    val list = rememberLazyListState(maxOf(0, here - 4))
    TakeFocus(focus)
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        T(stringResource(R.string.reader_contents), Type.H2)
        if (r.lines.isEmpty()) T(stringResource(R.string.reader_no_contents), Type.Body, Tok.TextMuted, Modifier.focusRequester(focus).focusable())
        LazyColumn(state = list, verticalArrangement = Arrangement.spacedBy(4.dp), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 8.dp, vertical = 10.dp)) {
            itemsIndexed(r.lines) { i, l -> Line(l.title, null, l.depth, i == here, if (i == here) Modifier.focusRequester(focus) else Modifier) { if (l.chapter >= 0) onGo(Target(l.chapter, l.offset)) } }
        }
    }
}

@Composable
private fun Marks(r: BookReading, marks: Places.Marked, onGo: (Target) -> Unit) {
    val focus = remember { FocusRequester() }
    TakeFocus(focus)
    val all = remember(marks) { (marks.bookmarks.map { Triple(it.label, it.percent, Target(it.place, it.offset)) } + marks.notes.map { n -> Triple("« ${n.quote.take(110)} »" + if (n.note.isBlank()) "" else "\n${n.note}", n.percent, Target(n.place, n.offset)) }).sortedBy { it.second } }
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        T(stringResource(R.string.reader_marks_and_notes), Type.H2)
        if (all.isEmpty()) T(stringResource(R.string.reader_tv_no_marks), Type.Body, Tok.TextMuted, Modifier.focusRequester(focus).focusable())
        LazyColumn(verticalArrangement = Arrangement.spacedBy(4.dp), contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 8.dp, vertical = 10.dp)) {
            itemsIndexed(all) { i, (label, percent, to) -> Line(label.ifBlank { stringResource(R.string.reader_page, to.place + 1) }, percentText(percent), 0, false, if (i == 0) Modifier.focusRequester(focus) else Modifier) { onGo(to) } }
        }
    }
}

/** Left and right stop at the ends of the line, instead of landing on the nearest choice of another one. */
private fun Modifier.oneLine() = focusProperties {
    onExit = { if (requestedFocusDirection == FocusDirection.Left || requestedFocusDirection == FocusDirection.Right) cancelFocusChange() }
}.focusGroup()

@Composable
private fun LookPanel(l: Look, pdf: Boolean, fixed: Boolean, onLook: (Look) -> Unit) {
    val focus = remember { FocusRequester() }
    TakeFocus(focus)
    @Composable
    fun <V> Few(title: Int, values: List<Pair<V, Int>>, current: V, first: Boolean = false, pick: (V) -> Unit) {
        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            T(stringResource(title), Type.Small, Tok.TextMuted)
            Row(Modifier.oneLine(), horizontalArrangement = Arrangement.spacedBy(10.dp)) { values.forEach { (v, label) -> Choice(v == current, stringResource(label), if (first && v == current) Modifier.focusRequester(focus) else Modifier) { pick(v) } } }
        }
    }
    Column(Modifier.verticalScroll(rememberScrollState()).padding(horizontal = 8.dp, vertical = 10.dp), verticalArrangement = Arrangement.spacedBy(24.dp)) {
        T(stringResource(R.string.reader_look), Type.H2)
        Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
            T(stringResource(R.string.look_paper), Type.Small, Tok.TextMuted)
            Row(Modifier.oneLine(), horizontalArrangement = Arrangement.spacedBy(22.dp)) {
                for (p in Paper.entries) Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
                    Box(
                        (if (p == l.paper) Modifier.focusRequester(focus) else Modifier).tvPress(radius = 40.dp, grow = 1.06f) { onLook(l.copy(paper = p)) }.size(80.dp).background(Color(p.paper), Tok.RPill)
                            .border(if (p == l.paper) 4.dp else 1.dp, if (p == l.paper) Tok.Info else Color.White.copy(alpha = 0.25f), Tok.RPill),
                        contentAlignment = Alignment.Center,
                    ) { T("Aa", Type.Title, Color(p.ink)) }
                    T(stringResource(when (p) { Paper.light -> R.string.look_light; Paper.sepia -> R.string.look_sepia; Paper.sage -> R.string.look_sage; Paper.dark -> R.string.look_dark; Paper.night -> R.string.look_night }), Type.Badge, Tok.TextMuted)
                }
            }
        }
        if (pdf) {
            Few(R.string.look_fit, listOf(Look.Fit.width to R.string.look_fit_width, Look.Fit.page to R.string.look_fit_page, Look.Fit.two to R.string.look_fit_two), l.fit) { onLook(l.copy(fit = it)) }
            Toggle(R.string.look_invert, R.string.look_invert_hint, l.invert) { onLook(l.copy(invert = it)) }
        } else if (fixed) T(stringResource(R.string.look_fixed), Type.Small, Tok.TextMuted)
        else {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                T(stringResource(R.string.look_size), Type.Small, Tok.TextMuted)
                Row(Modifier.oneLine(), horizontalArrangement = Arrangement.spacedBy(16.dp), verticalAlignment = Alignment.CenterVertically) {
                    Choice(false, "A −") { onLook(l.smaller()) }
                    T("${l.size}", Type.Title)
                    Choice(false, "A +") { onLook(l.bigger()) }
                }
            }
            Few(R.string.look_font, listOf(Look.BookFont.book to R.string.look_font_book, Look.BookFont.serif to R.string.look_font_serif, Look.BookFont.sans to R.string.look_font_sans), l.font) { onLook(l.copy(font = it)) }
            Few(R.string.look_line, listOf(Look.Spacing.tight to R.string.look_line_tight, Look.Spacing.normal to R.string.look_line_normal, Look.Spacing.loose to R.string.look_line_loose), l.line) { onLook(l.copy(line = it)) }
            Few(R.string.look_margin, listOf(Look.Margin.small to R.string.look_margin_small, Look.Margin.medium to R.string.look_margin_medium, Look.Margin.large to R.string.look_margin_large), l.margin) { onLook(l.copy(margin = it)) }
            Few(R.string.look_align, listOf(Look.Align.book to R.string.look_align_book, Look.Align.start to R.string.look_align_start, Look.Align.justify to R.string.look_align_justify), l.align) { onLook(l.copy(align = it)) }
            Few(R.string.look_turn, listOf(Look.Turn.slide to R.string.look_turn_slide, Look.Turn.fade to R.string.look_turn_fade, Look.Turn.none to R.string.look_turn_none), l.turn) { onLook(l.copy(turn = it)) }
            Toggle(R.string.look_spread, null, l.spread) { onLook(l.copy(spread = it)) }
            Toggle(R.string.look_airy, R.string.look_airy_hint, l.airy) { onLook(l.copy(airy = it)) }
            Toggle(R.string.look_ruler, R.string.look_ruler_hint, l.ruler) { onLook(l.copy(ruler = it)) }
        }
        Button(stringResource(R.string.look_reset), icon = Icons.RotateCcw) { onLook(Look()) }
    }
}

@Composable
private fun Toggle(label: Int, hint: Int?, on: Boolean, onChange: (Boolean) -> Unit) =
    SettingRow(stringResource(label), detail = hint?.let { stringResource(it) }, trailing = { Switch(on) }) { onChange(!on) }

/** Read elsewhere meanwhile: the page waits for an answer, nothing moves by itself. */
@Composable
private fun Asked(text: String, onStay: () -> Unit, onGo: () -> Unit) {
    val focus = remember { FocusRequester() }
    TakeFocus(focus)
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.35f)), contentAlignment = Alignment.BottomCenter) {
        Column(
            Modifier.padding(bottom = 90.dp).shadow(40.dp, Tok.RXl).background(Tok.FloatBg, Tok.RXl).padding(horizontal = 40.dp, vertical = 32.dp).focusProperties { onExit = { cancelFocusChange() } }.focusGroup(),
            horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(24.dp),
        ) {
            T(text, Type.Title)
            Row(horizontalArrangement = Arrangement.spacedBy(18.dp)) {
                Button(stringResource(R.string.reader_go_there), Modifier.focusRequester(focus), kind = ButtonKind.Contrast, onClick = onGo)
                Button(stringResource(R.string.reader_stay), onClick = onStay)
            }
        }
    }
}

@Composable
private fun TheEnd(book: Book, ink: Ink, onStay: () -> Unit) {
    val nav = LocalNav.current
    val api = LocalSession.current.api
    val focus = remember { FocusRequester() }
    var next by remember { mutableStateOf<Book?>(null) }
    TakeFocus(focus)
    LaunchedEffect(Unit) {
        val s = book.series
        val at = s?.index
        if (s == null || at == null || api == null) return@LaunchedEffect
        next = runCatching { api.books("series", series = s.key, limit = 200).items }.getOrNull()?.filter { (it.series?.index ?: 0.0) > at }?.minByOrNull { it.series?.index ?: 0.0 }
    }
    Row(Modifier.fillMaxSize().background(ink.paper), horizontalArrangement = Arrangement.spacedBy(90.dp, Alignment.CenterHorizontally), verticalAlignment = Alignment.CenterVertically) {
        Cover(book, Modifier.width(360.dp), depth = 40.dp)
        Column(Modifier.widthIn(max = 800.dp), verticalArrangement = Arrangement.spacedBy(24.dp)) {
            T(stringResource(R.string.reader_end), Type.Display, ink.ink)
            T(stringResource(R.string.reader_end_text, book.title), Type.H2, ink.dim)
            Column(Modifier.background(Tok.FloatBg, Tok.RXl).padding(28.dp), verticalArrangement = Arrangement.spacedBy(18.dp)) {
                Button(stringResource(R.string.reader_end_back), Modifier.focusRequester(focus), kind = ButtonKind.Contrast) { nav.back() }
                next?.let { n -> Button(stringResource(R.string.reader_end_next, n.title), icon = BookIcons.BookOpen) { nav.replace(Screen.BookReader(n.id)) } }
                Button(stringResource(R.string.reader_end_stay), onClick = onStay)
            }
        }
    }
}
