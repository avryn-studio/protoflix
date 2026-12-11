package dev.protoflix.tv.ui.screens

import android.view.KeyEvent as NativeKey
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.foundation.layout.widthIn

import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animate
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredWidth
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.Stable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.Channel
import dev.protoflix.core.api.Recording
import dev.protoflix.tv.R
import dev.protoflix.tv.data.ServerModules
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalEntry
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalRailFocus
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.TITLES_REFRESH_MS
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.Choice
import dev.protoflix.tv.ui.design.EmptyState
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.fadeEdges
import androidx.compose.foundation.border
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalTone
import dev.protoflix.tv.ui.design.SolidIcons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.fadeStart
import dev.protoflix.tv.ui.design.Tone
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.focusKey
import dev.protoflix.tv.ui.design.focusRing
import dev.protoflix.tv.ui.design.tintFor
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.player.channelAfter
import dev.protoflix.tv.ui.player.hourOf
import dev.protoflix.tv.ui.player.programmeProgress
import dev.protoflix.tv.ui.rememberLoad
import kotlinx.coroutines.delay
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/*
 * The live page, on the site's grammar and the home's: what the channel under the remote is showing
 * fills the screen, and the strip below walks through what is on now. Left and right change channel at
 * the cost of one state; up reaches the themes; typing a number goes straight to a channel, as on any
 * set-top box. OK opens it.
 */

private val CardStep = 360.dp
private val CardGap = 20.dp
private val LiveShade = Shade(leftStop = 0.74f, bottom = 0.56f, openSky = true, softSmall = true)

/** The themes of the line-up, in the site's order, only those it really has. */
internal fun themesOf(channels: List<Channel>): List<String> {
    val present = channels.mapNotNull { it.category }.toSet()
    return listOf("tnt", "entertainment", "news", "sport", "discovery", "kids", "music", "regional", "international", "iptv").filter { it in present }
}

internal fun channelsOf(channels: List<Channel>, theme: String): List<Channel> =
    if (theme == ALL_THEMES) channels else channels.filter { it.category == theme }

internal const val ALL_THEMES = "all"

/** Minutes left in a programme, from its end. */
internal fun minutesLeft(end: String?, nowMs: Long): Int? {
    val e = end?.let { runCatching { Instant.parse(it).toEpochMilli() }.getOrNull() } ?: return null
    return (((e - nowMs) + 59_999) / 60_000).toInt().coerceAtLeast(0)
}

@Composable
private fun themeName(theme: String): String = stringResource(
    when (theme) {
        "tnt" -> R.string.theme_tnt
        "entertainment" -> R.string.theme_general
        "news" -> R.string.theme_news
        "sport" -> R.string.theme_sport
        "discovery" -> R.string.theme_docs
        "kids" -> R.string.theme_kids
        "music" -> R.string.theme_music
        "regional" -> R.string.theme_regional
        "international" -> R.string.theme_international
        "iptv" -> R.string.theme_iptv
        else -> R.string.theme_all
    },
)

@Composable
fun LiveScreen() {
    val session = LocalSession.current
    val entry = LocalEntry.current
    val loaded by rememberLoad("channels") { session.api!!.channels() }
    // Programmes end: the line-up is asked again each minute while this page is open.
    var refreshed by remember { mutableStateOf<List<Channel>?>(null) }
    LaunchedEffect(Unit) {
        while (true) {
            delay(60_000)
            runCatching { session.api!!.channels() }.onSuccess { refreshed = it }
        }
    }
    // Which of the three: what is on, the guide, the box's recordings.
    var view by remember { mutableStateOf(entry.memo["view"] as? String ?: "now") }
    val tabs = remember { FocusRequester() }
    val channels = refreshed ?: (loaded as? Load.Ready)?.value
    // The tab shows when the box has recordings to give; a server or account without them refuses, and it stays away.
    val recorded by rememberLoad("recordings", TITLES_REFRESH_MS) { if (ServerModules.recordings == false) emptyList() else session.api!!.recordings() }
    val recordings = (recorded as? Load.Ready)?.value.orEmpty()
    fun show(v: String) { view = v; entry.memo["view"] = v }

    Box(Modifier.fillMaxSize().background(Tok.Bg)) {
        when {
            channels == null -> (loaded as? Load.Failed)?.let { ErrorPage(it.error) }
            channels.isEmpty() -> EmptyState(Icons.Radio, stringResource(R.string.live_empty), null, Modifier.padding(start = Tok.PageStart))
            view == "guide" -> Box(Modifier.fillMaxSize().padding(start = Tok.PageStart, top = 124.dp)) { GuideView(channels, tabs) }
            view == "recordings" && recorded is Load.Loading -> Unit
            view == "recordings" && recordings.isNotEmpty() -> Box(Modifier.fillMaxSize().padding(start = Tok.PageStart, top = 124.dp)) { RecordingsView(recordings, channels, tabs) }
            else -> LiveNow(channels)
        }
        Row(
            Modifier.padding(start = Tok.PageStart, top = 40.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            T(stringResource(R.string.nav_live), Type.H2, maxLines = 1, modifier = Modifier.padding(end = 24.dp))
            val current = if (view == "recordings" && recordings.isEmpty() && recorded !is Load.Loading) "now" else view
            Choice(current == "now", stringResource(R.string.live_now), if (current == "now") Modifier.focusRequester(tabs) else Modifier, key = "live:now") { show("now") }
            Choice(current == "guide", stringResource(R.string.live_guide), if (current == "guide") Modifier.focusRequester(tabs) else Modifier, key = "live:guide") { show("guide") }
            if (recordings.isNotEmpty()) {
                Choice(current == "recordings", stringResource(R.string.live_recordings), if (current == "recordings") Modifier.focusRequester(tabs) else Modifier, key = "live:recordings") { show("recordings") }
            }
        }
    }
}

/**
 * The box's recordings, newest first, under the day they were made: the channel's mark, what it is, when and how
 * long. OK plays one from the start, as the box made it; one still being made says so in red.
 */
@Composable
private fun RecordingsView(recordings: List<Recording>, channels: List<Channel>, tabs: FocusRequester) {
    val nav = LocalNav.current
    val context = LocalContext.current
    val configuration = LocalConfiguration.current
    val locale = configuration.locales[0]
    val zone = ZoneId.systemDefault()
    val days = remember(recordings) {
        recordings.sortedByDescending { it.start.orEmpty() }
            .groupBy { r -> r.start?.let { runCatching { Instant.parse(it).atZone(zone).toLocalDate() }.getOrNull() } }
            .toList()
    }
    val marks = remember(channels) { channels.associateBy { it.name.lowercase() } }
    val dayName = remember(locale) { DateTimeFormatter.ofPattern("EEEE d MMMM", locale) }
    val hour = remember(locale) { DateTimeFormatter.ofPattern("HH:mm", locale) }
    val today = java.time.LocalDate.now(zone)
    val list = rememberLazyListState()
    LazyColumn(
        Modifier.width(1320.dp).focusProperties { up = tabs }
            .fadeEdges(top = 40.dp, showTop = { list.canScrollBackward }),
        state = list,
        verticalArrangement = Arrangement.spacedBy(10.dp),
        contentPadding = PaddingValues(top = Tok.RingRoom, bottom = 64.dp, end = 64.dp),
    ) {
        days.forEachIndexed { d, (date, rows) ->
            item(key = "day:" + (date?.toString() ?: "unknown"), contentType = "day") {
                val name = when (date) {
                    null -> ""
                    today -> stringResource(R.string.rec_today)
                    today.minusDays(1) -> stringResource(R.string.rec_yesterday)
                    else -> date.format(dayName).replaceFirstChar { it.titlecase(locale) }
                }
                if (name.isNotEmpty()) {
                    T(name, Type.Title, Tok.TextSecondary, maxLines = 1, modifier = Modifier.padding(top = if (d == 0) 0.dp else 26.dp, bottom = 4.dp))
                }
            }
            items(rows, key = { it.id }, contentType = { "recording" }) { r ->
                RecordingRow(r, r.channel?.let { marks[it.lowercase()] }, hour, zone) {
                    if (r.playable) nav.push(Screen.Clip("/api/v1/tv/recordings/${r.id}/file", r.title, growing = r.state == "running"))
                }
            }
        }
    }
}

@Composable
private fun RecordingRow(r: Recording, channel: Channel?, hour: DateTimeFormatter, zone: ZoneId, onClick: () -> Unit) {
    val context = LocalContext.current
    val start = r.start?.let { runCatching { Instant.parse(it).atZone(zone) }.getOrNull() }
    val end = r.end?.let { runCatching { Instant.parse(it).atZone(zone) }.getOrNull() }
    val length = recordingLength(r)
    val ink = if (r.playable) Tok.Text else Tok.TextMuted
    Row(
        Modifier
            .fillMaxWidth()
            // Every row is reached, to read the list; only what exists opens.
            .tvPress("rec:${r.id}", radius = 16.dp, grow = 1.015f, onClick = onClick)
            .clip(Tok.RLg)
            .background(Tok.Surface2)
            .border(1.dp, Tok.BorderSubtle, Tok.RLg)
            .padding(start = 18.dp, end = 30.dp, top = 16.dp, bottom = 16.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(24.dp),
    ) {
        if (channel != null) {
            LiveMark(channel, 64.dp)
        } else {
            Box(Modifier.size(64.dp).clip(Tok.RMd).background(Tok.Surface3), contentAlignment = Alignment.Center) {
                Icon(Icons.Radio, 28.dp, Tok.TextMuted)
            }
        }
        Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(4.dp)) {
            T(r.title.ifBlank { stringResource(R.string.rec_untitled) }, Type.Title, ink, maxLines = 1)
            val under = listOfNotNull(r.channel?.takeIf { it.isNotBlank() }, r.subtitle?.takeIf { it.isNotBlank() }).joinToString(" · ")
            if (under.isNotEmpty()) T(under, Type.Small, Tok.TextMuted, maxLines = 1)
        }
        RecordingState(r.state)
        Column(horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(2.dp)) {
            T(listOfNotNull(start?.format(hour), end?.format(hour)).joinToString(" – "), Type.Numbers.copy(fontSize = 23.sp), ink, maxLines = 1)
            length?.let { T(formatDuration(context, it), Type.Small, Tok.TextMuted, maxLines = 1) }
        }
    }
}

/** A recording still being made, waiting or failed, said in one pill; a finished one says nothing. */
@Composable
private fun RecordingState(state: String) {
    val fx = LocalEffects.current
    val label: String
    val fill: Color
    val ink: Color
    when (state) {
        "finished", "" -> return
        "running" -> { label = stringResource(R.string.rec_running); fill = Tok.Accent; ink = Color.White }
        "failed" -> { label = stringResource(R.string.rec_failed); fill = Tok.Danger.copy(alpha = 0.16f); ink = Tok.Danger }
        else -> { label = stringResource(R.string.rec_waiting); fill = Color.White.copy(alpha = 0.1f); ink = Tok.TextSecondary }
    }
    Row(
        Modifier.clip(Tok.RPill).background(fill).padding(horizontal = 14.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(9.dp),
    ) {
        if (state == "running") {
            if (fx.dissolves) {
                val transition = rememberInfiniteTransition(label = "rec")
                val pulse by transition.animateFloat(0.35f, 1f, infiniteRepeatable(tween(1100), RepeatMode.Reverse), label = "rec")
                Box(Modifier.size(10.dp).graphicsLayer { alpha = pulse }.clip(Tok.RPill).background(Color.White))
            } else {
                Box(Modifier.size(10.dp).clip(Tok.RPill).background(Color.White))
            }
        }
        T(label.uppercase(), Type.Badge, ink, maxLines = 1)
    }
}

/** How long a recording runs, from its start and end. */
internal fun recordingLength(r: Recording): Long? {
    val s = r.start?.let { runCatching { Instant.parse(it) }.getOrNull() } ?: return null
    val e = r.end?.let { runCatching { Instant.parse(it) }.getOrNull() } ?: return null
    return (e.toEpochMilli() - s.toEpochMilli()).takeIf { it > 0 }
}

@Composable
private fun LiveNow(channels: List<Channel>) {
    val nav = LocalNav.current
    val rail = LocalRailFocus.current
    val entry = LocalEntry.current
    val fx = LocalEffects.current
    val themes = remember(channels) { themesOf(channels) }
    var theme by remember { mutableStateOf(entry.memo["theme"] as? String ?: themes.firstOrNull() ?: ALL_THEMES) }
    var place by remember { mutableIntStateOf(entry.memo["channel"] as? Int ?: 0) }
    var typed by remember { mutableStateOf("") }
    SideEffect {
        entry.memo["theme"] = theme
        entry.memo["channel"] = place
    }
    val shown = remember(channels, theme) { channelsOf(channels, theme).ifEmpty { channels } }
    val index = place.coerceIn(0, shown.lastIndex)
    val channel = shown[index]
    var focused by remember { mutableStateOf(true) }
    val tone = if (fx.ambient) Tone.of(tintFor(channel.id)) else Tone.Neutral
    val chosenTheme = remember { FocusRequester() }

    var clock by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(Unit) {
        while (true) {
            delay(15_000)
            clock = System.currentTimeMillis()
        }
    }

    // A number typed on the remote: the channel it names, wherever it is in the line-up.
    LaunchedEffect(typed) {
        if (typed.isEmpty()) return@LaunchedEffect
        delay(dev.protoflix.tv.ui.screens.DIAL_WAIT_MS.toLong())
        val number = typed.toIntOrNull()
        typed = ""
        val target = channels.firstOrNull { it.number == number } ?: return@LaunchedEffect
        if (target !in shown) theme = ALL_THEMES
        place = channelsOf(channels, theme).indexOf(target).coerceAtLeast(0)
        // As on a TV: the number is the channel, not a place in the list. The strip stays on it for the way back.
        // Kept now: the page leaves before its next composition would save it.
        entry.memo["theme"] = theme
        entry.memo["channel"] = place
        nav.push(Screen.LivePlayer(target.id, target.name))
    }

    CompositionLocalProvider(LocalTone provides tone) {
        Box(Modifier.fillMaxSize()) {
            Scene(SceneImage(channel.id, channel.now?.image), tone.ground, LiveShade, Modifier.fillMaxSize())
            Hero(channel, clock, Modifier.align(Alignment.TopStart).padding(start = Tok.PageStart, top = 136.dp))
            Column(Modifier.align(Alignment.BottomStart).padding(bottom = 28.dp)) {
                Row(Modifier.padding(start = Tok.PageStart, bottom = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    (themes + ALL_THEMES).forEach { t ->
                        Choice(theme == t, themeName(t), if (theme == t) Modifier.focusRequester(chosenTheme) else Modifier, key = "theme:$t") {
                            theme = t
                            place = 0
                        }
                    }
                }
                // The strip is one focus: its keys belong to it alone, the themes above keep theirs.
                Box(
                    Modifier
                        .onFocusChanged { focused = it.isFocused }
                        .focusKey("live:strip", default = true)
                        .onPreviewKeyEvent { e ->
                            if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                            val code = e.nativeKeyEvent.keyCode
                            when {
                                code == NativeKey.KEYCODE_DPAD_LEFT -> {
                                    if (index > 0) place = index - 1 else runCatching { rail.requestFocus() }
                                    true
                                }
                                code == NativeKey.KEYCODE_DPAD_RIGHT -> {
                                    if (index < shown.lastIndex) place = index + 1
                                    true
                                }
                                code == NativeKey.KEYCODE_CHANNEL_UP -> { channelAfter(shown, channel.id, 1)?.let { place = shown.indexOf(it) }; true }
                                code == NativeKey.KEYCODE_CHANNEL_DOWN -> { channelAfter(shown, channel.id, -1)?.let { place = shown.indexOf(it) }; true }
                                code == NativeKey.KEYCODE_DPAD_UP -> { runCatching { chosenTheme.requestFocus() }; true }
                                code == NativeKey.KEYCODE_DPAD_DOWN -> true
                                code in NativeKey.KEYCODE_0..NativeKey.KEYCODE_9 -> {
                                    typed = (typed + (code - NativeKey.KEYCODE_0)).takeLast(4)
                                    true
                                }
                                code == NativeKey.KEYCODE_DPAD_CENTER || code == NativeKey.KEYCODE_ENTER || code == NativeKey.KEYCODE_MEDIA_PLAY || code == NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> {
                                    if (e.nativeKeyEvent.repeatCount == 0) nav.push(Screen.LivePlayer(channel.id, channel.name))
                                    true
                                }
                                else -> false
                            }
                        }
                        .focusable(),
                ) { ChannelStrip(shown, index, focused, theme, clock) }
            }
            if (typed.isNotEmpty()) {
                DialChip(typed, channels, Modifier.align(Alignment.TopEnd).padding(end = Tok.SafeX, top = 36.dp))
            }
        }
    }
}

/** What is on, in full: nothing else on the page is this large. */
@Composable
private fun Hero(channel: Channel, clock: Long, modifier: Modifier) {
    val fx = LocalEffects.current
    val tone = LocalTone.current
    val now = channel.now
    val arrive = remember(channel.id) { Animatable(if (fx.dissolves) 0f else 1f) }
    LaunchedEffect(channel.id) { arrive.animateTo(1f, tween(if (fx.dissolves) 340 else 0, easing = Tok.EaseCine)) }
    Column(
        modifier
            .width(1080.dp)
            .graphicsLayer {
                alpha = arrive.value
                translationY = (1f - arrive.value) * 18f * density
                compositingStrategy = CompositingStrategy.ModulateAlpha
            },
        verticalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            LiveMark(channel, 60.dp)
            T(listOfNotNull(channel.number?.toString(), channel.name).joinToString(" · "), Type.Label.copy(fontWeight = FontWeight.SemiBold), maxLines = 1)
            if (now != null) OnAir()
        }
        T(now?.title ?: channel.name, Type.H1.copy(fontSize = 62.sp, lineHeight = 70.sp), maxLines = 2)
        now?.subtitle?.takeIf { it.isNotBlank() }?.let { T(it, Type.Body, Tok.TextSecondary, maxLines = 1) }
        val progress = programmeProgress(now, clock)
        if (progress != null) {
            Row(Modifier.padding(top = 4.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                T(hourOf(now?.start).orEmpty(), Type.Numbers, maxLines = 1)
                Box(Modifier.width(320.dp).height(5.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.22f))) {
                    Box(Modifier.fillMaxWidth(progress).height(5.dp).background(tone.mark))
                }
                T(hourOf(now?.end).orEmpty(), Type.Numbers, maxLines = 1)
                minutesLeft(now?.end, clock)?.let { T(stringResource(R.string.live_left, it), Type.Small, Tok.TextSecondary, maxLines = 1) }
            }
        }
        now?.description?.takeIf { it.isNotBlank() }?.let { T(it, Type.Small, Tok.TextSecondary, maxLines = 2, modifier = Modifier.width(820.dp)) }
        Row(Modifier.padding(top = 6.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(24.dp)) {
            OkHint(stringResource(R.string.live_watch), SolidIcons.Play)
            channel.next?.let { T(stringResource(R.string.live_next, hourOf(it.start).orEmpty(), it.title), Type.Small, Tok.TextSecondary, maxLines = 1) }
        }
    }
}

/** "En direct", with its pulse where the effects allow one. */
@Composable
private fun OnAir() {
    val fx = LocalEffects.current
    val tone = LocalTone.current
    Row(
        Modifier.clip(Tok.RPill).background(tone.fill).padding(horizontal = 14.dp, vertical = 5.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(9.dp),
    ) {
        if (fx.dissolves) {
            val transition = rememberInfiniteTransition(label = "pulse")
            val pulse by transition.animateFloat(0.35f, 1f, infiniteRepeatable(tween(1100), RepeatMode.Reverse), label = "pulse")
            Box(Modifier.size(10.dp).graphicsLayer { alpha = pulse }.clip(Tok.RPill).background(Color.White))
        } else {
            Box(Modifier.size(10.dp).clip(Tok.RPill).background(Color.White))
        }
        T(stringResource(R.string.live_on_air).uppercase(), Type.Badge.copy(fontWeight = FontWeight.SemiBold), Color.White, maxLines = 1)
    }
}

@Composable
fun LiveMark(channel: Channel, size: Dp) {
    Box(Modifier.size(size).clip(Tok.RMd).background(Tok.Surface2).padding(size / 7), contentAlignment = Alignment.Center) {
        if (channel.logo != null) {
            Artwork(channel.logo, channel.id, ArtWidth.Small, Modifier.fillMaxSize(), scale = ContentScale.Fit, drawnBehind = false)
        } else {
            T(channel.name.take(2), Type.Label.copy(fontWeight = FontWeight.SemiBold), maxLines = 1)
        }
    }
}

@Stable
private class CardMotion(var theme: String, var index: Int) {
    var slide by mutableFloatStateOf(0f)
}

/** What is on now, channel by channel. As on the home, one list that jumps and a layer that carries the eye. */
@Composable
private fun ChannelStrip(channels: List<Channel>, index: Int, focused: Boolean, theme: String, clock: Long) {
    val fx = LocalEffects.current
    val step = with(LocalDensity.current) { (CardStep + CardGap).toPx() }
    val bleed = if (fx.focusMotion) CardStep + CardGap else 0.dp
    val first = (index - 1).coerceAtMost(channels.size - 4).coerceAtLeast(0)
    val list = rememberLazyListState(initialFirstVisibleItemIndex = first)
    val motion = remember { CardMotion(theme, first) }
    SideEffect {
        if (motion.theme != theme) {
            motion.theme = theme
            motion.index = first
            motion.slide = 0f
            list.requestScrollToItem(first)
        } else if (motion.index != first) {
            if (fx.focusMotion) motion.slide = (motion.slide + (first - motion.index) * step).coerceIn(-step, step)
            motion.index = first
            list.requestScrollToItem(first)
        }
    }
    LaunchedEffect(theme, first) {
        if (motion.slide != 0f) animate(motion.slide, 0f, animationSpec = tween(Tok.Dur, easing = Tok.EaseCine)) { v, _ -> motion.slide = v }
    }
    LazyRow(
        Modifier.fadeStart(Tok.RailWidth, Tok.PageStart - Tok.RailWidth, origin = bleed) { first > 0 || motion.slide != 0f }.requiredWidth(1920.dp + bleed * 2).graphicsLayer { translationX = motion.slide },
        state = list,
        userScrollEnabled = false,
        contentPadding = PaddingValues(start = Tok.PageStart + bleed, end = 800.dp, top = 16.dp, bottom = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(CardGap),
    ) {
        itemsIndexed(channels, key = { _, c -> c.id }, contentType = { _, _ -> "card" }) { i, c ->
            ChannelCard(c, i == index, focused, clock)
        }
    }
}

@Composable
private fun ChannelCard(c: Channel, selected: Boolean, focused: Boolean, clock: Long) {
    val fx = LocalEffects.current
    val tone = remember(c.id) { Tone.of(tintFor(c.id)) }
    val lit by animateFloatAsState(if (selected) 1f else 0.55f, tween(fx.dur(Tok.DurFast)), label = "lit")
    val grow by animateFloatAsState(if (selected && focused && fx.focusMotion) 1.05f else 1f, tween(fx.dur(Tok.Dur), easing = Tok.EaseCine), label = "grow")
    val now = c.now
    Column(
        Modifier
            .width(CardStep)
            .graphicsLayer {
                alpha = lit
                compositingStrategy = CompositingStrategy.ModulateAlpha
            },
        verticalArrangement = Arrangement.spacedBy(8.dp),
    ) {
        Box(
            Modifier
                .size(CardStep, 170.dp)
                .graphicsLayer {
                    scaleX = grow
                    scaleY = grow
                }
                .focusRing({ selected && focused }, 14.dp),
        ) {
            Box(Modifier.fillMaxSize().clip(Tok.RMd).background(tone.ground)) {
                if (now?.image != null) {
                    Artwork(now.image, c.id, ArtWidth.Small, Modifier.fillMaxSize())
                } else {
                    Box(Modifier.fillMaxSize().background(tone.fill.copy(alpha = 0.28f)))
                }
                programmeProgress(now, clock)?.let { p ->
                    Box(Modifier.align(Alignment.BottomStart).fillMaxWidth().height(5.dp).background(Color.Black.copy(alpha = 0.45f))) {
                        Box(Modifier.fillMaxWidth(p).height(5.dp).background(tone.mark))
                    }
                }
                Box(Modifier.padding(10.dp)) { LiveMark(c, 52.dp) }
            }
        }
        T(now?.title ?: stringResource(R.string.live_no_programme), Type.Label, maxLines = 1, modifier = Modifier.padding(top = 4.dp))
        T(
            listOfNotNull(c.number?.toString(), c.name, minutesLeft(now?.end, clock)?.let { stringResource(R.string.live_left, it) }).joinToString(" · "),
            Type.Small, Tok.TextMuted, maxLines = 1,
        )
    }
}

/** How long the remote waits for another digit before it goes to the channel. */
internal const val DIAL_WAIT_MS = 1300

/**
 * The number being typed on the remote, as a set-top box shows it: the digits large, and as soon as they name a channel,
 * its mark and name, so the viewer sees where OK-less waiting will take them. A thin line runs out with the wait; a
 * number no channel has says so instead of vanishing.
 */
@Composable
fun DialChip(digits: String, channels: List<Channel>?, modifier: Modifier = Modifier) {
    val fx = LocalEffects.current
    val number = digits.toIntOrNull()
    val target = channels?.firstOrNull { it.number == number }
    // Each new digit starts the wait again, as the dialer does.
    val wait = remember(digits) { Animatable(0f) }
    LaunchedEffect(digits) { wait.animateTo(1f, tween(DIAL_WAIT_MS, easing = LinearEasing)) }
    val arrive = remember { Animatable(if (fx.dissolves) 0f else 1f) }
    LaunchedEffect(Unit) { arrive.animateTo(1f, tween(fx.dur(Tok.Dur), easing = Tok.EaseCine)) }
    Column(
        modifier
            .graphicsLayer {
                alpha = arrive.value
                translationY = (1f - arrive.value) * -12f * density
            }
            // As wide as what it says: the line at its foot follows the row, it does not stretch the chip.
            .width(androidx.compose.foundation.layout.IntrinsicSize.Max)
            .widthIn(min = 260.dp, max = 640.dp)
            .clip(Tok.RXl)
            .background(Color(0xE6121214))
            .border(1.dp, Color.White.copy(alpha = 0.14f), Tok.RXl),
    ) {
        Row(
            Modifier.padding(start = 22.dp, end = 30.dp, top = 16.dp, bottom = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            if (target != null) LiveMark(target, 64.dp)
            T(digits, Type.Display.copy(fontSize = 60.sp, lineHeight = 64.sp, letterSpacing = 2.sp, fontFeatureSettings = "tnum"), maxLines = 1)
            when {
                target != null -> T(target.name, Type.Title, Tok.TextSecondary, maxLines = 1)
                // The line-up is known and has no such number: said, not silently dropped.
                channels != null -> T(stringResource(R.string.live_dial_none), Type.Label, Tok.TextMuted, maxLines = 1)
            }
        }
        // Read while drawing: the line runs out without recomposing the chip each frame.
        val run = if (target != null) Tok.Accent else Tok.TextDim
        Box(
            Modifier.fillMaxWidth().height(3.dp).background(Color.White.copy(alpha = 0.08f)).drawBehind {
                drawRect(run, size = size.copy(width = size.width * (1f - wait.value)))
            },
        )
    }
}
