package dev.protoflix.mobile.music

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.DeviceQueue
import dev.protoflix.core.api.PlayQueueItem
import dev.protoflix.core.api.deviceQueues
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.queue_clear
import dev.protoflix.mobile.res.queue_coming
import dev.protoflix.mobile.res.queue_devices
import dev.protoflix.mobile.res.queue_down
import dev.protoflix.mobile.res.queue_end
import dev.protoflix.mobile.res.queue_end_radio
import dev.protoflix.mobile.res.queue_failed
import dev.protoflix.mobile.res.queue_nothing_there
import dev.protoflix.mobile.res.queue_now
import dev.protoflix.mobile.res.queue_other_device
import dev.protoflix.mobile.res.queue_play_there
import dev.protoflix.mobile.res.queue_remove
import dev.protoflix.mobile.res.queue_resume_here
import dev.protoflix.mobile.res.queue_sent_to
import dev.protoflix.mobile.res.queue_title
import dev.protoflix.mobile.res.queue_up
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import org.jetbrains.compose.resources.stringResource

/**
 * The server's queue on the phone (ADR 0057, lot 3): the song playing, what comes (moved, taken out, emptied), and
 * the account's other devices, whose music resumes here or to which this one goes.
 */
@Composable
fun QueueSheet(close: () -> Unit) {
    val q by ServerMusic.state.collectAsState()
    dev.protoflix.mobile.screens.BottomSheet(close) {
        Column(Modifier.heightIn(max = 560.dp).verticalScroll(rememberScrollState())) {
            T(stringResource(Res.string.queue_title), Type.Heading)
            val queue = q
            if (queue != null) {
                queue.current?.let {
                    Spacer(Modifier.height(Tok.Sp4))
                    T(stringResource(Res.string.queue_now), Type.Caption, Tok.TextDim)
                    Song(it)
                }
                Spacer(Modifier.height(Tok.Sp4))
                if (queue.upcoming.isEmpty()) {
                    T(stringResource(if (queue.settings.autoplay) Res.string.queue_end_radio else Res.string.queue_end), Type.Small, Tok.TextMuted)
                } else {
                    T(stringResource(Res.string.queue_coming), Type.Caption, Tok.TextDim)
                    queue.upcoming.forEachIndexed { i, it ->
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Song(it, Modifier.weight(1f))
                            IconButton(Icons.ChevronUp, stringResource(Res.string.queue_up, it.title), { if (i > 0) ServerMusic.move(it.id, -1) })
                            IconButton(Icons.ChevronDown, stringResource(Res.string.queue_down, it.title), { if (i < queue.upcoming.lastIndex) ServerMusic.move(it.id, 1) })
                            IconButton(Icons.X, stringResource(Res.string.queue_remove, it.title), { ServerMusic.remove(it.id) })
                        }
                    }
                    Spacer(Modifier.height(Tok.Sp3))
                    Button(stringResource(Res.string.queue_clear), { ServerMusic.clear() }, Modifier.fillMaxWidth(), kind = ButtonKind.Secondary)
                }
            }
            Devices(onSent = close)
        }
    }
}

@Composable
private fun Song(it: PlayQueueItem, modifier: Modifier = Modifier) {
    Column(modifier.padding(vertical = Tok.Sp1)) {
        T(it.title, Type.Label, if (it.unavailable != null) Tok.TextDim else Tok.Text, maxLines = 1)
        val under = listOfNotNull(it.artist.takeIf { a -> a.isNotBlank() }, it.reason?.text?.takeIf { r -> r.isNotBlank() }).joinToString(" · ")
        if (under.isNotEmpty()) T(under, Type.Caption, Tok.TextMuted, maxLines = 1)
    }
}

/**
 * « Vos autres appareils »: each other device of the account that has music, with « Reprendre ici » (its music
 * copied here) and, while this one plays the server's queue, « Écouter là-bas ». Nothing when there is none.
 */
@Composable
fun Devices(onSent: () -> Unit = {}, modifier: Modifier = Modifier) {
    val session = LocalSession.current
    val api = session.api ?: return
    val music = LocalPlatform.current.music ?: return
    val playing by ServerMusic.state.collectAsState()
    var others by remember { mutableStateOf<List<DeviceQueue>>(emptyList()) }
    var said by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(api) { others = runCatching { api.deviceQueues() }.getOrDefault(emptyList()).filter { !it.this_device } }
    if (others.isEmpty()) return
    Column(modifier.padding(top = Tok.Sp5), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        T(stringResource(Res.string.queue_devices), Type.Caption, Tok.TextDim)
        val other = stringResource(Res.string.queue_other_device)
        for (d in others) {
            val name = d.device_name.ifBlank { other }
            T(name, Type.Label, maxLines = 1)
            T(d.current?.let { listOf(it.title, it.artist).filter { s -> s.isNotBlank() }.joinToString(" · ") } ?: stringResource(Res.string.queue_nothing_there), Type.Caption, Tok.TextMuted, maxLines = 1)
            Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                if (d.current != null) Button(stringResource(Res.string.queue_resume_here), {
                    ServerMusic.resumeFrom(api, music, d.device_id) { ok -> if (ok) onSent() else said = "" }
                }, Modifier.weight(1f), kind = ButtonKind.Secondary)
                if (playing != null) Button(stringResource(Res.string.queue_play_there), {
                    ServerMusic.sendTo(api, d.device_id) { ok -> said = if (ok) name else ""; if (ok) onSent() }
                }, Modifier.weight(1f), kind = ButtonKind.Secondary)
            }
        }
        said?.let { T(if (it.isEmpty()) stringResource(Res.string.queue_failed) else stringResource(Res.string.queue_sent_to, it), Type.Small, Tok.TextSecondary) }
    }
}
