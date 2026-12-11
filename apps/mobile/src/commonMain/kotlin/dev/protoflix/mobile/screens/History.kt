package dev.protoflix.mobile.screens

import dev.protoflix.mobile.ui.shownTitle
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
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
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.HistoryEntry
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.cancel
import dev.protoflix.mobile.res.history_at
import dev.protoflix.mobile.res.history_clear
import dev.protoflix.mobile.res.history_clear_all
import dev.protoflix.mobile.res.history_clear_question
import dev.protoflix.mobile.res.history_cleared
import dev.protoflix.mobile.res.history_count
import dev.protoflix.mobile.res.history_earlier
import dev.protoflix.mobile.res.history_empty
import dev.protoflix.mobile.res.history_empty_text
import dev.protoflix.mobile.res.history_episode
import dev.protoflix.mobile.res.history_more
import dev.protoflix.mobile.res.history_rewatch
import dev.protoflix.mobile.res.history_title
import dev.protoflix.mobile.res.history_today
import dev.protoflix.mobile.res.history_watched
import dev.protoflix.mobile.res.history_week
import dev.protoflix.mobile.res.history_yesterday
import dev.protoflix.mobile.res.months
import dev.protoflix.mobile.res.weekdays
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.dayStart
import dev.protoflix.mobile.ui.duration
import dev.protoflix.mobile.ui.epochOf
import dev.protoflix.mobile.ui.errorText
import dev.protoflix.mobile.ui.hourMinute
import dev.protoflix.mobile.ui.localMoment
import dev.protoflix.mobile.ui.nowMs
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.rise
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringArrayResource
import org.jetbrains.compose.resources.stringResource

/*
 * What the account watched to the end, as the web's /historique: by day, the latest first, each one to watch again or
 * to open. Clearing it keeps every title's position and "watched" mark (the server's DELETE /me/history).
 */

private enum class Day { Today, Yesterday, Week, Earlier }

private fun dayOf(epochMs: Long, today: Long): Day = when {
    epochMs >= today -> Day.Today
    epochMs >= today - 86_400_000L -> Day.Yesterday
    epochMs >= today - 6 * 86_400_000L -> Day.Week
    else -> Day.Earlier
}

/** The pages read so far, and whether more follow. */
private class Pages {
    var rows by mutableStateOf<List<HistoryEntry>?>(null)
    var next by mutableStateOf<String?>(null)
    var error by mutableStateOf<Throwable?>(null)
    var busy by mutableStateOf(false)
}

@Composable
fun HistoryScreen() {
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val pages = remember(session.account?.id) { Pages() }
    var attempt by remember { mutableStateOf(0) }
    var confirm by remember { mutableStateOf(false) }
    var cleared by remember { mutableStateOf(false) }

    LaunchedEffect(attempt) {
        pages.error = null
        try {
            val p = api.history()
            pages.rows = p.items
            pages.next = p.next_cursor
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            pages.error = e
        }
    }
    fun more() {
        val cursor = pages.next ?: return
        if (pages.busy) return
        pages.busy = true
        scope.launch {
            try {
                val p = api.history(cursor)
                pages.rows = pages.rows.orEmpty() + p.items
                pages.next = p.next_cursor
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                pages.error = e
            } finally {
                pages.busy = false
            }
        }
    }
    fun clear() {
        if (pages.busy) return
        pages.busy = true
        scope.launch {
            try {
                api.clearHistory()
                pages.rows = emptyList()
                pages.next = null
                confirm = false
                cleared = true
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                pages.error = e
            } finally {
                pages.busy = false
            }
        }
    }

    val rows = pages.rows
    val today = remember { dayStart(nowMs()) }
    val groups = remember(rows) {
        // Today first, then Yesterday, the week, earlier: the order of Day. A common sort (toSortedMap is the JVM's only,
        // and stopped the iOS build); associate keeps that order.
        rows.orEmpty().groupBy { dayOf(epochOf(it.watched_at) ?: 0L, today) }.entries.sortedBy { it.key.ordinal }.associate { it.key to it.value }
    }

    LazyColumn(
        Modifier.fillMaxSize().drawBehind {
            drawRect(Brush.verticalGradient(0f to Tok.HueSeries.copy(alpha = 0.4f), 1f to Tok.Bg, startY = 0f, endY = 300.dp.toPx()))
        },
        contentPadding = PaddingValues(bottom = Tok.Sp10),
    ) {
        item(key = "head") {
            Column(Modifier.windowInsetsPadding(WindowInsets.statusBars)) {
                Row(Modifier.padding(start = Tok.Sp1, top = Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
                    IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
                }
                Column(Modifier.padding(start = Tok.Gutter + 2.dp, end = Tok.Gutter, top = Tok.Sp2, bottom = Tok.Sp5)) {
                    T(stringResource(Res.string.history_title), Type.Hero)
                    if (!rows.isNullOrEmpty()) {
                        val n = rows.size
                        val count = n.toString() + if (pages.next != null) "+" else ""
                        T(pluralStringResource(Res.plurals.history_count, n, count), Type.Small, Tok.TextMuted, modifier = Modifier.padding(top = Tok.Sp1))
                        Spacer(Modifier.height(Tok.Sp4))
                        if (confirm) {
                            Column(Modifier.fillMaxWidth().background(Tok.Surface2, Tok.RLg).padding(Tok.Sp4)) {
                                T(stringResource(Res.string.history_clear_question), Type.Small, Tok.TextSecondary)
                                Spacer(Modifier.height(Tok.Sp3))
                                Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                                    Button(stringResource(Res.string.history_clear), { clear() }, Modifier.weight(1f), kind = ButtonKind.Contrast, busy = pages.busy)
                                    Button(stringResource(Res.string.cancel), { confirm = false }, Modifier.weight(1f))
                                }
                            }
                        } else {
                            Button(stringResource(Res.string.history_clear_all), { confirm = true }, icon = Icons.Trash)
                        }
                    }
                }
            }
        }
        val error = pages.error
        when {
            rows == null && error != null -> item(key = "failed") { Failure(error, { attempt++ }) }
            rows == null -> item(key = "wait") { Box(Modifier.fillMaxWidth().height(200.dp)) { CenteredSpinner() } }
            rows.isEmpty() -> item(key = "empty") {
                Column(Modifier.fillMaxWidth().padding(horizontal = Tok.Gutter, vertical = Tok.Sp10), horizontalAlignment = Alignment.CenterHorizontally) {
                    Icon(Icons.History, size = 40.dp, tint = Tok.TextDim)
                    Spacer(Modifier.height(Tok.Sp3))
                    T(stringResource(Res.string.history_empty), Type.Heading)
                    Spacer(Modifier.height(Tok.Sp2))
                    T(stringResource(if (cleared) Res.string.history_cleared else Res.string.history_empty_text), Type.Body, Tok.TextMuted, align = TextAlign.Center)
                }
            }
            else -> {
                var order = 0
                groups.forEach { (day, entries) ->
                    item(key = "day:$day") {
                        T(dayLabel(day), Type.Section, modifier = Modifier.padding(start = Tok.Gutter + 2.dp, end = Tok.Gutter, top = Tok.Sp3, bottom = Tok.Sp3))
                    }
                    items(entries, key = { it.item.id + "@" + it.watched_at }) { h ->
                        val i = order++
                        Entry(h, day, Modifier.rise(minOf(i, 12)))
                    }
                }
                if (error != null) item(key = "failed-more") { T(errorText(error), Type.Small, Tok.Danger, align = TextAlign.Center, modifier = Modifier.fillMaxWidth().padding(Tok.Sp4)) }
                if (pages.next != null) item(key = "more") {
                    Box(Modifier.fillMaxWidth().padding(top = Tok.Sp4), contentAlignment = Alignment.Center) {
                        Button(stringResource(Res.string.history_more), { more() }, busy = pages.busy)
                    }
                }
            }
        }
    }
}

@Composable
private fun dayLabel(day: Day): String = stringResource(
    when (day) {
        Day.Today -> Res.string.history_today
        Day.Yesterday -> Res.string.history_yesterday
        Day.Week -> Res.string.history_week
        Day.Earlier -> Res.string.history_earlier
    },
)

/** "à 21:14" today and yesterday; "lundi 24 novembre" before. */
@Composable
private fun whenText(iso: String?, day: Day): String? {
    val ms = epochOf(iso) ?: return null
    if (day == Day.Today || day == Day.Yesterday) return stringResource(Res.string.history_at, hourMinute(ms))
    val m = localMoment(ms)
    val weekdays = stringArrayResource(Res.array.weekdays)
    val months = stringArrayResource(Res.array.months)
    return "${weekdays.getOrElse(m.weekday - 1) { "" }} ${m.day} ${months.getOrElse(m.month - 1) { "" }}".trim()
}

/** One viewing: its picture to watch it again, its name to open it. */
@Composable
private fun Entry(h: HistoryEntry, day: Day, modifier: Modifier) {
    val nav = LocalNav.current
    val base = LocalSession.current.server.orEmpty()
    val it = h.item
    val episode = it.kind == "episode"
    val name = if (episode) h.parent_title ?: it.title else it.title
    val play = { nav.open(Route.Player(it.id, h.parent_id.takeIf { episode }, fromStart = true)) }
    Row(
        modifier.fillMaxWidth().press(name) { nav.open(Route.Title(h.parent_id ?: it.id)) }.padding(horizontal = Tok.Gutter, vertical = Tok.Sp2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(
            Modifier.width(136.dp).aspectRatio(16f / 9f).shadow(8.dp, Tok.RMd).clip(Tok.RMd)
                .press(stringResource(Res.string.history_rewatch, name), onClick = play),
        ) {
            Art(artUrl(base, it.backdrop?.url, ArtWidth.Small), Modifier.fillMaxSize(), hueOf(it.kind), key = it.id)
            Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.18f)))
            Box(Modifier.align(Alignment.Center).size(34.dp).background(Color.Black.copy(alpha = 0.55f), Tok.RPill), contentAlignment = Alignment.Center) {
                Icon(Icons.RotateCcw, size = 16.dp)
            }
        }
        Spacer(Modifier.width(Tok.Sp4))
        Column(Modifier.weight(1f)) {
            T(name, Type.Label, maxLines = 2)
            val s = h.season_number
            val e = it.index_number
            if (episode && s != null && e != null) T(stringResource(Res.string.history_episode, s, e, it.shownTitle()), Type.Small, Tok.TextSecondary, maxLines = 1)
            Spacer(Modifier.height(Tok.Sp1))
            FlowRow(verticalArrangement = Arrangement.Center) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Check, size = 12.dp, tint = Tok.Success)
                    Spacer(Modifier.width(3.dp))
                    T(stringResource(Res.string.history_watched), Type.Caption, Tok.Success)
                }
                val rest = listOfNotNull(whenText(h.watched_at, day), it.duration_ms?.takeIf { !episode && it > 0 }?.let { duration(it) })
                if (rest.isNotEmpty()) T(" · " + rest.joinToString(" · "), Type.Caption, Tok.TextMuted)
            }
        }
    }
}
