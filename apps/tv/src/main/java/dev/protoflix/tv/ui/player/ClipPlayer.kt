package dev.protoflix.tv.ui.player

import android.view.KeyEvent as NativeKey
import androidx.annotation.OptIn
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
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
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.nativeKeyCode
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import dev.protoflix.tv.R
import dev.protoflix.tv.data.SharedHttp
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.LocalTone
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import kotlinx.coroutines.delay

/**
 * A file of the server's as it is, full screen: a trailer kept with its film, a recording from the box. Back leaves,
 * OK pauses, left and right move back 10 s and on 30 s; the time shows when the remote is used, and while paused.
 * Its end returns to the page.
 */
@OptIn(UnstableApi::class)
@Composable
fun ClipPlayerScreen(args: Screen.Clip) {
    val context = LocalContext.current
    val session = LocalSession.current
    val nav = LocalNav.current
    val view = LocalView.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    var waiting by remember { mutableStateOf(true) }
    var failed by remember { mutableStateOf(false) }
    var playing by remember { mutableStateOf(true) }
    var touched by remember { mutableLongStateOf(System.currentTimeMillis()) }
    var position by remember { mutableLongStateOf(0L) }
    var duration by remember { mutableLongStateOf(0L) }
    // A recording still being made reaches the end of what exists: it is opened again there, until it stops growing.
    var ends by remember { mutableIntStateOf(0) }
    var lastEnd by remember { mutableLongStateOf(-1L) }
    val player = remember {
        MusicPlayback.stop()
        val token = session.token?.takeIf { session.sendable() } // not before the server proved its key (audit V1, 6.6)
        val data = OkHttpDataSource.Factory(SharedHttp).setDefaultRequestProperties(if (token != null) mapOf("Authorization" to "Bearer $token") else emptyMap())
        ExoPlayer.Builder(context).setMediaSourceFactory(DefaultMediaSourceFactory(data)).build().apply {
            setMediaItem(MediaItem.fromUri(session.api!!.absolute(args.url)))
            prepare()
            playWhenReady = true
        }
    }
    DisposableEffect(player) {
        view.keepScreenOn = true
        val listener = object : Player.Listener {
            override fun onPlaybackStateChanged(state: Int) {
                waiting = state == Player.STATE_BUFFERING
                if (state == Player.STATE_ENDED) { if (args.growing) ends++ else nav.back() }
            }

            override fun onIsPlayingChanged(isPlaying: Boolean) {
                playing = player.playWhenReady
            }

            override fun onPlayerError(error: PlaybackException) {
                waiting = false
                failed = true
            }
        }
        val observer = LifecycleEventObserver { _, event -> if (event == Lifecycle.Event.ON_STOP) player.pause() }
        player.addListener(listener)
        lifecycle.addObserver(observer)
        if (lifecycle.away) player.pause()
        onDispose {
            view.keepScreenOn = false
            lifecycle.removeObserver(observer)
            player.removeListener(listener)
            player.release()
        }
    }
    LaunchedEffect(ends) {
        if (ends == 0) return@LaunchedEffect
        val at = player.currentPosition
        if (at <= lastEnd + 1000) { nav.back(); return@LaunchedEffect }
        lastEnd = at
        delay(3000)
        player.setMediaItem(MediaItem.fromUri(session.api!!.absolute(args.url)), at)
        player.prepare()
        player.play()
    }
    // The clock under the bar, read twice a second while it shows.
    LaunchedEffect(player) {
        while (true) {
            position = player.currentPosition.coerceAtLeast(0)
            duration = player.duration.takeIf { it != C.TIME_UNSET && it > 0 } ?: 0
            delay(500)
        }
    }
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(touched) {
        now = System.currentTimeMillis()
        delay(4000)
        now = System.currentTimeMillis()
    }
    val barShown = !playing || now - touched < 4000

    fun jump(deltaMs: Long) {
        val end = duration.takeIf { it > 0 } ?: Long.MAX_VALUE
        player.seekTo((player.currentPosition + deltaMs).coerceIn(0, end))
        touched = System.currentTimeMillis()
    }

    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black)
            .focusRequester(focus)
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                when (e.key.nativeKeyCode) {
                    NativeKey.KEYCODE_DPAD_CENTER, NativeKey.KEYCODE_ENTER, NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> {
                        player.playWhenReady = !player.playWhenReady
                        playing = player.playWhenReady
                        touched = System.currentTimeMillis()
                        true
                    }
                    NativeKey.KEYCODE_DPAD_LEFT, NativeKey.KEYCODE_MEDIA_REWIND -> { jump(-10_000); true }
                    NativeKey.KEYCODE_DPAD_RIGHT, NativeKey.KEYCODE_MEDIA_FAST_FORWARD -> { jump(30_000); true }
                    NativeKey.KEYCODE_DPAD_UP, NativeKey.KEYCODE_DPAD_DOWN -> { touched = System.currentTimeMillis(); true }
                    else -> false
                }
            }
            .focusable(),
        contentAlignment = Alignment.Center,
    ) {
        VideoSurface(player)
        if (failed) T(stringResource(R.string.trailer_failed), Type.Title, Tok.Text)
        else if (waiting) Preparing(Tok.Text, null)
        if (barShown && !failed) ClipBar(args.title, position, duration, Modifier.align(Alignment.BottomCenter))
    }
}

@Composable
private fun ClipBar(title: String?, position: Long, duration: Long, modifier: Modifier) {
    val tone = LocalTone.current
    Column(
        modifier
            .fillMaxWidth()
            .background(Brush.verticalGradient(0f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.85f)))
            .padding(start = Tok.SafeX, end = Tok.SafeX, top = 96.dp, bottom = 44.dp),
        verticalArrangement = Arrangement.spacedBy(12.dp),
    ) {
        title?.takeIf { it.isNotBlank() }?.let { T(it, Type.H2, maxLines = 1) }
        Box(Modifier.fillMaxWidth().height(6.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.18f))) {
            val done = if (duration > 0) (position.toFloat() / duration).coerceIn(0f, 1f) else 0f
            Box(
                Modifier
                    .fillMaxSize()
                    .graphicsLayer {
                        scaleX = done
                        transformOrigin = TransformOrigin(0f, 0.5f)
                    }
                    .background(tone.mark),
            )
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceBetween) {
            T(clock(position) + if (duration > 0) " / " + clock(duration) else "", Type.Numbers, Tok.TextSecondary, maxLines = 1)
            T(stringResource(R.string.clip_hint), Type.Small, Tok.TextMuted, maxLines = 1)
        }
    }
}

/** 1:05:09, or 5:09 under an hour. */
internal fun clock(ms: Long): String {
    val s = ms / 1000
    val h = s / 3600
    val m = (s % 3600) / 60
    val sec = s % 60
    return if (h > 0) "%d:%02d:%02d".format(h, m, sec) else "%d:%02d".format(m, sec)
}
