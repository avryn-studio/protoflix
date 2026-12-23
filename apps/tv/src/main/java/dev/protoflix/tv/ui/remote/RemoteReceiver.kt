package dev.protoflix.tv.ui.remote

import android.app.Activity
import android.view.KeyEvent
import androidx.activity.compose.LocalActivity
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import dev.protoflix.core.remote.DeliveredCommand
import dev.protoflix.core.remote.RemoteState
import dev.protoflix.tv.R
import dev.protoflix.tv.remote.PhoneTyping
import dev.protoflix.tv.remote.RemoteHub
import dev.protoflix.tv.remote.RemoteService
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Nav
import dev.protoflix.tv.ui.RootFocus
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.player.MusicPlayback
import dev.protoflix.tv.ui.saver.Saver
import kotlinx.coroutines.delay

/**
 * The phone's commands, run by the app in front (ADR 0044); the request of another account to drive the TV; the
 * discreet banner saying who drives it. Drawn over every page.
 */
@Composable
fun RemoteReceiver() {
    val context = LocalContext.current
    val nav = LocalNav.current
    val session = LocalSession.current
    val activity = LocalActivity.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle

    // Reachable while the TV is on: the service listens even when the app closes.
    LaunchedEffect(session.token) { if (session.token != null) RemoteService.start(context) }

    // What the TV shows, when no player is in front.
    LaunchedEffect(Unit) {
        snapshotFlow { nav.current.screen }.collect { s ->
            RemoteHub.screen = RemoteState(screen = when (s) {
                Screen.Home -> "home"
                is Screen.Title -> "title"
                else -> "other"
            }, item_id = (s as? Screen.Title)?.id)
            RemoteHub.changed()
        }
    }

    LaunchedEffect(Unit) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            RemoteHub.front++
            RemoteHub.changed()
            try {
                RemoteHub.pendingLaunch?.let { RemoteHub.pendingLaunch = null; run(it, nav, activity) }
                RemoteHub.commands.collect { run(it, nav, activity) }
            } finally {
                RemoteHub.front--
                RemoteHub.changed()
            }
        }
    }

    RemoteMusicWatch()
    RemoteRequestDialog()
    RemoteBanner()
}

private fun run(c: DeliveredCommand, nav: Nav, activity: Activity?) {
    // A command wakes the screen saver, as a key would.
    Saver.showing = false
    Saver.touched()
    when (c.type) {
        "play" -> {
            val id = c.item_id ?: return
            nav.reset()
            nav.push(Screen.Player(id, c.parent_id, atMs = c.position_ms, pass = c.pass))
        }
        "play_channel" -> {
            val id = c.channel_id ?: return
            nav.reset()
            nav.push(Screen.LivePlayer(id, ""))
        }
        "play_music" -> {
            val id = c.item_ids?.firstOrNull() ?: return
            nav.reset()
            nav.push(Screen.MusicPlayer(id, c.index ?: 0, playlist = id.startsWith("pll_")))
        }
        "key" -> key(c.key ?: return, nav, activity)
        "text" -> {
            val text = c.text ?: return
            // Into the field that is open; without one, only once confirmed, a search.
            if (PhoneTyping.type(text, c.submit == true) || c.submit != true || text.isBlank()) return
            if (nav.current.screen.let { it is Screen.Player || it is Screen.LivePlayer || it is Screen.Clip }) nav.reset()
            nav.tab(Screen.Search)
            nav.current.memo["query"] = text
            nav.current.memo["confirmed"] = true
        }
        else -> {
            if (RemoteHub.player?.handle(c) == true) return
            if (RemoteHub.music(c)) return
            // Nothing playing: "stop" closes what is open, the rest has nothing to act on.
            if (c.type == "stop" && nav.current.screen.let { it is Screen.LivePlayer || it is Screen.Clip }) nav.back()
        }
    }
}

/** The arrows, OK and back act on ProtoFlix's own pages, as the TV's remote would. "Home" is ProtoFlix's home. */
private fun key(k: String, nav: Nav, activity: Activity?) {
    if (k == "home") {
        nav.reset()
        return
    }
    val code = when (k) {
        "up" -> KeyEvent.KEYCODE_DPAD_UP
        "down" -> KeyEvent.KEYCODE_DPAD_DOWN
        "left" -> KeyEvent.KEYCODE_DPAD_LEFT
        "right" -> KeyEvent.KEYCODE_DPAD_RIGHT
        "ok" -> KeyEvent.KEYCODE_DPAD_CENTER
        "back" -> KeyEvent.KEYCODE_BACK
        "menu" -> KeyEvent.KEYCODE_MENU
        else -> return
    }
    val a = activity ?: return
    a.dispatchKeyEvent(KeyEvent(KeyEvent.ACTION_DOWN, code))
    a.dispatchKeyEvent(KeyEvent(KeyEvent.ACTION_UP, code))
}

@Composable
private fun RemoteRequestDialog() {
    val context = LocalContext.current
    // Unanswered, the request ends with the server's wait: the hub takes it away.
    val r = RemoteHub.request ?: return
    // Over a page whose focus is already placed: the window takes it, keeps it while it stands, and gives it back to
    // the page when it goes. The window sits outside the page's FocusMemory, so a `default` key would only work for
    // the first request of the app's life.
    val buttons = remember { List(2) { FocusRequester() } }
    var at by remember { mutableStateOf(0) }
    fun focus(i: Int) {
        at = i.coerceIn(0, buttons.lastIndex)
        runCatching { buttons[at].requestFocus() }
    }
    // The focus starts on Refuse: an OK pressed out of habit gives nobody the TV (audit V1, zone 6).
    LaunchedEffect(r.id) {
        withFrameNanos { }
        focus(1)
    }
    DisposableEffect(Unit) {
        onDispose { RootFocus.restore() }
    }
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.6f)), contentAlignment = Alignment.Center) {
        Column(
            Modifier.width(860.dp).clip(Tok.RLg).background(Tok.FloatBg).padding(48.dp)
                // The arrows move between the window's two buttons and never leave it for the page behind.
                .onPreviewKeyEvent { e ->
                    if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    when (e.key) {
                        Key.DirectionLeft -> { focus(at - 1); true }
                        Key.DirectionRight -> { focus(at + 1); true }
                        Key.DirectionUp, Key.DirectionDown -> true
                        else -> false
                    }
                },
            verticalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            T(stringResource(R.string.remote_request_title, r.from.account_name.ifBlank { "?" }), Type.H2)
            T(stringResource(R.string.remote_request_detail, r.from.device_name.ifBlank { "?" }), Type.Body, Tok.TextMuted)
            Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                Button(stringResource(R.string.remote_accept), Modifier.focusRequester(buttons[0]), kind = ButtonKind.Primary) {
                    RemoteHub.answer(context, true)
                }
                Button(stringResource(R.string.remote_refuse), Modifier.focusRequester(buttons[1])) {
                    RemoteHub.answer(context, false)
                }
            }
        }
    }
}

@Composable
private fun RemoteBanner() {
    val from = RemoteHub.banner
    val at = RemoteHub.bannerAt
    var shown by remember { mutableStateOf(false) }
    LaunchedEffect(at) {
        if (at == 0L) return@LaunchedEffect
        shown = true
        delay(4_000)
        shown = false
    }
    Box(Modifier.fillMaxSize().padding(top = 40.dp, end = 56.dp), contentAlignment = Alignment.TopEnd) {
        AnimatedVisibility(shown && from != null, enter = fadeIn(), exit = fadeOut()) {
            Box(Modifier.clip(Tok.RPill).background(Tok.FloatBg.copy(alpha = 0.92f)).padding(horizontal = 28.dp, vertical = 14.dp)) {
                T(if (RemoteHub.bannerLent) stringResource(R.string.remote_played_as, from?.account_name ?: "") else stringResource(R.string.remote_driven_by, from?.label ?: ""), Type.Label, Tok.TextSecondary)
            }
        }
    }
}

/** Keeps the music player known to the hub while nothing else plays (for "next" from the phone, its state). */
@Composable
fun RemoteMusicWatch() {
    LaunchedEffect(Unit) {
        snapshotFlow { MusicPlayback.controller?.let { Triple(it.playing, it.index, it.failed) } }.collect { RemoteHub.changed() }
    }
}
