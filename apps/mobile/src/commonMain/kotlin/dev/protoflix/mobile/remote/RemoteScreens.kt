package dev.protoflix.mobile.remote

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.liveRegion
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import dev.protoflix.core.remote.RemoteCommand
import dev.protoflix.core.remote.RemoteState
import dev.protoflix.core.remote.RemoteTarget
import dev.protoflix.core.remote.unpairTv
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.cast_again
import dev.protoflix.mobile.res.cast_age
import dev.protoflix.mobile.res.cast_as_me_line
import dev.protoflix.mobile.res.cast_ask
import dev.protoflix.mobile.res.cast_asleep
import dev.protoflix.mobile.res.remote_asleep
import dev.protoflix.mobile.res.cast_closed
import dev.protoflix.mobile.res.cast_failed
import dev.protoflix.mobile.res.cast_nobody
import dev.protoflix.mobile.res.cast_now
import dev.protoflix.mobile.res.cast_off
import dev.protoflix.mobile.res.cast_off_hint
import dev.protoflix.mobile.res.cast_old
import dev.protoflix.mobile.res.cast_on_profile
import dev.protoflix.mobile.res.cast_open_first
import dev.protoflix.mobile.res.cast_other_tv
import dev.protoflix.mobile.res.cast_own
import dev.protoflix.mobile.res.cast_put_away
import dev.protoflix.mobile.res.cast_ready
import dev.protoflix.mobile.res.cast_refused
import dev.protoflix.mobile.res.cast_refused_later
import dev.protoflix.mobile.res.cast_sending
import dev.protoflix.mobile.res.cast_silent
import dev.protoflix.mobile.res.cast_starting
import dev.protoflix.mobile.res.cast_this_phone
import dev.protoflix.mobile.res.cast_this_phone_line
import dev.protoflix.mobile.res.cast_title
import dev.protoflix.mobile.res.cast_to
import dev.protoflix.mobile.res.cast_unreachable
import dev.protoflix.mobile.res.cast_waiting
import dev.protoflix.mobile.res.cast_will_open
import dev.protoflix.mobile.res.player_pause
import dev.protoflix.mobile.res.player_play
import dev.protoflix.mobile.res.remote_choose
import dev.protoflix.mobile.res.remote_no_field
import dev.protoflix.mobile.res.remote_no_service
import dev.protoflix.mobile.res.remote_on
import dev.protoflix.mobile.res.remote_title
import dev.protoflix.mobile.res.remote_unpair
import dev.protoflix.mobile.res.remote_unpaired
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.StringResource
import org.jetbrains.compose.resources.stringResource

/* Sending to a TV, and the ways to its remote, on the phone (ADR 0044). The remote itself is in RemoteScreen.kt. */

/** "Play on…": opens the picker with [command]; always there, the picker says what to do when no TV answers. */
@Composable
fun CastButton(command: () -> RemoteCommand, modifier: Modifier = Modifier) {
    Button(stringResource(Res.string.cast_to), { Cast.pick(command()) }, modifier, kind = ButtonKind.Secondary, icon = RemoteIcons.Cast)
}

/** The same, as an icon over a player; [fromCast]: that player plays on a Cast receiver, the phone may take it back. */
@Composable
fun CastIcon(fromCast: Boolean = false, whenDropped: (() -> Unit)? = null, command: () -> RemoteCommand) {
    IconButton(RemoteIcons.Cast, stringResource(Res.string.cast_to), { Cast.pick(command(), fromCast, whenDropped) })
}

/** The remote at any time, whatever is known of the TVs: at the top of the home page. */
@Composable
fun RemoteEntry() {
    val nav = LocalNav.current
    IconButton(RemoteIcons.Remote, stringResource(Res.string.remote_title), { nav.open(Route.Remote()) })
}

/** The same over the other main pages, above the tabs; the bar takes its place while there is one. */
@Composable
fun RemoteFab(modifier: Modifier = Modifier) {
    if (Cast.waiting != null || Cast.near() != null) return
    val nav = LocalNav.current
    IconButton(
        RemoteIcons.Remote, stringResource(Res.string.remote_title), { nav.open(Route.Remote()) },
        modifier.padding(Tok.Sp3).shadow(10.dp, Tok.RPill).border(1.dp, Tok.Border, Tok.RPill), ground = Tok.FloatBg,
    )
}

private val Cast.Problem.text: StringResource
    get() = when (this) {
        Cast.Problem.Refused -> Res.string.cast_refused
        Cast.Problem.RefusedLately -> Res.string.cast_refused_later
        Cast.Problem.Closed -> Res.string.cast_closed
        Cast.Problem.Failed -> Res.string.cast_failed
        Cast.Problem.Unreachable -> Res.string.cast_unreachable
        Cast.Problem.Asleep -> Res.string.cast_asleep
        Cast.Problem.Off -> Res.string.cast_off_hint
        Cast.Problem.NobodyAnswered -> Res.string.cast_nobody
        Cast.Problem.TooYoung -> Res.string.cast_age
        Cast.Problem.TooOld -> Res.string.cast_old
        Cast.Problem.Unpaired -> Res.string.remote_unpaired
        Cast.Problem.NoField -> Res.string.remote_no_field
        Cast.Problem.NoService -> Res.string.remote_no_service
    }

/** What went wrong, said once at the top of the screen, with a way out: again, or on another TV. */
@Composable
private fun Said() {
    val api = LocalSession.current.api
    val silent = Cast.unanswered
    val p = Cast.problem
    if (p == null && silent == null) return
    val trip = if (p != null) Cast.retry else silent
    val close = { Cast.dismiss(); Cast.unanswered = null }
    LaunchedEffect(p, silent) { delay(if (trip != null) 14_000 else 7_000); close() }
    Box(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing).padding(Tok.Sp3), contentAlignment = Alignment.TopCenter) {
        Column(
            Modifier.widthIn(max = 480.dp).fillMaxWidth().shadow(16.dp, Tok.RXl).background(Tok.FloatBg, Tok.RXl)
                .clickable(remember { MutableInteractionSource() }, null) {}
                .semantics { liveRegion = LiveRegionMode.Polite }.padding(start = Tok.Sp4, top = Tok.Sp1, bottom = Tok.Sp1, end = Tok.Sp1),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                T(stringResource(p?.text ?: Res.string.cast_silent), Type.Label, modifier = Modifier.weight(1f).padding(vertical = Tok.Sp2))
                IconButton(Icons.X, stringResource(Res.string.cast_put_away), close)
            }
            if (trip != null && api != null) Row(Modifier.padding(bottom = Tok.Sp2, end = Tok.Sp3), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                Button(stringResource(Res.string.cast_again), { close(); Cast.push(api, trip.deviceId, trip.command) }, icon = Icons.RefreshCw)
                if (trip.command.plays && Cast.targets.size > 1) Button(stringResource(Res.string.cast_other_tv), { close(); Cast.pick(trip.command) }, kind = ButtonKind.Ghost)
            }
        }
    }
}

/** The TVs to choose from, over the page; also says what went wrong. */
@Composable
fun CastHost() {
    val api = LocalSession.current.api
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    if (!Cast.picking) Said()
    if (!Cast.picking || api == null) return
    val close = { Cast.picking = false; Cast.toSend = null; Cast.fromCast = false; Cast.whenDropped = null }
    val drop = { val back = Cast.whenDropped; close(); back?.invoke(); Unit }
    val fromCast = Cast.fromCast
    val sent = Cast.toSend
    // A film goes to a Cast receiver as a player of this phone's, at [route]'s place: over the page, or instead of the
    // player that plays on another receiver.
    val film = sent?.takeIf { it.type == "play" && it.item_id != null }
    val toPlayer = { route: Route.Player -> if (nav.top is Route.Player) nav.replace(route) else nav.open(route) }
    var own by remember { mutableStateOf(false) }
    var asking by remember { mutableStateOf<String?>(null) }
    SystemBack(enabled = true, onBack = drop)
    // The list lives while it shows: a TV turned on meanwhile takes its place in it.
    LaunchedEffect(Unit) { while (true) { Cast.refresh(api); delay(4_000) } }
    val go = { t: RemoteTarget ->
        close()
        if (sent == null) {
            if (nav.top is Route.Remote) nav.replace(Route.Remote(t.device_id)) else nav.open(Route.Remote(t.device_id))
        } else {
            // A film that plays here, or on a Cast receiver, closes now that it goes on elsewhere. The page stays: the bar
            // under it follows the title from the press on, and leads to the remote.
            if (nav.top is Route.Player) nav.back()
            Cast.push(api, t.device_id, Cast.to(t, sent, own))
        }
    }
    val blocked = { t: RemoteTarget -> sent != null && (t.offline && !t.wholeTv || Cast.closed(t)) }
    Box(
        Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.55f)).clickable(remember { MutableInteractionSource() }, null, onClick = drop),
        contentAlignment = Alignment.BottomCenter,
    ) {
        Column(
            Modifier.widthIn(max = 560.dp).fillMaxWidth().clip(Tok.RXl).background(Tok.BgElevated).clickable(remember { MutableInteractionSource() }, null) {}
                .windowInsetsPadding(WindowInsets.navigationBars).heightIn(max = 560.dp).verticalScroll(rememberScrollState()).padding(Tok.Gutter),
            verticalArrangement = Arrangement.spacedBy(Tok.Sp2),
        ) {
            T(stringResource(if (sent == null) Res.string.remote_choose else Res.string.cast_title), Type.Heading, modifier = Modifier.padding(bottom = Tok.Sp1))
            val targets = Cast.offered(sent)
            val receivers = if (film != null) Cast.otherReceivers() else emptyList()
            if (targets.isEmpty() && receivers.isEmpty()) NoTv(compact = true)
            // One line per TV: whose history it is, is chosen once, above them.
            if (film != null && targets.any { it.as_me }) OwnProfile(own) { own = it }
            if (fromCast && film != null) DeviceRow(Icons.Smartphone, stringResource(Res.string.cast_this_phone), stringResource(Res.string.cast_this_phone_line)) {
                close()
                toPlayer(Route.Player(film.item_id!!, film.parent_id, fromStart = false, atMs = film.position_ms))
            }
            targets.forEach { t ->
                val off = blocked(t)
                DeviceRow(Icons.Tv, t.name.ifBlank { "TV" }, line(t, forTitle = sent != null, own = own && film != null), dim = off || !t.allowed, busy = asking == t.device_id) {
                    // Known not to start anything: its line says what to do, and the press looks whether it is done.
                    if (!off) go(t) else if (asking == null) {
                        asking = t.device_id
                        scope.launch {
                            Cast.refresh(api)
                            asking = null
                            Cast.target(t.device_id)?.let { if (Cast.picking && !blocked(it)) go(it) }
                        }
                    }
                }
            }
            receivers.forEach { r ->
                DeviceRow(Icons.Tv, r.name, r.model.takeIf { it.isNotBlank() && it != r.name } ?: "Google Cast") {
                    close()
                    toPlayer(Route.Player(film!!.item_id!!, film.parent_id, fromStart = false, cast = r, atMs = film.position_ms))
                }
            }
            val here = (nav.top as? Route.Remote)?.let { Cast.target(Cast.active) }
            if (sent == null && here?.wholeTv == true && here.same_account) Button(
                stringResource(Res.string.remote_unpair), { close(); scope.launch { runCatching { api.unpairTv(here.device_id) }; Cast.refresh(api) } },
                Modifier.fillMaxWidth(), kind = ButtonKind.Ghost,
            )
        }
    }
}

@Composable
private fun OwnProfile(on: Boolean, set: (Boolean) -> Unit) {
    Row(
        Modifier.fillMaxWidth().clip(Tok.RMd).toggleable(on, role = Role.Switch, onValueChange = set).padding(vertical = Tok.Sp2, horizontal = Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Column(Modifier.weight(1f)) {
            T(stringResource(Res.string.cast_own), Type.Label, maxLines = 1)
            T(stringResource(Res.string.cast_as_me_line), Type.Caption, Tok.TextMuted, maxLines = 2)
        }
        Spacer(Modifier.width(Tok.Sp3))
        Box(Modifier.size(46.dp, 28.dp).background(if (on) Tok.Text else Tok.Surface3, Tok.RPill).padding(3.dp), contentAlignment = if (on) Alignment.CenterEnd else Alignment.CenterStart) {
            Box(Modifier.size(22.dp).background(if (on) Tok.OnContrast else Tok.TextMuted, Tok.RPill))
        }
    }
}

@Composable
private fun DeviceRow(icon: ImageVector, name: String, line: String, dim: Boolean = false, busy: Boolean = false, onClick: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().heightIn(min = 60.dp).clip(Tok.RMd).background(Tok.Surface2).clickable(role = Role.Button, onClick = onClick).padding(Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(icon, size = 24.dp, tint = if (dim) Tok.TextMuted else Tok.Text)
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(name, Type.Label, maxLines = 1)
            T(line, Type.Caption, Tok.TextMuted, maxLines = 2)
        }
        if (busy) Spinner(Modifier.size(20.dp))
    }
}

/** Where a TV stands, in a few words; [forTitle]: a title is about to be sent, [own] with this account's profile. */
@Composable
internal fun line(t: RemoteTarget, forTitle: Boolean, own: Boolean = false): String {
    val s = t.state
    val said = when {
        t.offline -> stringResource(if (t.wholeTv && forTitle) Res.string.cast_will_open else Res.string.cast_off)
        !t.allowed -> stringResource(Res.string.cast_ask) + " · " + t.account_name
        s?.playingSomething == true -> stringResource(Res.string.cast_now, listOfNotNull(s.title, s.subtitle).joinToString(" · "))
        s?.asleep == true && !(forTitle && t.wholeTv) -> stringResource(Res.string.remote_asleep)
        Cast.closed(t) -> stringResource(Res.string.cast_open_first)
        forTitle && s?.front == false -> stringResource(Res.string.cast_will_open)
        else -> stringResource(Res.string.cast_ready)
    }
    // Someone else's TV: whose resume point and history this will be.
    return if (forTitle && t.allowed && !t.same_account && !t.offline && !(own && t.as_me)) stringResource(Res.string.cast_on_profile, said, t.account_name) else said
}

/**
 * A bar over the tabs while a TV plays something, the one this phone drives or one it may drive that plays on its
 * own, from the moment a title is sent, and as long as this phone drives one: touched, the remote.
 */
@Composable
fun RemoteBar() {
    val api = LocalSession.current.api ?: return
    val nav = LocalNav.current
    val waiting = Cast.waiting
    if (waiting != null) {
        Row(Modifier.fillMaxWidth().background(Tok.Surface2).padding(horizontal = Tok.Sp3, vertical = Tok.Sp3), verticalAlignment = Alignment.CenterVertically) {
            Spinner(Modifier.size(20.dp))
            Spacer(Modifier.width(Tok.Sp3))
            T(stringResource(Res.string.cast_waiting, Cast.target(waiting)?.name ?: "TV"), Type.Caption, Tok.TextSecondary, Modifier.weight(1f))
        }
        return
    }
    val t = Cast.near() ?: return
    val s = t.state ?: RemoteState()
    val trip = Cast.trip?.takeIf { it.deviceId == t.device_id && it.command.plays }
    Row(
        Modifier.fillMaxWidth().background(Tok.Surface2).clickable(role = Role.Button) { nav.open(Route.Remote(t.device_id)) }
            .padding(start = Tok.Sp3, end = Tok.Sp1, top = Tok.Sp1, bottom = Tok.Sp1),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(RemoteIcons.Remote, size = 22.dp, tint = Tok.Accent)
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(if (trip == null && s.playingSomething) s.title.orEmpty() else stringResource(Res.string.remote_title), Type.Label, maxLines = 1)
            T(
                when {
                    trip == null -> stringResource(Res.string.remote_on, t.name)
                    trip.received -> stringResource(Res.string.cast_starting)
                    else -> stringResource(Res.string.cast_sending, t.name)
                }, Type.Caption, Tok.TextMuted, maxLines = 1,
            )
        }
        when {
            trip != null -> Box(Modifier.size(48.dp), contentAlignment = Alignment.Center) { Spinner(Modifier.size(20.dp)) }
            s.playingSomething -> IconButton(if (s.playing) Icons.Pause else Icons.Play, stringResource(if (s.playing) Res.string.player_pause else Res.string.player_play),
                { Cast.push(api, t.device_id, if (s.playing) RemoteCommand.pause else RemoteCommand.resume) })
            else -> IconButton(Icons.X, stringResource(Res.string.cast_put_away), { Cast.active = null })
        }
    }
}
