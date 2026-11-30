package dev.protoflix.tv.ui.remote

import androidx.activity.compose.BackHandler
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
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.focus.focusRequester
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.ErrorReports
import dev.protoflix.core.api.answerErrorReports
import dev.protoflix.core.api.errorReports
import dev.protoflix.core.api.events
import dev.protoflix.core.api.sendErrorReports
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.LocalFocusMemory
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.saver.Saver
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/*
 * The window that asks an admin signed in on the TV, at each important error, whether to send its report to the
 * ProtoFlix team (ADR 0053 § 5). A TV has no clipboard: it asks only when the server can send reports itself; the
 * copy stays for the web and the phone. Never over a film, a channel or the screen saver: it waits until they end.
 */
@Composable
fun ErrorReportHost() {
    val session = LocalSession.current
    val account = session.account
    if (account == null || !account.isAdmin || account.admin_password_required) return
    val api = session.api ?: return
    var state by remember { mutableStateOf<ErrorReports?>(null) }
    var later by remember { mutableStateOf(emptySet<String>()) }
    // A sending that went through: said for a few seconds, once the window has gone.
    var thanked by remember { mutableStateOf(0) }
    var thankedAt by remember { mutableStateOf(0L) }
    ThanksBanner(thankedAt, thanked)

    LaunchedEffect(api) {
        suspend fun read() {
            state = runCatching { api.errorReports() }.getOrNull()
        }
        read()
        var last: String? = null
        var wait = 1_000L
        while (true) {
            var heard = false
            try {
                last = api.events(listOf("error_report"), last) { heard = true; later = emptySet(); read() }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
            }
            if (heard) wait = 1_000L
            delay(wait)
            wait = (wait * 2).coerceAtMost(30_000L)
            if (!heard) read()
        }
    }

    val s = state ?: return
    if (!s.canSend) return
    val watching = when (LocalNav.current.current.screen) {
        is Screen.Player, is Screen.LivePlayer, is Screen.MusicPlayer -> true
        else -> false
    }
    if (watching || Saver.showing) return
    val items = s.toAsk(later)
    if (items.isEmpty()) return
    val ids = items.map { it.id }
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    val putOff = { later = later + ids }

    fun answer(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        scope.launch {
            try {
                block()
            } finally {
                busy = false
            }
        }
    }

    // Over a page whose focus is already placed: the window takes it, keeps it while it stands, and gives it back
    // where it stood when it goes (the page's FocusMemory).
    val memory = LocalFocusMemory.current
    val buttons = remember { List(3) { FocusRequester() } }
    var at by remember { mutableStateOf(0) }
    fun focus(i: Int) {
        at = i.coerceIn(0, buttons.lastIndex)
        runCatching { buttons[at].requestFocus() }
    }
    LaunchedEffect(ids) {
        withFrameNanos { }
        focus(0)
    }
    DisposableEffect(Unit) {
        onDispose { memory.restore() }
    }
    BackHandler(onBack = putOff)
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.6f)), contentAlignment = Alignment.Center) {
        Column(
            Modifier.width(900.dp).clip(Tok.RLg).background(Tok.FloatBg).padding(48.dp)
                // The arrows move between the window's three buttons and never leave it for the page behind.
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
            T(pluralStringResource(R.plurals.report_title, items.size, items.size), Type.H2)
            items.take(3).forEach { T(it.message, Type.Body, Tok.Text) }
            T(stringResource(if (failed) R.string.report_send_failed else R.string.report_text), Type.Body, Tok.TextMuted)
            Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                Button(pluralStringResource(R.plurals.report_send, items.size), Modifier.focusRequester(buttons[0]), kind = ButtonKind.Primary) {
                    answer {
                        runCatching { api.sendErrorReports(ids) }
                            .onSuccess { n ->
                                thanked = n
                                thankedAt = System.currentTimeMillis()
                                state = s.copy(pending = s.pending.filterNot { it.id in ids })
                            }
                            .onFailure { failed = true }
                    }
                }
                Button(stringResource(R.string.report_decline), Modifier.focusRequester(buttons[1])) {
                    answer {
                        runCatching { api.answerErrorReports(ids, "declined") }
                        state = s.copy(pending = s.pending.filterNot { it.id in ids })
                    }
                }
                Button(stringResource(R.string.report_later), Modifier.focusRequester(buttons[2])) { putOff() }
            }
        }
    }
}

/** « Rapport envoyé », at the top right for four seconds, as the remote's banner (RemoteReceiver). */
@Composable
private fun ThanksBanner(at: Long, count: Int) {
    var shown by remember { mutableStateOf(false) }
    LaunchedEffect(at) {
        if (at == 0L) return@LaunchedEffect
        shown = true
        delay(4_000)
        shown = false
    }
    Box(Modifier.fillMaxSize().padding(top = 40.dp, end = 56.dp), contentAlignment = Alignment.TopEnd) {
        AnimatedVisibility(shown, enter = fadeIn(), exit = fadeOut()) {
            Box(Modifier.clip(Tok.RPill).background(Tok.FloatBg.copy(alpha = 0.92f)).padding(horizontal = 28.dp, vertical = 14.dp)) {
                T(pluralStringResource(R.plurals.report_sent, count.coerceAtLeast(1), count.coerceAtLeast(1)), Type.Label, Tok.TextSecondary)
            }
        }
    }
}
