package dev.protoflix.tv.ui.player

import dev.protoflix.tv.ui.design.shownTitle
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.foundation.clickable
import androidx.compose.foundation.border
import androidx.compose.animation.animateContentSize
import androidx.compose.animation.core.animateDpAsState
import android.view.KeyEvent as NativeKey
import android.view.SurfaceView
import android.view.View
import androidx.activity.compose.BackHandler
import androidx.annotation.OptIn
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onKeyEvent
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.graphics.asImageBitmap
import androidx.media3.common.text.Cue as MediaCue
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.media3.common.C
import androidx.media3.common.MimeTypes
import androidx.media3.common.Player
import androidx.media3.common.VideoSize
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import coil3.request.allowRgb565
import dev.protoflix.core.api.ApiError
import androidx.compose.ui.res.pluralStringResource
import dev.protoflix.core.api.diagnosis
import dev.protoflix.core.api.PlaybackDiagnosis
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.Marker
import dev.protoflix.core.api.PlanReason
import dev.protoflix.core.api.Previews
import dev.protoflix.core.api.SubtitleResult
import dev.protoflix.core.api.SubtitleSearch
import dev.protoflix.core.playback.Band
import dev.protoflix.core.playback.Cue
import dev.protoflix.core.playback.audioDetail
import dev.protoflix.core.playback.cueAt
import dev.protoflix.core.playback.cueWait
import dev.protoflix.core.playback.playedAudioName
import dev.protoflix.core.playback.playedVideoName
import dev.protoflix.core.surfaces.Placement
import dev.protoflix.core.surfaces.SurfaceRef
import dev.protoflix.tv.R
import dev.protoflix.tv.app
import dev.protoflix.tv.data.ModuleSurfaces
import dev.protoflix.tv.data.ServerModules
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.BadgeRow
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.IconButton
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalServerBase
import dev.protoflix.tv.ui.design.LocalTone
import dev.protoflix.tv.ui.design.SolidIcons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Tone
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.artUrl
import dev.protoflix.tv.ui.design.rememberTitleColor
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.screens.SceneImage
import dev.protoflix.tv.ui.screens.SidePanel
import dev.protoflix.tv.ui.screens.errorText
import dev.protoflix.tv.ui.screens.formatClock
import dev.protoflix.tv.ui.screens.formatDuration
import dev.protoflix.tv.ui.surfaces.SurfaceContext
import dev.protoflix.tv.ui.surfaces.SurfacePanelContent
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/*
 * The player. Compose draws only what floats over the picture, and the picture stays on its own
 * surface: the interface hidden, this screen spends nothing but the subtitles' clock.
 */

/** The app is not on screen: nothing may start to play. */
internal val Lifecycle.away: Boolean get() = !currentState.isAtLeast(Lifecycle.State.STARTED)

private enum class Panel { Tracks, Plan, Episodes, Together }

@OptIn(UnstableApi::class)
@Composable
fun PlayerScreen(args: Screen.Player) {
    val context = LocalContext.current
    val session = LocalSession.current
    val nav = LocalNav.current
    val fx = LocalEffects.current
    val scope = rememberCoroutineScope()
    val store = context.app.store
    val controller = remember(args) { PlaybackController(context, session.api!!.lent(args.pass), store, scope) }
    val view = LocalView.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle

    LaunchedEffect(args) {
        MusicPlayback.stop()
        // A title opened otherwise than by the chain starts from the account's preferences alone.
        if (!args.chained) Sitting.clear()
        controller.start(args.itemId, args.parentId, args.fromStart, args.atMs)
    }
    // The phone drives this player too (ADR 0044).
    dev.protoflix.tv.ui.remote.RemotePlayer(controller, args)
    // Synced playback (ADR 0064): the player follows the room this TV is in, and its own moves go there.
    var togetherLine by remember { mutableStateOf<String?>(null) }
    var togetherSerial by remember { mutableIntStateOf(0) }
    val follower = remember(controller) {
        togetherFollower(
            dev.protoflix.core.together.TogetherCalls(session.api!!), controller, args.parentId,
            notify = { n -> togetherLine = togetherNoticeText(context, n); togetherSerial++ },
            goTo = { m, at -> nav.replace(Screen.Player(m.item_id, m.title_id.takeIf { it != m.item_id }, fromStart = false, atMs = at, chained = true, pass = args.pass)) },
        )
    }
    LaunchedEffect(follower) { follower.run(this) }
    // When the next episode starts by itself: set once when its card first shows, so the controls coming
    // and going over the card never start the count again. Staying for the credits gives the end its own count.
    var deadline by remember { mutableLongStateOf(0L) }
    DisposableEffect(controller) {
        view.keepScreenOn = true
        val observer = LifecycleEventObserver { _, event ->
            when (event) {
                // The next episode prepared is let go too: its conversion would hold a place for nobody.
                Lifecycle.Event.ON_STOP -> { controller.suspendPlayback(); controller.dropNext() }
                Lifecycle.Event.ON_START -> {
                    // The count to the next episode starts over: it did not run while the app was away.
                    if (deadline > 0L) {
                        deadline = System.currentTimeMillis() + NEXT_COUNTDOWN_S * 1000L
                        controller.prepareNext()
                    }
                    controller.resumePlayback()
                }
                else -> Unit
            }
        }
        lifecycle.addObserver(observer)
        // Put up with the app already away, it never hears ON_STOP: the next episode played on behind the home screen
        // (seen on the TV, 2026-12-15).
        if (lifecycle.away) controller.suspendPlayback()
        onDispose {
            lifecycle.removeObserver(observer)
            view.keepScreenOn = false
            controller.release()
            // The home screen's row follows each film or episode left, the next one of a chain included: when only the
            // app's leaving updated it, a TV turned off after an evening of episodes kept the first one (2026-12-06).
            context.app.syncWatchNext(delayMs = 2_000)
        }
    }

    var controls by remember { mutableStateOf(false) }
    var touched by remember { mutableLongStateOf(System.currentTimeMillis()) }
    var panel by remember { mutableStateOf<Panel?>(null) }
    val show = { controls = true; touched = System.currentTimeMillis() }
    // Where the controls open: on the buttons after up, down or OK, on the line after a jump left or right.
    var toButtons by remember { mutableStateOf(false) }

    // Controls rest after five seconds, unless a panel is open; a little longer in pause, where the pause screen takes over.
    LaunchedEffect(controls, touched, controller.isPlaying, panel) {
        if (controls && panel == null) {
            delay(if (controller.isPlaying) 5000 else 7000)
            controls = false
        }
    }

    val back = {
        when {
            // Leaving the player: a next episode prepared for it is closed at once.
            controller.phase is PlaybackController.Phase.Failed -> { controller.dropNext(); nav.back() }
            panel != null -> panel = null
            controls -> controls = false
            else -> { controller.dropNext(); nav.back() }
        }
        Unit
    }
    BackHandler(onBack = back)

    val phase = controller.phase
    val pictured = controller.pictured
    // The opening holds a moment, so it is seen and not flashed, however fast the picture comes.
    var held by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(if (fx.dissolves) CURTAIN_HOLD_MS else 0)
        held = true
    }
    // Up only once it really plays: a first picture can come before the player has reached the start (a cast, a resume).
    val lifted = pictured && held && controller.started
    // Credits with an episode after them: the next one is offered over them, unless the viewer stays for them.
    var watchCredits by remember { mutableStateOf(false) }
    val next = controller.nextEpisode
    // Asked at the very moment, not at the last drawing: nothing is drawn while the app is away.
    val due = { deadline > 0L && System.currentTimeMillis() >= deadline && !lifecycle.away }
    val goNext = { next?.let { n -> nav.replace(Screen.Player(n.id, args.parentId, fromStart = true, chained = true, pass = args.pass)) }; Unit }
    val offering = phase is PlaybackController.Phase.Playing && pictured && !controls && panel == null &&
        controller.marker?.kind == "credits" && next != null && !watchCredits
    val cardUp = offering || (phase is PlaybackController.Phase.Ended && next != null)
    // A pause during the credits holds the countdown; playing again lets it run from where it was (as on the web).
    LaunchedEffect(controller.isPlaying) {
        if (!controller.isPlaying && deadline > 0L && controller.phase !is PlaybackController.Phase.Ended) {
            val left = (deadline - System.currentTimeMillis()).coerceAtLeast(1_000L)
            while (true) {
                deadline = System.currentTimeMillis() + left
                delay(250)
            }
        }
    }
    LaunchedEffect(cardUp) {
        if (cardUp && deadline == 0L) {
            deadline = System.currentTimeMillis() + NEXT_COUNTDOWN_S * 1000L
            // Its session opened now: the server converts it during the countdown, and it starts at once.
            controller.prepareNext()
        }
    }
    // Its buttons, or the last screen's, take left and right: the remote moves between them instead of seeking.
    val choosing = offering || phase is PlaybackController.Phase.Ended
    // Picked up in the middle: for a few seconds, OK starts over instead of pausing.
    val offerStart = controller.resumedFrom != null && pictured && phase is PlaybackController.Phase.Playing && !choosing
    LaunchedEffect(offerStart) { if (offerStart) { delay(15_000); controller.dismissResume() } }

    val colour = rememberTitleColor(controller.detail?.id, controller.detail?.backdrop)
    val tone = if (fx.ambient && controller.detail != null) Tone.of(colour) else Tone.Neutral

    androidx.compose.runtime.CompositionLocalProvider(LocalTone provides tone) {
        val root = remember { FocusRequester() }
        // A marker's button leaving takes focus with it: without this, the remote would reach nothing.
        // Also when the viewer stays for the credits: their card leaves, the credits go on.
        val buttonUp = choosing || hasMarkerAction(controller.marker, store.skipIntro, next != null && !watchCredits)
        LaunchedEffect(controls, panel, buttonUp) { if (!controls && panel == null && !buttonUp) runCatching { root.requestFocus() } }
        Box(
            Modifier
                .fillMaxSize()
                .background(Color.Black)
                .focusRequester(root)
                .onPreviewKeyEvent { e ->
                    if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    touched = System.currentTimeMillis()
                    when (e.nativeKeyEvent.keyCode) {
                        // Taken here: left to Compose, Back from a focused button only moves focus out, and the press is lost.
                        NativeKey.KEYCODE_BACK -> { back(); true }
                        // Until the picture comes, the curtain has nothing to act on.
                        else -> if (!pictured && phase is PlaybackController.Phase.Playing) true else when (e.nativeKeyEvent.keyCode) {
                        NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> { controller.togglePause(); show(); true }
                        NativeKey.KEYCODE_MEDIA_PLAY -> { controller.player.play(); true }
                        NativeKey.KEYCODE_MEDIA_PAUSE -> { controller.player.pause(); show(); true }
                        NativeKey.KEYCODE_MEDIA_FAST_FORWARD -> { controller.seekBy(30_000); show(); true }
                        NativeKey.KEYCODE_MEDIA_REWIND -> { controller.seekBy(-10_000); show(); true }
                        else -> if (controls || panel != null) false else when (e.nativeKeyEvent.keyCode) {
                            NativeKey.KEYCODE_DPAD_CENTER, NativeKey.KEYCODE_ENTER -> { if (choosing || offerStart || hasMarkerAction(controller.marker, store.skipIntro, next != null && !watchCredits)) false else { controller.togglePause(); toButtons = true; show(); true } }
                            NativeKey.KEYCODE_DPAD_LEFT -> if (choosing) false else { controller.seekBy(-10_000); toButtons = false; show(); true }
                            NativeKey.KEYCODE_DPAD_RIGHT -> if (choosing) false else { controller.seekBy(30_000); toButtons = false; show(); true }
                            NativeKey.KEYCODE_DPAD_UP, NativeKey.KEYCODE_DPAD_DOWN -> { toButtons = true; show(); true }
                            else -> false
                        }
                        }
                    }
                }
                .focusable(),
        ) {
            // Its shape is known before its first picture: the surface never moves under the viewer's eyes.
            VideoSurface(controller.player, controller.version?.video?.firstOrNull()?.let { t -> shapeOf(t.width, t.height) })
            SubtitleLayer(controller, controls)
            PictureSubtitleLayer(controller)
            PauseScreen(controller, visible = pictured && !controls && panel == null, Modifier.fillMaxSize())

            when (phase) {
                is PlaybackController.Phase.Failed -> FailedLayer(errorText(phase.error), full = (phase.error as? ApiError)?.full == true) { nav.back() }
                PlaybackController.Phase.Ended -> if (next != null) {
                    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.72f)), contentAlignment = Alignment.Center) {
                        NextCard(controller, next, store.autoplayNext, deadline, due, onNext = goNext, onStay = null)
                    }
                } else {
                    EndScreen(controller, onReplay = { controller.replay() }, onBack = { nav.back() })
                }
                else -> {
                    if (pictured && controller.buffering) Preparing(tone.mark, stringResource(if (controller.serverSlow) R.string.player_server_slow else R.string.player_loading), Modifier.align(Alignment.Center))
                    val offered = next?.takeIf { offering }
                    if (offered != null) {
                        Box(Modifier.align(Alignment.BottomEnd).padding(end = Tok.SafeX, bottom = 72.dp)) {
                            NextCard(controller, offered, store.autoplayNext, deadline, due, onNext = goNext, onStay = { watchCredits = true; deadline = 0L; controller.dropNext() })
                        }
                    } else if (offerStart) {
                        StartOverAction(controller, controls, Modifier.align(Alignment.BottomEnd).padding(end = Tok.SafeX, bottom = if (controls) 240.dp else 72.dp))
                    } else if (controller.marker?.kind != "credits") {
                        MarkerAction(controller, controls, Modifier.align(Alignment.BottomEnd).padding(end = Tok.SafeX, bottom = if (controls) 240.dp else 72.dp))
                    }
                }
            }

            // « Jamais de pause » lowered the picture: said once per new height, for a few seconds, as on the web.
            var loweredNote by remember { mutableStateOf<Int?>(null) }
            LaunchedEffect(controller.lowered) {
                val l = controller.lowered ?: return@LaunchedEffect
                if (l.sessionId != controller.session?.id) return@LaunchedEffect
                loweredNote = l.height
                delay(6_000)
                loweredNote = null
            }
            AnimatedVisibility(
                loweredNote != null && phase is PlaybackController.Phase.Playing,
                enter = fadeIn(tween(if (fx.dissolves) 260 else 0)), exit = fadeOut(tween(if (fx.dissolves) 220 else 0)),
                modifier = Modifier.align(Alignment.TopCenter).padding(top = Tok.SafeY),
            ) {
                T(
                    stringResource(R.string.player_lowered, loweredNote ?: 0), Type.Label, Tok.Text,
                    Modifier.clip(Tok.RPill).background(Color.Black.copy(alpha = 0.5f)).border(1.dp, Color.White.copy(alpha = 0.12f), Tok.RPill)
                        .padding(horizontal = 22.dp, vertical = 10.dp),
                    maxLines = 1,
                )
            }

            // A stopped playback shows its reason and its way out, and nothing over them.
            AnimatedVisibility(controls && pictured && phase is PlaybackController.Phase.Playing, enter = fadeIn(tween(if (fx.dissolves) 260 else 0)) + androidx.compose.animation.slideInVertically(tween(if (fx.focusMotion) 600 else 0, easing = Tok.EaseCine)) { it / 70 }, exit = fadeOut(tween(if (fx.dissolves) 220 else 0)) + androidx.compose.animation.slideOutVertically(tween(if (fx.focusMotion) 400 else 0, easing = Tok.EaseCine)) { it / 70 }) {
                Controls(controller, panel, toButtons, onOpen = { panel = it; touched = System.currentTimeMillis() }, onTouch = { touched = System.currentTimeMillis() })
            }
            // The next episode in a row opens straight in: no curtain between two episodes (as on the web).
            if (phase !is PlaybackController.Phase.Failed && !args.chained) {
                val d = controller.detail
                val logo = controller.logo
                val isEpisode = d?.kind == "episode"
                val seriesName = controller.series?.title?.takeIf { logo == null }
                Curtain(
                    lifted = lifted,
                    tone = tone.mark,
                    backdrop = d?.let { SceneImage(it.id, it.backdrop?.url) },
                    title = d?.takeIf { isEpisode || logo == null }?.shownTitle(),
                    // The line's place is kept while the season is on its way: nothing shifts when it comes.
                    under = if (isEpisode) episodeLine(controller) ?: " " else null,
                ) {
                    when {
                        logo != null -> Artwork(logo.url, d?.id.orEmpty(), ArtWidth.Logo, Modifier.height(170.dp).width(760.dp), scale = ContentScale.Fit, alignment = Alignment.Center, drawnBehind = false)
                        seriesName != null -> T(seriesName, Type.H1.copy(textAlign = TextAlign.Center), maxLines = 2)
                        else -> Spacer(Modifier.height(if (d == null || isEpisode) 170.dp else 0.dp))
                    }
                }
            }
            TogetherLine(togetherLine, togetherSerial, Modifier.align(Alignment.TopCenter))
            panel?.takeIf { phase !is PlaybackController.Phase.Failed }?.let { p ->
                SidePanel {
                    when (p) {
                        Panel.Tracks -> TracksPanel(controller)
                        Panel.Plan -> PlanPanel(controller, args.pass)
                        Panel.Together -> TogetherPanel(follower)
                        Panel.Episodes -> EpisodesPanel(controller) { id -> nav.replace(Screen.Player(id, args.parentId, fromStart = false, pass = args.pass)) }
                    }
                }
            }
        }
    }
}

@OptIn(UnstableApi::class)
@Composable
internal fun VideoSurface(player: ExoPlayer, expected: Float? = null) {
    // The film's own shape, black bands around it: a surface left to fill the screen stretches a 2.39:1 picture.
    var decoded by remember { mutableStateOf(videoShape(player.videoSize)) }
    val shape = decoded ?: expected
    DisposableEffect(player) {
        val listener = object : Player.Listener {
            override fun onVideoSizeChanged(videoSize: VideoSize) {
                decoded = videoShape(videoSize)
            }
        }
        player.addListener(listener)
        onDispose { player.removeListener(listener) }
    }
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        AndroidView(
            factory = { ctx -> SurfaceView(ctx).also { player.setVideoSurfaceView(it) } },
            modifier = shape?.let { Modifier.aspectRatio(it) } ?: Modifier.fillMaxSize(),
            onRelease = { player.clearVideoSurface() },
        )
    }
}

/** Width over height as displayed, pixel shape included; null until the first frame says. */
@OptIn(UnstableApi::class)
internal fun videoShape(size: VideoSize): Float? =
    if (size.width > 0 && size.height > 0) size.width * size.pixelWidthHeightRatio / size.height else null

/** What a track says of its shape, before anything is decoded. */
internal fun shapeOf(width: Int?, height: Int?): Float? =
    if (width != null && height != null && width > 0 && height > 0) width.toFloat() / height else null

/** The foot and head shades of the controls: the web's, into plain black over the film; with the title's colour rising from below when staged. */
private fun Modifier.controlShades(glow: Color?): Modifier = drawWithCache {
    val top = Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.78f), 0.14f to Color.Black.copy(alpha = 0.5f), 0.34f to Color.Transparent)
    val foot = Brush.verticalGradient(0.55f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.88f))
    val rise = glow?.let { Brush.radialGradient(0f to it.copy(alpha = 0.4f), 1f to Color.Transparent, center = Offset(size.width * 0.3f, size.height), radius = size.width * 0.5f) }
    onDrawBehind {
        drawRect(top)
        if (rise != null) drawRect(rise)
        drawRect(foot)
    }
}

/**
 * A few seconds into a pause, once the controls rest, the film says what it is and how long is left, as on the site.
 * Any press of the remote brings the controls back.
 */
@Composable
private fun PauseScreen(c: PlaybackController, visible: Boolean, modifier: Modifier) {
    val context = LocalContext.current
    val fx = LocalEffects.current
    val paused = visible && !c.isPlaying && !c.buffering && c.phase is PlaybackController.Phase.Playing
    var shown by remember { mutableStateOf(false) }
    LaunchedEffect(paused) {
        if (paused) {
            delay(800)
            shown = true
        } else {
            shown = false
        }
    }
    AnimatedVisibility(shown, modifier, enter = fadeIn(tween(if (fx.dissolves) 700 else 0)), exit = fadeOut(tween(if (fx.dissolves) 180 else 0))) {
        val d = c.detail ?: return@AnimatedVisibility
        val left = (c.duration - c.position).coerceAtLeast(0)
        val endsAt = remember(left) { java.time.LocalTime.now().plusSeconds(left / 1000).format(java.time.format.DateTimeFormatter.ofPattern("HH:mm")) }
        Box(
            Modifier.fillMaxSize().drawWithCache {
                val veil = Brush.horizontalGradient(0f to Color.Black.copy(alpha = 0.88f), 0.7f to Color.Black.copy(alpha = 0.25f))
                onDrawBehind { drawRect(veil) }
            },
            contentAlignment = Alignment.CenterStart,
        ) {
            Column(Modifier.padding(start = Tok.PageStart).width(900.dp)) {
                val tone = LocalTone.current
                // Line after line, as on the site: each rises a little, a beat after the one above it.
                var n = 0
                @Composable
                fun Modifier.rise(): Modifier {
                    val i = n++
                    val shown = remember { androidx.compose.animation.core.Animatable(if (fx.dissolves) 0f else 1f) }
                    LaunchedEffect(Unit) { delay(80L * i); shown.animateTo(1f, tween(900, easing = Tok.EaseCine)) }
                    return graphicsLayer { alpha = shown.value; translationY = (1f - shown.value) * 8.dp.toPx() }
                }
                T(stringResource(R.string.player_watching).uppercase(), Type.Small.copy(letterSpacing = 2.sp, fontWeight = FontWeight.SemiBold), if (fx.flourish) tone.mark else Tok.TextSecondary, Modifier.rise(), maxLines = 1)
                val logo = c.logo
                if (logo != null) {
                    Artwork(logo.url, d.id, ArtWidth.Logo, Modifier.rise().padding(top = 18.dp).height(150.dp).width(640.dp), scale = ContentScale.Fit, alignment = Alignment.CenterStart, drawnBehind = false)
                } else {
                    T(c.series?.title ?: d.title, Type.Display, modifier = Modifier.rise().padding(top = 12.dp), maxLines = 2)
                }
                episodeLine(c)?.let { T(listOfNotNull(it, d.shownTitle().takeIf { logo != null || c.series != null }).joinToString(" · "), Type.Title, Tok.Text, Modifier.rise().padding(top = 20.dp), maxLines = 1) }
                d.synopsis?.takeIf { it.isNotBlank() }?.let { T(it, Type.Body.copy(lineHeight = 36.sp), Tok.TextSecondary, Modifier.rise().padding(top = 22.dp), maxLines = 4) }
                Row(Modifier.rise().padding(top = 30.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(18.dp)) {
                    val seen = if (c.duration > 0) (c.position.toFloat() / c.duration).coerceIn(0f, 1f) else 0f
                    Box(Modifier.width(220.dp).height(4.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.22f))) {
                        Box(Modifier.fillMaxWidth(seen).fillMaxHeight().background(if (fx.flourish) tone.mark else Tok.Text))
                    }
                    T(stringResource(R.string.player_left_until, formatDuration(context, left), endsAt), Type.Label, Tok.TextSecondary, maxLines = 1)
                }
            }
        }
    }
}

/** "Saison 2 · Épisode 3": what numbers an episode, named as its series page names its seasons. */
@Composable
private fun episodeLine(c: PlaybackController): String? {
    val d = c.detail?.takeIf { it.kind == "episode" } ?: return null
    val season = c.season?.let { s -> s.shownTitle().ifBlank { stringResource(R.string.title_season, s.index_number ?: 0) } } ?: return null
    return listOfNotNull(season, d.index_number?.let { stringResource(R.string.player_episode, it) }).joinToString(" · ")
}

@Composable
private fun Controls(c: PlaybackController, panel: Panel?, toButtons: Boolean, onOpen: (Panel) -> Unit, onTouch: () -> Unit) {
    val first = remember { FocusRequester() }
    val play = remember { FocusRequester() }
    // Up, down or OK open on Play/Pause, where left and right then move between buttons; a jump opens on the line.
    LaunchedEffect(Unit) { runCatching { (if (toButtons) play else first).requestFocus() } }
    // A closed panel gives focus back to the button that opened it.
    val origins = remember { Panel.entries.associateWith { FocusRequester() } }
    var opened by remember { mutableStateOf<Panel?>(null) }
    LaunchedEffect(panel) {
        val was = opened
        opened = panel
        if (panel == null && was != null) runCatching { origins.getValue(was).requestFocus() }
    }
    val d = c.detail
    val fxControls = LocalEffects.current
    val toneControls = LocalTone.current
    Box(Modifier.fillMaxSize().controlShades(if (fxControls.flourish) toneControls.fill else null).focusGroup()) {
        // When it ends, at the pace it plays: what an evening is planned by. A glass chip, out of the film's way.
        val left = (c.duration - c.position).coerceAtLeast(0)
        if (c.duration > 0) Row(
            Modifier.align(Alignment.TopEnd).padding(end = Tok.SafeX, top = Tok.SafeY)
                .clip(Tok.RPill).background(Color.Black.copy(alpha = 0.38f)).border(1.dp, Color.White.copy(alpha = 0.12f), Tok.RPill)
                .padding(horizontal = 22.dp, vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(14.dp),
        ) {
            val now = java.time.LocalTime.now()
            val hm = java.time.format.DateTimeFormatter.ofPattern("HH:mm")
            T(now.format(hm), Type.Label.copy(fontFeatureSettings = "tnum"), Tok.Text, maxLines = 1)
            Box(Modifier.size(5.dp).clip(Tok.RPill).background(Tok.TextMuted))
            T(stringResource(R.string.player_ends_at, now.plusSeconds(left / 1000).format(hm)), Type.Label, Tok.TextSecondary, maxLines = 1)
        }
        // What plays, in its corner: the logo, the episode it is, and what the file holds (4K, HDR, Atmos), as on its page.
        Column(Modifier.align(Alignment.TopStart).padding(start = Tok.SafeX, top = Tok.SafeY).width(760.dp)) {
            val logo = c.logo
            val episode = d?.takeIf { it.kind == "episode" }
            if (logo != null) Artwork(logo.url, d?.id.orEmpty(), ArtWidth.Logo, Modifier.height(80.dp).width(380.dp), scale = ContentScale.Fit, alignment = Alignment.CenterStart, drawnBehind = false)
            else T(c.series?.title ?: d?.title.orEmpty(), Type.H1, maxLines = 1)
            episode?.let { episodeLine(c) }?.let {
                T(it.uppercase(), Type.Small.copy(letterSpacing = 2.sp, fontWeight = FontWeight.SemiBold), toneControls.mark.takeIf { fxControls.flourish } ?: Tok.TextSecondary, Modifier.padding(top = 14.dp), maxLines = 1)
            }
            if (episode != null && (logo != null || c.series != null)) T(episode.shownTitle(), Type.Title, Tok.Text, Modifier.padding(top = 2.dp), maxLines = 1)
            d?.badges?.takeIf { it.isNotEmpty() }?.let { BadgeRow(it, Modifier.padding(top = 14.dp)) }
        }
        Column(Modifier.align(Alignment.BottomStart).padding(horizontal = Tok.SafeX).padding(bottom = 40.dp).fillMaxWidth()) {
            // The chapter it is in, over its line: where in the film, by name.
            val chapter = c.version?.chapters?.lastOrNull { c.position >= it.start_ms }?.title?.takeIf { it.isNotBlank() }
            if (chapter != null) T(chapter, Type.Label.copy(fontWeight = FontWeight.SemiBold), Tok.TextSecondary, Modifier.padding(bottom = 10.dp), maxLines = 1)
            Scrubber(c, Modifier.focusRequester(first), play, onTouch)
            Spacer(Modifier.height(18.dp))
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                PlayerAction(if (c.isPlaying) SolidIcons.Pause else SolidIcons.Play, stringResource(if (c.isPlaying) R.string.player_pause else R.string.player_play), Modifier.focusRequester(play), primary = true) { c.togglePause(); onTouch() }
                PlayerAction(Icons.RotateCcw, stringResource(R.string.player_back10_short)) { c.seekBy(-10_000); onTouch() }
                PlayerAction(Icons.RotateCw, stringResource(R.string.player_fwd30_short)) { c.seekBy(30_000); onTouch() }
                PlayerAction(Icons.SkipBack, stringResource(R.string.player_start_over_short)) { c.startOver(); onTouch() }
                Spacer(Modifier.weight(1f))
                if (c.episodes.isNotEmpty()) PlayerAction(Icons.ListVideo, stringResource(R.string.player_episodes), Modifier.focusRequester(origins.getValue(Panel.Episodes))) { onOpen(Panel.Episodes) }
                c.nextEpisode?.let { PlayerAction(Icons.SkipForward, stringResource(R.string.player_next_short)) { c.seekTo(c.duration) } }
                PlayerAction(Icons.Captions, stringResource(R.string.player_tracks), Modifier.focusRequester(origins.getValue(Panel.Tracks))) { onOpen(Panel.Tracks) }
                if (togetherOn()) PlayerAction(Icons.Users, stringResource(R.string.together_short), Modifier.focusRequester(origins.getValue(Panel.Together))) { onOpen(Panel.Together) }
                PlayerAction(Icons.Gauge, stringResource(R.string.player_plan_short), Modifier.focusRequester(origins.getValue(Panel.Plan))) { onOpen(Panel.Plan) }
            }
        }
    }
}

/**
 * A control of the player: a light disc at rest; focused, a white pill that says its name. The name is read where the
 * eye already is, never in a caption elsewhere, and the row stays calm over the film until the remote lands on it.
 */
@Composable
internal fun PlayerAction(icon: ImageVector, label: String, modifier: Modifier = Modifier, primary: Boolean = false, onClick: () -> Unit) {
    val fx = LocalEffects.current
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    val size = if (primary) 68.dp else 60.dp
    val fill by androidx.compose.animation.animateColorAsState(
        if (focused) Tok.Text else Color.White.copy(alpha = if (primary) 0.2f else 0.1f), tween(fx.dur(160)), label = "fill",
    )
    val ink by androidx.compose.animation.animateColorAsState(if (focused) Tok.OnContrast else Tok.Text, tween(fx.dur(160)), label = "ink")
    Row(
        modifier
            .height(size)
            .clip(Tok.RPill)
            .background(fill)
            .clickable(interactionSource = interaction, indication = null, onClick = onClick)
            .animateContentSize(tween(fx.dur(Tok.Dur), easing = Tok.EaseCine))
            .padding(horizontal = (size - size * 0.42f) / 2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, size * 0.42f, ink)
        if (focused) T(label, Type.Label.copy(fontWeight = FontWeight.SemiBold), ink, Modifier.padding(start = 12.dp, end = 6.dp), maxLines = 1)
    }
}

/** The film's line. Holding a direction moves a preview, and the film follows once the remote rests. */
@Composable
private fun Scrubber(c: PlaybackController, modifier: Modifier, below: FocusRequester, onTouch: () -> Unit) {
    val tone = LocalTone.current
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    var pending by remember { mutableStateOf<Long?>(null) }
    var repeat by remember { mutableIntStateOf(0) }
    val duration = c.duration
    val shown = pending ?: c.position

    LaunchedEffect(pending) {
        val target = pending ?: return@LaunchedEffect
        delay(700)
        c.seekTo(target)
        pending = null
    }

    Column(modifier) {
        Box(Modifier.fillMaxWidth().height(if (pending != null) 196.dp else 0.dp)) {
            if (pending != null && duration > 0) SeekPreview(c, shown, duration)
        }
        Column {
            Box(
                Modifier
                    .fillMaxWidth()
                    .height(36.dp)
                    .onKeyEvent { e ->
                        val code = e.nativeKeyEvent.keyCode
                        if (e.type != KeyEventType.KeyDown) return@onKeyEvent false
                        val step = when {
                            e.nativeKeyEvent.repeatCount > 24 -> 120_000L
                            e.nativeKeyEvent.repeatCount > 8 -> 60_000L
                            else -> 10_000L
                        }
                        when (code) {
                            NativeKey.KEYCODE_DPAD_LEFT -> { pending = (shown - step).coerceAtLeast(0); onTouch(); true }
                            NativeKey.KEYCODE_DPAD_RIGHT -> { pending = (shown + step).coerceAtMost(duration); onTouch(); true }
                            NativeKey.KEYCODE_DPAD_CENTER, NativeKey.KEYCODE_ENTER -> {
                                val p = pending
                                if (p != null) { c.seekTo(p); pending = null } else c.togglePause()
                                onTouch(); true
                            }
                            else -> false
                        }
                    }
                    // The line is as wide as the row under it: without this, Down lands on whatever is nearest its middle.
                    .focusProperties { down = below }
                    .focusable(interactionSource = interaction),
                contentAlignment = Alignment.CenterStart,
            ) {
                val p = if (duration > 0) (shown.toFloat() / duration).coerceIn(0f, 1f) else 0f
                val loaded = if (duration > 0) (c.player.bufferedPosition.toFloat() / duration).coerceIn(p, 1f) else 0f
                val fx = LocalEffects.current
                val h by animateDpAsState(if (focused) 10.dp else 5.dp, tween(fx.dur(260), easing = Tok.EaseCine), label = "line")
                // The chapters as the web draws them: pieces of the line, a short gap between them.
                val cuts = remember(c.version?.chapters, duration) {
                    if (duration <= 0) emptyList() else c.version?.chapters.orEmpty().map { it.start_ms.toFloat() / duration }.filter { it > 0.005f && it < 0.995f }
                }
                val played = if (focused) Tok.Text else tone.mark
                androidx.compose.foundation.Canvas(Modifier.fillMaxWidth().height(h)) {
                    val r = androidx.compose.ui.geometry.CornerRadius(size.height / 2)
                    val gap = 3.dp.toPx()
                    val edges = listOf(0f) + cuts + listOf(1f)
                    for (i in 0 until edges.size - 1) {
                        val a = edges[i] * size.width + if (i > 0) gap / 2 else 0f
                        val b = edges[i + 1] * size.width - if (i < edges.size - 2) gap / 2 else 0f
                        if (b <= a) continue
                        fun part(to: Float, colour: Color) {
                            val end = minOf(b, to * size.width)
                            if (end > a) drawRoundRect(colour, Offset(a, 0f), androidx.compose.ui.geometry.Size(end - a, size.height), r)
                        }
                        part(1f, Color.White.copy(alpha = 0.2f))
                        part(loaded, Color.White.copy(alpha = 0.22f))
                        part(p, played)
                    }
                }
                // The thumb only while the line is in hand, with a halo of the title's colour.
                val thumb by animateFloatAsState(if (focused) 1f else 0f, tween(fx.dur(260), easing = Tok.EaseCine), label = "thumb")
                if (thumb > 0f) Box(Modifier.fillMaxWidth(p.coerceAtLeast(0.001f)), contentAlignment = Alignment.CenterEnd) {
                    Box(
                        Modifier.offset(x = 11.dp).size(22.dp).graphicsLayer { scaleX = thumb; scaleY = thumb }
                            .drawBehind { drawCircle(tone.mark.copy(alpha = 0.35f), radius = size.minDimension / 2 + 6.dp.toPx()) }
                            .clip(Tok.RPill).background(Tok.Text),
                    )
                }
            }
            Row(Modifier.fillMaxWidth().padding(top = 2.dp)) {
                T(formatClock(shown), Type.Numbers.copy(fontWeight = FontWeight.SemiBold), Tok.Text)
                Spacer(Modifier.weight(1f))
                T("−" + formatClock((duration - shown).coerceAtLeast(0)), Type.Numbers, Tok.TextSecondary)
            }
        }
    }
}

/** The image of the moment when the server made one; otherwise the time and chapter alone, never a stand-in. */
@Composable
private fun SeekPreview(c: PlaybackController, at: Long, duration: Long) {
    val chapter = c.version?.chapters?.lastOrNull { at >= it.start_ms }?.title
    val fraction = (at.toFloat() / duration).coerceIn(0f, 1f)
    Box(Modifier.fillMaxSize()) {
        val previews = c.version?.previews
        val width = 300.dp
        androidx.compose.foundation.layout.BoxWithConstraints(Modifier.fillMaxSize()) {
            val x = (maxWidth * fraction - width / 2).coerceIn(0.dp, maxWidth - width)
            Column(Modifier.offset(x = x).width(width), horizontalAlignment = Alignment.CenterHorizontally) {
                if (previews != null) PreviewTile(previews, at, width)
                if (chapter != null) T(chapter, Type.Small, Tok.TextSecondary, maxLines = 1)
            }
        }
    }
}

@Composable
private fun PreviewTile(p: Previews, at: Long, width: Dp) {
    val context = LocalContext.current
    val base = LocalServerBase.current
    val perSheet = p.columns * p.rows
    if (perSheet == 0 || p.interval_ms == 0L) return
    val frame = (at / p.interval_ms).toInt()
    val sheet = p.sheets.getOrNull(frame / perSheet) ?: return
    val n = frame % perSheet
    val height = width * p.tile_height / p.tile_width
    val url = if (sheet.startsWith("http")) sheet else base.trimEnd('/') + sheet
    val request = remember(url) { ImageRequest.Builder(context).data(url).allowRgb565(true).build() }
    Box(Modifier.size(width, height).clip(Tok.RMd).background(Tok.Surface1)) {
        AsyncImage(
            request, null,
            Modifier
                .offset(x = -width * (n % p.columns), y = -height * (n / p.columns))
                .requiredSize(width * p.columns, height * p.rows),
            contentScale = ContentScale.FillBounds,
            alignment = Alignment.TopStart,
        )
    }
}

@Composable
private fun SubtitleLayer(c: PlaybackController, raised: Boolean) {
    val cues = c.cues
    if (cues.isEmpty()) return
    var line by remember { mutableStateOf<Cue?>(null) }
    LaunchedEffect(cues) {
        while (true) {
            val now = c.playerClock()
            line = cueAt(cues, now)
            delay(cueWait(cues, now))
        }
    }
    val cue = line ?: return
    val text = cue.text
    cue.band?.let { band ->
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) { BandLine(text, band, Modifier.aspectRatio(filmShape(c))) }
        return
    }
    Box(Modifier.fillMaxSize().padding(bottom = if (raised) 260.dp else 64.dp, start = 160.dp, end = 160.dp), contentAlignment = Alignment.BottomCenter) {
        T(
            text,
            Type.Title.copy(
                fontSize = 42.sp, lineHeight = 54.sp, textAlign = TextAlign.Center,
                shadow = Shadow(Color.Black, Offset(0f, 2f), 10f),
            ),
        )
    }
}

/** A translation over the line written in the picture: on the film's own picture, its letters sized by it. */
@Composable
private fun BandLine(text: String, band: Band, modifier: Modifier) {
    BoxWithConstraints(modifier) {
        val wide = maxWidth
        val high = maxHeight
        val letters = with(LocalDensity.current) { maxOf(high * 0.052f, 11.dp).toSp() }
        Box(
            Modifier.align(Alignment.BottomStart).offset(x = wide * (band.center - band.room / 2)).padding(bottom = high * band.bottom).width(wide * band.room),
            contentAlignment = Alignment.BottomCenter,
        ) {
            Box(
                Modifier.widthIn(min = wide * minOf(band.width, band.room)).heightIn(min = high * band.height).background(Color.Black).padding(horizontal = high * 0.02f),
                contentAlignment = Alignment.Center,
            ) {
                T(text, Type.Title.copy(fontSize = letters, lineHeight = letters * 1.25f, textAlign = TextAlign.Center), Color.White)
            }
        }
    }
}

/** Whether this marker shows a button, which OK then presses instead of pausing. */
internal fun hasMarkerAction(marker: Marker?, skipIntro: Boolean, hasNext: Boolean): Boolean = when (marker?.kind) {
    "recap" -> true
    "intro" -> !skipIntro
    "credits" -> hasNext
    else -> false
}

@Composable
private fun MarkerAction(c: PlaybackController, controls: Boolean, modifier: Modifier) {
    val m = c.marker ?: return
    val store = LocalContext.current.app.store
    val focus = remember { FocusRequester() }
    LaunchedEffect(m.kind, controls) { if (!controls) runCatching { focus.requestFocus() } }
    if (m.kind == "recap") {
        Button(stringResource(R.string.player_skip_recap), modifier.focusRequester(focus), icon = Icons.SkipForward, kind = ButtonKind.Glass) { c.seekTo(m.end_ms) }
    } else if (m.kind == "intro") {
        if (store.skipIntro) return
        Button(stringResource(R.string.player_skip_intro), modifier.focusRequester(focus), icon = Icons.SkipForward, kind = ButtonKind.Glass) { c.seekTo(m.end_ms) }
    }
}

/** Picked up where it was left: the way back to the beginning, in reach of OK for a few seconds. */
@Composable
private fun StartOverAction(c: PlaybackController, controls: Boolean, modifier: Modifier) {
    val at = c.resumedFrom ?: return
    val focus = remember { FocusRequester() }
    LaunchedEffect(controls) { if (!controls) runCatching { focus.requestFocus() } }
    Column(modifier, horizontalAlignment = Alignment.End, verticalArrangement = Arrangement.spacedBy(10.dp)) {
        T(stringResource(R.string.player_resumed_at, formatClock(at)), Type.Label, Tok.TextSecondary)
        Button(stringResource(R.string.player_start_over), Modifier.focusRequester(focus), icon = Icons.RotateCcw, kind = ButtonKind.Glass) { c.startOver() }
    }
}

// 5 s, as on the web (842231c): the credits are already running when it starts.
private const val NEXT_COUNTDOWN_S = 5

/**
 * The next episode, offered: its picture, its season and number, and a ring that fills as it comes. Over the credits
 * it can be declined to watch them; at the very end it is the only way on, besides Back.
 */
@Composable
private fun NextCard(c: PlaybackController, next: Item, autoplay: Boolean, deadline: Long, due: () -> Boolean, onNext: () -> Unit, onStay: (() -> Unit)?) {
    val fx = LocalEffects.current
    val tone = LocalTone.current
    val focus = remember { FocusRequester() }
    LaunchedEffect(next.id) { runCatching { focus.requestFocus() } }
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(deadline, autoplay) {
        while (true) {
            now = System.currentTimeMillis()
            if (autoplay && due()) { onNext(); break }
            delay(250)
        }
    }
    val left = if (deadline == 0L) NEXT_COUNTDOWN_S else (((deadline - now) + 999) / 1000).toInt().coerceIn(0, NEXT_COUNTDOWN_S)
    val filled by animateFloatAsState(1f - left.toFloat() / NEXT_COUNTDOWN_S, tween(if (fx.dissolves) 950 else 0, easing = LinearEasing), label = "countdown")
    val numbers = listOfNotNull(
        c.seasonOf(next.id)?.let { s -> s.shownTitle().ifBlank { stringResource(R.string.title_season, s.index_number ?: 0) } },
        next.index_number?.let { stringResource(R.string.player_episode, it) },
    ).joinToString(" · ")
    Column(Modifier.width(560.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
        T(if (autoplay) stringResource(R.string.player_next_in, left) else stringResource(R.string.player_next_episode), Type.Label, Tok.TextSecondary)
        Box(Modifier.size(560.dp, 315.dp).clip(Tok.RLg), contentAlignment = Alignment.Center) {
            Artwork(next.backdrop?.url, next.id, ArtWidth.Medium, Modifier.fillMaxSize())
            Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.28f)))
            if (autoplay) {
                Canvas(Modifier.size(84.dp)) {
                    val stroke = 5.dp.toPx()
                    drawCircle(Color.White.copy(alpha = 0.22f), radius = size.minDimension / 2 - stroke / 2, style = Stroke(stroke))
                    drawArc(tone.mark, -90f, 360f * filled, useCenter = false, style = Stroke(stroke, cap = StrokeCap.Round))
                }
            }
            Icon(SolidIcons.Play, 30.dp, Color.White)
            next.duration_ms?.let { T(formatDuration(LocalContext.current, it), Type.Small, Tok.Text, modifier = Modifier.align(Alignment.BottomEnd).padding(14.dp)) }
        }
        if (numbers.isNotEmpty()) T(numbers, Type.Label, Tok.TextSecondary, maxLines = 1)
        T(next.title, Type.H2, maxLines = 1)
        Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
            Button(stringResource(R.string.player_next_now), Modifier.focusRequester(focus), icon = SolidIcons.Play, kind = ButtonKind.Contrast, onClick = onNext)
            onStay?.let { Button(stringResource(R.string.player_watch_credits), onClick = it) }
        }
    }
}

/** The last frame of a film, or of a series' last episode: start again, or back to its page. Nothing leaves by itself. */
@Composable
private fun EndScreen(c: PlaybackController, onReplay: () -> Unit, onBack: () -> Unit) {
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.78f)), contentAlignment = Alignment.Center) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(20.dp)) {
            val logo = c.logo
            val d = c.detail
            if (logo != null) Artwork(logo.url, d?.id.orEmpty(), ArtWidth.Logo, Modifier.height(150.dp).width(680.dp), scale = ContentScale.Fit, alignment = Alignment.Center, drawnBehind = false)
            else T(c.series?.title ?: d?.title.orEmpty(), Type.H1, maxLines = 2)
            T(stringResource(R.string.player_finished), Type.Title, Tok.TextSecondary)
            Row(Modifier.padding(top = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Button(stringResource(R.string.player_replay), Modifier.focusRequester(focus), icon = Icons.RotateCcw, kind = ButtonKind.Contrast, onClick = onReplay)
                Button(stringResource(R.string.player_back_to_page), icon = Icons.ArrowLeft, onClick = onBack)
            }
        }
    }
}

@Composable
internal fun FailedLayer(message: String, full: Boolean = false, onBack: () -> Unit) {
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    Column(Modifier.fillMaxSize().background(Tok.Bg), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.Center) {
        Icon(Icons.TriangleAlert, 64.dp, Tok.Warning)
        Spacer(Modifier.height(20.dp))
        T(stringResource(if (full) R.string.player_server_full else R.string.player_failed), Type.H2)
        Spacer(Modifier.height(8.dp))
        T(message, Type.Body.copy(textAlign = androidx.compose.ui.text.style.TextAlign.Center), Tok.TextMuted, Modifier.widthIn(max = 1000.dp))
        Spacer(Modifier.height(28.dp))
        Button(stringResource(R.string.action_back), Modifier.focusRequester(focus), onClick = onBack)
    }
}

/** Left and right move the sound by 25 ms; OK puts it back at zero. */
@Composable
private fun SyncRow(c: PlaybackController) {
    val ms = c.audioDelayMs
    val value = when {
        ms > 0 -> stringResource(R.string.player_sync_late, ms)
        ms < 0 -> stringResource(R.string.player_sync_early, -ms)
        else -> stringResource(R.string.player_sync_zero)
    }
    Row(
        Modifier
            .fillMaxWidth()
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                when (e.nativeKeyEvent.keyCode) {
                    NativeKey.KEYCODE_DPAD_LEFT -> { c.setAudioDelay(ms - 25); true }
                    NativeKey.KEYCODE_DPAD_RIGHT -> { c.setAudioDelay(ms + 25); true }
                    else -> false
                }
            }
            .tvPress(radius = 12.dp, grow = 1.01f) { c.setAudioDelay(0) }
            .clip(Tok.RMd)
            .padding(horizontal = 20.dp, vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Column(Modifier.weight(1f)) {
            T(value, Type.Label, maxLines = 1)
            T(stringResource(R.string.player_sync_detail), Type.Small, Tok.TextMuted, maxLines = 2)
        }
    }
}

@Composable
private fun PanelRow(label: String, detail: String? = null, selected: Boolean, focus: FocusRequester? = null, onClick: () -> Unit) {
    Row(
        Modifier
            .then(if (focus != null) Modifier.focusRequester(focus) else Modifier)
            .fillMaxWidth()
            .tvPress(radius = 12.dp, grow = 1.01f, onClick = onClick)
            .clip(Tok.RMd)
            .background(if (selected) Color.White.copy(alpha = 0.12f) else Color.Transparent)
            .padding(horizontal = 20.dp, vertical = 14.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(14.dp),
    ) {
        Column(Modifier.weight(1f)) {
            T(label, Type.Label, maxLines = 1)
            if (detail != null) T(detail, Type.Small, Tok.TextMuted, maxLines = 1)
        }
        if (selected) Icon(Icons.Check, 26.dp)
    }
}

@Composable
private fun TracksPanel(c: PlaybackController) {
    var searching by remember { mutableStateOf(false) }
    var surface by remember { mutableStateOf<SurfaceRef?>(null) }
    val open = surface
    when {
        open != null -> {
            val at = remember(open) { SurfaceContext(itemId = c.detail?.id, positionMs = c.filmPosition()) }
            SurfacePanelContent(open.module, open.name, open.label, at)
        }
        searching -> SubtitleSearchList(c) { searching = false }
        else -> TrackList(c, onSearch = { searching = true }, onSurface = { surface = it })
    }
}

@Composable
private fun TrackList(c: PlaybackController, onSearch: () -> Unit, onSurface: (SurfaceRef) -> Unit) {
    val context = LocalContext.current
    val resources = LocalResources.current
    val account = LocalSession.current.account
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    val v = c.version
    LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp), contentPadding = PaddingValues(vertical = Tok.RingRoom)) {
        item { T(stringResource(R.string.player_audio), Type.H2, modifier = Modifier.padding(bottom = 8.dp)) }
        items(v?.audio.orEmpty(), key = { "a" + it.id }) { t ->
            PanelRow(
                trackName(t, context) ?: stringResource(R.string.player_language_unknown),
                audioDetail(t).ifBlank { null },
                t.id == c.audioTrack?.id,
                focus = if (t.id == c.audioTrack?.id || v?.audio?.size == 1) focus else null,
            ) { c.chooseAudio(t) }
        }
        item { T(stringResource(R.string.player_subtitles), Type.H2, modifier = Modifier.padding(top = 24.dp, bottom = 8.dp)) }
        item(key = "sub-off") { PanelRow(stringResource(R.string.player_subtitles_off), null, c.subtitleTrack == null) { c.chooseSubtitle(null) } }
        items(v?.subtitles.orEmpty(), key = { "s" + it.id }) { t ->
            val tags = buildList {
                if (t.forced) add(resources.getString(R.string.track_forced))
                if (t.hearing_impaired) add(resources.getString(R.string.track_sdh))
                if (t.subtitle_format == "bitmap") add(resources.getString(R.string.track_image))
                if (t.saved) add(resources.getString(R.string.track_saved)) else if (t.external) add(resources.getString(R.string.track_external))
            }
            PanelRow(trackName(t, context) ?: stringResource(R.string.player_language_unknown), tags.joinToString(" · ").ifBlank { null }, t.id == c.subtitleTrack?.id) { c.chooseSubtitle(t) }
        }
        // Offered only where it can answer: a server that says its subtitle module is off is not asked.
        if (account?.mayFetch == true && c.detail != null && ServerModules.subtitlesOnline != false) item(key = "sub-search") {
            PanelRow(stringResource(R.string.subs_search), stringResource(R.string.subs_search_detail), false, onClick = onSearch)
        }
        val extras = ModuleSurfaces.at(Placement.PLAYER)
        if (extras.isNotEmpty()) {
            item { T(stringResource(R.string.player_more), Type.H2, modifier = Modifier.padding(top = 24.dp, bottom = 8.dp)) }
            items(extras, key = { "m:${it.module}.${it.name}" }) { s -> PanelRow(s.label, null, false) { onSurface(s) } }
        }
        item { T(stringResource(R.string.player_sync), Type.H2, modifier = Modifier.padding(top = 24.dp, bottom = 8.dp)) }
        item(key = "sync") { SyncRow(c) }
        item { T(stringResource(R.string.play_quality), Type.H2, modifier = Modifier.padding(top = 24.dp, bottom = 8.dp)) }
        val choices = listOf("auto" to R.string.quality_auto, "original" to R.string.quality_original, "1080p" to R.string.quality_1080, "720p" to R.string.quality_720, "480p" to R.string.quality_480)
        items(choices, key = { it.first }) { (value, label) -> PanelRow(stringResource(label), null, c.quality == value) { c.chooseQuality(value) } }
    }
}

/**
 * Subtitles found online by the server's module, for this very file first. A choice is kept by the server for every
 * account and shown at once; the service's own credit stays at the foot, as it asks.
 */
@Composable
private fun SubtitleSearchList(c: PlaybackController, onBack: () -> Unit) {
    val context = LocalContext.current
    val resources = LocalResources.current
    val configuration = LocalConfiguration.current
    val scope = rememberCoroutineScope()
    val focus = remember { FocusRequester() }
    val ui = configuration.locales[0].language.ifBlank { "fr" }
    val languages = remember { c.subtitleLanguages(ui) }
    var found by remember { mutableStateOf<SubtitleSearch?>(null) }
    var failed by remember { mutableStateOf<Throwable?>(null) }
    var adding by remember { mutableStateOf<String?>(null) }
    val quota = found?.quota
    LaunchedEffect(Unit) {
        try {
            found = c.searchSubtitles(languages)
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            failed = e
        }
    }
    val results = remember(found) { found?.results.orEmpty().sortedWith(compareByDescending<SubtitleResult> { it.hash_match }.thenBy { it.machine_made }.thenByDescending { it.downloads }) }
    LaunchedEffect(found, failed) { runCatching { focus.requestFocus() } }
    LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp), contentPadding = PaddingValues(vertical = Tok.RingRoom)) {
        item { T(stringResource(R.string.subs_search), Type.H2, modifier = Modifier.padding(bottom = 4.dp)) }
        item { T(languages.mapNotNull { languageName(it, context) }.joinToString(", "), Type.Small, Tok.TextMuted, modifier = Modifier.padding(bottom = 8.dp)) }
        // The free service gives a few files a day: how many are left, before one is spent.
        quota?.remaining?.let { left ->
            item {
                T(
                    context.resources.getQuantityString(R.plurals.subs_quota, left, left) +
                        (subsResetTime(quota.reset_at, context)?.let { " " + resources.getString(R.string.subs_quota_reset, it) } ?: ""),
                    Type.Small, if (left == 0) Tok.Warning else Tok.TextSecondary, modifier = Modifier.padding(bottom = 8.dp),
                )
            }
        }
        val error = failed
        when {
            error != null -> item {
                // When the server says how long to wait, the hour it comes back.
                val back = (error as? ApiError)?.retryAfter?.takeIf { it > 0 }?.let { subsResetTime(java.time.Instant.now().plusSeconds(it.toLong()).toString(), context) }
                T(stringResource(subsErrorText(error)) + (back?.let { " " + stringResource(R.string.subs_quota_reset, it) } ?: ""), Type.Body, Tok.TextSecondary, modifier = Modifier.padding(vertical = 8.dp))
            }
            found == null -> item { Preparing(Tok.Text, stringResource(R.string.subs_searching), Modifier.padding(vertical = 24.dp)) }
            results.isEmpty() -> item { T(stringResource(R.string.subs_none), Type.Body, Tok.TextSecondary, modifier = Modifier.padding(vertical = 8.dp)) }
            else -> itemsIndexed(results, key = { _, r -> r.id }) { i, r ->
                val tags = buildList {
                    if (r.saved) add(resources.getString(R.string.subs_saved))
                    if (r.hash_match) add(resources.getString(R.string.subs_exact))
                    if (r.machine_made) add(resources.getString(R.string.subs_machine))
                    if (r.hearing_impaired) add(resources.getString(R.string.track_sdh))
                    add(context.resources.getQuantityString(R.plurals.subs_downloads, r.downloads, r.downloads))
                }
                PanelRow(
                    listOfNotNull(languageName(r.language, context), r.release.takeIf { it.isNotBlank() }).joinToString(" · "),
                    if (adding == r.id) stringResource(R.string.subs_adding) else tags.joinToString(" · "),
                    false,
                    focus = if (i == 0) focus else null,
                ) {
                    if (adding != null || r.saved) return@PanelRow
                    adding = r.id
                    scope.launch {
                        try {
                            c.addSubtitle(r)
                            onBack()
                        } catch (e: CancellationException) {
                            throw e
                        } catch (e: Exception) {
                            failed = e
                        } finally {
                            adding = null
                        }
                    }
                }
            }
        }
        item(key = "back") { PanelRow(stringResource(R.string.action_back), null, false, focus = if (results.isEmpty()) focus else null, onClick = onBack) }
        found?.credit?.takeIf { it.isNotBlank() }?.let { credit -> item { T(credit, Type.Small, Tok.TextMuted, modifier = Modifier.padding(top = 16.dp)) } }
    }
}

/** When the day's quota comes back, as the viewer reads time: "18:00". */
internal fun subsResetTime(instant: String?, context: android.content.Context): String? = instant?.let {
    runCatching {
        java.time.Instant.parse(it).atZone(java.time.ZoneId.systemDefault())
            .format(java.time.format.DateTimeFormatter.ofPattern(if (android.text.format.DateFormat.is24HourFormat(context)) "HH:mm" else "h:mm a"))
    }.getOrNull()
}

/** What a failed search or fetch means to the viewer, by the server's stable codes. */
internal fun subsErrorText(e: Throwable): Int = when ((e as? ApiError)?.code) {
    "subtitles_unavailable" -> R.string.subs_unavailable
    "subtitles_full" -> R.string.subs_full
    "subtitles_not_text" -> R.string.subs_not_text
    "subtitles_duplicate" -> R.string.subs_duplicate
    "subtitles_refused", "subtitles_quota" -> R.string.subs_refused
    "subtitles_busy" -> R.string.subs_busy
    "subtitles_login" -> R.string.subs_login
    "forbidden" -> R.string.subs_forbidden
    else -> if (e is ApiError && e.status == 502) R.string.subs_service_down else R.string.subs_failed
}

/** "Une lecture expliquée": what is sent, and why. */
@OptIn(UnstableApi::class)
@Composable
private fun PlanPanel(c: PlaybackController, pass: String?) {
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    val s = c.session
    Column(Modifier.focusRequester(focus).focusable(), verticalArrangement = Arrangement.spacedBy(14.dp)) {
        T(stringResource(R.string.plan_title), Type.H2)
        if (s == null) return@Column
        T(stringResource(when (s.mode) { "direct_play" -> R.string.plan_direct; "remux" -> R.string.plan_remux; else -> R.string.plan_transcode }), Type.Title)
        T(stringResource(when (s.mode) { "direct_play" -> R.string.plan_direct_detail; "remux" -> R.string.plan_remux_detail; else -> R.string.plan_transcode_detail }), Type.Small, Tok.TextMuted)
        s.reasons.forEach { r -> T(reasonText(r), Type.Small, Tok.TextSecondary) }
        s.adapted?.let { a ->
            val rate = if (a.to_bps > 0) "%.1f Mb/s".format(a.to_bps / 1e6) else null
            T(
                when {
                    rate == null -> stringResource(R.string.plan_adapted_none)
                    a.direction == "up" -> stringResource(R.string.plan_adapted_up, rate)
                    else -> stringResource(R.string.plan_adapted_down, rate)
                },
                Type.Small, Tok.TextSecondary,
            )
        }
        s.conversion_speed?.let { T(stringResource(R.string.plan_speed, "%.1f".format(it)), Type.Small, Tok.TextMuted) }
        if (s.software_fallback) T(stringResource(R.string.plan_software), Type.Small, Tok.Warning)
        val format = c.player.videoFormat
        if (format != null) {
            val hdr = when (format.colorInfo?.colorTransfer) { C.COLOR_TRANSFER_ST2084 -> "HDR10"; C.COLOR_TRANSFER_HLG -> "HLG"; else -> null }
            val visionShown = format.sampleMimeType == MimeTypes.VIDEO_DOLBY_VISION && c.showsDolbyVision
            T(listOfNotNull("${format.width}×${format.height}", playedVideoName(format.sampleMimeType), if (visionShown) "Dolby Vision" else hdr).joinToString(" · "), Type.Numbers, Tok.TextMuted)
            if (format.sampleMimeType == MimeTypes.VIDEO_DOLBY_VISION && !c.showsDolbyVision) T(stringResource(R.string.plan_vision_base), Type.Small, Tok.TextSecondary)
        }
        val audio = c.player.audioFormat
        if (audio != null) T(playedAudioName(audio.sampleMimeType, audio.channelCount), Type.Numbers, Tok.TextMuted)
        if (s.support == "experimental") T(stringResource(R.string.plan_experimental), Type.Small, Tok.TextMuted)
        Doctor(s.id, pass)
    }
}

/** « Pourquoi ça saccade ? » (ADR 0040): the server's doctor, asked on demand; nothing when its module is off. */
@Composable
private fun Doctor(sessionId: String, pass: String?) {
    val api = LocalSession.current.api?.lent(pass) ?: return
    var asked by remember(sessionId) { mutableStateOf(false) }
    var found by remember(sessionId) { mutableStateOf<PlaybackDiagnosis?>(null) }
    var off by remember(sessionId) { mutableStateOf(false) }
    if (off) return
    if (!asked) {
        PanelRow(stringResource(R.string.doctor_ask), null, false) { asked = true }
        return
    }
    LaunchedEffect(sessionId) {
        try {
            found = api.diagnosis(sessionId)
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            off = true // the module is off, or the server is older: the panel says what it already says
        }
    }
    val d = found ?: return
    T(stringResource(R.string.doctor_title), Type.Small, Tok.TextMuted)
    T(
        when (d.verdict) {
            "smooth" -> stringResource(R.string.doctor_smooth)
            "stalled" -> pluralStringResource(R.plurals.doctor_stalled, d.stalls, d.stalls)
            else -> stringResource(R.string.doctor_unknown)
        },
        Type.Title,
    )
    // The plan's own reasons are said above; here, what the measures show.
    d.findings.filterNot { it.code.startsWith("plan.") }.forEach { f ->
        T(stringResource(doctorFinding(f.code)), Type.Small, if (f.severity == "problem") Tok.Warning else Tok.TextSecondary)
        f.fix?.let { doctorFix(it) }?.let { T(stringResource(it), Type.Small, Tok.TextMuted) }
    }
}

private fun doctorFinding(code: String): Int = when (code) {
    "network_too_slow" -> R.string.doctor_network
    "server_too_slow" -> R.string.doctor_server
    "hardware_gave_way" -> R.string.doctor_hardware
    "device_struggles" -> R.string.doctor_device
    else -> R.string.doctor_other
}

private fun doctorFix(code: String): Int? = when (code) {
    "lower_quality_or_move_closer" -> R.string.doctor_fix_closer
    "lower_quality_remote" -> R.string.doctor_fix_remote
    "enable_hardware_or_direct_play", "check_hardware_acceleration" -> R.string.doctor_fix_hardware
    "server_busy" -> R.string.doctor_fix_busy
    "restart_or_other_device" -> R.string.doctor_fix_restart
    else -> null
}

@Composable
private fun reasonText(r: PlanReason): String = when (r.code) {
    "not_arrived_yet" -> {
        val ms = (r.params as? kotlinx.serialization.json.JsonObject)?.get("reachable_ms")?.let { (it as? kotlinx.serialization.json.JsonPrimitive)?.content?.toLongOrNull() } ?: 0L
        stringResource(R.string.reason_not_arrived, (ms / 60_000).toInt())
    }
    else -> reasonTextFixed(r)
}

@Composable
private fun reasonTextFixed(r: PlanReason): String = stringResource(
    when (r.code) {
        "file_arriving" -> R.string.reason_file_arriving
        "audio_channels_unsupported" -> R.string.reason_audio_channels
        "audio_codec_unsupported" -> R.string.reason_audio_codec
        "audio_object_metadata_dropped" -> R.string.reason_audio_object
        "audio_track_selection" -> R.string.reason_audio_track
        "client_profile_fallback" -> R.string.reason_profile
        "container_unsupported" -> R.string.reason_container
        "hdr_tone_mapped" -> R.string.reason_hdr_mapped
        "hdr_tonemap_unavailable", "hdr_unsupported" -> R.string.reason_hdr_unavailable
        "output_limited_by_server" -> R.string.reason_limited
        "server_too_slow" -> R.string.reason_server_slow
        "subtitle_burn_in_required" -> R.string.reason_burn
        "subtitle_burn_in_unavailable" -> R.string.reason_burn_unavailable
        "subtitle_converted" -> R.string.reason_sub_converted
        "subtitle_not_yet_supported" -> R.string.reason_sub_unsupported
        "subtitle_style_lost" -> R.string.reason_sub_style
        "video_codec_unsupported" -> R.string.reason_video_codec
        "video_profile_unsupported" -> R.string.reason_video_profile
        "video_resolution_exceeds_limit" -> R.string.reason_video_size
        "video_interlaced" -> R.string.reason_interlaced
        "video_refused_by_device" -> R.string.reason_refused_by_device
        "bitrate_exceeds_limit" -> R.string.reason_bitrate
        "user_requested_quality" -> R.string.reason_quality
        "user_policy_limit" -> R.string.reason_policy
        else -> R.string.reason_other
    },
)

@Composable
private fun EpisodesPanel(c: PlaybackController, onPick: (String) -> Unit) {
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    val current = c.detail?.id
    LazyColumn(verticalArrangement = Arrangement.spacedBy(6.dp), contentPadding = PaddingValues(vertical = Tok.RingRoom)) {
        item { T(stringResource(R.string.player_episodes), Type.H2, modifier = Modifier.padding(bottom = 8.dp)) }
        items(c.episodes, key = { it.id }) { e ->
            PanelRow(listOfNotNull(e.index_number?.let { "$it." }, e.shownTitle()).joinToString(" "), null, e.id == current, focus = if (e.id == current) focus else null) { onPick(e.id) }
        }
    }
}

/** The shape of the film's own picture: what is decoded, else what the file says. */
@OptIn(UnstableApi::class)
private fun filmShape(c: PlaybackController): Float =
    videoShape(c.player.videoSize) ?: c.version?.video?.firstOrNull()?.let { shapeOf(it.width, it.height) } ?: (16f / 9f)

/** Picture subtitles drawn where the player places them, on the film's own frame. */
@OptIn(UnstableApi::class)
@Composable
private fun PictureSubtitleLayer(c: PlaybackController) {
    val cues = c.pictureCues
    if (cues.isEmpty()) return
    val shape = filmShape(c)
    Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
        BoxWithConstraints(Modifier.aspectRatio(shape)) {
            val frameW = maxWidth
            val frameH = maxHeight
            cues.forEach { cue ->
                val bitmap = cue.bitmap ?: return@forEach
                val image = remember(bitmap) { bitmap.asImageBitmap() }
                val w = if (cue.size != MediaCue.DIMEN_UNSET) frameW * cue.size else frameW * (bitmap.width / 1920f)
                val h = if (cue.bitmapHeight != MediaCue.DIMEN_UNSET) frameH * cue.bitmapHeight else w * (bitmap.height.toFloat() / bitmap.width)
                val x = frameW * (if (cue.position != MediaCue.DIMEN_UNSET) cue.position else 0.5f) - w * anchor(cue.positionAnchor)
                val y = frameH * (if (cue.line != MediaCue.DIMEN_UNSET) cue.line else 0.85f) - h * anchor(cue.lineAnchor)
                androidx.compose.foundation.Image(image, null, Modifier.offset(x, y).size(w, h), contentScale = ContentScale.FillBounds)
            }
        }
    }
}

/** Where a cue hangs from its point: its start, its middle or its end. */
private fun anchor(type: Int): Float = when (type) {
    MediaCue.ANCHOR_TYPE_MIDDLE -> 0.5f
    MediaCue.ANCHOR_TYPE_END -> 1f
    else -> 0f
}
