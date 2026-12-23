package dev.protoflix.mobile.screens

import dev.protoflix.mobile.ui.shownTitle
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.draw.drawBehind
import dev.protoflix.mobile.res.player_credits
import dev.protoflix.mobile.ui.Art
import dev.protoflix.core.api.Item
import dev.protoflix.mobile.ui.reasonLine
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectHorizontalDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.PlaybackSession
import dev.protoflix.core.api.Track
import dev.protoflix.core.playback.Band
import dev.protoflix.core.playback.Cue
import dev.protoflix.core.playback.Playback
import dev.protoflix.core.playback.audioDetail
import dev.protoflix.core.playback.cueAt
import dev.protoflix.core.playback.cueWait
import dev.protoflix.core.playback.normLanguage
import dev.protoflix.core.playback.trackVariant
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.PlaybackDiagnosis
import dev.protoflix.core.api.diagnosis
import org.jetbrains.compose.resources.StringResource
import dev.protoflix.core.api.SubtitleSearch
import dev.protoflix.mobile.ui.errorRes
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import dev.protoflix.core.surfaces.Placement
import dev.protoflix.core.surfaces.SurfaceRef
import dev.protoflix.mobile.surfaces.SurfaceContext
import dev.protoflix.mobile.surfaces.SurfaceOverlayHost
import dev.protoflix.mobile.surfaces.SurfacePanel
import dev.protoflix.mobile.surfaces.surfaceIcon
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.title_episode
import dev.protoflix.mobile.res.player_audio
import dev.protoflix.mobile.res.player_back_10
import dev.protoflix.mobile.res.player_ended
import dev.protoflix.mobile.res.player_failed
import dev.protoflix.mobile.res.player_server_slow
import dev.protoflix.mobile.res.player_lowered
import dev.protoflix.mobile.res.player_failed_detail
import dev.protoflix.mobile.res.player_server_full
import dev.protoflix.mobile.res.player_forced
import dev.protoflix.mobile.res.retry
import dev.protoflix.mobile.res.player_forward_10
import dev.protoflix.mobile.res.player_next
import dev.protoflix.mobile.res.player_no_subtitles
import dev.protoflix.mobile.res.player_pause
import dev.protoflix.mobile.res.cast_failed_detail
import dev.protoflix.mobile.res.cast_playing_on
import dev.protoflix.mobile.res.remote_vol_down
import dev.protoflix.mobile.res.remote_vol_up
import dev.protoflix.mobile.cast.castCapabilities
import kotlin.math.roundToInt
import dev.protoflix.mobile.res.player_play
import dev.protoflix.mobile.res.player_plan
import dev.protoflix.mobile.res.doctor_fix_restart
import dev.protoflix.mobile.res.doctor_fix_busy
import dev.protoflix.mobile.res.doctor_fix_hardware
import dev.protoflix.mobile.res.doctor_fix_remote
import dev.protoflix.mobile.res.doctor_fix_closer
import dev.protoflix.mobile.res.doctor_other
import dev.protoflix.mobile.res.doctor_device
import dev.protoflix.mobile.res.doctor_hardware
import dev.protoflix.mobile.res.doctor_server
import dev.protoflix.mobile.res.doctor_network
import dev.protoflix.mobile.res.doctor_unknown
import dev.protoflix.mobile.res.doctor_stalled
import dev.protoflix.mobile.res.doctor_smooth
import dev.protoflix.mobile.res.doctor_title
import dev.protoflix.mobile.res.doctor_ask
import dev.protoflix.mobile.res.player_commentary
import dev.protoflix.mobile.res.player_quality
import dev.protoflix.mobile.res.player_quality_auto
import dev.protoflix.mobile.res.player_quality_original
import dev.protoflix.mobile.res.player_search_adding
import dev.protoflix.mobile.res.player_search_exact
import dev.protoflix.mobile.res.player_search_hi
import dev.protoflix.mobile.res.player_search_none
import dev.protoflix.mobile.res.player_search_subtitles
import dev.protoflix.mobile.res.player_search_unavailable
import dev.protoflix.mobile.res.player_replay
import dev.protoflix.mobile.res.player_skip_intro
import dev.protoflix.mobile.res.player_subtitles
import dev.protoflix.mobile.res.player_tracks
import dev.protoflix.mobile.res.plan_software
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.PlayerWindow
import dev.protoflix.mobile.ui.modeText
import dev.protoflix.mobile.ui.reasonText
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.ArtWidth
import dev.protoflix.mobile.ui.artUrl
import dev.protoflix.mobile.ui.rememberCurtainLifted
import dev.protoflix.mobile.ui.Curtain
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.VideoSurface
import dev.protoflix.mobile.ui.errorText
import kotlinx.coroutines.delay
import dev.protoflix.core.together.togetherPlayer
import dev.protoflix.mobile.res.together_title
import org.jetbrains.compose.resources.stringResource

private sealed interface Sheet {
    data object Tracks : Sheet
    data object Plan : Sheet
    data object Together : Sheet

    /** A module's lines about the moment played (ADR 0030, placement player), read when the panel opens. */
    data class Module(val ref: SurfaceRef, val positionMs: Long) : Sheet
}

/** A film or an episode, full screen. The controls show on a touch and go after three seconds of play. */
@Composable
fun PlayerScreen(route: Route.Player) {
    val platform = LocalPlatform.current
    val api = LocalSession.current.api ?: return
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    // On a Cast receiver (idea 4): the receiver plays the address itself, this screen is its remote.
    val casting = platform.casting
    val cast = route.cast?.takeIf { casting != null }
    val owner = remember(route) { arrayOfNulls<Playback>(1) }
    val player = remember(route) {
        if (cast != null) casting!!.player(cast) { owner[0]?.let(::castTitle) } else platform.newPlayer()
    }
    val playback = remember(route) {
        if (cast != null) {
            // As on the TV app: a receiver failing a stream it was given as it is gets it converted next time.
            Playback(api, player, { without -> castCapabilities(cast.model, without) }, scope, options = Playback.Options(retryInRemux = true))
        } else {
            Playback(api, player, platform::capabilities, scope)
        }.also { owner[0] = it }
    }
    // Left for the next episode: what was prepared for it is kept for its player; left otherwise, it is closed.
    val goingNext = remember(route) { mutableStateOf(false) }
    DisposableEffect(playback) {
        playback.start(route.id, route.parentId, route.fromStart, atMs = route.atMs)
        onDispose {
            if (!goingNext.value) playback.dropNext()
            playback.release()
        }
    }

    val phase by playback.phase.collectAsState()
    val playing by playback.isPlaying.collectAsState()
    val buffering by playback.buffering.collectAsState()
    val pictured by playback.pictured.collectAsState()
    val videoSize by playback.videoSize.collectAsState()
    val session by playback.session.collectAsState()
    val behind by playback.serverBehind.collectAsState()
    // The server does not keep up: forecast before the start, or said while the player waited. A wait says why.
    val serverSlow = session.let { s -> s != null && (behind == s.id || s.reasons.any { it.code == "server_too_slow" }) }
    // « Jamais de pause » lowered the picture: said once per new height, for a few seconds, as on the web.
    val lowered by playback.lowered.collectAsState()
    var loweredNote by remember(route) { mutableStateOf<Int?>(null) }
    LaunchedEffect(lowered) {
        val l = lowered ?: return@LaunchedEffect
        if (l.sessionId != session?.id) return@LaunchedEffect
        loweredNote = l.height
        delay(LOWERED_NOTE_MS)
        loweredNote = null
    }
    var inPip by remember { mutableStateOf(false) }
    // The curtain lifts on the picture: the controls wait for a touch, the picture comes alone.
    var controls by remember { mutableStateOf(false) }
    var sheet by remember { mutableStateOf<Sheet?>(null) }
    var touched by remember { mutableStateOf(0) }
    val overlays = remember(route) { SurfaceOverlayHost(scope) }
    val detail by playback.detail.collectAsState()
    val series by playback.series.collectAsState()

    // Synced playback (ADR 0064): the player follows the room this app is in, and its own moves go there.
    val together = togetherOn()
    val notice = remember { dev.protoflix.mobile.ui.Notice() }
    val follower = remember(playback) {
        dev.protoflix.core.together.TogetherFollower(
            dev.protoflix.core.together.TogetherCalls(api), api,
            playback.togetherPlayer {
                val d = playback.detail.value ?: return@togetherPlayer null
                dev.protoflix.core.together.TogetherMedia(d.id, route.parentId ?: d.id, name = d.title)
            },
            notify = { n -> scope.launch { notice.show(togetherNoticeText(n)) } },
            goTo = { m, _ ->
                goingNext.value = true
                nav.replace(Route.Player(m.item_id, m.title_id.takeIf { it != m.item_id }, fromStart = false, cast = route.cast))
            },
        )
    }
    LaunchedEffect(follower) { follower.run(this) }

    // The next episode a few seconds after its closing credits begin (the server's marker), or at its end when they
    // are not known, as on the web; unless the viewer stays for the credits. In the credits it runs only while
    // playing: a pause holds it. Its session is opened when the countdown starts, so it is ready when it comes.
    val next by playback.nextEpisode.collectAsState()
    val marker by playback.marker.collectAsState()
    val position by playback.position.collectAsState()
    var creditsAt by remember(route) { mutableStateOf<Long?>(null) }
    LaunchedEffect(marker) { marker?.takeIf { it.kind == "credits" }?.let { creditsAt = it.start_ms } }
    var stay by remember(route) { mutableStateOf(false) }
    val inCredits = creditsAt?.let { position >= it } == true
    val countdown = next != null && !stay && (phase is Playback.Phase.Ended || (inCredits && playing))
    var left by remember(route) { mutableStateOf(NEXT_IN_MS) }
    // The app is away: the countdown waits, and starts over on the way back.
    var away by remember { mutableStateOf(false) }
    val goNext = {
        next?.let { n ->
            goingNext.value = true
            nav.replace(Route.Player(n.id, route.parentId, fromStart = false, cast = route.cast))
        }
        Unit
    }
    LaunchedEffect(countdown) {
        if (!countdown) {
            left = NEXT_IN_MS
            return@LaunchedEffect
        }
        playback.prepareNext()
        var start = kotlin.time.TimeSource.Monotonic.markNow()
        while (true) {
            if (away) start = kotlin.time.TimeSource.Monotonic.markNow()
            left = (NEXT_IN_MS - start.elapsedNow().inWholeMilliseconds).coerceAtLeast(0)
            if (left == 0L) break
            delay(100)
        }
        goNext()
    }
    // Lights down until the first frame is there (at its place, the resume point included), or until there is
    // something else to say; then up, once, for good.
    val lifted = rememberCurtainLifted(pictured || phase is Playback.Phase.Failed || phase is Playback.Phase.Ended)
    // The screen turns once the curtain is drawn: on black, the turn is not seen.
    var turn by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(80)
        turn = true
    }

    val aspect = videoSize?.let { (w, h) -> w.toFloat() / h }
    // On a receiver the phone is a remote: no turn, no picture in picture, and it plays on when the phone is put away.
    if (cast == null) {
        PlayerWindow(
            playing = playing,
            aspect = aspect,
            onPip = { inPip = it; if (it) sheet = null },
            onBackground = { away = true; playback.suspendPlayback() },
            onForeground = { away = false; playback.resumePlayback() },
            landscape = turn,
        )
    }
    SystemBack(enabled = true) { if (sheet != null) sheet = null else nav.back() }

    // Three seconds after the last touch, while it plays, the picture is left alone.
    LaunchedEffect(controls, playing, touched, sheet) {
        if (controls && playing && sheet == null && cast == null) {
            delay(3000)
            controls = false
        }
    }

    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black)
            .pointerInput(Unit) {
                detectTapGestures(
                    onTap = { controls = !controls || cast != null; touched++ },
                    onDoubleTap = { at -> playback.seekBy(if (at.x < size.width / 2f) -10_000 else 10_000); controls = true; touched++ },
                )
            },
        contentAlignment = Alignment.Center,
    ) {
        val base = LocalSession.current.server.orEmpty()
        val curtain = @Composable {
            val d = detail
            val show = series?.takeIf { d?.kind == "episode" }
            Curtain(
                lifted = lifted && cast == null,
                key = show?.id ?: d?.id ?: route.id,
                backdrop = artUrl(base, (d?.backdrop ?: show?.backdrop)?.url, ArtWidth.Large),
                logo = artUrl(base, (show ?: d)?.logo?.url, ArtWidth.Small),
                title = d?.title,
                over = show?.title,
                waiting = cast == null,
            )
        }
        // On a receiver, the film's picture stays behind the remote: it plays on the TV.
        if (cast != null) curtain()
        if (cast == null) {
            Box(if (aspect != null) Modifier.aspectRatio(aspect) else Modifier.fillMaxSize()) {
                VideoSurface(player, Modifier.fillMaxSize())
                Subtitles(playback, Modifier.fillMaxSize(), bands = true)
            }
            Subtitles(playback, Modifier.align(Alignment.BottomCenter).padding(bottom = if (controls && !inPip) 96.dp else 24.dp))
        }

        val p = phase
        when {
            p is Playback.Phase.Failed -> Veil { Failed(p.error, onRetry = { playback.retry() }, onBack = { nav.back() }, onTv = cast != null) }
            p is Playback.Phase.Ended && !countdown -> Veil { Ended(playback, route) }
            p is Playback.Phase.Ended -> Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.6f)))
            cast != null -> Unit
            !inPip && lifted && (!pictured || buffering) && !controls && serverSlow -> Column(
                Modifier.padding(horizontal = Tok.Sp5),
                horizontalAlignment = Alignment.CenterHorizontally,
                verticalArrangement = Arrangement.spacedBy(Tok.Sp3),
            ) {
                Spinner(Modifier.size(40.dp), Tok.Text)
                T(stringResource(Res.string.player_server_slow), Type.Body, Tok.Text, align = TextAlign.Center)
            }
            !inPip && lifted && (!pictured || buffering) && !controls -> Spinner(Modifier.size(40.dp), Tok.Text)
        }

        if (!inPip && p !is Playback.Phase.Failed && p !is Playback.Phase.Ended) {
            AnimatedVisibility((controls && lifted) || cast != null, enter = fadeIn(), exit = fadeOut(), modifier = Modifier.fillMaxSize()) {
                Controls(playback, together, buffering = !pictured || buffering, onSheet = { sheet = it; touched++ }, onTouch = { touched++ }, cast = cast, castPlayer = player)
            }
            SkipIntro(playback)
        }
        val n = next
        if (!inPip && n != null && countdown) {
            NextUpCard(
                n, left, onPlay = goNext,
                onStay = { stay = true; playback.dropNext() },
                modifier = Modifier.align(Alignment.BottomEnd),
            )
        }
        if (!inPip && cast == null) curtain()
        when (val open = sheet) {
            Sheet.Tracks -> SideSheet({ sheet = null }) { TracksSheet(playback) }
            Sheet.Plan -> SideSheet({ sheet = null }) { PlanSheet(playback) }
            Sheet.Together -> SideSheet({ sheet = null }) { TogetherSheet(follower, (series ?: detail)?.title.orEmpty()) }
            is Sheet.Module -> SideSheet({ sheet = null }) {
                SurfacePanel(open.ref, remember(open) { SurfaceContext(route.id, open.positionMs) }, overlays)
            }
            null -> Unit
        }
        val note = loweredNote
        AnimatedVisibility(
            !inPip && note != null && p !is Playback.Phase.Failed && p !is Playback.Phase.Ended,
            enter = fadeIn(), exit = fadeOut(),
            modifier = Modifier.align(Alignment.TopCenter).windowInsetsPadding(WindowInsets.safeDrawing).padding(top = Tok.Sp4),
        ) {
            T(
                stringResource(Res.string.player_lowered, note ?: 0), Type.Small, Tok.Text,
                modifier = Modifier.clip(RoundedCornerShape(50)).background(Color.Black.copy(alpha = 0.66f)).padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
            )
        }
        overlays.Host(Modifier.align(Alignment.BottomCenter))
        notice.Host(Modifier.align(Alignment.TopCenter))
        // The picker, over the film: the app draws it only beside the pages, and this screen stays until a TV is chosen.
        dev.protoflix.mobile.remote.CastHost()
    }
}

@Composable
private fun Controls(
    playback: Playback,
    together: Boolean,
    buffering: Boolean,
    onSheet: (Sheet) -> Unit,
    onTouch: () -> Unit,
    cast: dev.protoflix.mobile.cast.CastDevice? = null,
    castPlayer: dev.protoflix.core.playback.MediaPlayer? = null,
) {
    val nav = LocalNav.current
    val detail by playback.detail.collectAsState()
    val series by playback.series.collectAsState()
    val playing by playback.isPlaying.collectAsState()
    val position by playback.position.collectAsState()
    Box(
        Modifier
            .fillMaxSize()
            .background(Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.65f), 0.3f to Color.Transparent, 0.65f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.75f)))
            .windowInsetsPadding(WindowInsets.safeDrawing),
    ) {
        Row(Modifier.fillMaxWidth().padding(Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
            IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
            Column(Modifier.weight(1f).padding(horizontal = Tok.Sp2)) {
                val d = detail
                val s = series
                if (d != null && s != null && d.kind == "episode") {
                    T(s.title, Type.Label, maxLines = 1)
                    T(stringResource(Res.string.title_episode, d.index_number ?: 0, d.shownTitle()), Type.Small, Tok.TextSecondary, maxLines = 1)
                } else {
                    T(d?.title.orEmpty(), Type.Label, maxLines = 1)
                }
            }
            // The modules' lines for the player: one button each, read at the moment it is touched.
            LocalSession.current.screens.at(Placement.PLAYER).forEach { s ->
                IconButton(surfaceIcon(s), s.label, { onSheet(Sheet.Module(s, playback.position.value)) })
            }
            if (together) IconButton(Icons.Users, stringResource(Res.string.together_title), { onSheet(Sheet.Together) })
            IconButton(Icons.Info, stringResource(Res.string.player_plan), { onSheet(Sheet.Plan) })
            IconButton(Icons.Captions, stringResource(Res.string.player_tracks), { onSheet(Sheet.Tracks) })
            // On to the TV, from here (ADR 0044): the film pauses here while the TV is chosen, and closes once it is sent.
            // From a Cast receiver, the picker replaces this player, this phone among the choices.
            detail?.let { d ->
                // Nothing sent in the end: the film that played goes on.
                var played by remember { mutableStateOf(false) }
                dev.protoflix.mobile.remote.CastIcon(fromCast = cast != null, whenDropped = { if (played) playback.play() }) {
                    val at = playback.position.value
                    played = cast == null && playing
                    if (cast == null) playback.pause()
                    dev.protoflix.core.remote.RemoteCommand.play(d.id, series?.id, at)
                }
            }
        }

        Row(Modifier.align(Alignment.Center), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Tok.Sp8)) {
            IconButton(Icons.RotateCcw, stringResource(Res.string.player_back_10), { playback.seekBy(-10_000); onTouch() })
            Box(
                Modifier.size(72.dp).background(Color.Black.copy(alpha = 0.35f), Tok.RPill)
                    .clickable(onClickLabel = stringResource(if (playing) Res.string.player_pause else Res.string.player_play), role = Role.Button) {
                        playback.togglePause(); onTouch()
                    },
                contentAlignment = Alignment.Center,
            ) {
                if (buffering && !playing) Spinner(Modifier.size(36.dp), Tok.Text)
                else Icon(if (playing) Icons.Pause else Icons.Play, size = 32.dp)
            }
            IconButton(Icons.RotateCw, stringResource(Res.string.player_forward_10), { playback.seekBy(10_000); onTouch() })
        }

        Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(horizontal = Tok.Sp4, vertical = Tok.Sp3)) {
            if (cast != null) {
                Row(Modifier.fillMaxWidth().padding(bottom = Tok.Sp3), verticalAlignment = Alignment.CenterVertically) {
                    Icon(dev.protoflix.mobile.remote.RemoteIcons.Cast, size = 18.dp, tint = Tok.TextSecondary)
                    Spacer(Modifier.width(Tok.Sp2))
                    T(stringResource(Res.string.cast_playing_on, cast.name), Type.Small, Tok.TextSecondary, maxLines = 1, modifier = Modifier.weight(1f))
                    castPlayer?.let { CastVolume(it) }
                }
            }
            SeekBar(position, playback.duration, onSeek = { playback.seekTo(it); onTouch() }, onScrub = onTouch)
            Row(Modifier.fillMaxWidth()) {
                T(clock(position), Type.Caption, Tok.TextSecondary)
                Spacer(Modifier.weight(1f))
                T(clock(playback.duration), Type.Caption, Tok.TextSecondary)
            }
        }
    }
}

/** The receiver's volume, as its own remote moves it. */
@Composable
private fun CastVolume(player: dev.protoflix.core.playback.MediaPlayer) {
    val casting = LocalPlatform.current.casting ?: return
    val level by (remember(player) { casting.volume(player) } ?: return).collectAsState()
    val now = level ?: return
    IconButton(dev.protoflix.mobile.remote.RemoteIcons.Minus, stringResource(Res.string.remote_vol_down), { casting.setVolume(player, now - VOLUME_STEP) })
    T("${(now * 100).roundToInt()}", Type.Caption, Tok.TextSecondary)
    IconButton(Icons.Plus, stringResource(Res.string.remote_vol_up), { casting.setVolume(player, now + VOLUME_STEP) })
}

private const val VOLUME_STEP = 0.05

/** What the TV shows of the film: the series and the episode's title, or the film's. */
private fun castTitle(p: Playback): String? {
    val d = p.detail.value ?: return null
    val s = p.series.value
    return if (s != null && d.kind == "episode") "${s.title} · ${d.title}" else d.title
}

/** "1:05:09", "4:07". */
internal fun clock(ms: Long): String {
    val s = (ms / 1000).coerceAtLeast(0)
    val h = s / 3600
    val m = (s % 3600) / 60
    val sec = (s % 60).toString().padStart(2, '0')
    return if (h > 0) "$h:${m.toString().padStart(2, '0')}:$sec" else "$m:$sec"
}

/** A line to touch or drag along; the jump is asked once the finger lifts, each one costing the server a conversion. */
@Composable
internal fun SeekBar(position: Long, duration: Long, onSeek: (Long) -> Unit, onScrub: () -> Unit) {
    var dragging by remember { mutableStateOf<Float?>(null) }
    BoxWithConstraints(
        Modifier
            .fillMaxWidth()
            .height(32.dp)
            .pointerInput(duration) {
                if (duration <= 0) return@pointerInput
                detectTapGestures { at -> onSeek((at.x / size.width * duration).toLong()) }
            }
            .pointerInput(duration) {
                if (duration <= 0) return@pointerInput
                detectHorizontalDragGestures(
                    onDragStart = { at -> dragging = (at.x / size.width).coerceIn(0f, 1f); onScrub() },
                    onDragEnd = { dragging?.let { onSeek((it * duration).toLong()) }; dragging = null },
                    onDragCancel = { dragging = null },
                    onHorizontalDrag = { change, _ -> dragging = (change.position.x / size.width).coerceIn(0f, 1f); onScrub() },
                )
            },
        contentAlignment = Alignment.CenterStart,
    ) {
        val fraction = dragging ?: if (duration > 0) (position.toFloat() / duration).coerceIn(0f, 1f) else 0f
        Box(Modifier.fillMaxWidth().height(4.dp).background(Color.White.copy(alpha = 0.25f), Tok.RPill))
        Box(Modifier.fillMaxWidth(fraction).height(4.dp).background(Tok.ToneMark, Tok.RPill))
        Box(Modifier.offset(x = maxWidth * fraction - 8.dp).size(16.dp).background(Tok.Text, Tok.RPill))
    }
}

/** Text subtitles, read by the app and drawn over the picture; `bands`: those that go over a line written in it, and only those. */
@Composable
private fun Subtitles(playback: Playback, modifier: Modifier, bands: Boolean = false) {
    val cues by playback.cues.collectAsState()
    if (cues.isEmpty()) return
    // The cues are written on the player's clock, read again when a line comes or goes.
    var line by remember { mutableStateOf<Cue?>(null) }
    LaunchedEffect(cues) {
        while (true) {
            val now = playback.playerClock()
            line = cueAt(cues, now)
            delay(cueWait(cues, now))
        }
    }
    val cue = line ?: return
    val band = cue.band
    if ((band != null) != bands) return
    if (band != null) return BandLine(cue.text, band, modifier)
    T(
        cue.text,
        Type.Large.copy(fontSize = 19.sp, lineHeight = 25.sp, shadow = Shadow(Color.Black, blurRadius = 6f)),
        Color.White,
        modifier.widthIn(max = 640.dp).padding(horizontal = Tok.Sp6),
        align = TextAlign.Center,
    )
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
                T(text, Type.Large.copy(fontSize = letters, lineHeight = letters * 1.25f), Color.White, align = TextAlign.Center)
            }
        }
    }
}

@Composable
private fun SkipIntro(playback: Playback) {
    val marker by playback.marker.collectAsState()
    val m = marker ?: return
    if (m.kind != "intro") return
    Box(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing).padding(bottom = 88.dp, end = Tok.Sp6), contentAlignment = Alignment.BottomEnd) {
        Button(stringResource(Res.string.player_skip_intro), { playback.seekTo(m.end_ms) }, kind = ButtonKind.Contrast)
    }
}

@Composable
private fun Failed(error: Throwable, onRetry: () -> Unit, onBack: () -> Unit, onTv: Boolean = false) {
    Column(Modifier.widthIn(max = 420.dp).padding(Tok.Sp6), horizontalAlignment = Alignment.CenterHorizontally) {
        T(stringResource(if ((error as? ApiError)?.full == true) Res.string.player_server_full else Res.string.player_failed), Type.Heading, align = TextAlign.Center)
        Spacer(Modifier.height(Tok.Sp2))
        T(if (error is Playback.PlayerFailed) stringResource(if (onTv) Res.string.cast_failed_detail else Res.string.player_failed_detail) else errorText(error), Type.Body, Tok.TextSecondary, align = TextAlign.Center)
        Spacer(Modifier.height(Tok.Sp5))
        Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
            Button(stringResource(Res.string.back), onBack)
            Button(stringResource(Res.string.retry), onRetry, kind = ButtonKind.Contrast, icon = Icons.RotateCw)
        }
    }
}

@Composable
private fun Ended(playback: Playback, route: Route.Player) {
    val nav = LocalNav.current
    val next by playback.nextEpisode.collectAsState()
    Column(Modifier.padding(Tok.Sp6), horizontalAlignment = Alignment.CenterHorizontally) {
        T(stringResource(Res.string.player_ended), Type.Heading)
        Spacer(Modifier.height(Tok.Sp5))
        Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
            Button(stringResource(Res.string.player_replay), { playback.replay() }, icon = Icons.RotateCcw)
            next?.let { n ->
                Button(stringResource(Res.string.player_next), { nav.replace(Route.Player(n.id, route.parentId, fromStart = false)) }, kind = ButtonKind.Contrast, icon = Icons.Play)
            }
        }
    }
}

/** How long the countdown to the next episode lasts, as on the web. */
private const val NEXT_IN_MS = 5_000L
/** How long « Définition réduite » stays up, as on the web. */
private const val LOWERED_NOTE_MS = 6_000L

/**
 * The next episode, in a corner over the credits: its picture, its name, and a play button that fills as the
 * countdown runs; or the credits, watched to the end.
 */
@Composable
private fun NextUpCard(next: Item, leftMs: Long, onPlay: () -> Unit, onStay: () -> Unit, modifier: Modifier) {
    val base = LocalSession.current.server.orEmpty()
    Row(
        modifier
            .windowInsetsPadding(WindowInsets.safeDrawing)
            .padding(Tok.Sp5)
            .widthIn(max = 460.dp)
            .clip(Tok.RCard)
            .background(Tok.FloatBg.copy(alpha = 0.94f))
            .padding(Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.width(128.dp).aspectRatio(16f / 9f).clip(Tok.RMd)) {
            Art(artUrl(base, next.backdrop?.url, ArtWidth.Small), Modifier.fillMaxSize(), hueOf(next.kind), key = next.id)
        }
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(stringResource(Res.string.player_next), Type.Caption, Tok.TextSecondary, maxLines = 1)
            T(next.index_number?.let { stringResource(Res.string.title_episode, it, next.shownTitle()) } ?: next.shownTitle(), Type.Label.copy(fontWeight = FontWeight.SemiBold), maxLines = 2)
            Spacer(Modifier.height(Tok.Sp2))
            Row(verticalAlignment = Alignment.CenterVertically) {
                // White, darkened over what is left of the countdown: it fills towards the start.
                val done = 1f - leftMs.toFloat() / NEXT_IN_MS
                Box(
                    Modifier.height(40.dp).clip(Tok.RPill).background(Color.White)
                        .clickable(role = Role.Button, onClickLabel = stringResource(Res.string.player_play), onClick = onPlay),
                    contentAlignment = Alignment.CenterStart,
                ) {
                    Box(Modifier.matchParentSize().drawBehind {
                        drawRect(Color.Black.copy(alpha = 0.22f), topLeft = androidx.compose.ui.geometry.Offset(size.width * done, 0f), size = androidx.compose.ui.geometry.Size(size.width * (1f - done), size.height))
                    })
                    Row(Modifier.padding(horizontal = Tok.Sp4), verticalAlignment = Alignment.CenterVertically) {
                        Icon(Icons.Play, size = 18.dp, tint = Color.Black)
                        Spacer(Modifier.width(Tok.Sp2))
                        T(stringResource(Res.string.player_play), Type.Label.copy(fontWeight = FontWeight.SemiBold), Color.Black, maxLines = 1)
                    }
                }
                Spacer(Modifier.width(Tok.Sp2))
                Button(stringResource(Res.string.player_credits), onStay, kind = ButtonKind.Ghost)
            }
        }
    }
}

/** A dark veil under a message, so that it reads over any picture. */
@Composable
internal fun Veil(content: @Composable () -> Unit) {
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.6f)), contentAlignment = Alignment.Center) { content() }
}

/** A panel from the right, over the picture; a touch outside closes it. */
@Composable
private fun SideSheet(onClose: () -> Unit, content: @Composable () -> Unit) {
    Box(
        Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.5f)).clickable(remember { MutableInteractionSource() }, null, onClick = onClose),
        contentAlignment = Alignment.CenterEnd,
    ) {
        Column(
            Modifier
                .fillMaxHeight()
                .width(360.dp)
                .background(Tok.FloatBg)
                .clickable(remember { MutableInteractionSource() }, null) {}
                .windowInsetsPadding(WindowInsets.safeDrawing)
                .verticalScroll(rememberScrollState())
                .padding(Tok.Sp5),
        ) { content() }
    }
}

@Composable
private fun TracksSheet(playback: Playback) {
    val version by playback.version.collectAsState()
    val audio by playback.audioTrack.collectAsState()
    val subtitle by playback.subtitleTrack.collectAsState()
    val quality by playback.quality.collectAsState()
    var searching by remember { mutableStateOf(false) }
    val v = version ?: return
    if (searching) {
        SubtitleSearchPanel(playback) { searching = false }
        return
    }
    if (v.audio.size > 1) {
        T(stringResource(Res.string.player_audio), Type.Heading)
        Spacer(Modifier.height(Tok.Sp2))
        v.audio.forEach { t -> Choice(trackLabel(t), audioDetail(t), t.id == audio?.id) { playback.chooseAudio(t) } }
        Spacer(Modifier.height(Tok.Sp5))
    }
    T(stringResource(Res.string.player_subtitles), Type.Heading)
    Spacer(Modifier.height(Tok.Sp2))
    Choice(stringResource(Res.string.player_no_subtitles), null, subtitle == null) { playback.chooseSubtitle(null) }
    v.subtitles.forEach { t -> Choice(trackLabel(t), t.label?.takeIf { it.isNotBlank() && it != trackLabel(t) }, t.id == subtitle?.id) { playback.chooseSubtitle(t) } }
    Choice(stringResource(Res.string.player_search_subtitles), null, false) { searching = true }
    Spacer(Modifier.height(Tok.Sp5))
    // By hand, the quality stays; "automatic" lets the server adapt it to the connection.
    T(stringResource(Res.string.player_quality), Type.Heading)
    Spacer(Modifier.height(Tok.Sp2))
    listOf(
        "auto" to Res.string.player_quality_auto, "original" to Res.string.player_quality_original,
        "1080p" to null, "720p" to null, "480p" to null,
    ).forEach { (value, label) ->
        Choice(label?.let { stringResource(it) } ?: value, null, quality == value) { playback.chooseQuality(value) }
    }
}

/** A track as the viewer says it: "Anglais (commentaire) · forcés"; the file's own title when it gives no language. */
@Composable
private fun trackLabel(t: Track): String {
    val platform = LocalPlatform.current
    val language = normLanguage(t.language)?.let { platform.languageName(it) ?: it.uppercase() }
    val variant = trackVariant(t.label, stringResource(Res.string.player_commentary))
    val name = when {
        language == null -> t.label?.takeIf { it.isNotBlank() }
        variant != null -> "$language ($variant)"
        else -> language
    }
    return listOfNotNull(name, if (t.forced) stringResource(Res.string.player_forced) else null).joinToString(" · ").ifEmpty { "—" }
}

/** Subtitles found online by the server's module, in the account's languages; a touch keeps one and shows it. */
@Composable
private fun SubtitleSearchPanel(playback: Playback, close: () -> Unit) {
    val platform = LocalPlatform.current
    val scope = rememberCoroutineScope()
    var found by remember { mutableStateOf<SubtitleSearch?>(null) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    var adding by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) {
        try {
            found = playback.searchSubtitles(playback.subtitleLanguages(platform.language))
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            error = e
        }
    }
    Row(verticalAlignment = Alignment.CenterVertically) {
        IconButton(Icons.ArrowLeft, stringResource(Res.string.back), close)
        T(stringResource(Res.string.player_search_subtitles), Type.Heading)
    }
    Spacer(Modifier.height(Tok.Sp2))
    val f = found
    when {
        error != null -> T(
            stringResource(if ((error as? ApiError)?.code == "subtitles_unavailable") Res.string.player_search_unavailable else errorRes(error!!)),
            Type.Body, Tok.TextSecondary,
        )
        f == null -> Spinner()
        f.results.isEmpty() -> T(stringResource(Res.string.player_search_none), Type.Body, Tok.TextSecondary)
        else -> {
            f.results.forEach { r ->
                val detail = listOfNotNull(
                    platform.languageName(r.language) ?: r.language.uppercase(),
                    if (r.hearing_impaired) stringResource(Res.string.player_search_hi) else null,
                    if (r.hash_match) stringResource(Res.string.player_search_exact) else null,
                ).joinToString(" · ")
                Choice(r.release.ifBlank { r.language }, if (adding == r.id) stringResource(Res.string.player_search_adding) else detail, false) {
                    if (adding != null) return@Choice
                    adding = r.id
                    scope.launch {
                        try {
                            playback.addSubtitle(r)
                            close()
                        } catch (e: CancellationException) {
                            throw e
                        } catch (e: Exception) {
                            error = e
                        }
                        adding = null
                    }
                }
            }
            f.credit?.let { T(it, Type.Caption, Tok.TextDim) }
        }
    }
}

@Composable
private fun Choice(label: String, detail: String?, on: Boolean, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clickable(role = Role.RadioButton, onClick = onClick).padding(vertical = Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Box(Modifier.size(20.dp), contentAlignment = Alignment.Center) { if (on) Icon(Icons.Check, size = 18.dp) }
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(label, Type.Body, if (on) Tok.Text else Tok.TextSecondary, maxLines = 1)
            detail?.takeIf { it.isNotEmpty() }?.let { T(it, Type.Caption, Tok.TextDim, maxLines = 1) }
        }
    }
}

/** What the server sends and why: the plan the product promises to show (PRODUCT.md, « une lecture expliquée »). */
@Composable
private fun PlanSheet(playback: Playback) {
    val session by playback.session.collectAsState()
    val s = session ?: return
    val (title, detail) = modeText(s.mode)
    T(stringResource(Res.string.player_plan), Type.Caption, Tok.TextDim)
    Spacer(Modifier.height(Tok.Sp2))
    T(stringResource(title), Type.Heading)
    T(stringResource(detail), Type.Body, Tok.TextSecondary)
    if (s.reasons.isNotEmpty()) {
        Spacer(Modifier.height(Tok.Sp4))
        s.reasons.distinctBy { it.code }.forEach { r ->
            Row(Modifier.padding(vertical = Tok.Sp1)) {
                T("•", Type.Body, Tok.TextDim)
                Spacer(Modifier.width(Tok.Sp2))
                T(reasonLine(r), Type.Body, Tok.TextSecondary)
            }
        }
    }
    if (s.software_fallback) {
        Spacer(Modifier.height(Tok.Sp3))
        T(stringResource(Res.string.plan_software), Type.Small, Tok.Warning)
    }
    Doctor(s.id)
}

/** "Why does it stutter?" (ADR 0040): the server's doctor, when its module is on; nothing otherwise. */
@Composable
private fun Doctor(sessionId: String) {
    val api = LocalSession.current.api ?: return
    var asked by remember(sessionId) { mutableStateOf(false) }
    var found by remember(sessionId) { mutableStateOf<PlaybackDiagnosis?>(null) }
    var off by remember(sessionId) { mutableStateOf(false) }
    if (off) return
    Spacer(Modifier.height(Tok.Sp5))
    if (!asked) {
        Button(stringResource(Res.string.doctor_ask), { asked = true }, Modifier.fillMaxWidth(), icon = Icons.Info)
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
    val d = found ?: run { Spinner(); return }
    T(stringResource(Res.string.doctor_title), Type.Caption, Tok.TextDim)
    Spacer(Modifier.height(Tok.Sp1))
    T(
        stringResource(when (d.verdict) { "smooth" -> Res.string.doctor_smooth; "stalled" -> Res.string.doctor_stalled; else -> Res.string.doctor_unknown }, d.stalls),
        Type.Heading,
    )
    // The plan's own reasons are said above; here, what the measures show.
    d.findings.filterNot { it.code.startsWith("plan.") }.forEach { f ->
        Spacer(Modifier.height(Tok.Sp3))
        T(stringResource(findingText(f.code)), Type.Body, if (f.severity == "problem") Tok.Warning else Tok.TextSecondary)
        f.fix?.let { fix -> fixText(fix)?.let { T(stringResource(it), Type.Small, Tok.TextMuted) } }
    }
}

private fun findingText(code: String): StringResource = when (code) {
    "network_too_slow" -> Res.string.doctor_network
    "server_too_slow" -> Res.string.doctor_server
    "hardware_gave_way" -> Res.string.doctor_hardware
    "device_struggles" -> Res.string.doctor_device
    else -> Res.string.doctor_other
}

private fun fixText(code: String): StringResource? = when (code) {
    "lower_quality_or_move_closer" -> Res.string.doctor_fix_closer
    "lower_quality_remote" -> Res.string.doctor_fix_remote
    "enable_hardware_or_direct_play", "check_hardware_acceleration" -> Res.string.doctor_fix_hardware
    "server_busy" -> Res.string.doctor_fix_busy
    "restart_or_other_device" -> Res.string.doctor_fix_restart
    else -> null
}
