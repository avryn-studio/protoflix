package dev.protoflix.tv.ui.screens

import dev.protoflix.core.api.ytLyrics
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.animateScrollBy
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.DeviceQueue
import dev.protoflix.core.api.Lyrics
import dev.protoflix.core.api.PlayQueueItem
import dev.protoflix.core.api.deviceQueues
import dev.protoflix.core.api.lyrics
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.player.MusicPlayback
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import android.view.KeyEvent as NativeKey

/** The panel over the right of the music player: the queue or the lyrics. */
@Composable
private fun Panel(modifier: Modifier = Modifier, content: @Composable androidx.compose.foundation.layout.ColumnScope.() -> Unit) {
    Column(
        modifier.fillMaxHeight().width(900.dp).background(Tok.FloatBg.copy(alpha = 0.97f))
            .padding(horizontal = 48.dp, vertical = Tok.SafeY),
        verticalArrangement = Arrangement.spacedBy(20.dp),
    ) { content() }
}

private fun PlayQueueItem.line(): String = listOf(title, artist).filter { it.isNotBlank() }.joinToString(" · ")

/**
 * The server's queue (ADR 0057, lot 3): the song playing, those to come with « Monter », « Descendre » and « Retirer »,
 * « Vider la suite », and the account's other devices. Each change shows at once; the server's answer prevails.
 */
@Composable
internal fun QueuePanel(api: Api, close: () -> Unit) {
    val q = MusicPlayback.server
    if (q == null) {
        LaunchedEffect(Unit) { close() }
        return
    }
    val first = remember { FocusRequester() }
    LaunchedEffect(Unit) {
        delay(50)
        runCatching { first.requestFocus() }
    }
    Panel {
        T(stringResource(R.string.queue_title), Type.H2, maxLines = 1)
        LazyColumn(
            Modifier.weight(1f).fillMaxWidth().focusRequester(first).focusGroup(),
            verticalArrangement = Arrangement.spacedBy(12.dp),
            contentPadding = PaddingValues(vertical = Tok.RingRoom),
        ) {
            q.current?.let { now ->
                item(key = "now") {
                    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                        T(stringResource(R.string.queue_now).uppercase(), Type.Small, Tok.TextMuted, maxLines = 1)
                        T(now.line(), Type.Label, maxLines = 1)
                    }
                }
            }
            item(key = "coming") { T(stringResource(R.string.queue_coming).uppercase(), Type.Small, Tok.TextMuted, Modifier.padding(top = 12.dp), maxLines = 1) }
            if (q.upcoming.isEmpty()) {
                item(key = "end") {
                    T(stringResource(if (q.settings.autoplay) R.string.queue_end_radio else R.string.queue_end), Type.Body, Tok.TextSecondary)
                }
            }
            itemsIndexed(q.upcoming, key = { _, it -> "u:" + it.id }) { i, it ->
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Column(Modifier.weight(1f)) {
                        T(it.title, Type.Label, maxLines = 1)
                        T(it.artist, Type.Small, Tok.TextMuted, maxLines = 1)
                    }
                    if (i > 0) Button(stringResource(R.string.queue_up), icon = Icons.ChevronUp, kind = ButtonKind.Glass, key = "qp:up:${it.id}") { MusicPlayback.serverMove(it.id, -1) }
                    if (i < q.upcoming.lastIndex) Button(stringResource(R.string.queue_down), icon = Icons.ChevronDown, kind = ButtonKind.Glass, key = "qp:down:${it.id}") { MusicPlayback.serverMove(it.id, 1) }
                    Button(stringResource(R.string.queue_remove), icon = Icons.X, kind = ButtonKind.Glass, key = "qp:rm:${it.id}") { MusicPlayback.serverRemove(it.id) }
                }
            }
            if (q.upcoming.isNotEmpty()) {
                item(key = "clear") { Button(stringResource(R.string.queue_clear), icon = Icons.Trash2, kind = ButtonKind.Glass, key = "qp:clear") { MusicPlayback.serverClear() } }
            }
            item(key = "devices") { MusicDevices(api, here = true, modifier = Modifier.padding(top = 20.dp)) { close() } }
        }
    }
}

/**
 * « Vos autres appareils » (ADR 0057, lot 3): what each plays, « Reprendre ici » to play it on this TV from where it
 * is, and, while this TV plays, « Écouter là-bas » to send it there. Nothing shown when no other device has a queue,
 * or the server keeps none.
 */
@Composable
internal fun MusicDevices(api: Api, here: Boolean, modifier: Modifier = Modifier, done: () -> Unit) {
    val context = LocalContext.current
    var list by remember { mutableStateOf<List<DeviceQueue>>(emptyList()) }
    var said by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(Unit) { list = runCatching { api.deviceQueues() }.getOrDefault(emptyList()).filter { !it.this_device } }
    if (list.isEmpty()) return
    val failed = stringResource(R.string.queue_failed)
    Column(modifier.focusGroup(), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        T(stringResource(R.string.queue_devices), Type.Title, maxLines = 1)
        list.forEach { d ->
            val name = d.device_name.ifBlank { stringResource(R.string.queue_other_device) }
            Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Column(Modifier.weight(1f)) {
                    T(name, Type.Label, maxLines = 1)
                    T(d.current?.line() ?: stringResource(R.string.queue_nothing_there), Type.Small, Tok.TextMuted, maxLines = 1)
                }
                if (d.current != null) Button(stringResource(R.string.queue_resume_here), icon = Icons.Download, kind = ButtonKind.Glass, key = "qd:here:${d.device_id}") {
                    MusicPlayback.resumeFrom(context, api, d.device_id) { ok -> if (ok) done() else said = failed }
                }
                if (here) Button(stringResource(R.string.queue_play_there), icon = Icons.Tv, kind = ButtonKind.Glass, key = "qd:there:${d.device_id}") {
                    MusicPlayback.sendTo(api, d.device_id) { ok -> if (ok) done() else said = failed }
                }
            }
        }
        said?.let { T(it, Type.Small, Tok.Warning) }
    }
}

/**
 * A song's lyrics (ADR 0057, lot 6): synced ones follow the song, the line sung lit and kept near the top third; the
 * arrows scroll through them.
 */
@Composable
internal fun LyricsPanel(api: Api, trackId: String) {
    var lyrics by remember(trackId) { mutableStateOf<Lyrics?>(null) }
    var loaded by remember(trackId) { mutableStateOf(false) }
    LaunchedEffect(trackId) {
        lyrics = runCatching {
            if (trackId.startsWith(MusicPlayback.PASSING)) api.ytLyrics(trackId.removePrefix(MusicPlayback.PASSING)) else api.lyrics(trackId)
        }.getOrNull()
        loaded = true
    }
    val list = rememberLazyListState()
    val focus = remember { FocusRequester() }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) {
        delay(50)
        runCatching { focus.requestFocus() }
    }
    val l = lyrics
    val at = l?.lineAt(MusicPlayback.controller?.position ?: 0) ?: -1
    LaunchedEffect(at) { if (at >= 0) list.animateScrollToItem((at - 3).coerceAtLeast(0)) }
    Panel(
        Modifier.focusRequester(focus).focusable().onPreviewKeyEvent { e ->
            if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
            when (e.nativeKeyEvent.keyCode) {
                NativeKey.KEYCODE_DPAD_UP -> { scope.launch { list.animateScrollBy(-240f) }; true }
                NativeKey.KEYCODE_DPAD_DOWN -> { scope.launch { list.animateScrollBy(240f) }; true }
                else -> false
            }
        },
    ) {
        T(stringResource(R.string.lyrics_title), Type.H2, maxLines = 1)
        when {
            !loaded -> T("…", Type.Body, Tok.TextMuted)
            l == null || l.lines.isEmpty() -> T(stringResource(R.string.lyrics_none), Type.Body, Tok.TextMuted)
            else -> LazyColumn(Modifier.weight(1f).fillMaxWidth(), state = list) {
                // The provider YouTube Music names is cited above them.
                if (l.source.isNotBlank() && l.source != "lrc" && l.source != "txt") item(key = "source") {
                    T(stringResource(R.string.lyrics_source, l.source), Type.Small, Tok.TextMuted, Modifier.padding(bottom = 12.dp))
                }
                itemsIndexed(l.lines) { i, line ->
                    val colour = when {
                        !l.synced || i == at -> Tok.Text
                        i < at -> Tok.TextDim
                        else -> Tok.TextMuted
                    }
                    T(line.text.ifEmpty { " " }, if (l.synced && i == at) Type.H2 else Type.Body, colour, Modifier.padding(vertical = 6.dp))
                }
            }
        }
    }
}
