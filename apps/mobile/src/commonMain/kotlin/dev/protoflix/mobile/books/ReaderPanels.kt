package dev.protoflix.mobile.books

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.withStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.BookHit
import dev.protoflix.core.api.BookNote
import dev.protoflix.core.books.BookReading
import dev.protoflix.core.books.Look
import dev.protoflix.core.books.Paper
import dev.protoflix.core.books.Places
import dev.protoflix.core.books.Shown
import dev.protoflix.core.books.Target
import dev.protoflix.core.books.entryAt
import dev.protoflix.mobile.res.*
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalFont
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource

/** The colours of the highlights, as the page paints them (frame/epub.css). */
internal val Highlights = listOf("yellow" to Color(0xFFF2C94C), "green" to Color(0xFF6FCF97), "blue" to Color(0xFF56A8F5), "pink" to Color(0xFFF27AA8))

@Composable
internal fun highlightName(c: String) = stringResource(
    when (c) { "green" -> Res.string.reader_green; "blue" -> Res.string.reader_blue; "pink" -> Res.string.reader_pink; else -> Res.string.reader_yellow },
)

@Composable
internal fun Dots(current: String?, onPick: (String) -> Unit) {
    for ((name, color) in Highlights) {
        val label = stringResource(Res.string.reader_highlight, highlightName(name))
        Box(
            Modifier.size(44.dp).clip(Tok.RPill).clickable(role = Role.RadioButton, onClickLabel = label) { onPick(name) }.semantics { contentDescription = label; selected = name == current },
            contentAlignment = Alignment.Center,
        ) {
            Box(Modifier.size(26.dp).background(color, Tok.RPill), contentAlignment = Alignment.Center) { if (name == current) Icon(Icons.Check, size = 15.dp, tint = Color.Black) }
        }
    }
}

/** Contents, bookmarks and notes: the three ways to a place already known. */
@Composable
internal fun ContentsPanel(r: BookReading, s: Shown?, marks: Places.Marked, ink: Ink, onGo: (Target) -> Unit, onNote: (BookNote) -> Unit) {
    var tab by rememberSaveable { mutableStateOf(0) }
    val here = remember(s?.place, s?.offset) { if (s == null) -1 else entryAt(r.lines, s.place, s.offset) }
    Box(Modifier.padding(horizontal = Tok.Sp5, vertical = Tok.Sp2)) {
        Choices(listOf(0 to stringResource(Res.string.reader_contents), 1 to stringResource(Res.string.reader_marks), 2 to stringResource(Res.string.reader_notes)).let { if (r.pdf) it.take(2) else it }, tab, ink) { tab = it }
    }
    val room = Modifier.fillMaxWidth().heightIn(min = 240.dp)
    val pad = PaddingValues(start = Tok.Sp3, end = Tok.Sp3, bottom = Tok.Sp6)
    when (tab) {
        0 -> if (r.lines.isEmpty() || r.pdf) Nothing(stringResource(if (r.pdf) Res.string.reader_pdf_contents else Res.string.reader_no_contents), ink) else {
            val list = rememberLazyListState(maxOf(0, here - 3))
            LazyColumn(room, list, contentPadding = pad) {
                itemsIndexed(r.lines) { i, l ->
                    val on = i == here
                    Row(
                        Modifier.fillMaxWidth().clip(Tok.RMd).background(if (on) ink.accent.copy(alpha = 0.14f) else Color.Transparent)
                            .clickable(enabled = l.chapter >= 0, role = Role.Button) { onGo(Target(l.chapter, l.offset)) }.semantics { selected = on }
                            .padding(start = Tok.Sp3 + 18.dp * minOf(l.depth, 4), end = Tok.Sp3).padding(vertical = 13.dp),
                    ) { T(l.title, if (l.depth == 0) Type.Label else Type.Small, if (on) ink.accent else if (l.depth == 0) ink.ink else ink.dim, maxLines = 3) }
                }
            }
        }
        1 -> if (marks.bookmarks.isEmpty()) Nothing(stringResource(Res.string.reader_no_marks), ink) else LazyColumn(room, contentPadding = pad) {
            items(marks.bookmarks, key = { it.id }) { m ->
                Row(Modifier.animateItem().fillMaxWidth().clip(Tok.RMd).clickable(role = Role.Button) { onGo(Target(m.place, m.offset)) }.padding(start = Tok.Sp3), verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Bookmark, size = 18.dp, tint = ink.accent)
                    Column(Modifier.weight(1f).padding(horizontal = Tok.Sp3, vertical = Tok.Sp3)) {
                        T(m.label.ifBlank { stringResource(Res.string.reader_page, m.place + 1) }, Type.Label, ink.ink, maxLines = 2)
                        T(percentText(m.percent), Type.Caption, ink.dim)
                    }
                    Tap(Icons.X, stringResource(Res.string.reader_unmark), ink, tint = ink.dim) { r.removeMark(m.id) }
                }
            }
        }
        else -> if (marks.notes.isEmpty()) Nothing(stringResource(Res.string.reader_no_notes), ink) else LazyColumn(room, contentPadding = pad) {
            items(marks.notes, key = { it.id }) { n ->
                Row(Modifier.animateItem().fillMaxWidth().clip(Tok.RMd).clickable(role = Role.Button) { onGo(Target(n.place, n.offset)) }.padding(start = Tok.Sp3), verticalAlignment = Alignment.CenterVertically) {
                    Box(Modifier.size(4.dp, 40.dp).background(Highlights.firstOrNull { it.first == n.color }?.second ?: Highlights[0].second, Tok.RPill))
                    Column(Modifier.weight(1f).padding(horizontal = Tok.Sp3, vertical = Tok.Sp3)) {
                        T(n.quote, Type.Small, ink.ink, maxLines = 3)
                        if (n.note.isNotBlank()) T(n.note, Type.Small.copy(fontWeight = FontWeight.SemiBold), ink.accent, Modifier.padding(top = 2.dp), maxLines = 4)
                    }
                    Tap(Icons.Pen, stringResource(Res.string.reader_note), ink, tint = ink.dim) { onNote(n) }
                }
            }
        }
    }
}

@Composable
private fun Nothing(text: String, ink: Ink) = Centered(text, ink.dim, Modifier.padding(vertical = 56.dp))

/** What is asked of the search, kept while the reader is open. */
internal class Seeking {
    var words by mutableStateOf("")
    var hits by mutableStateOf<List<BookHit>?>(null)
    var problem by mutableStateOf<String?>(null)
    var busy by mutableStateOf(false)
}

@Composable
internal fun SearchPanel(r: BookReading, q: Seeking, ink: Ink, onAsk: () -> Unit, onGo: (BookHit) -> Unit) {
    if (r.pdf) return Nothing(stringResource(Res.string.reader_search_pdf), ink)
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { if (q.words.isEmpty()) runCatching { focus.requestFocus() } }
    InkField(q.words, stringResource(Res.string.reader_query), ink, Modifier.padding(horizontal = Tok.Sp5, vertical = Tok.Sp2).focusRequester(focus), onDone = onAsk) { q.words = it }
    LaunchedEffect(q.words) {
        kotlinx.coroutines.delay(450)
        if (q.words.trim().length >= 2) onAsk()
    }
    val hits = q.hits
    Column(Modifier.fillMaxWidth().heightIn(min = 240.dp)) {
        when {
            q.busy && hits == null -> Box(Modifier.fillMaxWidth().padding(56.dp), contentAlignment = Alignment.Center) { Spinner(color = ink.dim) }
            q.problem != null -> Nothing(q.problem.orEmpty(), ink)
            hits == null -> Unit
            hits.isEmpty() -> Nothing(stringResource(Res.string.reader_no_hits), ink)
            else -> {
                T(pluralStringResource(Res.plurals.reader_hits, hits.size, hits.size), Type.Caption, ink.dim, Modifier.padding(horizontal = Tok.Sp5, vertical = Tok.Sp1))
                LazyColumn(Modifier.fillMaxWidth(), contentPadding = PaddingValues(start = Tok.Sp3, end = Tok.Sp3, bottom = Tok.Sp6)) {
                    itemsIndexed(hits) { _, h ->
                        Column(Modifier.fillMaxWidth().clip(Tok.RMd).clickable(role = Role.Button) { onGo(h) }.padding(Tok.Sp3)) {
                            Quoted(h, ink)
                            r.titleAt(h.chapter, h.offset)?.let { T(it, Type.Caption, ink.dim, Modifier.padding(top = 2.dp), maxLines = 1) }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun Quoted(h: BookHit, ink: Ink) {
    val text: AnnotatedString = buildAnnotatedString {
        append(h.before)
        withStyle(SpanStyle(color = ink.accent, fontWeight = FontWeight.Bold)) { append(h.match) }
        append(h.after)
    }
    androidx.compose.foundation.text.BasicText(text, style = Type.Small.copy(color = ink.ink, fontFamily = LocalFont.current), maxLines = 3)
}

@Composable
internal fun paperName(p: Paper) = stringResource(
    when (p) { Paper.light -> Res.string.look_light; Paper.sepia -> Res.string.look_sepia; Paper.sage -> Res.string.look_sage; Paper.dark -> Res.string.look_dark; Paper.night -> Res.string.look_night },
)

/** How the book is shown; the page behind changes as one touches. */
@Composable
internal fun LookPanel(l: Look, ink: Ink, pdf: Boolean, fixed: Boolean, wide: Boolean, onLook: (Look) -> Unit) {
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(start = Tok.Sp5, end = Tok.Sp5, bottom = Tok.Sp6), verticalArrangement = Arrangement.spacedBy(Tok.Sp4)) {
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            for (p in Paper.entries) {
                val on = l.paper == p
                val name = paperName(p)
                Column(Modifier.clip(Tok.RMd).clickable(role = Role.RadioButton, onClickLabel = name) { onLook(l.copy(paper = p)) }.semantics { selected = on }.padding(4.dp), horizontalAlignment = Alignment.CenterHorizontally) {
                    Box(Modifier.size(50.dp).background(Color(p.paper), Tok.RPill).border(if (on) 2.5.dp else 1.dp, if (on) ink.accent else ink.ink.copy(alpha = 0.22f), Tok.RPill), contentAlignment = Alignment.Center) {
                        T("Aa", Type.Large.copy(fontWeight = FontWeight.SemiBold), Color(p.ink))
                    }
                    Spacer(Modifier.height(4.dp))
                    T(name, Type.Caption, if (on) ink.accent else ink.dim)
                }
            }
        }
        Named(stringResource(Res.string.look_bright), ink) {
            Slide((l.bright - Look.DIMMEST) / (1f - Look.DIMMEST), stringResource(Res.string.look_bright), ink, onMove = { onLook(l.copy(bright = Look.DIMMEST + it * (1f - Look.DIMMEST))) }) {}
        }
        if (pdf) Switch(stringResource(Res.string.look_invert), stringResource(Res.string.look_invert_hint), l.invert, ink) { onLook(l.copy(invert = it)) }
        else if (fixed) T(stringResource(Res.string.look_fixed), Type.Small, ink.dim)
        else {
            Named(stringResource(Res.string.look_size), ink) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Size("A", 15, stringResource(Res.string.look_smaller), ink, l.size > Look.SIZES.first) { onLook(l.smaller()) }
                    T(percentText(l.size / 100.0).let { if (l.size > 100) it.replace("100", l.size.toString()) else it }, Type.Label, ink.ink, Modifier.width(84.dp), align = androidx.compose.ui.text.style.TextAlign.Center)
                    Size("A", 25, stringResource(Res.string.look_bigger), ink, l.size < Look.SIZES.last) { onLook(l.bigger()) }
                }
            }
            Named(stringResource(Res.string.look_font), ink) {
                Choices(listOf(Look.BookFont.book to stringResource(Res.string.look_font_book), Look.BookFont.serif to stringResource(Res.string.look_font_serif), Look.BookFont.sans to stringResource(Res.string.look_font_sans)), l.font, ink) { onLook(l.copy(font = it)) }
            }
            Named(stringResource(Res.string.look_line), ink) {
                Choices(listOf(Look.Spacing.tight to stringResource(Res.string.look_line_tight), Look.Spacing.normal to stringResource(Res.string.look_line_normal), Look.Spacing.loose to stringResource(Res.string.look_line_loose)), l.line, ink) { onLook(l.copy(line = it)) }
            }
            Named(stringResource(Res.string.look_margin), ink) {
                Choices(listOf(Look.Margin.small to stringResource(Res.string.look_margin_small), Look.Margin.medium to stringResource(Res.string.look_margin_medium), Look.Margin.large to stringResource(Res.string.look_margin_large)), l.margin, ink) { onLook(l.copy(margin = it)) }
            }
            Named(stringResource(Res.string.look_align), ink) {
                Choices(listOf(Look.Align.book to stringResource(Res.string.look_align_book), Look.Align.start to stringResource(Res.string.look_align_start), Look.Align.justify to stringResource(Res.string.look_align_justify)), l.align, ink) { onLook(l.copy(align = it)) }
            }
            Named(stringResource(Res.string.look_flow), ink) {
                Choices(listOf(false to stringResource(Res.string.look_flow_pages), true to stringResource(Res.string.look_flow_scroll)), l.scroll, ink) { onLook(l.copy(scroll = it)) }
            }
            if (!l.scroll) Named(stringResource(Res.string.look_turn), ink) {
                Choices(listOf(Look.Turn.slide to stringResource(Res.string.look_turn_slide), Look.Turn.fade to stringResource(Res.string.look_turn_fade), Look.Turn.none to stringResource(Res.string.look_turn_none)), l.turn, ink) { onLook(l.copy(turn = it)) }
            }
            if (wide && !l.scroll) Switch(stringResource(Res.string.look_spread), stringResource(Res.string.look_spread_hint), l.spread, ink) { onLook(l.copy(spread = it)) }
            Switch(stringResource(Res.string.look_airy), stringResource(Res.string.look_airy_hint), l.airy, ink) { onLook(l.copy(airy = it)) }
            Switch(stringResource(Res.string.look_ruler), stringResource(Res.string.look_ruler_hint), l.ruler, ink) { onLook(l.copy(ruler = it)) }
        }
        if (pdf || !l.scroll) Switch(stringResource(Res.string.look_one_hand), stringResource(Res.string.look_one_hand_hint), l.oneHand, ink) { onLook(l.copy(oneHand = it)) }
        InkButton(stringResource(Res.string.look_reset), ink, Modifier.fillMaxWidth()) { onLook(Look()) }
    }
}

@Composable
private fun Named(name: String, ink: Ink, content: @Composable () -> Unit) = Column {
    T(name, Type.Small, ink.dim, Modifier.padding(bottom = 6.dp))
    content()
}

@Composable
private fun androidx.compose.foundation.layout.RowScope.Size(letter: String, size: Int, label: String, ink: Ink, enabled: Boolean, onClick: () -> Unit) {
    Box(
        Modifier.weight(1f).height(48.dp).clip(Tok.RLg).background(ink.ink.copy(alpha = 0.08f)).clickable(enabled, onClickLabel = label, role = Role.Button, onClick = onClick).semantics { contentDescription = label },
        contentAlignment = Alignment.Center,
    ) { T(letter, Type.Label.copy(fontSize = size.sp, lineHeight = (size + 4).sp, fontWeight = FontWeight.SemiBold), ink.ink.copy(alpha = if (enabled) 1f else 0.35f)) }
}

/** A highlight: its colour and what one thinks of it. */
@Composable
internal fun NotePanel(n: BookNote, ink: Ink, onSave: (BookNote) -> Unit, onRemove: () -> Unit) {
    var color by remember(n.id) { mutableStateOf(n.color) }
    var words by remember(n.id) { mutableStateOf(n.note) }
    Column(Modifier.verticalScroll(rememberScrollState()).padding(start = Tok.Sp5, end = Tok.Sp5, bottom = Tok.Sp6), verticalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
        T(n.quote, Type.Body, ink.ink, maxLines = 5)
        Row { Dots(color) { color = it } }
        InkField(words, stringResource(Res.string.reader_note_hint), ink, lines = 3) { words = it.take(4000) }
        InkButton(stringResource(Res.string.reader_note_save), ink, Modifier.fillMaxWidth(), strong = true) { onSave(n.copy(color = color, note = words.trim())) }
        InkButton(stringResource(Res.string.reader_note_remove), ink, Modifier.fillMaxWidth(), onClick = onRemove)
    }
}
