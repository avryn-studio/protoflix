package dev.protoflix.tv.ui.screens

import dev.protoflix.core.api.ytLyrics
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.focusProperties
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.PlayQueue
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.Menu
import dev.protoflix.tv.ui.design.MenuItem
import dev.protoflix.tv.ui.design.SolidIcons
import dev.protoflix.tv.ui.design.fadeEdges
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.player.clock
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
    val context = LocalContext.current
    val first = remember { FocusRequester() }
    // The focus is the panel's until it closes; a song moved or removed gives it back to the list.
    var holds by remember { mutableStateOf(false) }
    LaunchedEffect(holds, Menu.open) {
        if (holds || Menu.open) return@LaunchedEffect
        delay(50)
        runCatching { first.requestFocus() }
    }
    Panel(Modifier.onFocusChanged { holds = it.hasFocus }.focusProperties { onExit = { cancelFocusChange() } }.focusGroup()) {
        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            T(stringResource(R.string.queue_title), Type.H2, maxLines = 1)
            T(stringResource(R.string.music_hint_coming), Type.Small, Tok.TextMuted, maxLines = 1)
        }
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
            items(q.upcoming, key = { "u:" + it.id }) { it ->
                val gone = it.unavailable != null
                Row(
                    Modifier.fillMaxWidth()
                        .tvPress("qp:${it.id}", radius = 12.dp, grow = 1.01f, enabled = !gone, onHold = { queueSongMenu(context, q, it) }) { MusicPlayback.serverJump(it.id); close() }
                        .clip(Tok.RMd).background(Color.White.copy(alpha = 0.06f)).padding(12.dp),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(18.dp),
                ) {
                    Box(Modifier.size(64.dp).clip(Tok.RSm).background(Tok.Surface3)) { Artwork(it.cover_url, it.album_id ?: it.id, ArtWidth.Large, Modifier.fillMaxSize()) }
                    Column(Modifier.weight(1f)) {
                        T(it.title, Type.Label, if (gone) Tok.TextDim else Tok.Text, maxLines = 1)
                        T(it.artist, Type.Small, Tok.TextMuted, maxLines = 1)
                    }
                    T(clock(it.duration_ms), Type.Numbers, Tok.TextMuted, maxLines = 1)
                }
            }
            if (q.upcoming.isNotEmpty()) {
                item(key = "clear") { Button(stringResource(R.string.queue_clear), icon = Icons.Trash2, kind = ButtonKind.Glass, key = "qp:clear") { MusicPlayback.serverClear() } }
            }
            item(key = "devices") { MusicDevices(api, here = true, modifier = Modifier.padding(top = 20.dp)) { close() } }
        }
    }
}

/** OK held on a song to come: play it, put it next, move it, take it out. */
internal fun queueSongMenu(context: android.content.Context, q: PlayQueue, it: PlayQueueItem) {
    val at = q.upcoming.indexOfFirst { u -> u.id == it.id }
    Menu.show(it.title, it.artist, it.cover_url to (it.album_id ?: it.id), listOfNotNull(
        MenuItem(context.getString(R.string.action_play), SolidIcons.Play) { MusicPlayback.serverJump(it.id) },
        MenuItem(context.getString(R.string.music_play_next), Icons.SkipForward) { MusicPlayback.serverMove(it.id, -at) }.takeIf { at > 0 },
        MenuItem(context.getString(R.string.queue_up), Icons.ChevronUp) { MusicPlayback.serverMove(it.id, -1) }.takeIf { at > 1 },
        MenuItem(context.getString(R.string.queue_down), Icons.ChevronDown) { MusicPlayback.serverMove(it.id, 1) }.takeIf { at in 0 until q.upcoming.lastIndex },
        MenuItem(context.getString(R.string.queue_remove), Icons.Trash2) { MusicPlayback.serverRemove(it.id) },
    ))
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
 * A song's lyrics (ADR 0057, lot 6), in place of its title: synced ones follow the song, the line sung lit; the others
 * scroll under the arrows, which leave them at their ends.
 */
@Composable
internal fun LyricsView(api: Api, trackId: String, modifier: Modifier) {
    var lyrics by remember(trackId) { mutableStateOf<Lyrics?>(null) }
    var loaded by remember(trackId) { mutableStateOf(false) }
    LaunchedEffect(trackId) {
        lyrics = runCatching {
            if (trackId.startsWith(MusicPlayback.PASSING)) api.ytLyrics(trackId.removePrefix(MusicPlayback.PASSING)) else api.lyrics(trackId)
        }.getOrNull()
        loaded = true
    }
    val list = remember(trackId) { LazyListState() }
    val scope = rememberCoroutineScope()
    val l = lyrics
    val at = l?.lineAt(MusicPlayback.controller?.position ?: 0) ?: -1
    // The provider's line, when shown, comes first in the list.
    val cited = l != null && l.source.isNotBlank() && l.source != "lrc" && l.source != "txt"
    LaunchedEffect(at) { if (at >= 0) list.animateScrollToItem((at - 2 + if (cited) 1 else 0).coerceAtLeast(0)) }
    var focused by remember { mutableStateOf(false) }
    when {
        !loaded -> T("…", Type.Body, Tok.TextMuted)
        l == null || l.lines.isEmpty() -> T(stringResource(R.string.lyrics_none), Type.Body, Tok.TextMuted)
        else -> LazyColumn(
            modifier.fadeEdges(top = 40.dp, bottom = 60.dp, showTop = { list.canScrollBackward }).then(
                // Nothing to press in lyrics that follow the song by themselves.
                if (l.synced) Modifier else Modifier.onFocusChanged { focused = it.isFocused }.onPreviewKeyEvent { e ->
                    val up = e.nativeKeyEvent.keyCode == NativeKey.KEYCODE_DPAD_UP
                    val down = e.nativeKeyEvent.keyCode == NativeKey.KEYCODE_DPAD_DOWN
                    if (!(up && list.canScrollBackward) && !(down && list.canScrollForward)) return@onPreviewKeyEvent false
                    if (e.type == KeyEventType.KeyDown) scope.launch { list.animateScrollBy(if (up) -180f else 180f) }
                    true
                }.focusable(),
            ),
            state = list, userScrollEnabled = false,
        ) {
            // The provider YouTube Music names is cited above them.
            if (cited) item(key = "source") { T(stringResource(R.string.lyrics_source, l.source), Type.Small, Tok.TextMuted, Modifier.padding(bottom = 12.dp)) }
            itemsIndexed(l.lines) { i, line ->
                val colour = when {
                    i == at -> Tok.Text
                    !l.synced -> if (focused) Tok.Text else Tok.TextSecondary
                    i < at -> Tok.TextDim
                    else -> Tok.TextMuted
                }
                T(line.text.ifEmpty { " " }, if (l.synced && i == at) Type.H2.copy(fontSize = 36.sp, lineHeight = 44.sp) else Type.H2.copy(fontWeight = FontWeight.Normal), colour, Modifier.padding(vertical = 7.dp))
            }
        }
    }
}
