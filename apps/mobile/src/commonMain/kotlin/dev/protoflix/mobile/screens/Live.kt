package dev.protoflix.mobile.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.rememberScrollState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import dev.protoflix.core.api.Channel
import dev.protoflix.core.api.Recording
import dev.protoflix.core.api.TvProgramme
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.live_all_channels
import dev.protoflix.mobile.res.live_empty
import dev.protoflix.mobile.res.live_featured
import dev.protoflix.mobile.res.live_guide
import dev.protoflix.mobile.res.live_left
import dev.protoflix.mobile.res.live_next
import dev.protoflix.mobile.res.live_no_programme
import dev.protoflix.mobile.res.live_now
import dev.protoflix.mobile.res.live_on_air
import dev.protoflix.mobile.res.live_recording_running
import dev.protoflix.mobile.res.live_recordings
import dev.protoflix.mobile.res.live_title
import dev.protoflix.mobile.res.live_today
import dev.protoflix.mobile.res.live_tomorrow
import dev.protoflix.mobile.res.live_watch
import dev.protoflix.mobile.res.theme_all
import dev.protoflix.mobile.res.theme_docs
import dev.protoflix.mobile.res.theme_general
import dev.protoflix.mobile.res.theme_iptv
import dev.protoflix.mobile.res.theme_international
import dev.protoflix.mobile.res.theme_kids
import dev.protoflix.mobile.res.theme_music
import dev.protoflix.mobile.res.theme_news
import dev.protoflix.mobile.res.theme_regional
import dev.protoflix.mobile.res.theme_sport
import dev.protoflix.mobile.res.theme_tnt
import dev.protoflix.mobile.res.weekdays
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.CenteredSpinner
import dev.protoflix.mobile.ui.Failure
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Motion
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Scene
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.dayStart
import dev.protoflix.mobile.ui.epochOf
import dev.protoflix.mobile.ui.hourMinute
import dev.protoflix.mobile.ui.localMoment
import dev.protoflix.mobile.ui.nowMs
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.rememberLoad
import dev.protoflix.mobile.ui.rememberTone
import dev.protoflix.mobile.ui.rise
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import org.jetbrains.compose.resources.stringArrayResource
import org.jetbrains.compose.resources.stringResource
import kotlin.time.Instant

/*
 * Live TV on the phone, on the TV's grammar (apps/tv/.../screens/Live.kt, Guide.kt): what is on now, the guide, the
 * box's recordings. A touch on a channel opens it full screen, from its live edge.
 */

private const val MINUTE_MS = 60_000L
private const val HOUR_MS = 60 * MINUTE_MS
private const val HALF_HOUR_MS = 30 * MINUTE_MS
private const val LOOK_BACK_MS = HOUR_MS
private const val LOOK_AHEAD_MS = 6 * HOUR_MS

/** Width of one hour in the guide. */
private val HourWidth = 240.dp
private val ChannelColumn = 76.dp
private val GuideRow = 64.dp

/** The themes of the line-up, in the site's order, only those it really has. */
internal fun themesOf(channels: List<Channel>): List<String> {
    val present = channels.mapNotNull { it.category }.toSet()
    return listOf("tnt", "entertainment", "news", "sport", "discovery", "kids", "music", "regional", "international", "iptv").filter { it in present }
}

/** How far through its slot a programme is, from 0 to 1; null when the guide does not say. */
internal fun programmeProgress(p: TvProgramme?, now: Long): Float? {
    val start = epochOf(p?.start) ?: return null
    val end = epochOf(p?.end) ?: return null
    if (end <= start) return null
    return ((now - start).toFloat() / (end - start)).coerceIn(0f, 1f)
}

/** Minutes left in a programme, from its end. */
internal fun minutesLeft(p: TvProgramme?, now: Long): Int? {
    val end = epochOf(p?.end) ?: return null
    return (((end - now) + 59_999) / MINUTE_MS).toInt().coerceAtLeast(0)
}

@Composable
private fun themeName(theme: String): String = stringResource(
    when (theme) {
        "tnt" -> Res.string.theme_tnt
        "entertainment" -> Res.string.theme_general
        "news" -> Res.string.theme_news
        "sport" -> Res.string.theme_sport
        "discovery" -> Res.string.theme_docs
        "kids" -> Res.string.theme_kids
        "music" -> Res.string.theme_music
        "regional" -> Res.string.theme_regional
        "international" -> Res.string.theme_international
        "iptv" -> Res.string.theme_iptv
        else -> Res.string.theme_all
    },
)

/** The line-up with what is on now and next, asked again each minute while shown: programmes end. */
@Composable
internal fun rememberChannels(): Pair<List<Channel>?, Load<List<Channel>>> {
    val api = LocalSession.current.api
    val loaded = rememberLoad("live:channels") { api?.channels().orEmpty() }
    var refreshed by remember { mutableStateOf<List<Channel>?>(null) }
    LaunchedEffect(api) {
        while (true) {
            delay(MINUTE_MS)
            runCatching { api?.channels() }.getOrNull()?.let { refreshed = it }
        }
    }
    return (refreshed ?: (loaded.state as? Load.Ready)?.value) to loaded.state
}

/** The clock of the page, a tick a minute: progress bars and "minutes left" move with it. */
@Composable
internal fun rememberMinuteClock(): Long {
    var now by remember { mutableLongStateOf(nowMs()) }
    LaunchedEffect(Unit) {
        while (true) {
            delay(MINUTE_MS - now % MINUTE_MS)
            now = nowMs()
        }
    }
    return now
}

@Composable
fun LiveScreen() {
    val session = LocalSession.current
    val api = session.api ?: return
    val (channels, state) = rememberChannels()
    val recorded = rememberLoad("live:recordings") { runCatching { api.recordings() }.getOrDefault(emptyList()) }
    val recordings = (recorded.state as? Load.Ready)?.value.orEmpty()
    var view by rememberSaveable { mutableStateOf("now") }
    val now = rememberMinuteClock()

    // The room takes the colour of what is on the first channel with a picture, as the home does with what was watched.
    val lead = channels?.firstOrNull { it.now?.image != null }
    val base = session.server.orEmpty()
    val tone by rememberTone(artUrl(base, lead?.now?.image, ArtWidth.Small), lead?.id ?: "live")

    Column(
        Modifier.fillMaxSize().drawBehind {
            drawRect(Brush.verticalGradient(0f to tone.copy(alpha = 0.9f), 1f to Tok.Bg, startY = 0f, endY = 360.dp.toPx()))
        }.windowInsetsPadding(WindowInsets.statusBars),
    ) {
        Row(Modifier.padding(start = Tok.Gutter + 2.dp, end = Tok.Gutter, top = Tok.Sp6, bottom = Tok.Sp4), verticalAlignment = Alignment.CenterVertically) {
            T(stringResource(Res.string.live_title), Type.Hero, maxLines = 1, modifier = Modifier.weight(1f, fill = false))
            Spacer(Modifier.width(Tok.Sp3))
            OnAir()
        }
        Row(Modifier.padding(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
            Segment(stringResource(Res.string.live_now), view == "now") { view = "now" }
            Segment(stringResource(Res.string.live_guide), view == "guide") { view = "guide" }
            if (recordings.isNotEmpty()) Segment(stringResource(Res.string.live_recordings), view == "recordings") { view = "recordings" }
        }
        Spacer(Modifier.height(Tok.Sp4))
        when {
            channels == null -> (state as? Load.Failed)?.let { Failure(it.error, {}) } ?: CenteredSpinner()
            channels.isEmpty() -> Column(Modifier.fillMaxWidth().padding(top = Tok.Sp10), horizontalAlignment = Alignment.CenterHorizontally) {
                Icon(Icons.Radio, size = 40.dp, tint = Tok.TextDim)
                Spacer(Modifier.height(Tok.Sp3))
                T(stringResource(Res.string.live_empty), Type.Body, Tok.TextMuted)
            }
            view == "guide" -> Guide(channels)
            view == "recordings" && recordings.isNotEmpty() -> Recordings(recordings)
            else -> OnNow(channels, now)
        }
    }
}

/** "En direct", with a slow pulse: the page is alive. White, not red: red is the brand's alone. */
@Composable
internal fun OnAir(modifier: Modifier = Modifier) {
    val pulse by rememberInfiniteTransition(label = "air").animateFloat(0.35f, 1f, infiniteRepeatable(tween(1100), RepeatMode.Reverse), label = "air")
    Row(
        modifier.background(Color.White.copy(alpha = 0.12f), Tok.RPill).padding(horizontal = 10.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(7.dp).graphicsLayer { alpha = pulse }.background(Color.White, Tok.RPill))
        Spacer(Modifier.width(6.dp))
        T(stringResource(Res.string.live_on_air).uppercase(), Type.Caption.copy(fontWeight = FontWeight.Bold, letterSpacing = androidx.compose.ui.unit.TextUnit(0.8f, androidx.compose.ui.unit.TextUnitType.Sp)), maxLines = 1)
    }
}

@Composable
internal fun Segment(label: String, on: Boolean, onClick: () -> Unit) {
    val bg by androidx.compose.animation.animateColorAsState(if (on) Color.White else Color.White.copy(alpha = 0.1f), tween(Motion.Fast), label = "seg")
    Box(
        Modifier.heightIn(min = 40.dp).clip(Tok.RPill).background(bg).clickable(role = Role.Tab, onClickLabel = label, onClick = onClick).padding(horizontal = Tok.Sp4),
        contentAlignment = Alignment.Center,
    ) {
        T(label, Type.Label.copy(fontWeight = FontWeight.SemiBold), if (on) Color.Black else Tok.Text, maxLines = 1)
    }
}

/** The channel's logo on a tile, or its first letters. */
@Composable
internal fun ChannelMark(c: Channel, size: Dp, modifier: Modifier = Modifier) {
    val base = LocalSession.current.server.orEmpty()
    Box(modifier.size(size).clip(Tok.RMd).background(Tok.Surface2).padding(size / 7), contentAlignment = Alignment.Center) {
        val logo = artUrl(base, c.logo, ArtWidth.Small)
        if (logo != null) {
            AsyncImage(logo, c.name, Modifier.fillMaxSize(), contentScale = ContentScale.Fit)
        } else {
            T(c.name.take(2), Type.Label.copy(fontWeight = FontWeight.SemiBold), maxLines = 1)
        }
    }
}

/* ---------- On now ---------- */

@Composable
private fun OnNow(channels: List<Channel>, now: Long) {
    val nav = LocalNav.current
    val themes = remember(channels) { themesOf(channels) }
    var theme by rememberSaveable { mutableStateOf("all") }
    val shown = remember(channels, theme) { if (theme == "all") channels else channels.filter { it.category == theme } }
    val onAir = remember(shown) { shown.filter { it.now?.image != null }.take(10) }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = Tok.Sp10)) {
        if (themes.size > 1) {
            item(key = "themes") {
                LazyRow(contentPadding = PaddingValues(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                    item { Theme(stringResource(Res.string.theme_all), theme == "all") { theme = "all" } }
                    items(themes) { t -> Theme(themeName(t), theme == t) { theme = t } }
                }
            }
        }
        if (onAir.isNotEmpty()) {
            item(key = "onair") {
                Shelf(stringResource(Res.string.live_featured)) {
                    LazyRow(contentPadding = PaddingValues(horizontal = Tok.Gutter), horizontalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
                        itemsIndexed(onAir, key = { _, c -> c.id }) { i, c -> OnAirCard(c, now, Modifier.width(290.dp).rise(i)) { nav.open(Route.Channel(c.id, c.name)) } }
                    }
                }
            }
        }
        item(key = "all") {
            T(stringResource(Res.string.live_all_channels), Type.Section, modifier = Modifier.padding(start = Tok.Gutter + 2.dp, top = Tok.Sp8, bottom = Tok.Sp2))
        }
        itemsIndexed(shown, key = { _, c -> "row:" + c.id }) { i, c -> ChannelRow(c, now, Modifier.rise(i % 12)) { nav.open(Route.Channel(c.id, c.name)) } }
    }
}

@Composable
private fun Theme(label: String, on: Boolean, onClick: () -> Unit) {
    Box(
        Modifier.heightIn(min = 36.dp).clip(Tok.RPill)
            .background(if (on) Color.White.copy(alpha = 0.22f) else Color.Transparent)
            .then(if (on) Modifier else Modifier.background(Color.White.copy(alpha = 0.06f), Tok.RPill))
            .clickable(role = Role.Button, onClickLabel = label, onClick = onClick).padding(horizontal = Tok.Sp4),
        contentAlignment = Alignment.Center,
    ) { T(label, Type.Label, if (on) Tok.Text else Tok.TextSecondary, maxLines = 1) }
}

/** What is on, large: the programme's picture, the channel's mark, its title and how far it is. */
@Composable
private fun OnAirCard(c: Channel, now: Long, modifier: Modifier, onClick: () -> Unit) {
    val base = LocalSession.current.server.orEmpty()
    val p = c.now
    Column(modifier.press(c.name, onClick = onClick)) {
        Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).shadow(12.dp, Tok.RCard).clip(Tok.RCard)) {
            Scene(c.id, Modifier.fillMaxSize())
            AsyncImage(artUrl(base, p?.image, ArtWidth.Medium), p?.title, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
            Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0.45f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.85f))))
            ChannelMark(c, 40.dp, Modifier.padding(Tok.Sp3))
            Column(Modifier.align(Alignment.BottomStart).padding(Tok.Sp3)) {
                T(p?.title ?: c.name, Type.Title.copy(fontWeight = FontWeight.Bold), maxLines = 1)
                minutesLeft(p, now)?.let { T(stringResource(Res.string.live_left, it), Type.Caption, Tok.TextSecondary, maxLines = 1) }
            }
            programmeProgress(p, now)?.let { Progress(it, Modifier.align(Alignment.BottomStart)) }
        }
    }
}

@Composable
private fun Progress(fraction: Float, modifier: Modifier) {
    Box(modifier.fillMaxWidth().height(3.dp).background(Color.White.copy(alpha = 0.2f))) {
        Box(Modifier.fillMaxWidth(fraction).height(3.dp).background(Color.White))
    }
}

/** A channel in the list: its mark, what is on and how far, then what is next. */
@Composable
private fun ChannelRow(c: Channel, now: Long, modifier: Modifier, onClick: () -> Unit) {
    val p = c.now
    Row(
        modifier.fillMaxWidth().clickable(role = Role.Button, onClickLabel = c.name, onClick = onClick).padding(horizontal = Tok.Gutter, vertical = Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        ChannelMark(c, 56.dp)
        Spacer(Modifier.width(Tok.Sp4))
        Column(Modifier.weight(1f)) {
            T(listOfNotNull(c.number?.toString(), c.name).joinToString(" · "), Type.Caption, Tok.TextMuted, maxLines = 1)
            T(p?.title ?: stringResource(Res.string.live_no_programme), Type.Label.copy(fontWeight = FontWeight.SemiBold), if (p != null) Tok.Text else Tok.TextMuted, maxLines = 1)
            programmeProgress(p, now)?.let { f ->
                Spacer(Modifier.height(6.dp))
                Box(Modifier.fillMaxWidth().height(3.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.14f))) {
                    Box(Modifier.fillMaxWidth(f).height(3.dp).background(Color.White.copy(alpha = 0.85f), Tok.RPill))
                }
            }
            c.next?.let { n ->
                Spacer(Modifier.height(4.dp))
                T(stringResource(Res.string.live_next, epochOf(n.start)?.let(::hourMinute).orEmpty(), n.title), Type.Caption, Tok.TextMuted, maxLines = 1)
            }
        }
        minutesLeft(p, now)?.let {
            Spacer(Modifier.width(Tok.Sp3))
            T("${it} min", Type.Caption, Tok.TextMuted, maxLines = 1)
        }
    }
}

/* ---------- Guide ---------- */

/** A programme with its times read. */
private data class Slot(val p: TvProgramme, val start: Long, val end: Long)

@Composable
private fun Guide(channels: List<Channel>) {
    val api = LocalSession.current.api ?: return
    val opened = remember { nowMs() }
    val origin = remember { (opened - LOOK_BACK_MS).let { it - it % HALF_HOUR_MS } }
    val until = opened + LOOK_AHEAD_MS
    // Close to a megabyte for a full line-up: held while the guide is shown, never kept with the replies.
    var loaded by remember { mutableStateOf<Load<Map<String, List<Slot>>>>(Load.Loading) }
    var attempt by remember { mutableStateOf(0) }
    LaunchedEffect(attempt) {
        loaded = Load.Loading
        loaded = try {
            fun iso(ms: Long) = Instant.fromEpochMilliseconds(ms - ms % 1000).toString()
            val programmes = api.guide(iso(origin), iso(until))
            Load.Ready(
                programmes.mapNotNull { p -> val s = epochOf(p.start); val e = epochOf(p.end); if (s != null && e != null && e > s) Slot(p, s, e) else null }
                    .groupBy { it.p.channel_id }.mapValues { (_, v) -> v.sortedBy { it.start } },
            )
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            Load.Failed(e)
        }
    }
    when (val l = loaded) {
        Load.Loading -> CenteredSpinner()
        is Load.Failed -> Failure(l.error, { attempt++ })
        is Load.Ready -> GuideGrid(channels, l.value, origin, until)
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun GuideGrid(channels: List<Channel>, slots: Map<String, List<Slot>>, origin: Long, until: Long) {
    val nav = LocalNav.current
    val density = LocalDensity.current
    val now = rememberMinuteClock()
    val scroll = rememberScrollState()
    val total = HourWidth * ((until - origin).toFloat() / HOUR_MS)
    fun x(at: Long): Dp = HourWidth * ((at - origin).toFloat() / HOUR_MS)
    // Opens on now, a quarter of an hour before it in view.
    LaunchedEffect(Unit) { scroll.scrollTo(with(density) { x(now - 15 * MINUTE_MS).roundToPx() }.coerceAtLeast(0)) }
    var open by remember { mutableStateOf<Pair<Channel, Slot>?>(null) }

    Box(Modifier.fillMaxSize()) {
        LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = Tok.Sp10)) {
            stickyHeader(key = "hours") {
                Row(Modifier.fillMaxWidth().background(Tok.Bg.copy(alpha = 0.96f)).height(36.dp)) {
                    Box(Modifier.width(ChannelColumn).fillMaxHeight(), contentAlignment = Alignment.CenterStart) {
                        T(dayLabel(now), Type.Caption.copy(fontWeight = FontWeight.SemiBold), Tok.TextSecondary, maxLines = 1, modifier = Modifier.padding(start = Tok.Gutter))
                    }
                    Box(Modifier.weight(1f).fillMaxHeight().horizontalScroll(scroll)) {
                        Box(Modifier.width(total).fillMaxHeight()) {
                            var at = origin
                            while (at < until) {
                                T(hourMinute(at), Type.Caption, Tok.TextMuted, maxLines = 1, modifier = Modifier.offset(x = x(at) + 6.dp).align(Alignment.CenterStart))
                                at += HALF_HOUR_MS
                            }
                            NowLine(x(now))
                        }
                    }
                }
            }
            items(channels, key = { it.id }) { c ->
                Row(Modifier.fillMaxWidth().height(GuideRow)) {
                    Box(Modifier.width(ChannelColumn).fillMaxHeight().clickable(role = Role.Button, onClickLabel = c.name) { nav.open(Route.Channel(c.id, c.name)) }, contentAlignment = Alignment.Center) {
                        ChannelMark(c, 48.dp)
                    }
                    Box(Modifier.weight(1f).fillMaxHeight().horizontalScroll(scroll)) {
                        Box(Modifier.width(total).fillMaxHeight()) {
                            slots[c.id].orEmpty().forEach { s ->
                                val from = maxOf(s.start, origin)
                                val to = minOf(s.end, until)
                                if (to > from) {
                                    val airing = now in s.start until s.end
                                    Box(
                                        Modifier.offset(x = x(from)).width(x(to) - x(from)).fillMaxHeight().padding(2.dp)
                                            .clip(Tok.RMd)
                                            .background(if (airing) Color.White.copy(alpha = 0.16f) else Tok.Surface2)
                                            .clickable(role = Role.Button, onClickLabel = s.p.title) { open = c to s }
                                            .padding(horizontal = 10.dp, vertical = 8.dp),
                                    ) {
                                        Column {
                                            T(s.p.title, Type.Small.copy(fontWeight = FontWeight.SemiBold), if (airing) Tok.Text else Tok.TextSecondary, maxLines = 1)
                                            T(hourMinute(s.start), Type.Caption, Tok.TextMuted, maxLines = 1)
                                        }
                                    }
                                }
                            }
                            NowLine(x(now))
                        }
                    }
                }
            }
        }
        val o = open
        AnimatedVisibility(o != null, enter = fadeIn(tween(Motion.Fast)), exit = fadeOut(tween(Motion.Fast))) {
            Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.55f)).clickable(remember { MutableInteractionSource() }, null) { open = null })
        }
        AnimatedVisibility(
            o != null, Modifier.align(Alignment.BottomCenter),
            enter = slideInVertically(tween(Motion.Normal, easing = Motion.Cine)) { it }, exit = slideOutVertically(tween(Motion.Fast)) { it },
        ) {
            var last by remember { mutableStateOf(o) }
            if (o != null) last = o
            last?.let { (c, s) -> ProgrammeSheet(c, s, now, onWatch = { open = null; nav.open(Route.Channel(c.id, c.name)) }) }
        }
    }
}

@Composable
private fun NowLine(at: Dp) {
    Box(Modifier.offset(x = at - 1.dp).width(2.dp).fillMaxHeight().background(Color.White.copy(alpha = 0.85f)))
}

/** "Aujourd'hui", "Demain" or the day's name, for the guide's corner. */
@Composable
private fun dayLabel(at: Long): String {
    val today = dayStart(nowMs())
    val day = dayStart(at)
    val names = stringArrayResource(Res.array.weekdays)
    return when (day) {
        today -> stringResource(Res.string.live_today)
        today + 24 * HOUR_MS -> stringResource(Res.string.live_tomorrow)
        else -> names.getOrNull(localMoment(at).weekday - 1).orEmpty().replaceFirstChar { it.uppercase() }
    }
}

/** A programme touched in the guide: what it is, when, and the channel to open while it is on. */
@Composable
private fun ProgrammeSheet(c: Channel, s: Slot, now: Long, onWatch: () -> Unit) {
    val base = LocalSession.current.server.orEmpty()
    Column(
        Modifier.fillMaxWidth().clip(androidx.compose.foundation.shape.RoundedCornerShape(topStart = 28.dp, topEnd = 28.dp)).background(Tok.FloatBg)
            .clickable(remember { MutableInteractionSource() }, null) {}
            .windowInsetsPadding(WindowInsets.navigationBars).padding(Tok.Gutter),
    ) {
        Box(Modifier.align(Alignment.CenterHorizontally).size(width = 36.dp, height = 4.dp).background(Color.White.copy(alpha = 0.28f), Tok.RPill))
        Spacer(Modifier.height(Tok.Sp4))
        artUrl(base, s.p.image, ArtWidth.Medium)?.let { img ->
            Box(Modifier.fillMaxWidth().aspectRatio(16f / 9f).clip(Tok.RCard)) {
                Scene(c.id, Modifier.fillMaxSize())
                AsyncImage(img, s.p.title, Modifier.fillMaxSize(), contentScale = ContentScale.Crop)
            }
            Spacer(Modifier.height(Tok.Sp4))
        }
        Row(verticalAlignment = Alignment.CenterVertically) {
            ChannelMark(c, 36.dp)
            Spacer(Modifier.width(Tok.Sp3))
            T(listOfNotNull(c.number?.toString(), c.name).joinToString(" · "), Type.Caption, Tok.TextMuted, maxLines = 1)
        }
        Spacer(Modifier.height(Tok.Sp3))
        T(s.p.title, Type.Heading, maxLines = 2)
        s.p.subtitle?.takeIf { it.isNotBlank() }?.let { T(it, Type.Body, Tok.TextSecondary, maxLines = 1) }
        T("${hourMinute(s.start)} – ${hourMinute(s.end)}", Type.Small, Tok.TextMuted)
        s.p.description?.takeIf { it.isNotBlank() }?.let {
            Spacer(Modifier.height(Tok.Sp3))
            T(it, Type.Body, Tok.TextSecondary, maxLines = 6)
        }
        if (now in s.start until s.end) {
            Spacer(Modifier.height(Tok.Sp5))
            Button(stringResource(Res.string.live_watch), onWatch, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.Play)
        }
    }
}

/* ---------- Recordings ---------- */

@Composable
private fun Recordings(recordings: List<Recording>) {
    val nav = LocalNav.current
    val sorted = remember(recordings) { recordings.sortedByDescending { epochOf(it.start) ?: 0 } }
    LazyColumn(Modifier.fillMaxSize(), contentPadding = PaddingValues(bottom = Tok.Sp10)) {
        itemsIndexed(sorted, key = { _, r -> r.id }) { i, r ->
            val start = epochOf(r.start)
            val end = epochOf(r.end)
            Row(
                Modifier.fillMaxWidth().rise(i % 12)
                    .clickable(enabled = r.playable, role = Role.Button, onClickLabel = r.title) {
                        nav.open(Route.Clip("/api/v1/tv/recordings/${r.id}/file", r.title, growing = r.state == "running"))
                    }
                    .padding(horizontal = Tok.Gutter, vertical = Tok.Sp3),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(Modifier.size(width = 112.dp, height = 63.dp).clip(Tok.RMd)) {
                    Scene(r.id, Modifier.fillMaxSize())
                    Box(Modifier.align(Alignment.Center).size(30.dp).background(Color.Black.copy(alpha = 0.45f), Tok.RPill), contentAlignment = Alignment.Center) {
                        Icon(Icons.Play, size = 14.dp)
                    }
                }
                Spacer(Modifier.width(Tok.Sp4))
                Column(Modifier.weight(1f)) {
                    T(r.title, Type.Label.copy(fontWeight = FontWeight.SemiBold), maxLines = 2, color = if (r.playable) Tok.Text else Tok.TextMuted)
                    r.subtitle?.takeIf { it.isNotBlank() }?.let { T(it, Type.Caption, Tok.TextSecondary, maxLines = 1) }
                    val line = listOfNotNull(
                        r.channel,
                        start?.let { s -> "${dayName(s)} · ${hourMinute(s)}" },
                        if (start != null && end != null && end > start) "${(end - start) / MINUTE_MS} min" else null,
                    ).joinToString(" · ")
                    if (line.isNotEmpty()) T(line, Type.Caption, Tok.TextMuted, maxLines = 1)
                    if (r.state == "running") T(stringResource(Res.string.live_recording_running), Type.Caption.copy(fontWeight = FontWeight.SemiBold), Tok.Text, maxLines = 1)
                }
            }
        }
    }
}

/** "lundi 12", on the local calendar. */
@Composable
private fun dayName(at: Long): String {
    val m = localMoment(at)
    val names = stringArrayResource(Res.array.weekdays)
    return "${names.getOrNull(m.weekday - 1).orEmpty()} ${m.day}"
}
