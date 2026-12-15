package dev.protoflix.tv.ui.player

import android.view.KeyEvent as NativeKey
import androidx.activity.compose.BackHandler
import androidx.annotation.OptIn
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.Timeline
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Channel
import dev.protoflix.core.api.TvProgramme
import dev.protoflix.tv.R
import dev.protoflix.tv.data.SharedHttp
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.IconButton
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.SolidIcons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Tone
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.tintFor
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.rememberLoad
import dev.protoflix.tv.ui.screens.SceneImage
import dev.protoflix.tv.ui.screens.SidePanel
import dev.protoflix.tv.ui.screens.errorText
import dev.protoflix.tv.ui.screens.formatClock
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/*
 * The live player, on the web's grammar: the channel alone on black until the picture comes, then
 * the picture and nothing else. OK brings the programme and the controls, up and down change channel
 * at any moment, and a pause turns "live" into "delayed", one press from live again.
 */

/** Behind live by this much, the badge says so. */
private const val BEHIND_MS = 8_000L

/** A run of the remote through the channels only starts the one it stops on. */
private const val ZAP_REST_MS = 450L

private val HourFormat: DateTimeFormatter = DateTimeFormatter.ofPattern("HH:mm")

private fun instantOf(iso: String?): Instant? = iso?.let { runCatching { Instant.parse(it) }.getOrNull() }

internal fun hourOf(iso: String?, zone: ZoneId = ZoneId.systemDefault()): String? =
    instantOf(iso)?.atZone(zone)?.format(HourFormat)

/** How far through its slot a programme is, from 0 to 1; null when the guide does not say. */
internal fun programmeProgress(p: TvProgramme?, nowMs: Long): Float? {
    val start = instantOf(p?.start)?.toEpochMilli() ?: return null
    val end = instantOf(p?.end)?.toEpochMilli() ?: return null
    if (end <= start) return null
    return ((nowMs - start).toFloat() / (end - start)).coerceIn(0f, 1f)
}

/** The channel a step away in the line-up, going round at its ends. */
internal fun channelAfter(channels: List<Channel>, current: String, step: Int): Channel? {
    if (channels.isEmpty()) return null
    val at = channels.indexOfFirst { it.id == current }
    if (at < 0) return channels.first()
    return channels[Math.floorMod(at + step, channels.size)]
}

/** How far behind the point live playback settles on. The window's own default, not the guide's clock. */
@OptIn(UnstableApi::class)
private fun Player.lagMs(): Long {
    val timeline = currentTimeline
    if (timeline.isEmpty) return 0
    val edge = timeline.getWindow(currentMediaItemIndex, Timeline.Window()).defaultPositionMs
    return (edge - currentPosition).coerceAtLeast(0)
}

@OptIn(UnstableApi::class)
private fun Player.seekWithinLive(deltaMs: Long) {
    val timeline = currentTimeline
    if (timeline.isEmpty) return
    val edge = timeline.getWindow(currentMediaItemIndex, Timeline.Window()).defaultPositionMs
    seekTo((currentPosition + deltaMs).coerceIn(0, edge))
}

@OptIn(UnstableApi::class)
@Composable
fun LivePlayerScreen(args: Screen.LivePlayer) {
    val context = LocalContext.current
    val session = LocalSession.current
    val nav = LocalNav.current
    val view = LocalView.current
    val fx = LocalEffects.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val api = session.api!!

    val player = remember {
        MusicPlayback.stop()
        val token = session.token?.takeIf { session.sendable() } // not before the server proved its key (audit V1, 6.6)
        val data = OkHttpDataSource.Factory(SharedHttp).setDefaultRequestProperties(if (token != null) mapOf("Authorization" to "Bearer $token") else emptyMap())
        ExoPlayer.Builder(context).setMediaSourceFactory(DefaultMediaSourceFactory(data)).build()
    }

    // The line-up, with what is on now and next: asked again each minute, since programmes end.
    val loaded by rememberLoad("channels") { api.channels() }
    var refreshed by remember { mutableStateOf<List<Channel>?>(null) }
    LaunchedEffect(Unit) {
        while (true) {
            delay(60_000)
            runCatching { api.channels() }.onSuccess { refreshed = it }
        }
    }
    val channels = refreshed ?: (loaded as? Load.Ready)?.value.orEmpty()

    var tuned by remember { mutableStateOf(args.channelId) }
    val channel = channels.firstOrNull { it.id == tuned } ?: Channel(tuned, args.name)

    var failed by remember { mutableStateOf<Throwable?>(null) }
    var pictured by remember { mutableStateOf(false) }
    var releasing by remember { mutableStateOf(false) }
    var buffering by remember { mutableStateOf(false) }
    var paused by remember { mutableStateOf(false) }
    var reopen by remember { mutableIntStateOf(0) }
    var recoveries by remember { mutableIntStateOf(0) }
    var opened by remember { mutableStateOf(false) }

    LaunchedEffect(tuned, reopen) {
        failed = null
        pictured = false
        releasing = false
        player.stop()
        player.clearMediaItems()
        if (opened) delay(ZAP_REST_MS)
        opened = true
        var busy = 0
        while (true) {
            try {
                val watch = api.watchChannel(tuned)
                releasing = false
                // Home pressed while the channel was opening: coming back asks for it again.
                if (lifecycle.away) break
                player.setMediaItem(MediaItem.Builder().setUri(api.absolute(watch.playlist)).setMimeType(MimeTypes.APPLICATION_M3U8).build())
                player.prepare()
                player.playWhenReady = true
                break
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiError) {
                // A channel just left is still being released: the box frees up within seconds.
                if (e.code == "tv_tuner_busy" && busy++ < 5) {
                    releasing = true
                    delay(1500)
                } else {
                    releasing = false
                    failed = e
                    break
                }
            } catch (e: Exception) {
                releasing = false
                failed = e
                break
            }
        }
    }

    DisposableEffect(Unit) {
        view.keepScreenOn = true
        val listener = object : Player.Listener {
            override fun onPlaybackStateChanged(state: Int) {
                buffering = state == Player.STATE_BUFFERING
            }

            override fun onPlayWhenReadyChanged(playWhenReady: Boolean, reason: Int) {
                paused = !playWhenReady
            }

            override fun onRenderedFirstFrame() {
                pictured = true
                recoveries = 0
            }

            override fun onPlayerError(error: PlaybackException) {
                when {
                    // Paused longer than the server keeps: back to what is on now.
                    error.errorCode == PlaybackException.ERROR_CODE_BEHIND_LIVE_WINDOW -> {
                        player.seekToDefaultPosition()
                        player.prepare()
                    }
                    // A live stream hiccups, or stopped for lack of requests while paused: ask for it again.
                    recoveries++ < 3 -> reopen++
                    else -> failed = ApiError(0, "tv_stream_failed")
                }
            }
        }
        player.addListener(listener)
        val observer = LifecycleEventObserver { _, event ->
            // Leaving the app stops the sound and the tuner; coming back asks for the channel again.
            when (event) {
                Lifecycle.Event.ON_STOP -> player.stop()
                Lifecycle.Event.ON_START -> if (player.playbackState == Player.STATE_IDLE && opened && failed == null) reopen++
                else -> Unit
            }
        }
        lifecycle.addObserver(observer)
        onDispose {
            view.keepScreenOn = false
            lifecycle.removeObserver(observer)
            player.removeListener(listener)
            player.release()
        }
    }

    var controls by remember { mutableStateOf(false) }
    var panel by remember { mutableStateOf(false) }
    var touched by remember { mutableLongStateOf(System.currentTimeMillis()) }
    val show = { controls = true; touched = System.currentTimeMillis() }
    LaunchedEffect(controls, touched, paused, panel) {
        if (controls && !paused && !panel) {
            delay(5000)
            controls = false
        }
    }

    // The number lands in the corner when the channel changes.
    var numberShown by remember { mutableStateOf(false) }
    LaunchedEffect(tuned, pictured) {
        if (pictured) {
            numberShown = true
            delay(3500)
            numberShown = false
        }
    }

    var lag by remember { mutableLongStateOf(0L) }
    var clock by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(controls, paused, pictured) {
        while (pictured && (controls || paused)) {
            lag = player.lagMs()
            clock = System.currentTimeMillis()
            delay(500)
        }
    }

    var zapped by remember { mutableStateOf(false) }
    val zap = { step: Int ->
        channelAfter(channels, tuned, step)?.let { zapped = true; tuned = it.id }
        Unit
    }
    // A number typed on the remote: that channel, once the fingers rest.
    var typed by remember { mutableStateOf("") }
    LaunchedEffect(typed) {
        if (typed.isEmpty()) return@LaunchedEffect
        delay(dev.protoflix.tv.ui.screens.DIAL_WAIT_MS.toLong())
        val number = typed.toIntOrNull()
        typed = ""
        channels.firstOrNull { it.number == number }?.let { zapped = true; tuned = it.id }
    }
    val tone = remember(tuned) { Tone.of(tintFor(tuned)) }
    val back = {
        when {
            panel -> panel = false
            controls && failed == null -> controls = false
            else -> nav.back()
        }
        Unit
    }
    BackHandler(onBack = back)

    val root = remember { FocusRequester() }
    LaunchedEffect(controls, panel, pictured) { if ((!controls || !pictured) && !panel) runCatching { root.requestFocus() } }

    val togglePause = {
        if (player.playWhenReady) player.pause() else player.play()
    }
    val goLive = {
        player.seekToDefaultPosition()
        player.play()
    }

    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black)
            .focusRequester(root)
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                touched = System.currentTimeMillis()
                val code = e.nativeKeyEvent.keyCode
                when {
                    code == NativeKey.KEYCODE_BACK -> { back(); true }
                    code in NativeKey.KEYCODE_0..NativeKey.KEYCODE_9 -> { typed = (typed + (code - NativeKey.KEYCODE_0)).takeLast(4); true }
                    code == NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> { togglePause(); show(); true }
                    code == NativeKey.KEYCODE_MEDIA_PLAY -> { player.play(); true }
                    code == NativeKey.KEYCODE_MEDIA_PAUSE -> { player.pause(); show(); true }
                    code == NativeKey.KEYCODE_CHANNEL_UP -> { zap(1); true }
                    code == NativeKey.KEYCODE_CHANNEL_DOWN -> { zap(-1); true }
                    code == NativeKey.KEYCODE_GUIDE || code == NativeKey.KEYCODE_MENU -> { panel = !panel; true }
                    panel -> false
                    // Up and down are the channel at every moment: the controls hold one row, nothing lies above or below it.
                    code == NativeKey.KEYCODE_DPAD_UP -> { zap(1); true }
                    code == NativeKey.KEYCODE_DPAD_DOWN -> { zap(-1); true }
                    failed != null -> false
                    !pictured -> if (code == NativeKey.KEYCODE_DPAD_CENTER || code == NativeKey.KEYCODE_ENTER) { panel = true; true } else false
                    controls -> false
                    code == NativeKey.KEYCODE_DPAD_CENTER || code == NativeKey.KEYCODE_ENTER -> { show(); true }
                    code == NativeKey.KEYCODE_DPAD_LEFT -> { player.seekWithinLive(-10_000); show(); true }
                    code == NativeKey.KEYCODE_DPAD_RIGHT -> { player.seekWithinLive(30_000); show(); true }
                    else -> false
                }
            }
            .focusable(),
    ) {
        VideoSurface(player)

        if (pictured && buffering && failed == null) Preparing(tone.mark, stringResource(R.string.player_loading), Modifier.align(Alignment.Center))

        if (failed == null) {
            // A new curtain per channel, so its mark comes into focus again; a zap holds less than an opening.
            androidx.compose.runtime.key(tuned) {
                var held by remember { mutableStateOf(false) }
                LaunchedEffect(Unit) {
                    delay(if (!fx.dissolves) 0 else if (zapped) 500 else CURTAIN_HOLD_MS)
                    held = true
                }
                Curtain(
                    lifted = pictured && held,
                    tone = tone.mark,
                    backdrop = SceneImage(channel.id, channel.now?.image),
                    over = listOfNotNull(channel.number?.toString(), channel.name).joinToString(" · "),
                    title = channel.now?.title,
                    note = if (releasing) stringResource(R.string.live_releasing) else null,
                ) { ChannelMark(channel, 150.dp) }
            }
        }
        if (typed.isNotEmpty()) {
            dev.protoflix.tv.ui.screens.DialChip(typed, channels.takeIf { it.isNotEmpty() }, Modifier.align(Alignment.TopEnd).padding(end = Tok.SafeX, top = Tok.SafeY))
        }

        val problem = failed
        if (problem != null) {
            FailedLayer(errorText(problem)) { nav.back() }
        } else {
            if (numberShown && !controls && !panel) ChannelNumber(channel, Modifier.align(Alignment.TopEnd).padding(end = Tok.SafeX, top = Tok.SafeY))
            AnimatedVisibility(controls && pictured, enter = fadeIn(tween(if (fx.dissolves) 180 else 0)), exit = fadeOut(tween(if (fx.dissolves) 220 else 0))) {
                LiveControls(channel, paused, lag, clock, panel, togglePause, goLive, zap, onChannels = { panel = true }, onTouch = { touched = System.currentTimeMillis() })
            }
        }
        if (panel) {
            SidePanel {
                ChannelsPanel(channels, tuned, clock) {
                    tuned = it
                    panel = false
                }
            }
        }
    }
}

/** The box's logo, white on transparent, on its dark plate; the name's first letters when it has none. */
@Composable
private fun ChannelMark(channel: Channel, size: androidx.compose.ui.unit.Dp) {
    Box(Modifier.size(size).clip(Tok.RMd).background(Tok.Surface3).padding(size / 7), contentAlignment = Alignment.Center) {
        if (channel.logo != null) {
            Artwork(channel.logo, channel.id, ArtWidth.Small, Modifier.fillMaxSize(), scale = ContentScale.Fit, drawnBehind = false)
        } else {
            T(channel.name.take(3), Type.Label.copy(fontWeight = FontWeight.SemiBold), maxLines = 1)
        }
    }
}

@Composable
private fun ChannelNumber(channel: Channel, modifier: Modifier) {
    val shadow = Shadow(Color.Black, Offset(0f, 2f), 12f)
    Column(modifier, horizontalAlignment = Alignment.End) {
        channel.number?.let { T(it.toString(), Type.Display.copy(fontSize = 84.sp, lineHeight = 92.sp, shadow = shadow, fontFeatureSettings = "tnum"), maxLines = 1) }
        T(channel.name, Type.Title.copy(shadow = shadow), maxLines = 1)
    }
}

@Composable
private fun LiveBadge(behind: Boolean, lag: Long) {
    Row(
        Modifier.clip(Tok.RPill).background(Color.Black.copy(alpha = 0.55f)).padding(horizontal = 18.dp, vertical = 8.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(10.dp),
    ) {
        Box(Modifier.size(12.dp).clip(Tok.RPill).background(if (behind) Tok.Warning else Tok.Accent))
        T(stringResource(if (behind) R.string.live_behind else R.string.live_on_air), Type.Label.copy(fontWeight = FontWeight.SemiBold), maxLines = 1)
        if (behind) T("−" + formatClock(lag), Type.Numbers, Tok.TextSecondary, maxLines = 1)
    }
}

@Composable
private fun LiveControls(
    channel: Channel,
    paused: Boolean,
    lag: Long,
    clock: Long,
    panel: Boolean,
    togglePause: () -> Unit,
    goLive: () -> Unit,
    zap: (Int) -> Unit,
    onChannels: () -> Unit,
    onTouch: () -> Unit,
) {
    val play = remember { FocusRequester() }
    val list = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { play.requestFocus() } }
    // A closed panel gives focus back to the button that opened it.
    var wasOpen by remember { mutableStateOf(false) }
    LaunchedEffect(panel) {
        if (!panel && wasOpen) runCatching { list.requestFocus() }
        wasOpen = panel
    }
    val behind = paused || lag > BEHIND_MS
    val now = channel.now
    val next = channel.next
    Box(
        Modifier
            .fillMaxSize()
            .drawWithCache {
                val top = Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.72f), 0.22f to Color.Transparent)
                val foot = Brush.verticalGradient(0.45f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.9f))
                onDrawBehind { drawRect(top); drawRect(foot) }
            }
            .focusGroup(),
    ) {
        Row(
            Modifier.align(Alignment.TopStart).padding(start = Tok.SafeX, end = Tok.SafeX, top = Tok.SafeY).fillMaxWidth(),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            LiveBadge(behind, lag)
            Spacer(Modifier.weight(1f))
            T(listOfNotNull(channel.number?.toString(), channel.name).joinToString(" · "), Type.Title, maxLines = 1)
            ChannelMark(channel, 72.dp)
        }
        Column(Modifier.align(Alignment.BottomStart).padding(horizontal = Tok.SafeX).padding(bottom = 36.dp).fillMaxWidth()) {
            T(now?.title ?: stringResource(R.string.live_no_programme), Type.H1, maxLines = 1)
            now?.subtitle?.takeIf { it.isNotBlank() }?.let { T(it, Type.Label, Tok.TextSecondary, maxLines = 1) }
            Spacer(Modifier.height(18.dp))
            val progress = programmeProgress(now, clock)
            if (progress != null) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                    T(hourOf(now?.start).orEmpty(), Type.Numbers, maxLines = 1)
                    Box(Modifier.weight(1f).height(6.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.28f))) {
                        Box(Modifier.fillMaxWidth(progress).height(6.dp).background(Tok.HueTv))
                    }
                    T(hourOf(now?.end).orEmpty(), Type.Numbers, Tok.TextSecondary, maxLines = 1)
                }
                Spacer(Modifier.height(20.dp))
            }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                PlayerAction(if (paused) SolidIcons.Play else SolidIcons.Pause, stringResource(if (paused) R.string.player_play else R.string.player_pause), Modifier.focusRequester(play), primary = true) { togglePause(); onTouch() }
                if (behind) Button(stringResource(R.string.live_back), icon = SolidIcons.Play, kind = ButtonKind.Glass) { goLive(); onTouch() }
                if (next != null) T(stringResource(R.string.live_next, hourOf(next.start).orEmpty(), next.title), Type.Small, Tok.TextSecondary, maxLines = 1, modifier = Modifier.weight(1f).padding(start = 12.dp))
                else Spacer(Modifier.weight(1f))
                PlayerAction(Icons.ChevronUp, stringResource(R.string.live_ch_up)) { zap(1); onTouch() }
                PlayerAction(Icons.ChevronDown, stringResource(R.string.live_ch_down)) { zap(-1); onTouch() }
                PlayerAction(Icons.ListVideo, stringResource(R.string.live_channels), Modifier.focusRequester(list), onClick = onChannels)
            }
        }
    }
}

/** Every channel, from inside the player: what is on, one press away. Opens on the one being watched. */
@Composable
private fun ChannelsPanel(channels: List<Channel>, current: String, clock: Long, onPick: (String) -> Unit) {
    val focus = remember { FocusRequester() }
    val start = channels.indexOfFirst { it.id == current }.coerceAtLeast(0)
    val list = rememberLazyListState(initialFirstVisibleItemIndex = (start - 3).coerceAtLeast(0))
    LaunchedEffect(Unit) {
        withFrameNanos { }
        runCatching { focus.requestFocus() }
    }
    Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
        T(stringResource(R.string.live_channels), Type.H2)
        LazyColumn(state = list, verticalArrangement = Arrangement.spacedBy(6.dp), contentPadding = PaddingValues(vertical = Tok.RingRoom)) {
            items(channels, key = { it.id }) { c ->
                val on = c.id == current
                Row(
                    Modifier
                        .then(if (on) Modifier.focusRequester(focus) else Modifier)
                        .fillMaxWidth()
                        .tvPress(radius = 12.dp, grow = 1.01f) { onPick(c.id) }
                        .clip(Tok.RMd)
                        .background(if (on) Color.White.copy(alpha = 0.12f) else Color.Transparent)
                        .padding(horizontal = 14.dp, vertical = 10.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(14.dp),
                ) {
                    T(c.number?.toString().orEmpty(), Type.Numbers, Tok.TextMuted, maxLines = 1, modifier = Modifier.width(52.dp))
                    ChannelMark(c, 56.dp)
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        T(c.name, Type.Label, maxLines = 1)
                        T(c.now?.title ?: stringResource(R.string.live_no_programme), Type.Small, Tok.TextMuted, maxLines = 1)
                        programmeProgress(c.now, clock)?.let { p ->
                            Box(Modifier.padding(top = 4.dp).fillMaxWidth().height(4.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.18f))) {
                                Box(Modifier.fillMaxWidth(p).height(4.dp).background(Tok.HueTv))
                            }
                        }
                    }
                }
            }
        }
    }
}
