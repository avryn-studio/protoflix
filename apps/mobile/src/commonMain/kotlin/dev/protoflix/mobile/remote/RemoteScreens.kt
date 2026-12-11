package dev.protoflix.mobile.remote

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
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
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.core.remote.RemoteCommand
import dev.protoflix.core.remote.RemoteTarget
import dev.protoflix.core.remote.RemoteTrack
import dev.protoflix.mobile.res.cast_this_phone
import dev.protoflix.mobile.res.cast_this_phone_line
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.cast_ask
import dev.protoflix.mobile.res.cast_asleep
import dev.protoflix.mobile.res.cast_closed
import dev.protoflix.mobile.res.cast_failed
import dev.protoflix.mobile.res.cast_refused_later
import dev.protoflix.mobile.res.cast_none
import dev.protoflix.mobile.res.cast_refused
import dev.protoflix.mobile.res.cast_title
import dev.protoflix.mobile.res.cast_to
import dev.protoflix.mobile.res.cast_unreachable
import dev.protoflix.mobile.res.cast_waiting
import dev.protoflix.mobile.res.player_pause
import dev.protoflix.mobile.res.player_play
import dev.protoflix.mobile.res.remote_audio
import dev.protoflix.mobile.res.remote_back10
import dev.protoflix.mobile.res.remote_down
import dev.protoflix.mobile.res.remote_fwd30
import dev.protoflix.mobile.res.remote_home
import dev.protoflix.mobile.res.remote_idle
import dev.protoflix.mobile.res.remote_keys
import dev.protoflix.mobile.res.remote_left
import dev.protoflix.mobile.res.remote_mute
import dev.protoflix.mobile.res.remote_next
import dev.protoflix.mobile.res.remote_ok
import dev.protoflix.mobile.res.remote_on
import dev.protoflix.mobile.res.remote_previous
import dev.protoflix.mobile.res.remote_right
import dev.protoflix.mobile.res.remote_stop
import dev.protoflix.mobile.res.remote_subtitles
import dev.protoflix.mobile.res.remote_title
import dev.protoflix.mobile.res.remote_up
import dev.protoflix.mobile.res.remote_vol_down
import dev.protoflix.mobile.res.remote_vol_up
import dev.protoflix.mobile.res.remote_volume
import dev.protoflix.mobile.screens.SeekBar
import dev.protoflix.mobile.screens.clock
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.stringResource

/* Sending to a TV and driving it, on the phone (ADR 0044). */

/** "Play on TV": opens the picker with [command]. Shown only when a TV is reachable. */
@Composable
fun CastButton(command: () -> RemoteCommand, modifier: Modifier = Modifier, resumeMs: Long? = null) {
    if (!Cast.any) return
    Button(stringResource(Res.string.cast_to), { Cast.pick(command(), resumeMs) }, modifier, kind = ButtonKind.Secondary, icon = RemoteIcons.Cast)
}

/** The same, as an icon over a player; [fromCast]: that player plays on a Cast receiver, the phone may take it back. */
@Composable
fun CastIcon(fromCast: Boolean = false, command: () -> RemoteCommand) {
    if (!Cast.any && !fromCast) return
    IconButton(RemoteIcons.Cast, stringResource(Res.string.cast_to), { Cast.pick(command(), fromCast = fromCast) })
}

/** The TVs to choose from, over the page; also says what went wrong, once. */
@Composable
fun CastHost() {
    val api = LocalSession.current.api
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    Cast.problem?.let { p ->
        LaunchedEffect(p) { delay(5_000); Cast.problem = null }
        Box(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing).padding(Tok.Gutter), contentAlignment = Alignment.TopCenter) {
            Box(Modifier.clip(Tok.RPill).background(Tok.FloatBg).clickable { Cast.problem = null }.padding(horizontal = Tok.Sp4, vertical = Tok.Sp3)) {
                T(stringResource(when (p) {
                    Cast.Problem.Refused -> Res.string.cast_refused
                    Cast.Problem.RefusedLately -> Res.string.cast_refused_later
                    Cast.Problem.Closed -> Res.string.cast_closed
                    Cast.Problem.Failed -> Res.string.cast_failed
                    Cast.Problem.Unreachable -> Res.string.cast_unreachable
                    Cast.Problem.Asleep -> Res.string.cast_asleep
                }), Type.Label)
            }
        }
    }
    if (!Cast.picking || api == null) return
    val close = { Cast.picking = false; Cast.toSend = null; Cast.fromCast = false }
    val fromCast = Cast.fromCast
    // A film goes to a Cast receiver as a player of this phone's, at [route]'s place: over the page, or instead of the
    // player that plays on another receiver.
    val film = Cast.toSend?.takeIf { it.type == "play" && it.item_id != null }
    val toPlayer = { route: Route.Player -> if (fromCast) nav.replace(route) else nav.open(route) }
    SystemBack(enabled = true, onBack = close)
    LaunchedEffect(Unit) { Cast.refresh(api) }
    Box(
        Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.55f)).clickable(remember { MutableInteractionSource() }, null, onClick = close),
        contentAlignment = Alignment.BottomCenter,
    ) {
        Column(
            Modifier.fillMaxWidth().clip(Tok.RXl).background(Tok.BgElevated).clickable(remember { MutableInteractionSource() }, null) {}
                .windowInsetsPadding(WindowInsets.navigationBars).padding(Tok.Gutter),
            verticalArrangement = Arrangement.spacedBy(Tok.Sp2),
        ) {
            T(stringResource(Res.string.cast_title), Type.Heading, modifier = Modifier.padding(bottom = Tok.Sp2))
            if (!Cast.any) T(stringResource(Res.string.cast_none), Type.Body, Tok.TextSecondary)
            if (fromCast && film != null) {
                DeviceRow(Icons.Smartphone, stringResource(Res.string.cast_this_phone), stringResource(Res.string.cast_this_phone_line)) {
                    close()
                    toPlayer(Route.Player(film.item_id!!, film.parent_id, fromStart = false, atMs = film.position_ms))
                }
            }
            if (film != null) Cast.receivers.forEach { r ->
                DeviceRow(Icons.Tv, r.name, r.model.takeIf { it.isNotBlank() && it != r.name } ?: "Google Cast") {
                    close()
                    toPlayer(Route.Player(film.item_id!!, film.parent_id, fromStart = false, cast = r, atMs = film.position_ms))
                }
            }
            Cast.targets.forEach { t ->
                TargetRow(t) {
                    // From a film on a Cast receiver: that player closes first, as the phone's own does.
                    if (fromCast) nav.back()
                    // Another account's TV knows nothing of this one's resume point: it goes with the command.
                    val cmd = Cast.toSend?.let { c ->
                        if (!t.same_account && c.type == "play" && c.position_ms == null) c.copy(position_ms = Cast.resumeHint) else c
                    }
                    close()
                    scope.launch {
                        if (cmd != null) Cast.send(api, t.device_id, cmd) else Cast.active = t.device_id
                        if (t.allowed || cmd == null) nav.open(Route.Remote(t.device_id))
                    }
                }
            }
        }
    }
}

@Composable
private fun DeviceRow(icon: ImageVector, name: String, line: String, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clip(Tok.RMd).background(Tok.Surface2).clickable(role = Role.Button, onClick = onClick).padding(Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, size = 24.dp)
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(name, Type.Label, maxLines = 1)
            T(line, Type.Caption, Tok.TextMuted, maxLines = 1)
        }
    }
}

@Composable
private fun TargetRow(t: RemoteTarget, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clip(Tok.RMd).background(Tok.Surface2).clickable(role = Role.Button, onClick = onClick).padding(Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Tv, size = 24.dp, tint = if (t.allowed) Tok.Text else Tok.TextMuted)
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(t.name.ifBlank { "TV" }, Type.Label, maxLines = 1)
            val line = when {
                !t.allowed -> stringResource(Res.string.cast_ask) + " · " + t.account_name
                t.state?.title != null -> listOfNotNull(t.state?.title, t.state?.subtitle).joinToString(" · ")
                else -> t.account_name
            }
            T(line, Type.Caption, Tok.TextMuted, maxLines = 1)
        }
    }
}

/**
 * A bar over the tabs while a TV plays something, the one this phone drives or one it may drive that plays on its
 * own: touched, the remote.
 */
@Composable
fun RemoteBar() {
    val api = LocalSession.current.api ?: return
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val waiting = Cast.waiting
    if (waiting != null) {
        Row(Modifier.fillMaxWidth().background(Tok.Surface2).padding(horizontal = Tok.Sp3, vertical = Tok.Sp3), verticalAlignment = Alignment.CenterVertically) {
            Icon(RemoteIcons.Cast, size = 22.dp, tint = Tok.TextSecondary)
            Spacer(Modifier.width(Tok.Sp3))
            T(stringResource(Res.string.cast_waiting, Cast.target(waiting)?.name ?: "TV"), Type.Caption, Tok.TextSecondary, Modifier.weight(1f))
        }
        return
    }
    val t = Cast.watched() ?: return
    val s = t.state ?: return
    // On the remote itself, the bar would say the same thing twice.
    if (!s.playingSomething || (nav.top as? Route.Remote)?.deviceId == t.device_id) return
    Row(
        Modifier.fillMaxWidth().background(Tok.Surface2).clickable(role = Role.Button) { nav.open(Route.Remote(t.device_id)) }
            .padding(horizontal = Tok.Sp3, vertical = Tok.Sp2),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(RemoteIcons.Cast, size = 22.dp, tint = Tok.Accent)
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(s.title.orEmpty(), Type.Label, maxLines = 1)
            T(stringResource(Res.string.remote_on, t.name), Type.Caption, Tok.TextMuted, maxLines = 1)
        }
        IconButton(if (s.playing) Icons.Pause else Icons.Play, stringResource(if (s.playing) Res.string.player_pause else Res.string.player_play),
            { scope.launch { Cast.send(api, t.device_id, RemoteCommand.toggle) } })
    }
}

/** The remote: what plays on the TV, its controls, its tracks and volume, and the arrows as a fallback. */
@Composable
fun RemoteScreen(deviceId: String) {
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val t = Cast.target(deviceId)
    // Read afresh: a TV found playing on its own was last heard whenever it last changed, and its position runs from now.
    LaunchedEffect(deviceId) { Cast.active = deviceId; Cast.refresh(api) }
    val send: (RemoteCommand) -> Unit = { c -> scope.launch { Cast.send(api, deviceId, c) } }

    // The position moves between two states, as the TV plays.
    var tick by remember { mutableLongStateOf(Cast.now()) }
    LaunchedEffect(Unit) { while (true) { delay(500); tick = Cast.now() } }
    var seekHold by remember { mutableStateOf<Long?>(null) }

    Column(Modifier.fillMaxSize().background(Tok.Bg).windowInsetsPadding(WindowInsets.safeDrawing).verticalScroll(rememberScrollState()).padding(Tok.Gutter)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
            Spacer(Modifier.width(Tok.Sp2))
            Column(Modifier.weight(1f)) {
                T(stringResource(Res.string.remote_title), Type.Caption, Tok.TextMuted)
                T(t?.name ?: "TV", Type.Heading, maxLines = 1)
            }
        }
        Spacer(Modifier.height(Tok.Sp5))
        val s = t?.state
        if (Cast.waiting == deviceId) T(stringResource(Res.string.cast_waiting, t?.name ?: "TV"), Type.Body, Tok.TextSecondary)
        if (s != null && s.playingSomething) {
            val base = session.server.orEmpty()
            Art(artUrl(base, s.image, 720), Modifier.fillMaxWidth().widthIn(max = 640.dp).aspectRatio(16f / 9f).clip(Tok.RLg))
            Spacer(Modifier.height(Tok.Sp4))
            T(s.title.orEmpty(), Type.Heading, maxLines = 2)
            s.subtitle?.let { T(it, Type.Body, Tok.TextSecondary, maxLines = 2) }
            Spacer(Modifier.height(Tok.Sp4))
            val pos = seekHold ?: s.positionAfter(tick - Cast.heardAt)
            if (s.duration_ms > 0) {
                SeekBar(pos, s.duration_ms, onSeek = { send(RemoteCommand.seekTo(it)); seekHold = it }, onScrub = {})
                LaunchedEffect(seekHold) { if (seekHold != null) { delay(2_500); seekHold = null } }
                Row(Modifier.fillMaxWidth()) {
                    T(clock(pos), Type.Caption, Tok.TextSecondary)
                    Spacer(Modifier.weight(1f))
                    T(clock(s.duration_ms), Type.Caption, Tok.TextSecondary)
                }
            }
            Spacer(Modifier.height(Tok.Sp4))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.SpaceEvenly, verticalAlignment = Alignment.CenterVertically) {
                if (s.can_previous) IconButton(RemoteIcons.SkipBack, stringResource(Res.string.remote_previous), { send(RemoteCommand.previous) })
                IconButton(Icons.RotateCcw, stringResource(Res.string.remote_back10), { send(RemoteCommand.seekBy(-10_000)) })
                Box(
                    Modifier.size(72.dp).background(Tok.Text, Tok.RPill).clip(Tok.RPill).clickable(role = Role.Button) { send(RemoteCommand.toggle) },
                    contentAlignment = Alignment.Center,
                ) { Icon(if (s.playing) Icons.Pause else Icons.Play, size = 30.dp, tint = Tok.OnContrast) }
                IconButton(Icons.RotateCw, stringResource(Res.string.remote_fwd30), { send(RemoteCommand.seekBy(30_000)) })
                if (s.can_next) IconButton(RemoteIcons.SkipForward, stringResource(Res.string.remote_next), { send(RemoteCommand.next) })
            }
            Spacer(Modifier.height(Tok.Sp4))
            Tracks(stringResource(Res.string.remote_audio), s.audio) { send(RemoteCommand.audio(it)) }
            Tracks(stringResource(Res.string.remote_subtitles), s.subtitles) { send(RemoteCommand.subtitles(it)) }
            Button(stringResource(Res.string.remote_stop), { send(RemoteCommand.stop) }, Modifier.padding(top = Tok.Sp3), kind = ButtonKind.Ghost, icon = Icons.X)
        } else if (t != null && t.allowed) {
            T(stringResource(Res.string.remote_idle, t.name), Type.Body, Tok.TextSecondary)
        }
        Spacer(Modifier.height(Tok.Sp5))
        Volume(s?.volume, s?.muted == true, send)
        Spacer(Modifier.height(Tok.Sp5))
        T(stringResource(Res.string.remote_keys), Type.Section, Tok.TextMuted)
        Spacer(Modifier.height(Tok.Sp3))
        Pad(send)
    }
}

@Composable
private fun Tracks(label: String, tracks: List<RemoteTrack>, choose: (String) -> Unit) {
    if (tracks.size < 2) return
    T(label, Type.Section, Tok.TextMuted, Modifier.padding(top = Tok.Sp3, bottom = Tok.Sp2))
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        Column(verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
            tracks.forEach { tr ->
                Row(
                    Modifier.clip(Tok.RPill).background(if (tr.selected) Tok.Text else Tok.Surface2)
                        .clickable(role = Role.Button) { choose(tr.id) }.padding(horizontal = Tok.Sp4, vertical = Tok.Sp2),
                ) { T(tr.label, Type.Label, if (tr.selected) Tok.OnContrast else Tok.Text, maxLines = 1) }
            }
        }
    }
}

@Composable
private fun Volume(level: Int?, muted: Boolean, send: (RemoteCommand) -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        T(stringResource(Res.string.remote_volume) + (level?.let { " · $it %" } ?: ""), Type.Section, Tok.TextMuted, Modifier.weight(1f))
        IconButton(RemoteIcons.VolumeX, stringResource(Res.string.remote_mute), { send(RemoteCommand.volumeStep(if (muted) "unmute" else "mute")) },
            ground = if (muted) Tok.Surface3 else Color.Transparent)
        IconButton(RemoteIcons.Minus, stringResource(Res.string.remote_vol_down), { send(RemoteCommand.volumeStep("down")) }, ground = Tok.Surface2)
        Spacer(Modifier.width(Tok.Sp2))
        IconButton(Icons.Plus, stringResource(Res.string.remote_vol_up), { send(RemoteCommand.volumeStep("up")) }, ground = Tok.Surface2)
    }
}

/** The arrows and OK, as on the TV's remote; back and home beside. */
@Composable
private fun Pad(send: (RemoteCommand) -> Unit) {
    Column(Modifier.fillMaxWidth(), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        IconButton(RemoteIcons.ChevronUp, stringResource(Res.string.remote_up), { send(RemoteCommand.key("up")) }, ground = Tok.Surface2)
        Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
            IconButton(RemoteIcons.ChevronLeft, stringResource(Res.string.remote_left), { send(RemoteCommand.key("left")) }, ground = Tok.Surface2)
            Box(
                Modifier.size(72.dp).clip(Tok.RPill).background(Tok.Surface3).clickable(role = Role.Button) { send(RemoteCommand.key("ok")) },
                contentAlignment = Alignment.Center,
            ) { T(stringResource(Res.string.remote_ok), Type.Label, align = TextAlign.Center) }
            IconButton(RemoteIcons.ChevronRight, stringResource(Res.string.remote_right), { send(RemoteCommand.key("right")) }, ground = Tok.Surface2)
        }
        IconButton(RemoteIcons.ChevronDown, stringResource(Res.string.remote_down), { send(RemoteCommand.key("down")) }, ground = Tok.Surface2)
        Row(Modifier.padding(top = Tok.Sp3), horizontalArrangement = Arrangement.spacedBy(Tok.Sp4)) {
            Button(stringResource(Res.string.back), { send(RemoteCommand.key("back")) }, kind = ButtonKind.Secondary, icon = Icons.ArrowLeft)
            Button(stringResource(Res.string.remote_home), { send(RemoteCommand.key("home")) }, kind = ButtonKind.Secondary, icon = Icons.House)
        }
    }
}

/** Icons only the remote uses (lucide), drawn as the app's others. */
object RemoteIcons {
    val Cast by lazy { lucide("M2 8V6a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-6M2 12a9 9 0 0 1 8 8M2 16a5 5 0 0 1 4 4M2 20h.01") }
    val ChevronUp by lazy { lucide("m18 15-6-6-6 6") }
    val ChevronDown by lazy { lucide("m6 9 6 6 6-6") }
    val ChevronLeft by lazy { lucide("m15 18-6-6 6-6") }
    val ChevronRight by lazy { lucide("m9 18 6-6-6-6") }
    val SkipBack by lazy { lucide("M17.971 4.285A2 2 0 0 1 21 6v12a2 2 0 0 1-3.029 1.715l-9.997-5.998a2 2 0 0 1-.003-3.432zM3 20V4") }
    val SkipForward by lazy { lucide("M21 4v16M6.029 4.285A2 2 0 0 0 3 6v12a2 2 0 0 0 3.029 1.715l9.997-5.998a2 2 0 0 0 .003-3.432z") }
    val Minus by lazy { lucide("M5 12h14") }
    val VolumeX by lazy { lucide("M11 4.702a.705.705 0 0 0-1.203-.498L6.413 7.587A1.4 1.4 0 0 1 5.416 8H3a1 1 0 0 0-1 1v6a1 1 0 0 0 1 1h2.416a1.4 1.4 0 0 1 .997.413l3.383 3.384A.705.705 0 0 0 11 19.298zM22 9l-6 6M16 9l6 6") }

    private fun lucide(path: String): ImageVector =
        ImageVector.Builder(defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f)
            .addPath(
                pathData = addPathNodes(path),
                stroke = SolidColor(Color.White),
                strokeLineWidth = 2f,
                strokeLineCap = StrokeCap.Round,
                strokeLineJoin = StrokeJoin.Round,
            )
            .build()
}
