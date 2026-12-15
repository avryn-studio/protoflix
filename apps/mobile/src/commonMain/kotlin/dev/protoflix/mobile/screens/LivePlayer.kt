package dev.protoflix.mobile.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.gestures.detectVerticalDragGestures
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
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Channel
import dev.protoflix.core.playback.MediaPlayer
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.live_back
import dev.protoflix.mobile.res.live_channels
import dev.protoflix.mobile.res.live_failed
import dev.protoflix.mobile.res.live_next
import dev.protoflix.mobile.res.live_next_channel
import dev.protoflix.mobile.res.live_no_programme
import dev.protoflix.mobile.res.live_prev_channel
import dev.protoflix.mobile.res.live_releasing
import dev.protoflix.mobile.res.player_back_10
import dev.protoflix.mobile.res.player_failed
import dev.protoflix.mobile.res.player_forward_10
import dev.protoflix.mobile.res.player_pause
import dev.protoflix.mobile.res.player_play
import dev.protoflix.mobile.res.retry
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Curtain
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.PlayerWindow
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.VideoSurface
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.epochOf
import dev.protoflix.mobile.ui.errorText
import dev.protoflix.mobile.ui.hourMinute
import dev.protoflix.mobile.ui.nowMs
import dev.protoflix.mobile.ui.rememberCurtainLifted
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import org.jetbrains.compose.resources.stringResource

/*
 * A channel full screen, on the TV's live player (apps/tv/.../player/LivePlayer.kt): the channel alone on black until
 * its picture comes, then the picture and nothing else. A touch brings what is on and the controls; a swipe up or
 * down, or the arrows, change channel; a pause turns "live" into "delayed", one touch from live again.
 */

/** Behind live by this much, the badge becomes a way back. */
private const val BEHIND_MS = 8_000L

/** A run through the channels only opens the one it stops on. */
private const val ZAP_REST_MS = 450L

/** The channel a step away in the line-up, going round at its ends. */
internal fun channelAfter(channels: List<Channel>, current: String, step: Int): Channel? {
    if (channels.isEmpty()) return null
    val at = channels.indexOfFirst { it.id == current }
    if (at < 0) return channels.first()
    return channels[(at + step).mod(channels.size)]
}

@Composable
fun ChannelScreen(route: Route.Channel) {
    val platform = LocalPlatform.current
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val player = remember { platform.newPlayer() }
    val (list, _) = rememberChannels()
    val channels = list.orEmpty()
    var tuned by rememberSaveable { mutableStateOf(route.channelId) }
    val channel = channels.firstOrNull { it.id == tuned } ?: Channel(tuned, route.name)

    var failed by remember { mutableStateOf<Throwable?>(null) }
    var pictured by remember { mutableStateOf(false) }
    var buffering by remember { mutableStateOf(false) }
    var playing by remember { mutableStateOf(false) }
    var releasing by remember { mutableStateOf(false) }
    var reopen by remember { mutableIntStateOf(0) }
    var recoveries by remember { mutableIntStateOf(0) }
    var opened by remember { mutableStateOf(false) }
    var zapped by remember { mutableStateOf(false) }
    var aspect by remember { mutableStateOf<Float?>(null) }
    var inPip by remember { mutableStateOf(false) }
    var away by remember { mutableStateOf(false) }

    LaunchedEffect(tuned, reopen) {
        failed = null
        pictured = false
        releasing = false
        player.stop()
        if (opened) delay(ZAP_REST_MS)
        opened = true
        var busy = 0
        while (true) {
            try {
                val watch = api.watchChannel(tuned)
                releasing = false
                // The app left while the channel was opening: coming back asks for it again.
                if (away) break
                player.loadLive(api.absolute(watch.playlist))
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

    DisposableEffect(player) {
        player.listener = object : MediaPlayer.Listener {
            override fun onPlayingChanged(now: Boolean) {
                playing = now
            }

            override fun onState(state: MediaPlayer.State) {
                buffering = state == MediaPlayer.State.Buffering
            }

            override fun onFirstFrame() {
                pictured = true
                recoveries = 0
            }

            override fun onVideoSize(width: Int, height: Int, pixelRatio: Float) {
                if (width > 0 && height > 0) aspect = width * pixelRatio / height
            }

            override fun onFailure(failure: MediaPlayer.Failure) {
                // A live stream hiccups, or fell out of the window while paused: asked for again, three times.
                if (recoveries++ < 3) reopen++ else failed = ApiError(0, "tv_stream_failed")
            }
        }
        onDispose { player.release() }
    }

    var turn by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(80)
        turn = true
    }
    PlayerWindow(
        playing = playing,
        aspect = aspect,
        onPip = { inPip = it },
        // Leaving the app stops the sound and the tuner; coming back asks for the channel again.
        onBackground = { away = true; player.stop() },
        onForeground = { away = false; if (failed == null) reopen++ },
        landscape = turn,
    )

    var controls by remember { mutableStateOf(false) }
    var panel by remember { mutableStateOf(false) }
    var touched by remember { mutableIntStateOf(0) }
    LaunchedEffect(controls, touched, playing, panel) {
        if (controls && playing && !panel) {
            delay(4000)
            controls = false
        }
    }
    SystemBack(enabled = true) { if (panel) panel = false else nav.back() }

    var lag by remember { mutableLongStateOf(0L) }
    var clock by remember { mutableLongStateOf(nowMs()) }
    LaunchedEffect(controls, playing, pictured) {
        while (pictured && (controls || !playing)) {
            lag = player.liveLagMs ?: 0
            clock = nowMs()
            delay(500)
        }
    }
    val zap = { step: Int ->
        channelAfter(channels, tuned, step)?.let { zapped = true; tuned = it.id }
        Unit
    }

    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black)
            .pointerInput(channels) {
                detectTapGestures(onTap = { controls = !controls; touched++ })
            }
            .pointerInput(channels) {
                // A swipe up is the next channel, down the one before, as a thumb flicks through.
                var travel = 0f
                detectVerticalDragGestures(
                    onDragStart = { travel = 0f },
                    onDragEnd = { if (travel < -120f) zap(1) else if (travel > 120f) zap(-1) },
                    onVerticalDrag = { _, dy -> travel += dy },
                )
            },
        contentAlignment = Alignment.Center,
    ) {
        Box(if (aspect != null) Modifier.aspectRatio(aspect!!) else Modifier.fillMaxSize()) { VideoSurface(player, Modifier.fillMaxSize()) }
        if (pictured && buffering && failed == null && !controls) Spinner(Modifier.size(40.dp), Tok.Text)

        val problem = failed
        if (problem != null) {
            Veil {
                Column(Modifier.widthIn(max = 420.dp).padding(Tok.Sp6), horizontalAlignment = Alignment.CenterHorizontally) {
                    T(stringResource(Res.string.player_failed), Type.Heading, align = TextAlign.Center)
                    Spacer(Modifier.height(Tok.Sp2))
                    T(if (problem is ApiError && problem.code == "tv_stream_failed") stringResource(Res.string.live_failed) else errorText(problem), Type.Body, Tok.TextSecondary, align = TextAlign.Center)
                    Spacer(Modifier.height(Tok.Sp5))
                    Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                        Button(stringResource(Res.string.back), { nav.back() })
                        Button(stringResource(Res.string.retry), { recoveries = 0; reopen++ }, kind = ButtonKind.Contrast, icon = Icons.RotateCw)
                    }
                }
            }
        } else if (!inPip) {
            AnimatedVisibility(controls && pictured, enter = fadeIn(), exit = fadeOut(), modifier = Modifier.fillMaxSize()) {
                LiveControls(
                    channel, playing, lag, clock,
                    onPause = { player.playWhenReady = !player.playWhenReady; touched++ },
                    onLive = { player.seekToLive(); player.playWhenReady = true; touched++ },
                    onZap = { zap(it); touched++ },
                    onChannels = { panel = true },
                )
            }
            // A new curtain per channel, so its mark comes into focus again; a zap holds less than an opening.
            key(tuned) {
                val lifted = rememberCurtainLifted(pictured, holdMs = if (zapped) 500 else dev.protoflix.mobile.ui.CURTAIN_HOLD_MS)
                val base = session.server.orEmpty()
                Curtain(
                    lifted = lifted,
                    key = channel.id,
                    backdrop = artUrl(base, channel.now?.image, ArtWidth.Large),
                    logo = artUrl(base, channel.logo, ArtWidth.Small),
                    title = channel.now?.title ?: channel.name,
                    over = listOfNotNull(channel.number?.toString(), channel.name).joinToString(" · "),
                    under = if (releasing) stringResource(Res.string.live_releasing) else null,
                )
            }
        }
        if (panel) {
            ChannelsPanel(channels, tuned, clock, onClose = { panel = false }) { id ->
                zapped = true
                tuned = id
                panel = false
            }
        }
    }
}

@Composable
private fun LiveControls(
    c: Channel,
    playing: Boolean,
    lag: Long,
    clock: Long,
    onPause: () -> Unit,
    onLive: () -> Unit,
    onZap: (Int) -> Unit,
    onChannels: () -> Unit,
) {
    val nav = LocalNav.current
    Box(
        Modifier
            .fillMaxSize()
            .background(Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.7f), 0.3f to Color.Transparent, 0.6f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.8f)))
            .windowInsetsPadding(WindowInsets.safeDrawing),
    ) {
        Row(Modifier.fillMaxWidth().padding(Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
            IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
            Spacer(Modifier.width(Tok.Sp2))
            ChannelMark(c, 40.dp)
            Column(Modifier.weight(1f).padding(horizontal = Tok.Sp3)) {
                T(listOfNotNull(c.number?.toString(), c.name).joinToString(" · "), Type.Caption, Tok.TextSecondary, maxLines = 1)
                T(c.now?.title ?: stringResource(Res.string.live_no_programme), Type.Label.copy(fontWeight = FontWeight.SemiBold), maxLines = 1)
            }
            IconButton(Icons.ListVideo, stringResource(Res.string.live_channels), onChannels)
        }

        Row(Modifier.align(Alignment.Center), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Tok.Sp8)) {
            IconButton(Icons.SkipBack, stringResource(Res.string.live_prev_channel), { onZap(-1) }, ground = Color.Black.copy(alpha = 0.35f))
            Box(
                Modifier.size(72.dp).background(Color.Black.copy(alpha = 0.35f), Tok.RPill)
                    .clickable(onClickLabel = stringResource(if (playing) Res.string.player_pause else Res.string.player_play), role = Role.Button, onClick = onPause),
                contentAlignment = Alignment.Center,
            ) { Icon(if (playing) Icons.Pause else Icons.Play, size = 32.dp) }
            IconButton(Icons.SkipForward, stringResource(Res.string.live_next_channel), { onZap(1) }, ground = Color.Black.copy(alpha = 0.35f))
        }

        Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(horizontal = Tok.Sp5, vertical = Tok.Sp4)) {
            val p = c.now
            val start = epochOf(p?.start)
            val end = epochOf(p?.end)
            if (start != null && end != null && end > start) {
                val f = ((clock - start).toFloat() / (end - start)).coerceIn(0f, 1f)
                Box(Modifier.fillMaxWidth().height(4.dp).background(Color.White.copy(alpha = 0.25f), Tok.RPill)) {
                    Box(Modifier.fillMaxWidth(f).height(4.dp).background(Color.White, Tok.RPill))
                }
                Spacer(Modifier.height(Tok.Sp2))
                Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                    T(hourMinute(start), Type.Caption, Tok.TextSecondary)
                    Spacer(Modifier.weight(1f))
                    T(hourMinute(end), Type.Caption, Tok.TextSecondary)
                }
                Spacer(Modifier.height(Tok.Sp2))
            }
            Row(verticalAlignment = Alignment.CenterVertically) {
                if (lag > BEHIND_MS || !playing) {
                    Button(stringResource(Res.string.live_back), onLive, kind = ButtonKind.Contrast, icon = Icons.Radio)
                } else {
                    OnAir()
                }
                c.next?.let { n ->
                    Spacer(Modifier.width(Tok.Sp4))
                    T(stringResource(Res.string.live_next, epochOf(n.start)?.let(::hourMinute).orEmpty(), n.title), Type.Caption, Tok.TextSecondary, maxLines = 1)
                }
            }
        }
    }
}

/** The line-up beside the picture: a touch tunes. */
@Composable
private fun ChannelsPanel(channels: List<Channel>, tuned: String, now: Long, onClose: () -> Unit, onTune: (String) -> Unit) {
    val state = rememberLazyListState(initialFirstVisibleItemIndex = channels.indexOfFirst { it.id == tuned }.coerceAtLeast(0))
    Box(
        Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.5f)).clickable(remember { MutableInteractionSource() }, null, onClick = onClose),
        contentAlignment = Alignment.CenterEnd,
    ) {
        LazyColumn(
            Modifier.fillMaxHeight().width(380.dp).background(Tok.FloatBg).clickable(remember { MutableInteractionSource() }, null) {}
                .windowInsetsPadding(WindowInsets.safeDrawing),
            state = state,
            contentPadding = PaddingValues(vertical = Tok.Sp3),
        ) {
            items(channels, key = { it.id }) { c ->
                val here = c.id == tuned
                Row(
                    Modifier.fillMaxWidth().background(if (here) Color.White.copy(alpha = 0.1f) else Color.Transparent)
                        .clickable(role = Role.Button, onClickLabel = c.name) { onTune(c.id) }
                        .padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
                    verticalAlignment = Alignment.CenterVertically,
                ) {
                    ChannelMark(c, 44.dp)
                    Spacer(Modifier.width(Tok.Sp3))
                    Column(Modifier.weight(1f)) {
                        T(listOfNotNull(c.number?.toString(), c.name).joinToString(" · "), Type.Caption, Tok.TextMuted, maxLines = 1)
                        T(c.now?.title ?: "—", Type.Label.copy(fontWeight = if (here) FontWeight.Bold else FontWeight.Medium), maxLines = 1)
                        programmeProgress(c.now, now)?.let { f ->
                            Spacer(Modifier.height(4.dp))
                            Box(Modifier.fillMaxWidth().height(2.dp).background(Color.White.copy(alpha = 0.14f))) {
                                Box(Modifier.fillMaxWidth(f).height(2.dp).background(Color.White.copy(alpha = 0.8f)))
                            }
                        }
                    }
                }
            }
        }
    }
}

/**
 * A file played as it is, full screen: a recording of the box. One still being made reaches the end of what exists:
 * it is opened again there, until it stops growing.
 */
@Composable
fun ClipScreen(route: Route.Clip) {
    val platform = LocalPlatform.current
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val player = remember { platform.newPlayer() }
    var playing by remember { mutableStateOf(false) }
    var state by remember { mutableStateOf(MediaPlayer.State.Idle) }
    var failed by remember { mutableStateOf(false) }
    var pictured by remember { mutableStateOf(false) }
    var aspect by remember { mutableStateOf<Float?>(null) }
    var position by remember { mutableLongStateOf(0L) }
    var duration by remember { mutableLongStateOf(0L) }
    var inPip by remember { mutableStateOf(false) }
    val url = remember(route) { api.absolute(route.url) }

    DisposableEffect(player) {
        player.listener = object : MediaPlayer.Listener {
            override fun onPlayingChanged(now: Boolean) {
                playing = now
            }

            override fun onState(now: MediaPlayer.State) {
                state = now
                if (now == MediaPlayer.State.Ended && route.growing) {
                    // Still being recorded: what came since is read from where the picture stopped.
                    player.load(url, hls = false, growing = true, startMs = player.positionMs)
                    player.playWhenReady = true
                }
            }

            override fun onFirstFrame() {
                pictured = true
            }

            override fun onVideoSize(width: Int, height: Int, pixelRatio: Float) {
                if (width > 0 && height > 0) aspect = width * pixelRatio / height
            }

            override fun onFailure(failure: MediaPlayer.Failure) {
                failed = true
            }
        }
        player.load(url, hls = false, growing = route.growing, startMs = 0)
        player.playWhenReady = true
        onDispose { player.release() }
    }
    LaunchedEffect(player) {
        while (true) {
            position = player.positionMs
            player.knownDurationMs?.takeIf { it > 0 }?.let { duration = it }
            delay(500)
        }
    }
    var turn by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(80)
        turn = true
    }
    PlayerWindow(playing, aspect, onPip = { inPip = it }, onBackground = { player.playWhenReady = false }, onForeground = {}, landscape = turn)
    SystemBack(enabled = true) { nav.back() }

    var controls by remember { mutableStateOf(false) }
    var touched by remember { mutableIntStateOf(0) }
    LaunchedEffect(controls, playing, touched) {
        if (controls && playing) {
            delay(3000)
            controls = false
        }
    }
    val lifted = rememberCurtainLifted(pictured || failed)
    Box(
        Modifier.fillMaxSize().background(Color.Black).pointerInput(Unit) {
            detectTapGestures(
                onTap = { controls = !controls; touched++ },
                onDoubleTap = { at -> player.seekTo((player.positionMs + if (at.x < size.width / 2f) -10_000 else 10_000).coerceAtLeast(0)); controls = true; touched++ },
            )
        },
        contentAlignment = Alignment.Center,
    ) {
        Box(aspect?.let { Modifier.aspectRatio(it) } ?: Modifier.fillMaxSize()) { VideoSurface(player, Modifier.fillMaxSize()) }
        when {
            failed -> Veil {
                Column(Modifier.widthIn(max = 420.dp).padding(Tok.Sp6), horizontalAlignment = Alignment.CenterHorizontally) {
                    T(stringResource(Res.string.player_failed), Type.Heading, align = TextAlign.Center)
                    Spacer(Modifier.height(Tok.Sp5))
                    Button(stringResource(Res.string.back), { nav.back() })
                }
            }
            !inPip && lifted && state == MediaPlayer.State.Buffering && !controls -> Spinner(Modifier.size(40.dp), Tok.Text)
        }
        if (!inPip && !failed) {
            AnimatedVisibility(controls && lifted, enter = fadeIn(), exit = fadeOut(), modifier = Modifier.fillMaxSize()) {
                Box(
                    Modifier.fillMaxSize()
                        .background(Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.65f), 0.3f to Color.Transparent, 0.65f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.75f)))
                        .windowInsetsPadding(WindowInsets.safeDrawing),
                ) {
                    Row(Modifier.fillMaxWidth().padding(Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
                        IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
                        T(route.title, Type.Label, maxLines = 1, modifier = Modifier.weight(1f).padding(horizontal = Tok.Sp2))
                    }
                    Row(Modifier.align(Alignment.Center), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Tok.Sp8)) {
                        IconButton(Icons.RotateCcw, stringResource(Res.string.player_back_10), { player.seekTo((player.positionMs - 10_000).coerceAtLeast(0)); touched++ })
                        Box(
                            Modifier.size(72.dp).background(Color.Black.copy(alpha = 0.35f), Tok.RPill)
                                .clickable(onClickLabel = stringResource(if (playing) Res.string.player_pause else Res.string.player_play), role = Role.Button) {
                                    player.playWhenReady = !player.playWhenReady; touched++
                                },
                            contentAlignment = Alignment.Center,
                        ) { Icon(if (playing) Icons.Pause else Icons.Play, size = 32.dp) }
                        IconButton(Icons.RotateCw, stringResource(Res.string.player_forward_10), { player.seekTo(player.positionMs + 10_000); touched++ })
                    }
                    Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(horizontal = Tok.Sp4, vertical = Tok.Sp3)) {
                        SeekBar(position, duration, onSeek = { player.seekTo(it); touched++ }, onScrub = { touched++ })
                        Row(Modifier.fillMaxWidth()) {
                            T(clock(position), Type.Caption, Tok.TextSecondary)
                            Spacer(Modifier.weight(1f))
                            T(clock(duration), Type.Caption, Tok.TextSecondary)
                        }
                    }
                }
            }
            Curtain(lifted = lifted, key = route.url, backdrop = null, logo = null, title = route.title)
        }
    }
}
