package dev.protoflix.core.books

import dev.protoflix.core.api.BookToc
import dev.protoflix.core.api.Wire
import kotlinx.serialization.Serializable
import kotlin.math.floor
import kotlin.math.max
import kotlin.math.min
import kotlin.math.roundToInt

/*
 * How a book is shown, as the site shows it (web/src/features/books/look.ts), kept on each device: a phone and a
 * television do not want the same letters.
 */

/** Paper, ink and what goes with them; the reader's bars take them too. */
enum class Paper(val paper: Long, val ink: Long, val soft: Long, val accent: Long, val raise: Long, val dim: Long, val isDark: Boolean) {
    light(0xFFFBFAF7, 0xFF1D1C1A, 0xFFC9C5BB, 0xFF8A4A12, 0xFFFFFFFF, 0xFF625E55, false),
    sepia(0xFFF2E6CF, 0xFF3B2D1D, 0xFFCDB993, 0xFF8A3F0A, 0xFFFAF1DF, 0xFF6D5A40, false),
    sage(0xFFE3EADF, 0xFF24301F, 0xFFB3C2AB, 0xFF2F6B3A, 0xFFEFF4EC, 0xFF51604A, false),
    dark(0xFF121214, 0xFFCFCFD3, 0xFF45454C, 0xFFE6AD78, 0xFF1C1C1F, 0xFFA3A3AA, true),
    night(0xFF000000, 0xFFB3A797, 0xFF3A352E, 0xFFD9925A, 0xFF14120F, 0xFF94897A, true),
}

@Serializable
data class Look(
    val paper: Paper = Paper.dark,
    /** Percent of the usual size. */
    val size: Int = 100,
    val font: BookFont = BookFont.book,
    val line: Spacing = Spacing.normal,
    val margin: Margin = Margin.medium,
    val align: Align = Align.book,
    /** The text runs in one column instead of turning by pages. */
    val scroll: Boolean = false,
    /** Two pages side by side, where the screen is wide enough. */
    val spread: Boolean = false,
    /** Letters set apart. */
    val airy: Boolean = false,
    /** Three lines in the light, the others behind a veil. */
    val ruler: Boolean = false,
    /** Both edges turn the page forward. */
    val oneHand: Boolean = false,
    val turn: Turn = Turn.slide,
    /** How bright the page is: 1 leaves it alone. */
    val bright: Float = 1f,
    /** A PDF's pages in light on dark. */
    val invert: Boolean = false,
    /** A PDF on a television: as wide as the screen allows, a whole page, or two. */
    val fit: Fit = Fit.width,
) {
    enum class BookFont(val family: String) {
        book(""),
        serif("Charter, Georgia, 'Noto Serif', serif"),
        sans("system-ui, Roboto, 'Noto Sans', sans-serif"),
    }
    enum class Spacing(val height: Double) { tight(1.35), normal(1.6), loose(1.9) }
    enum class Margin(val share: Double) { small(0.035), medium(0.07), large(0.12) }
    enum class Align { book, start, justify }
    enum class Turn { slide, fade, none }
    enum class Fit { width, page, two }

    fun bigger() = copy(size = min(SIZES.last, size + SIZE_STEP))
    fun smaller() = copy(size = max(SIZES.first, size - SIZE_STEP))

    fun write(): String = Wire.encodeToString(serializer(), this)

    companion object {
        val SIZES = 70..220
        const val SIZE_STEP = 10
        const val DIMMEST = 0.35f

        /** What was kept, whatever it holds: anything unknown gives the usual look back. */
        fun read(raw: String?, usual: Look = Look()): Look {
            val l = raw?.let { runCatching { Wire.decodeFromString(serializer(), it) }.getOrNull() } ?: return usual
            return l.copy(size = l.size.coerceIn(SIZES), bright = if (l.bright.isNaN()) 1f else l.bright.coerceIn(DIMMEST, 1f))
        }
    }
}

/** From how far a page is read: the letters of a television are bigger. */
enum class Screen(internal val letters: Double, internal val top: Int) { Phone(17.0, 12), Tablet(19.0, 24), Tv(23.0, 34) }

/** What the page of a chapter reads (`settings` in frame/epub.js). */
@Serializable
data class FrameSettings(
    val paged: Boolean,
    val columns: Int,
    val size: Double,
    val line: Double,
    val forceLine: Boolean,
    val family: String,
    val align: String,
    val side: Int,
    val top: Int,
    val paper: String,
    val ink: String,
    val soft: String,
    val accent: String,
    val dark: Boolean,
    val recolor: Boolean,
    val airy: Boolean,
    val ruler: Boolean,
    val oneHand: Boolean,
    val turn: String,
    val nextLabel: String,
    val hasNext: Boolean,
    val auto: Int = 0,
)

/** The page's measures for a room [width] CSS pixels wide. */
fun frameSettings(l: Look, width: Int, screen: Screen, nextLabel: String, hasNext: Boolean): FrameSettings {
    val size = screen.letters * l.size / 100
    // About 68 letters to a line, whatever the size of the letters.
    val measure = size * 34
    val margin = (l.margin.share * min(width, 900)).roundToInt() + if (screen == Screen.Phone) 4 else 0
    val columns = if (!l.scroll && l.spread && !l.ruler && width >= 2 * size * 17) 2 else 1
    fun css(c: Long) = "#" + (c and 0xFFFFFF).toString(16).padStart(6, '0')
    return FrameSettings(
        paged = !l.scroll, columns = columns, size = size, line = l.line.height, forceLine = l.line != Look.Spacing.normal, family = l.font.family,
        align = l.align.name, side = if (columns == 2) margin else max(margin, ((width - measure) / 2).roundToInt()), top = screen.top,
        paper = css(l.paper.paper), ink = css(l.paper.ink), soft = css(l.paper.soft), accent = css(l.paper.accent), dark = l.paper.isDark,
        // On white paper a book keeps its own colours.
        recolor = l.paper != Paper.light,
        airy = l.airy, ruler = l.ruler, oneHand = l.oneHand, turn = l.turn.name, nextLabel = nextLabel, hasNext = hasNext,
    )
}

/* ---------- where one is ---------- */

/** A place to go to: at [offset], at an [anchor] of the chapter, or at its [end]. [turn]: reached by turning a page, 1 or -1. */
data class Target(val place: Int, val offset: Int = 0, val anchor: String? = null, val end: Boolean = false, val turn: Int = 0)

/** Chapters weigh what they hold; those of a book of pictures alone, the same each. */
private fun weights(lengths: List<Int>): List<Long> =
    if (lengths.sumOf { it.toLong() } < lengths.size * 40L) lengths.map { 1L } else lengths.map { max(it, 1).toLong() }

fun percentAt(lengths: List<Int>, chapter: Int, offset: Int): Double {
    val w = weights(lengths)
    val total = w.sum()
    if (total == 0L) return 0.0
    val length = lengths.getOrElse(chapter) { 0 }
    val inside = if (length > 0) min(1.0, offset.toDouble() / length) * w[chapter] else 0.0
    return min(1.0, (w.take(chapter).sum() + inside) / total)
}

fun placeAt(lengths: List<Int>, percent: Double): Target {
    val w = weights(lengths)
    var left = percent.coerceIn(0.0, 1.0) * w.sum()
    for (i in w.indices) {
        if (left < w[i] || i == w.lastIndex) return Target(i, floor(min(1.0, left / w[i]) * lengths[i]).toInt())
        left -= w[i]
    }
    return Target(0)
}

/** Of a PDF: its last page is the whole of it. */
fun pagePercent(page: Int, pages: Int): Double = if (pages <= 1) 1.0 else (page.toDouble() / (pages - 1)).coerceIn(0.0, 1.0)
fun pageAt(percent: Double, pages: Int): Int = (percent.coerceIn(0.0, 1.0) * max(0, pages - 1)).roundToInt()

data class TocLine(val title: String, val chapter: Int, val offset: Int, val depth: Int)

fun flatten(toc: List<BookToc>, depth: Int = 0): List<TocLine> =
    toc.flatMap { listOf(TocLine(it.title, it.chapter, it.offset, depth)) + flatten(it.children, depth + 1) }

/** The entry one is under: the last that starts at or before this place; -1 before the first. */
fun entryAt(lines: List<TocLine>, place: Int, offset: Int): Int {
    var found = -1
    lines.forEachIndexed { i, l ->
        if (l.chapter < 0 || l.chapter > place || (l.chapter == place && l.offset > offset)) return@forEachIndexed
        val f = lines.getOrNull(found)
        if (f == null || l.chapter > f.chapter || (l.chapter == f.chapter && l.offset >= f.offset)) found = i
    }
    return found
}

/** Down (or back up) a page taller than the [room]: the new top, or null when it is time to turn it. */
fun alongPage(top: Float, height: Float, room: Float, by: Int): Float? {
    val last = max(0f, height - room)
    return when {
        by > 0 -> if (top >= last - 4) null else min(last, top + room * 0.86f)
        else -> if (top <= 4) null else max(0f, top - room * 0.86f)
    }
}

/** 43, never 100 before the end nor 0 once begun. */
fun percentShown(p: Double): Int = if (p >= 1) 100 else min(99, max(if (p > 0) 1 else 0, floor(p * 100).toInt()))
