package dev.protoflix.mobile.books

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.intl.Locale
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.Book
import dev.protoflix.core.books.percentShown
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.book_finished
import dev.protoflix.mobile.res.book_unknown_author
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.press
import org.jetbrains.compose.resources.stringResource

/** « 43 % », as the app's language writes it. */
@Composable
internal fun percentText(p: Double): String = percentIn(p, Locale.current.language)

internal fun percentIn(p: Double, language: String): String = percentShown(p).let { if (language == "fr") "$it\u00A0%" else "$it%" }

@Composable
internal fun authorsOf(b: Book): String =
    if (b.authors.isEmpty()) stringResource(Res.string.book_unknown_author) else b.authors.take(3).joinToString(", ") { it.name } + if (b.authors.size > 3) "…" else ""

/** A closed book has a spine: square on the bound side, a fold of light along it. */
internal val BookShape = RoundedCornerShape(topStart = 3.dp, bottomStart = 3.dp, topEnd = 8.dp, bottomEnd = 8.dp)

/** A book's cover, or a drawn one with its title when it has none. */
@Composable
internal fun Cover(b: Book, modifier: Modifier = Modifier, width: Int = ArtWidth.Small, depth: Dp = 10.dp) {
    Box(modifier.aspectRatio(2f / 3f).shadow(depth, BookShape).clip(BookShape)) {
        Art(artUrl(LocalSession.current.server.orEmpty(), b.cover_url, width), Modifier.fillMaxSize(), key = b.id)
        if (b.cover_url == null) {
            Column(Modifier.fillMaxSize().padding(start = 16.dp, end = 10.dp, top = 18.dp, bottom = 12.dp)) {
                T(b.title, Type.Label.copy(fontWeight = FontWeight.Bold), Color.White, Modifier.weight(1f), maxLines = 5)
                T(authorsOf(b), Type.Tiny, Color.White.copy(alpha = 0.8f), maxLines = 2)
            }
        }
        Box(
            Modifier.fillMaxHeight().width(12.dp).background(
                Brush.horizontalGradient(0f to Color.Black.copy(alpha = 0.28f), 0.35f to Color.White.copy(alpha = 0.16f), 0.6f to Color.Black.copy(alpha = 0.16f), 1f to Color.Transparent),
            ),
        )
    }
}

/** A book of the shelves; touching it opens its page. */
@Composable
internal fun BookCard(b: Book, modifier: Modifier = Modifier, line: String? = null) {
    val nav = LocalNav.current
    val p = b.progress
    Column(modifier.press(b.title) { nav.open(Route.Book(b.id)) }) {
        Box {
            Cover(b, Modifier.fillMaxWidth())
            if (p?.finished == true) FinishedMark(Modifier.align(Alignment.TopEnd).padding(7.dp))
            else if (p != null && p.percent > 0) ProgressLine(p.percent.toFloat().coerceAtLeast(0.02f), Modifier.align(Alignment.BottomStart).clip(BookShape))
        }
        Spacer(Modifier.height(Tok.Sp2))
        T(b.title, Type.Label, maxLines = 1)
        T(line ?: authorsOf(b), Type.Caption, Tok.TextMuted, maxLines = 1)
    }
}

@Composable
private fun FinishedMark(modifier: Modifier) {
    Box(modifier.size(22.dp).background(Color.Black.copy(alpha = 0.66f), Tok.RPill), contentAlignment = Alignment.Center) { Icon(Icons.Check, size = 13.dp, tint = Color.White) }
}

@Composable
internal fun finishedText() = stringResource(Res.string.book_finished)

/** « 1 h 05 », « 12 min ». */
@Composable
internal fun minutesText(m: Int): String = dev.protoflix.mobile.ui.duration(maxOf(1, m) * 60_000L)

@Composable
internal fun Centered(text: String, color: Color, modifier: Modifier = Modifier) =
    T(text, Type.Body.copy(lineHeight = 23.sp), color, modifier.fillMaxWidth().padding(horizontal = Tok.Sp8), align = TextAlign.Center)
