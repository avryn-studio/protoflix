package dev.protoflix.mobile.remote

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.remote.RemoteCommand
import dev.protoflix.core.remote.RemoteState
import dev.protoflix.core.remote.RemoteTarget
import dev.protoflix.core.remote.RemoteTrack
import dev.protoflix.core.remote.pairTv
import dev.protoflix.core.remote.pairTvCode
import dev.protoflix.core.remote.sendRemote
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.cast_again
import dev.protoflix.mobile.res.cast_closed
import dev.protoflix.mobile.res.cast_off_hint
import dev.protoflix.mobile.res.cast_sending
import dev.protoflix.mobile.res.cast_starting
import dev.protoflix.mobile.res.cast_waiting
import dev.protoflix.mobile.res.player_pause
import dev.protoflix.mobile.res.player_play
import dev.protoflix.mobile.res.remote_ask
import dev.protoflix.mobile.res.remote_ask_line
import dev.protoflix.mobile.res.remote_asleep_line
import dev.protoflix.mobile.res.remote_wake
import dev.protoflix.mobile.res.remote_audio
import dev.protoflix.mobile.res.remote_back10
import dev.protoflix.mobile.res.remote_change
import dev.protoflix.mobile.res.remote_fwd30
import dev.protoflix.mobile.res.remote_gone
import dev.protoflix.mobile.res.remote_home
import dev.protoflix.mobile.res.remote_idle
import dev.protoflix.mobile.res.remote_keyboard
import dev.protoflix.mobile.res.remote_later
import dev.protoflix.mobile.res.remote_mute
import dev.protoflix.mobile.res.remote_next
import dev.protoflix.mobile.res.remote_no_service
import dev.protoflix.mobile.res.remote_none_1
import dev.protoflix.mobile.res.remote_none_2
import dev.protoflix.mobile.res.remote_none_3
import dev.protoflix.mobile.res.remote_none_server
import dev.protoflix.mobile.res.remote_none_title
import dev.protoflix.mobile.res.remote_off_power
import dev.protoflix.mobile.res.remote_open_app
import dev.protoflix.mobile.res.remote_other_app
import dev.protoflix.mobile.res.remote_pair_code
import dev.protoflix.mobile.res.remote_pair_line
import dev.protoflix.mobile.res.remote_pair_over
import dev.protoflix.mobile.res.remote_pair_start
import dev.protoflix.mobile.res.remote_pair_title
import dev.protoflix.mobile.res.remote_pair_wrong
import dev.protoflix.mobile.res.remote_play_pause
import dev.protoflix.mobile.res.remote_power
import dev.protoflix.mobile.res.remote_previous
import dev.protoflix.mobile.res.remote_searching
import dev.protoflix.mobile.res.remote_stop
import dev.protoflix.mobile.res.remote_subtitles
import dev.protoflix.mobile.res.remote_title
import dev.protoflix.mobile.res.remote_tracks
import dev.protoflix.mobile.res.remote_vol_down
import dev.protoflix.mobile.res.remote_vol_up
import dev.protoflix.mobile.res.remote_volume
import dev.protoflix.mobile.screens.BottomSheet
import dev.protoflix.mobile.screens.SeekBar
import dev.protoflix.mobile.screens.clock
import dev.protoflix.mobile.ui.Art
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.artUrl
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.StringResource
import org.jetbrains.compose.resources.stringResource

/*
 * The remote, whole on one screen (ADR 0044): the TV's name at the top, what plays in the middle, and the keys at the
 * bottom, under the thumb. The keys never move: what plays, a message or the keyboard take the room above them.
 */

private val HEADER = 60.dp
private val KEYS = 56.dp
private val GAP = 10.dp

/** Kept free above the keys for what plays, whether or not something does. */
private val CARD = 176.dp

/** The pad's size in [height] (all the screen's, system bars out): as large as the thumb reaches, never under a usable ring. */
internal fun padSize(height: Dp, header: Boolean): Dp =
    (height - KEYS * 2 - GAP * 4 - (if (header) HEADER + CARD else 0.dp)).coerceIn(168.dp, 288.dp)

@Composable
fun RemoteScreen(deviceId: String) {
    val session = LocalSession.current
    val api = session.api ?: return
    // Asked for without a name: the TV found first, and that one from then on (its keys never go to another TV).
    var chosen by rememberSaveable(deviceId) { mutableStateOf(deviceId) }
    val found = Cast.choice()?.device_id
    LaunchedEffect(found, chosen) { if (chosen.isBlank() && found != null) chosen = found }
    LaunchedEffect(Unit) { while (true) { if (session.foreground) Cast.refresh(api); delay(if (Cast.target(chosen) == null) 4_000 else 20_000) } }
    val t = Cast.target(chosen)
    Box(Modifier.fillMaxSize().background(Tok.Bg).windowInsetsPadding(WindowInsets.systemBars.union(WindowInsets.displayCutout))) {
        if (t == null) Missing(named = chosen.isNotBlank()) else Driving(api, t)
    }
}

/** No TV to drive: what to do, while the list goes on being asked for. */
@Composable
private fun Missing(named: Boolean) {
    val nav = LocalNav.current
    Column(Modifier.fillMaxSize()) {
        Row(Modifier.height(HEADER).padding(horizontal = Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
            IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
            T(stringResource(Res.string.remote_title), Type.Heading, modifier = Modifier.padding(start = Tok.Sp2), maxLines = 1)
        }
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            Column(Modifier.widthIn(max = 420.dp).verticalScroll(rememberScrollState()).padding(Tok.Sp6), horizontalAlignment = Alignment.CenterHorizontally) {
                if (named && Cast.targets.isNotEmpty()) {
                    T(stringResource(Res.string.remote_gone), Type.Heading, align = TextAlign.Center)
                    Spacer(Modifier.height(Tok.Sp5))
                    Button(stringResource(Res.string.remote_change), { Cast.pick(null) }, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.Tv)
                } else {
                    Box(Modifier.size(84.dp).background(Tok.Surface2, Tok.RPill), contentAlignment = Alignment.Center) { Icon(RemoteIcons.Remote, size = 36.dp, tint = Tok.TextSecondary) }
                    Spacer(Modifier.height(Tok.Sp5))
                    NoTv()
                }
            }
        }
    }
}

/** What to do when no TV shows, and « Réessayer »; in the picker too ([compact]). */
@Composable
internal fun NoTv(compact: Boolean = false) {
    val api = LocalSession.current.api ?: return
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(Tok.Sp3)) {
        if (!Cast.looked) {
            Row(Modifier.fillMaxWidth().padding(vertical = Tok.Sp4), horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) {
                Spinner(Modifier.size(20.dp))
                Spacer(Modifier.width(Tok.Sp3))
                T(stringResource(Res.string.remote_searching), Type.Body, Tok.TextSecondary)
            }
            return@Column
        }
        T(stringResource(Res.string.remote_none_title), if (compact) Type.Large else Type.Title, modifier = Modifier.fillMaxWidth(), align = if (compact) TextAlign.Start else TextAlign.Center)
        if (Cast.lookFailed) T(stringResource(Res.string.remote_none_server), Type.Body, Tok.Warning)
        else listOf(Res.string.remote_none_1, Res.string.remote_none_2, Res.string.remote_none_3).forEachIndexed { i, line ->
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(28.dp).background(Tok.Surface3, Tok.RPill), contentAlignment = Alignment.Center) { T("${i + 1}", Type.Label) }
                Spacer(Modifier.width(Tok.Sp3))
                T(stringResource(line), Type.Body, Tok.TextSecondary, Modifier.weight(1f))
            }
        }
        Button(stringResource(Res.string.cast_again), {
            busy = true
            scope.launch { Cast.refresh(api); delay(400); busy = false }
        }, Modifier.fillMaxWidth().padding(top = Tok.Sp2), kind = ButtonKind.Contrast, icon = Icons.RefreshCw, busy = busy)
    }
}

@Composable
private fun Driving(api: Api, t: RemoteTarget) {
    val session = LocalSession.current
    val haptics = LocalHapticFeedback.current
    val id = t.device_id
    LaunchedEffect(id, t.allowed) { if (t.allowed) Cast.active = id }
    // Paired, the arrows are those of the TV's own remote, in every app; else they stay in ProtoFlix.
    val whole = t.wholeTv
    val send: (RemoteCommand) -> Unit = { c ->
        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
        Cast.push(api, id, c)
    }
    val queue = remember(id) { KeyQueue() }
    LaunchedEffect(id) { queue.run { Cast.send(api, id, it) } }
    var pressed by remember { mutableIntStateOf(0) }
    val key: (String, Boolean) -> Unit = { k, held ->
        pressed++
        val c = RemoteCommand("key", key = k, system = if (whole) true else null)
        if (held) queue.again(c) else queue.press(c)
    }
    val volume: (String, Boolean) -> Unit = { step, held ->
        // ProtoFlix silent there: the TV's own service turns the sound up and down.
        val c = if (t.offline && whole) RemoteCommand("key", key = if (step == "up" || step == "down") "volume_$step" else "mute", system = true) else RemoteCommand.volumeStep(step)
        if (held) queue.again(c) else queue.press(c)
    }
    // The link with the TV stays open while its remote is on screen: the keys go at once, and a field that waits for
    // text is known of.
    LaunchedEffect(id, whole, t.offline, session.foreground) {
        while (whole && session.foreground) {
            try { api.sendRemote(id, RemoteCommand.listen) } catch (e: CancellationException) { throw e } catch (_: Exception) {}
            delay(60_000)
        }
    }
    var typing by remember(id) { mutableStateOf(false) }
    var tracks by remember(id) { mutableStateOf(false) }
    val s = t.state

    val middle: @Composable () -> Unit = {
        when (Cast.typingOf(t)) {
            Cast.Typing.System -> if (typing || t.system_typing) TypeAnywhere(api, id, t.system_typing, t.system_search, pressed) { typing = false }
            Cast.Typing.App -> if (typing || s?.typing != null) TypeOnTv(api, id, s?.typing, typing) { typing = false }
            Cast.Typing.None -> LaunchedEffect(Unit) { typing = false }
        }
        Middle(api, t, send, { key("play_pause", false) }) { tracks = true }
    }
    val keys: @Composable (Dp) -> Unit = { pad ->
        Pad(pad, key)
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
            Key(Icons.ArrowLeft, stringResource(Res.string.back), Modifier.weight(1f)) { key("back", false) }
            Key(Icons.House, stringResource(Res.string.remote_home), Modifier.weight(1f)) { key("home", false) }
            Key(RemoteIcons.Keyboard, stringResource(Res.string.remote_keyboard), Modifier.weight(1f), on = typing) {
                when {
                    typing -> typing = false
                    Cast.typingOf(t) == Cast.Typing.None -> { Cast.dismiss(); Cast.problem = Cast.Problem.NoField }
                    else -> typing = true
                }
            }
        }
        Volume(s, volume)
    }

    BoxWithConstraints(Modifier.fillMaxSize()) {
        if (maxWidth > maxHeight && maxHeight < 560.dp) {
            // On its side: what plays on the left, the keys on the right.
            val pad = padSize(maxHeight, header = false)
            Row(Modifier.fillMaxSize().padding(horizontal = Tok.Sp3), horizontalArrangement = Arrangement.spacedBy(Tok.Sp5)) {
                Column(Modifier.weight(1f).fillMaxHeight()) {
                    Header(t, { key("power", false) })
                    Column(Modifier.weight(1f).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(Tok.Sp3)) { middle() }
                }
                Column(Modifier.weight(1f).fillMaxHeight().verticalScroll(rememberScrollState()), Arrangement.spacedBy(GAP), Alignment.CenterHorizontally) { keys(pad) }
            }
        } else {
            val pad = padSize(maxHeight, header = true)
            Column(Modifier.align(Alignment.TopCenter).widthIn(max = 480.dp).fillMaxSize().padding(horizontal = Tok.Sp3), horizontalAlignment = Alignment.CenterHorizontally) {
                Header(t, { key("power", false) })
                // Only this part gives way: at a very large text size it scrolls, and the keys stay whole.
                Column(Modifier.weight(1f).fillMaxWidth().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(Tok.Sp3)) { middle() }
                Column(Modifier.fillMaxWidth().padding(vertical = GAP), Arrangement.spacedBy(GAP), Alignment.CenterHorizontally) { keys(pad) }
            }
        }
    }
    if (tracks && s != null) TracksSheet(s, send) { tracks = false }
}

/** The TV's name, which opens the choice of another; under it, where it stands or what the last press became. */
@Composable
private fun Header(t: RemoteTarget, power: () -> Unit) {
    val nav = LocalNav.current
    val trip = Cast.trip?.takeIf { it.deviceId == t.device_id && it.command.type != "text" }
    // A key answers in the blink of an eye: only one that takes its time is spoken of.
    var slow by remember { mutableStateOf(false) }
    LaunchedEffect(trip?.command, trip == null) { slow = false; if (trip != null) { delay(700); slow = true } }
    val name = t.name.ifBlank { "TV" }
    Row(Modifier.fillMaxWidth().heightIn(min = HEADER), verticalAlignment = Alignment.CenterVertically) {
        IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
        Column(
            Modifier.weight(1f).clip(Tok.RMd).clickable(role = Role.Button, onClickLabel = stringResource(Res.string.remote_change)) { Cast.pick(null) }
                .padding(horizontal = Tok.Sp2, vertical = Tok.Sp1),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                T(name, Type.Large, modifier = Modifier.weight(1f, fill = false), maxLines = 1)
                Spacer(Modifier.width(Tok.Sp1))
                Icon(RemoteIcons.ChevronDown, size = 18.dp, tint = Tok.TextMuted)
            }
            T(
                when {
                    Cast.waiting == t.device_id -> stringResource(Res.string.cast_waiting, name)
                    trip != null && trip.command.plays && trip.received -> stringResource(Res.string.cast_starting)
                    trip != null && (slow || trip.command.plays) -> stringResource(Res.string.cast_sending, name)
                    t.state?.playingSomething == true -> stringResource(Res.string.remote_title)
                    else -> line(t, forTitle = false)
                }, Type.Caption, Tok.TextMuted, maxLines = 1,
            )
        }
        if (t.wholeTv) IconButton(RemoteIcons.Power, stringResource(Res.string.remote_power), power, ground = Tok.Surface2)
    }
}

/** Above the keys: what plays, or the one thing to do now, or that nothing plays. */
@Composable
private fun Middle(api: Api, t: RemoteTarget, send: (RemoteCommand) -> Unit, playPause: () -> Unit, onTracks: () -> Unit) {
    val s = t.state
    val settings = LocalPlatform.current.settings
    val name = t.name.ifBlank { "TV" }
    var later by remember(t.device_id) { mutableStateOf(settings[LATER + t.device_id] != null) }
    var pairing by remember(t.device_id) { mutableStateOf(false) }
    when {
        !t.allowed && !t.offline -> Note(if (Cast.waiting == t.device_id) stringResource(Res.string.cast_waiting, name) else stringResource(Res.string.remote_ask_line)) {
            if (Cast.waiting != t.device_id) Button(stringResource(Res.string.remote_ask), { send(RemoteCommand.ask) }, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast)
        }
        pairing -> PairTv(api, t) { pairing = false }
        s?.playingSomething == true -> NowPlaying(t, s, send, onTracks)
        t.offline -> Note(stringResource(if (t.wholeTv) Res.string.remote_off_power else Res.string.cast_off_hint)) {}
        // The TV itself is off, or asleep: one press turns it on.
        s?.asleep == true && t.wholeTv -> Note(stringResource(Res.string.remote_asleep_line)) {
            Button(stringResource(Res.string.remote_wake), { send(RemoteCommand("key", key = "power", system = true)) }, Modifier.fillMaxWidth(), icon = RemoteIcons.Power)
        }
        // Once per TV, offered where it is missed; put away, it waits beside « nothing plays ».
        t.system == "available" && !later -> Note(stringResource(Res.string.remote_pair_line), stringResource(Res.string.remote_pair_title)) {
            Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                Button(stringResource(Res.string.remote_pair_start), { pairing = true }, Modifier.weight(1f), kind = ButtonKind.Contrast)
                Button(stringResource(Res.string.remote_later), { later = true; settings[LATER + t.device_id] = "1" }, kind = ButtonKind.Ghost)
            }
        }
        // Another app in front there: the keys act on it, and ProtoFlix is one press away.
        s?.front == false && t.wholeTv -> Note(stringResource(Res.string.remote_other_app)) {
            Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                Button(stringResource(Res.string.remote_open_app), { send(RemoteCommand.key("home")) }, Modifier.weight(1f), icon = Icons.Tv)
                IconButton(Icons.Play, stringResource(Res.string.remote_play_pause), playPause, ground = Tok.Surface3)
            }
        }
        s?.front == false -> Note(stringResource(if (t.can_launch) Res.string.remote_other_app else Res.string.cast_closed)) {
            if (t.can_launch) Button(stringResource(Res.string.remote_open_app), { send(RemoteCommand.key("home")) }, Modifier.fillMaxWidth(), icon = Icons.Tv)
        }
        Cast.trip?.command?.plays == true -> Unit // the header says it is on its way
        else -> Column(Modifier.fillMaxWidth().padding(top = Tok.Sp5), horizontalAlignment = Alignment.CenterHorizontally) {
            T(stringResource(Res.string.remote_idle, name), Type.Body, Tok.TextMuted, align = TextAlign.Center)
            if (t.system == "available") Button(stringResource(Res.string.remote_pair_start), { pairing = true }, kind = ButtonKind.Ghost)
        }
    }
}

private const val LATER = "remote.pair_later."

@Composable
private fun Note(text: String, title: String? = null, action: @Composable () -> Unit) {
    Column(Modifier.fillMaxWidth().clip(Tok.RLg).background(Tok.Surface1).padding(Tok.Sp3), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        title?.let { T(it, Type.Large, maxLines = 1) }
        T(text, Type.Small, Tok.TextSecondary)
        action()
    }
}

/** What plays on the TV, in one card: its picture, where it is, its controls. */
@Composable
private fun NowPlaying(t: RemoteTarget, s: RemoteState, send: (RemoteCommand) -> Unit, onTracks: () -> Unit) {
    val base = LocalSession.current.server.orEmpty()
    // The position moves between two states, as the TV plays.
    var tick by remember { mutableLongStateOf(Cast.now()) }
    LaunchedEffect(Unit) { while (true) { delay(500); tick = Cast.now() } }
    var seekHold by remember(s.item_id) { mutableStateOf<Long?>(null) }
    LaunchedEffect(seekHold) { if (seekHold != null) { delay(2_500); seekHold = null } }
    val timed = s.duration_ms > 0
    Column(Modifier.fillMaxWidth().clip(Tok.RLg).background(Tok.Surface1).padding(start = Tok.Sp3, end = Tok.Sp1, top = Tok.Sp2, bottom = Tok.Sp1)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Art(artUrl(base, s.image, 360), Modifier.height(48.dp).aspectRatio(if (s.screen == "music") 1f else 16f / 9f).clip(Tok.RSm), key = s.item_id ?: t.device_id)
            Spacer(Modifier.width(Tok.Sp3))
            Column(Modifier.weight(1f)) {
                T(s.title.orEmpty(), Type.Label, maxLines = 1)
                s.subtitle?.let { T(it, Type.Caption, Tok.TextMuted, maxLines = 1) }
            }
            if (s.audio.size > 1 || s.subtitles.size > 1) IconButton(Icons.Captions, stringResource(Res.string.remote_tracks), onTracks)
            IconButton(Icons.X, stringResource(Res.string.remote_stop), { send(RemoteCommand.stop) })
        }
        if (timed) {
            val pos = seekHold ?: s.positionAfter(tick - Cast.heardAt)
            Row(Modifier.fillMaxWidth().padding(end = Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
                T(clock(pos), Type.Caption, Tok.TextSecondary, maxLines = 1)
                Box(Modifier.weight(1f).padding(horizontal = Tok.Sp3)) { SeekBar(pos, s.duration_ms, onSeek = { send(RemoteCommand.seekTo(it)); seekHold = it }, onScrub = {}) }
                T(clock(s.duration_ms), Type.Caption, Tok.TextSecondary, maxLines = 1)
            }
        }
        Row(Modifier.fillMaxWidth().padding(end = Tok.Sp2), horizontalArrangement = Arrangement.SpaceEvenly, verticalAlignment = Alignment.CenterVertically) {
            if (s.can_previous) IconButton(RemoteIcons.SkipBack, stringResource(Res.string.remote_previous), { send(RemoteCommand.previous) })
            if (timed) IconButton(Icons.RotateCcw, stringResource(Res.string.remote_back10), { send(RemoteCommand.seekBy(-10_000)) })
            val says = stringResource(if (s.playing) Res.string.player_pause else Res.string.player_play)
            Box(
                Modifier.size(56.dp).clip(Tok.RPill).background(Tok.Text)
                    // What the button shows is what is asked: pressed twice, it does not undo itself.
                    .clickable(role = Role.Button, onClickLabel = says) { send(if (s.playing) RemoteCommand.pause else RemoteCommand.resume) }
                    .semantics { contentDescription = says },
                contentAlignment = Alignment.Center,
            ) { Icon(if (s.playing) Icons.Pause else Icons.Play, size = 26.dp, tint = Tok.OnContrast) }
            if (timed) IconButton(Icons.RotateCw, stringResource(Res.string.remote_fwd30), { send(RemoteCommand.seekBy(30_000)) })
            if (s.can_next) IconButton(RemoteIcons.SkipForward, stringResource(Res.string.remote_next), { send(RemoteCommand.next) })
        }
    }
}

/** A key of the bottom rows: its drawing, and its word under it. */
@Composable
private fun Key(icon: ImageVector, label: String, modifier: Modifier, on: Boolean = false, onClick: () -> Unit) {
    val haptics = LocalHapticFeedback.current
    Column(
        modifier.heightIn(min = KEYS).clip(Tok.RLg).background(if (on) Tok.Text else Tok.Surface2)
            .clickable(role = Role.Button) { haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove); onClick() }.padding(vertical = 6.dp, horizontal = Tok.Sp1),
        Arrangement.Center, Alignment.CenterHorizontally,
    ) {
        Icon(icon, size = 20.dp, tint = if (on) Tok.OnContrast else Tok.Text)
        T(label, Type.Caption, if (on) Tok.OnContrast else Tok.TextSecondary, maxLines = 1)
    }
}

/** Mute, then the volume between its two keys, which repeat while held. */
@Composable
private fun Volume(s: RemoteState?, act: (String, Boolean) -> Unit) {
    val muted = s?.muted == true
    val haptics = LocalHapticFeedback.current
    Row(Modifier.fillMaxWidth().heightIn(min = KEYS), Arrangement.spacedBy(Tok.Sp2), Alignment.CenterVertically) {
        Box(
            Modifier.weight(1f).height(KEYS).clip(Tok.RLg).background(if (muted) Tok.Text else Tok.Surface2)
                .clickable(role = Role.Button) { haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove); act(if (muted) "unmute" else "mute", false) }
                .reads(stringResource(Res.string.remote_mute)) { act(if (muted) "unmute" else "mute", false) },
            contentAlignment = Alignment.Center,
        ) { Icon(RemoteIcons.VolumeX, size = 22.dp, tint = if (muted) Tok.OnContrast else Tok.Text) }
        Row(Modifier.weight(2.05f).height(KEYS).clip(Tok.RLg).background(Tok.Surface2), verticalAlignment = Alignment.CenterVertically) {
            Step(RemoteIcons.Minus, stringResource(Res.string.remote_vol_down)) { act("down", it) }
            Column(Modifier.weight(1f), horizontalAlignment = Alignment.CenterHorizontally) {
                T(stringResource(Res.string.remote_volume), Type.Caption, Tok.TextMuted, maxLines = 1)
                s?.volume?.let { T("$it", Type.Label, maxLines = 1) }
            }
            Step(Icons.Plus, stringResource(Res.string.remote_vol_up)) { act("up", it) }
        }
    }
}

@Composable
private fun Step(icon: ImageVector, name: String, press: (Boolean) -> Unit) {
    var down by remember { mutableStateOf(false) }
    Box(
        Modifier.size(KEYS).background(if (down) Tok.SurfaceHover else Tok.Surface2).reads(name) { press(false) }.held(Unit, { down = it }, press),
        contentAlignment = Alignment.Center,
    ) { Icon(icon, size = 22.dp) }
}

@Composable
private fun TracksSheet(s: RemoteState, send: (RemoteCommand) -> Unit, close: () -> Unit) {
    BottomSheet(close) {
        Column(Modifier.heightIn(max = 480.dp).verticalScroll(rememberScrollState())) {
            Tracks(stringResource(Res.string.remote_audio), s.audio) { send(RemoteCommand.audio(it)) }
            Tracks(stringResource(Res.string.remote_subtitles), s.subtitles) { send(RemoteCommand.subtitles(it)) }
        }
    }
}

@Composable
private fun Tracks(label: String, tracks: List<RemoteTrack>, choose: (String) -> Unit) {
    if (tracks.size < 2) return
    T(label, Type.Section, modifier = Modifier.padding(top = Tok.Sp2, bottom = Tok.Sp1))
    tracks.forEach { tr ->
        Row(
            Modifier.fillMaxWidth().heightIn(min = 48.dp).clip(Tok.RMd).clickable(role = Role.RadioButton) { choose(tr.id) }.padding(horizontal = Tok.Sp3),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            T(tr.label, Type.Body, if (tr.selected) Tok.Text else Tok.TextSecondary, Modifier.weight(1f), maxLines = 2)
            if (tr.selected) Icon(Icons.Check, size = 20.dp)
        }
    }
}

/** Once per TV, for everyone who may drive it: the TV shows a code, typed here; its remote then works in every app. */
@Composable
private fun PairTv(api: Api, t: RemoteTarget, close: () -> Unit) {
    var code by remember { mutableStateOf("") }
    var shown by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<StringResource?>(null) }
    // Each count is a try: the TV shows a code of its own for each.
    var turn by remember { mutableIntStateOf(0) }
    val said = { e: Exception ->
        shown = false
        error = when ((e as? ApiError)?.code) {
            "tv_pairing_code" -> Res.string.remote_pair_wrong
            "tv_pairing_over" -> Res.string.remote_pair_over
            else -> Res.string.remote_no_service
        }
    }
    LaunchedEffect(turn) {
        try { api.pairTv(t.device_id); shown = true } catch (e: CancellationException) { throw e } catch (e: Exception) { said(e) }
    }
    val ready = shown && code.length == 6
    LaunchedEffect(ready) {
        if (ready) try { api.pairTvCode(t.device_id, code); Cast.refresh(api); close() } catch (e: CancellationException) { throw e } catch (e: Exception) { said(e) }
    }
    val wrong = error
    Note(stringResource(wrong ?: Res.string.remote_pair_code), stringResource(Res.string.remote_pair_title)) {
        when {
            wrong != null -> Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                Button(stringResource(Res.string.cast_again), { error = null; code = ""; turn++ }, Modifier.weight(1f), kind = ButtonKind.Contrast, icon = Icons.RefreshCw)
                Button(stringResource(Res.string.remote_later), close, kind = ButtonKind.Ghost)
            }
            !shown || ready -> Box(Modifier.fillMaxWidth().height(50.dp), contentAlignment = Alignment.Center) { Spinner(Modifier.size(22.dp)) }
            else -> Field("", code, { v -> code = v.uppercase().filter { it in '0'..'9' || it in 'A'..'F' }.take(6) }, ime = ImeAction.Done, placeholder = "A1B2C3")
        }
    }
}
