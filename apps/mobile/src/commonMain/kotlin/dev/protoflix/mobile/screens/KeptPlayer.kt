package dev.protoflix.mobile.screens

import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.offline.Kept
import dev.protoflix.core.playback.MediaPlayer
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.offline_unplayable
import dev.protoflix.mobile.res.player_back_10
import dev.protoflix.mobile.res.player_ended
import dev.protoflix.mobile.res.player_failed
import dev.protoflix.mobile.res.player_forward_10
import dev.protoflix.mobile.res.player_pause
import dev.protoflix.mobile.res.player_play
import dev.protoflix.mobile.res.player_replay
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.PlayerWindow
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
import kotlinx.coroutines.delay
import org.jetbrains.compose.resources.stringResource

/** As the server counts a title watched (playback/session.go, completedAt). */
private const val COMPLETED_AT = 0.90

/**
 * A title kept on the device, played from its file: no server, no session, nothing to decide. Where it was left is
 * kept here every few seconds, and sent to the server when the network is back.
 */
@Composable
fun KeptPlayerScreen(copyId: String) {
    val platform = LocalPlatform.current
    val session = LocalSession.current
    val nav = LocalNav.current
    val shelf = session.shelf
    val kept = remember(copyId) { shelf.find(copyId) }
    val url = kept?.let { shelf.playable(it) }
    if (kept == null || url == null) {
        LaunchedEffect(Unit) { nav.back() }
        return
    }
    val player = remember(copyId) { platform.newPlayer() }
    var playing by remember { mutableStateOf(false) }
    var state by remember { mutableStateOf(MediaPlayer.State.Idle) }
    var failed by remember { mutableStateOf(false) }
    var aspect by remember { mutableStateOf<Float?>(null) }
    var position by remember { mutableLongStateOf(0L) }
    var duration by remember { mutableLongStateOf(kept.durationMs) }
    // As the server player: the curtain lifts on the picture alone, the controls wait for a touch.
    var controls by remember { mutableStateOf(false) }
    var touched by remember { mutableStateOf(0) }
    var inPip by remember { mutableStateOf(false) }
    var pictured by remember { mutableStateOf(false) }
    val lifted = rememberCurtainLifted(pictured || failed || state == MediaPlayer.State.Ended)
    var turn by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(80)
        turn = true
    }

    fun save() {
        val d = player.knownDurationMs ?: duration
        val p = player.positionMs
        if (d <= 0 || (p <= 0 && !kept.completed)) return
        shelf.watched(copyId, p, d, completed = kept.completed || p >= d * COMPLETED_AT || player.state == MediaPlayer.State.Ended)
    }

    DisposableEffect(player) {
        player.listener = object : MediaPlayer.Listener {
            override fun onPlayingChanged(now: Boolean) {
                playing = now
            }

            override fun onState(now: MediaPlayer.State) {
                state = now
            }

            override fun onVideoSize(width: Int, height: Int, pixelRatio: Float) {
                if (width > 0 && height > 0) aspect = width * pixelRatio / height
            }

            override fun onFirstFrame() {
                pictured = true
            }

            override fun onFailure(failure: MediaPlayer.Failure) {
                failed = true
            }
        }
        // A title seen to the end starts again; otherwise where it was left.
        val start = if (kept.completed || (kept.durationMs > 0 && kept.positionMs >= kept.durationMs * COMPLETED_AT)) 0L else kept.positionMs
        player.load(url, hls = false, growing = false, startMs = start)
        player.playWhenReady = true
        onDispose {
            save()
            player.release()
        }
    }

    // Where the picture is, a few times a second; where it was left, every ten seconds.
    LaunchedEffect(player) {
        var tick = 0
        while (true) {
            position = player.positionMs
            player.knownDurationMs?.takeIf { it > 0 }?.let { duration = it }
            if (++tick % 20 == 0 && player.isPlaying) save()
            delay(500)
        }
    }
    LaunchedEffect(state) { if (state == MediaPlayer.State.Ended) save() }

    PlayerWindow(
        playing = playing,
        aspect = aspect,
        onPip = { inPip = it },
        onBackground = { save(); player.playWhenReady = false },
        onForeground = {},
        landscape = turn,
    )
    SystemBack(enabled = true) { nav.back() }
    LaunchedEffect(controls, playing, touched) {
        if (controls && playing) {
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
                    onTap = { controls = !controls; touched++ },
                    onDoubleTap = { at ->
                        player.seekTo((player.positionMs + if (at.x < size.width / 2f) -10_000 else 10_000).coerceAtLeast(0))
                        controls = true; touched++
                    },
                )
            },
        contentAlignment = Alignment.Center,
    ) {
        Box(aspect?.let { Modifier.aspectRatio(it) } ?: Modifier.fillMaxSize()) { VideoSurface(player, Modifier.fillMaxSize()) }
        when {
            failed -> Veil {
                Column(Modifier.widthIn(max = 420.dp).padding(Tok.Sp6), horizontalAlignment = Alignment.CenterHorizontally) {
                    T(stringResource(Res.string.player_failed), Type.Heading, align = TextAlign.Center)
                    Spacer(Modifier.height(Tok.Sp2))
                    T(stringResource(Res.string.offline_unplayable), Type.Body, Tok.TextSecondary, align = TextAlign.Center)
                    Spacer(Modifier.height(Tok.Sp5))
                    Button(stringResource(Res.string.back), { nav.back() })
                }
            }
            state == MediaPlayer.State.Ended -> Veil {
                Column(Modifier.padding(Tok.Sp6), horizontalAlignment = Alignment.CenterHorizontally) {
                    T(stringResource(Res.string.player_ended), Type.Heading)
                    Spacer(Modifier.height(Tok.Sp5))
                    Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                        Button(stringResource(Res.string.back), { nav.back() })
                        Button(stringResource(Res.string.player_replay), { player.seekTo(0); player.playWhenReady = true }, kind = ButtonKind.Contrast, icon = Icons.RotateCcw)
                    }
                }
            }
            !inPip && lifted && state == MediaPlayer.State.Buffering && !controls -> Spinner(Modifier.size(40.dp), Tok.Text)
        }
        if (!inPip && !failed && state != MediaPlayer.State.Ended) {
            AnimatedVisibility(controls && lifted, enter = fadeIn(), exit = fadeOut(), modifier = Modifier.fillMaxSize()) {
                KeptControls(kept, player, playing, position, duration, onTouch = { touched++ })
            }
        }
        if (!inPip) {
            Curtain(
                lifted = lifted,
                key = kept.seriesId ?: kept.itemId,
                backdrop = artUrl(kept.server, kept.image, ArtWidth.Large),
                logo = null,
                title = kept.title,
                over = kept.seriesTitle,
                under = kept.episodeLine,
            )
        }
    }
}

@Composable
private fun KeptControls(k: Kept, player: MediaPlayer, playing: Boolean, position: Long, duration: Long, onTouch: () -> Unit) {
    val nav = LocalNav.current
    Box(
        Modifier
            .fillMaxSize()
            .background(Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.65f), 0.3f to Color.Transparent, 0.65f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.75f)))
            .windowInsetsPadding(WindowInsets.safeDrawing),
    ) {
        Row(Modifier.fillMaxWidth().padding(Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
            IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
            Column(Modifier.weight(1f).padding(horizontal = Tok.Sp2)) {
                if (k.seriesTitle != null) {
                    T(k.seriesTitle.orEmpty(), Type.Label, maxLines = 1)
                    T(k.episodeLine ?: k.title, Type.Small, Tok.TextSecondary, maxLines = 1)
                } else {
                    T(k.title, Type.Label, maxLines = 1)
                }
            }
        }
        Row(Modifier.align(Alignment.Center), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(Tok.Sp8)) {
            IconButton(Icons.RotateCcw, stringResource(Res.string.player_back_10), { player.seekTo((player.positionMs - 10_000).coerceAtLeast(0)); onTouch() })
            Box(
                Modifier.size(72.dp).background(Color.Black.copy(alpha = 0.35f), Tok.RPill)
                    .clickable(onClickLabel = stringResource(if (playing) Res.string.player_pause else Res.string.player_play), role = Role.Button) {
                        player.playWhenReady = !player.playWhenReady; onTouch()
                    },
                contentAlignment = Alignment.Center,
            ) { Icon(if (playing) Icons.Pause else Icons.Play, size = 32.dp) }
            IconButton(Icons.RotateCw, stringResource(Res.string.player_forward_10), { player.seekTo(player.positionMs + 10_000); onTouch() })
        }
        Column(Modifier.align(Alignment.BottomCenter).fillMaxWidth().padding(horizontal = Tok.Sp4, vertical = Tok.Sp3)) {
            SeekBar(position, duration, onSeek = { player.seekTo(it); onTouch() }, onScrub = onTouch)
            Row(Modifier.fillMaxWidth()) {
                T(clock(position), Type.Caption, Tok.TextSecondary)
                Spacer(Modifier.weight(1f))
                T(clock(duration), Type.Caption, Tok.TextSecondary)
            }
        }
    }
}
