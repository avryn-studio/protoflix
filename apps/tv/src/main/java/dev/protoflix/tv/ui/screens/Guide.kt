package dev.protoflix.tv.ui.screens

import androidx.compose.ui.graphics.drawscope.clipRect
import androidx.compose.ui.draw.drawWithContent
import androidx.compose.ui.zIndex
import android.view.KeyEvent as NativeKey
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Channel
import dev.protoflix.core.api.TvProgramme
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalRailFocus
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.fadeEdges
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.focusKey
import dev.protoflix.tv.ui.design.focusRing
import dev.protoflix.tv.ui.player.hourOf
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.time.Instant
import java.time.temporal.ChronoUnit

/*
 * The guide. Like the home, it holds focus once and answers the remote itself: a press changes one
 * state, so holding a direction through hundreds of channels costs no focus search. Only the rows
 * on screen exist, and only the programmes in the visible hours of those.
 */

private const val HOUR_MS = 3_600_000L
private const val HALF_HOUR_MS = HOUR_MS / 2
private const val SPAN_MS = 3 * HOUR_MS
private const val LOOK_BACK_MS = HOUR_MS
private const val LOOK_AHEAD_MS = 6 * HOUR_MS
private val ChannelColumn = 250.dp
private val SpanWidth = 1470.dp
private val RowHeight = 76.dp

/** A programme with its times read, sorted within its channel. */
@Immutable
internal data class Slot(val startMs: Long, val endMs: Long, val programme: TvProgramme)

/** The guide by channel. Unreadable or empty slots are dropped; overlaps keep the order of their starts. */
internal fun slotsByChannel(programmes: List<TvProgramme>): Map<String, List<Slot>> =
    programmes.mapNotNull { p ->
        val start = runCatching { Instant.parse(p.start).toEpochMilli() }.getOrNull() ?: return@mapNotNull null
        val end = runCatching { Instant.parse(p.end).toEpochMilli() }.getOrNull() ?: return@mapNotNull null
        if (end > start) p.channel_id to Slot(start, end, p) else null
    }.groupBy({ it.first }, { it.second }).mapValues { (_, v) -> v.sortedBy { it.startMs } }

internal fun slotAt(slots: List<Slot>, at: Long): Slot? = slots.firstOrNull { at >= it.startMs && at < it.endMs }

/** Where the remote lands going right: the next programme's start, or an hour on where the guide says nothing. */
internal fun cursorAfter(slots: List<Slot>, at: Long): Long =
    slots.firstOrNull { it.startMs > at }?.startMs ?: (at + HOUR_MS)

/** Going left: the start of the programme before, or an hour back where the guide says nothing. */
internal fun cursorBefore(slots: List<Slot>, at: Long): Long {
    val here = slotAt(slots, at)
    val before = slots.lastOrNull { it.endMs <= (here?.startMs ?: at) }
    return before?.startMs ?: (at - HOUR_MS)
}

/** Half-hour start of the visible hours, moved only as far as needed to keep the cursor in them. */
internal fun originFor(origin: Long, cursor: Long): Long = when {
    cursor < origin -> cursor - Math.floorMod(cursor, HALF_HOUR_MS)
    cursor >= origin + SPAN_MS - HALF_HOUR_MS -> (cursor - Math.floorMod(cursor, HALF_HOUR_MS)) - SPAN_MS + 2 * HALF_HOUR_MS
    else -> origin
}

@Composable
fun GuideView(channels: List<Channel>, tabs: FocusRequester, modifier: Modifier = Modifier) {
    val session = LocalSession.current
    val now = remember { System.currentTimeMillis() }
    // Close to a megabyte of programmes for the line-up: held while the guide is open, never kept with the replies.
    var loaded by remember { mutableStateOf<Load<Map<String, List<Slot>>>>(Load.Loading) }
    LaunchedEffect(Unit) {
        val from = Instant.ofEpochMilli(now - LOOK_BACK_MS).truncatedTo(ChronoUnit.SECONDS).toString()
        val to = Instant.ofEpochMilli(now + LOOK_AHEAD_MS).truncatedTo(ChronoUnit.SECONDS).toString()
        loaded = try {
            val programmes = session.api!!.guide(from, to)
            Load.Ready(withContext(Dispatchers.Default) { slotsByChannel(programmes) })
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Load.Failed(e)
        }
    }
    when (val l = loaded) {
        Load.Loading -> Box(modifier.fillMaxSize())
        is Load.Failed -> ErrorPage(l.error)
        is Load.Ready -> GuideGrid(channels, l.value, now, tabs, modifier)
    }
}

@Composable
private fun GuideGrid(channels: List<Channel>, slots: Map<String, List<Slot>>, now: Long, tabs: FocusRequester, modifier: Modifier) {
    val nav = LocalNav.current
    val rail = LocalRailFocus.current
    var row by remember { mutableIntStateOf(0) }
    var cursor by remember { mutableLongStateOf(now) }
    var origin by remember { mutableLongStateOf(originFor(now - Math.floorMod(now, HALF_HOUR_MS), now)) }
    var focused by remember { mutableStateOf(false) }
    val list = rememberLazyListState()
    LaunchedEffect(row) { list.scrollToItem((row - 2).coerceAtLeast(0)) }

    val channel = channels.getOrNull(row)
    val here = channel?.let { slots[it.id] }.orEmpty()
    val selected = slotAt(here, cursor)

    Column(
        modifier
            .fillMaxSize()
            .onFocusChanged { focused = it.isFocused }
            .focusKey("guide")
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                when (e.nativeKeyEvent.keyCode) {
                    NativeKey.KEYCODE_DPAD_UP -> {
                        if (row > 0) row-- else runCatching { tabs.requestFocus() }
                        true
                    }
                    NativeKey.KEYCODE_DPAD_DOWN -> {
                        if (row < channels.lastIndex) row++
                        true
                    }
                    NativeKey.KEYCODE_DPAD_RIGHT -> {
                        val next = cursorAfter(here, cursor)
                        if (next <= now + LOOK_AHEAD_MS) { cursor = next; origin = originFor(origin, cursor) }
                        true
                    }
                    NativeKey.KEYCODE_DPAD_LEFT -> {
                        val before = cursorBefore(here, cursor).coerceAtLeast(now - LOOK_BACK_MS)
                        if (before < cursor) { cursor = before; origin = originFor(origin, cursor) } else runCatching { rail.requestFocus() }
                        true
                    }
                    NativeKey.KEYCODE_DPAD_CENTER, NativeKey.KEYCODE_ENTER, NativeKey.KEYCODE_MEDIA_PLAY, NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> {
                        if (e.nativeKeyEvent.repeatCount == 0) channel?.let { nav.push(Screen.LivePlayer(it.id, it.name)) }
                        true
                    }
                    else -> false
                }
            }
            .focusable(),
    ) {
        // What the remote rests on, in full. Fixed height: the rows never jump.
        Column(Modifier.height(150.dp).padding(end = Tok.SafeX), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            val p = selected?.programme
            T(p?.title ?: stringResource(R.string.live_no_programme), Type.H2, maxLines = 1)
            T(
                listOfNotNull(
                    channel?.name,
                    selected?.let { "${hourOf(it.programme.start).orEmpty()} – ${hourOf(it.programme.end).orEmpty()}" },
                    p?.subtitle?.takeIf { it.isNotBlank() },
                ).joinToString("  ·  "),
                Type.Small, Tok.TextSecondary, maxLines = 1,
            )
            p?.description?.takeIf { it.isNotBlank() }?.let { T(it, Type.Small, Tok.TextMuted, maxLines = 2) }
        }
        HoursRuler(origin)
        // A programme on air shows how far it is, in itself; the hour now crosses the grid, fine and a little faint over the titles.
        Box(Modifier.fillMaxSize().fadeEdges(end = 96.dp)) {
            LazyColumn(state = list, userScrollEnabled = false, contentPadding = PaddingValues(bottom = 40.dp)) {
                itemsIndexed(channels, key = { _, c -> c.id }, contentType = { _, _ -> "row" }) { i, c ->
                    GuideRow(c, slots[c.id].orEmpty(), origin, now, selected = if (i == row) selected else null, focused = focused && i == row, current = i == row)
                }
            }
            NowLine(now, origin)
        }
    }
}

private fun xOf(at: Long, origin: Long) = SpanWidth * ((at - origin).toFloat() / SPAN_MS)

@Composable
private fun HoursRuler(origin: Long) {
    Box(Modifier.fillMaxWidth().height(36.dp).padding(start = ChannelColumn)) {
        for (i in 0 until 6) {
            val at = origin + i * HALF_HOUR_MS
            T(hourOf(Instant.ofEpochMilli(at).toString()).orEmpty(), Type.Numbers, Tok.TextMuted, Modifier.offset(x = xOf(at, origin)), maxLines = 1)
        }
    }
}

@Composable
private fun NowLine(now: Long, origin: Long) {
    if (now < origin || now >= origin + SPAN_MS) return
    Box(Modifier.padding(start = ChannelColumn).offset(x = xOf(now, origin)).width(2.dp).fillMaxHeight().background(Tok.Accent.copy(alpha = 0.75f)))
}

@Composable
private fun GuideRow(c: Channel, slots: List<Slot>, origin: Long, now: Long, selected: Slot?, focused: Boolean, current: Boolean) {
    // The row in hand above the others, so the ring of its programme is not covered by the row under it.
    Row(Modifier.fillMaxWidth().height(RowHeight).zIndex(if (current) 1f else 0f), verticalAlignment = Alignment.CenterVertically) {
        Row(Modifier.width(ChannelColumn).padding(end = 14.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            T(c.number?.toString().orEmpty(), Type.Numbers, if (current) Tok.Text else Tok.TextMuted, Modifier.width(48.dp), maxLines = 1)
            Box(Modifier.size(52.dp).clip(Tok.RSm).background(Tok.Surface2).padding(7.dp), contentAlignment = Alignment.Center) {
                if (c.logo != null) Artwork(c.logo, c.id, ArtWidth.Small, Modifier.fillMaxSize(), scale = ContentScale.Fit, drawnBehind = false)
                else T(c.name.take(2), Type.Badge, maxLines = 1)
            }
            T(c.name, Type.Small, if (current) Tok.Text else Tok.TextSecondary, Modifier.weight(1f), maxLines = 1)
        }
        // Cut on the right only, where the hours go on: the ring of a programme at the left edge, above or below, stays whole.
        Box(Modifier.width(SpanWidth).fillMaxHeight().drawWithContent { clipRect(left = -Tok.RingRoom.toPx(), top = -Tok.RingRoom.toPx(), right = size.width, bottom = size.height + Tok.RingRoom.toPx()) { this@drawWithContent.drawContent() } }) {
            for (s in slots) {
                if (s.endMs <= origin || s.startMs >= origin + SPAN_MS) continue
                val isSelected = s === selected
                // A programme begun before the visible hours starts at their edge, its title whole.
                val left = xOf(maxOf(s.startMs, origin), origin)
                val width = xOf(s.endMs, origin) - left
                Box(
                    Modifier
                        .zIndex(if (isSelected) 1f else 0f)
                        .offset(x = left + 3.dp, y = 8.dp)
                        .size(width - 6.dp, RowHeight - 16.dp)
                        .focusRing({ isSelected && focused }, 10.dp)
                        .clip(Tok.RSm)
                        .background(
                            when {
                                isSelected -> Tok.SurfaceHover
                                s.endMs <= now -> Color.White.copy(alpha = 0.03f)
                                s.startMs <= now -> Tok.Surface3
                                else -> Tok.Surface2
                            },
                        )
                        .padding(horizontal = 12.dp),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    if (s.startMs <= now && now < s.endMs) {
                        val seen = ((now - s.startMs).toFloat() / (s.endMs - s.startMs)).coerceIn(0f, 1f)
                        Box(Modifier.align(Alignment.BottomStart).padding(bottom = 6.dp).fillMaxWidth(seen).height(3.dp).clip(Tok.RPill).background(Tok.Accent))
                    }
                    // A slot too narrow for a word says nothing rather than a fragment.
                    if (width > 110.dp) T(s.programme.title, Type.Small, if (s.endMs <= now) Tok.TextDim else Tok.Text, maxLines = 1)
                }
            }
        }
    }
}
