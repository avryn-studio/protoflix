package dev.protoflix.mobile.screens

import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.windowInsetsTopHeight
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.relocation.BringIntoViewRequester
import androidx.compose.foundation.relocation.bringIntoViewRequester
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.onFocusEvent
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Device
import dev.protoflix.core.api.myDevices
import dev.protoflix.core.api.revokeDevice
import dev.protoflix.core.offline.Kept
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.account_color
import dev.protoflix.mobile.res.account_color_n
import dev.protoflix.mobile.res.account_device_home
import dev.protoflix.mobile.res.account_device_remote
import dev.protoflix.mobile.res.account_devices_hint
import dev.protoflix.mobile.res.account_devices_title
import dev.protoflix.mobile.res.account_name
import dev.protoflix.mobile.res.account_other_copies_confirm
import dev.protoflix.mobile.res.account_other_copies_count
import dev.protoflix.mobile.res.account_other_copies_hint
import dev.protoflix.mobile.res.account_other_copies_remove
import dev.protoflix.mobile.res.account_other_copies_title
import dev.protoflix.mobile.res.account_pair_action
import dev.protoflix.mobile.res.account_pair_code
import dev.protoflix.mobile.res.account_pair_done
import dev.protoflix.mobile.res.account_pair_lead
import dev.protoflix.mobile.res.account_pair_title
import dev.protoflix.mobile.res.account_pair_unknown
import dev.protoflix.mobile.res.account_password_change
import dev.protoflix.mobile.res.account_password_changed
import dev.protoflix.mobile.res.account_password_current
import dev.protoflix.mobile.res.account_password_new
import dev.protoflix.mobile.res.account_password_rule
import dev.protoflix.mobile.res.account_password_save
import dev.protoflix.mobile.res.account_password_title
import dev.protoflix.mobile.res.account_role_admin_text
import dev.protoflix.mobile.res.account_role_adult_text
import dev.protoflix.mobile.res.account_role_child_text
import dev.protoflix.mobile.res.account_saved
import dev.protoflix.mobile.res.account_title
import dev.protoflix.mobile.res.admin_device_current
import dev.protoflix.mobile.res.admin_device_revoke
import dev.protoflix.mobile.res.admin_device_revoke_detail
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.error_credentials
import dev.protoflix.mobile.ui.Avatar
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Confirm
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.accountColor
import dev.protoflix.mobile.ui.ago
import dev.protoflix.mobile.ui.bytes
import dev.protoflix.mobile.ui.errorMessage
import dev.protoflix.mobile.ui.keyboardPadding
import dev.protoflix.mobile.ui.press
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource

/*
 * The account itself, as the web's /compte and /appareil: the name and colour others see, a TV signed in by the code
 * it shows, the password, and the devices signed in with this account. Playback languages stay in the panel and the
 * player.
 */

/** The web's colours (web/src/lib/household.ts), in its order. */
internal val Hues = listOf("#e0645a", "#f2a93b", "#d9c24a", "#3fbf7f", "#17b8a6", "#4f9dff", "#7c6cf0", "#d66bc4")

@Composable
fun AccountScreen() {
    dev.protoflix.mobile.ui.SecureScreen()
    val session = LocalSession.current
    val api = session.api ?: return
    val account = session.account ?: return
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val notice = remember { Notice() }
    var devices by remember { mutableStateOf<List<Device>?>(null) }
    var reload by remember { mutableStateOf(0) }
    var revoking by remember { mutableStateOf<Device?>(null) }
    // The other accounts' copies being removed: how many, as the confirmation says it.
    var droppingOthers by remember { mutableStateOf<String?>(null) }

    LaunchedEffect(reload) { devices = runCatching { api.myDevices() }.getOrNull() ?: devices }

    /** Runs a change; says it was saved, or why not. */
    fun act(run: suspend () -> String?) {
        scope.launch {
            try {
                notice.show(run() ?: getString(Res.string.account_saved))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                notice.show(errorMessage(e))
            }
        }
    }

    val hue = accountColor(account.color) ?: Tok.HueSeries
    val scroll = rememberLazyListState()
    Box(Modifier.fillMaxSize()) {
        LazyColumn(
            state = scroll,
            // Above the keyboard, so the field being typed in and its button stay in view.
            modifier = Modifier.fillMaxSize().keyboardPadding().drawBehind {
                drawRect(Brush.verticalGradient(0f to hue.copy(alpha = 0.42f), 1f to Tok.Bg, startY = 0f, endY = 340.dp.toPx()))
            },
            contentPadding = PaddingValues(bottom = Tok.Sp10),
        ) {
            item(key = "head") {
                Column(Modifier.windowInsetsPadding(WindowInsets.statusBars)) {
                    Row(Modifier.padding(start = Tok.Sp1, top = Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
                        IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
                    }
                    T(stringResource(Res.string.account_title), Type.Hero, modifier = Modifier.padding(start = Tok.Gutter + 2.dp, end = Tok.Gutter, top = Tok.Sp2, bottom = Tok.Sp5))
                }
            }
            item(key = "profile") { Profile { name, color -> act { session.account = api.setProfile(name, color); null } } }
            // The TV shows in the devices once it has fetched its session, a moment after the code is approved.
            item(key = "pair") { Pair { scope.launch { reload++; delay(6_000); reload++ } } }
            item(key = "password") { Password { reload++ } }
            item(key = "devices-title") {
                Heading(stringResource(Res.string.account_devices_title), stringResource(Res.string.account_devices_hint))
            }
            val list = devices
            if (list == null) {
                item(key = "devices-wait") { Box(Modifier.fillMaxWidth().padding(Tok.Sp6), contentAlignment = Alignment.Center) { Spinner() } }
            } else {
                items(list.sortedByDescending { it.current }, key = { "device-" + it.id }) { d -> DeviceRow(d) { revoking = d } }
            }
            item(key = "others") { OtherCopies { droppingOthers = it } }
        }
        // Under the clock and the icons, a dark band: the page scrolled up does not run into them.
        val band by animateFloatAsState(if (scroll.firstVisibleItemIndex > 0 || scroll.firstVisibleItemScrollOffset > 24) 0.92f else 0f, label = "band")
        Box(Modifier.fillMaxWidth().windowInsetsTopHeight(WindowInsets.statusBars).background(Tok.Bg.copy(alpha = band)))
        notice.Host(Modifier.align(Alignment.BottomCenter))
        droppingOthers?.let { count ->
            Confirm(
                stringResource(Res.string.account_other_copies_remove), stringResource(Res.string.account_other_copies_confirm, count),
                stringResource(Res.string.account_other_copies_remove),
                onConfirm = { scope.launch { session.shelf.dropOthers(session.server, session.accountId) } }, onDismiss = { droppingOthers = null },
            )
        }
        revoking?.let { d ->
            val name = d.name.ifEmpty { d.client }
            Confirm(
                stringResource(Res.string.admin_device_revoke), stringResource(Res.string.admin_device_revoke_detail, name), stringResource(Res.string.admin_device_revoke),
                onConfirm = { act { api.revokeDevice(d.id); reload++; null } }, onDismiss = { revoking = null },
            )
        }
    }
}

/**
 * The copies kept on this phone by another account, or from a server left with its copies (security audit V1, zone
 * 11): hidden from this account, they would fill the storage for good. Only their number and size are shown, never
 * their titles, which are someone else's; removing them asks first.
 */
@Composable
private fun OtherCopies(onRemove: (count: String) -> Unit) {
    val session = LocalSession.current
    val all by session.shelf.items.collectAsState()
    val others = remember(all, session.server, session.accountId) { session.shelf.others(session.server, session.accountId) }
    if (others.isEmpty()) return
    val size = others.sumOf { if (it.state == Kept.KEPT) it.sizeBytes else it.done }
    val count = pluralStringResource(Res.plurals.account_other_copies_count, others.size, others.size)
    Heading(stringResource(Res.string.account_other_copies_title), stringResource(Res.string.account_other_copies_hint))
    Panel {
        T(if (size > 0) "$count · ${bytes(size)}" else count, Type.Body)
        Spacer(Modifier.height(Tok.Sp3))
        Button(stringResource(Res.string.account_other_copies_remove), { onRemove(count) }, Modifier.fillMaxWidth(), icon = Icons.Trash)
    }
}

/** A part of the page: its title and what it is for. */
@Composable
private fun Heading(title: String, hint: String? = null) {
    Column(Modifier.padding(start = Tok.Gutter + 2.dp, end = Tok.Gutter, top = Tok.Sp8, bottom = Tok.Sp3)) {
        T(title, Type.Section)
        hint?.let { T(it, Type.Small, Tok.TextMuted, modifier = Modifier.padding(top = Tok.Sp1)) }
    }
}

/** A surface the parts sit on. */
@Composable
private fun Panel(content: @Composable () -> Unit) {
    Column(Modifier.padding(horizontal = Tok.Gutter).fillMaxWidth().background(Tok.Surface1, Tok.RXl).border(1.dp, Tok.BorderSubtle, Tok.RXl).padding(Tok.Sp5)) {
        content()
    }
}

/**
 * Brought whole into view when a field in it takes the focus, and again when [keys] change: its button and its answer
 * are not left under the keyboard (tried on the Pixel 9 Pro: both were).
 */
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun InView(vararg keys: Any?, content: @Composable () -> Unit) {
    val bring = remember { BringIntoViewRequester() }
    var focused by remember { mutableStateOf(false) }
    LaunchedEffect(focused, *keys) {
        if (focused) {
            delay(350) // the keyboard's rise
            bring.bringIntoView()
        }
    }
    Column(Modifier.bringIntoViewRequester(bring).onFocusEvent { focused = it.hasFocus }) { content() }
}

/** The name and the colour: the name saved when typing is done, a colour at once. */
@Composable
private fun Profile(save: (name: String?, color: String?) -> Unit) {
    val account = LocalSession.current.account ?: return
    var name by remember(account.id) { mutableStateOf(account.display_name) }
    val shown = name.ifBlank { account.display_name }
    Panel {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Avatar(shown.ifBlank { account.email.orEmpty() }, account.id, 64.dp, account.color)
            Spacer(Modifier.width(Tok.Sp4))
            Column(Modifier.weight(1f)) {
                T(roleName(account.role), Type.Label)
                T(
                    stringResource(
                        when (account.role) {
                            "admin" -> Res.string.account_role_admin_text
                            "child" -> Res.string.account_role_child_text
                            else -> Res.string.account_role_adult_text
                        },
                    ),
                    Type.Small, Tok.TextMuted,
                )
                account.email?.let { T(it, Type.Small, Tok.TextDim, maxLines = 1) }
            }
        }
        Spacer(Modifier.height(Tok.Sp5))
        val changed = name.trim().isNotEmpty() && name.trim() != account.display_name
        Field(
            stringResource(Res.string.account_name), name, { name = it.take(64) },
            ime = ImeAction.Done, onDone = { if (changed) save(name.trim(), null) },
        )
        if (changed) {
            Spacer(Modifier.height(Tok.Sp3))
            Button(stringResource(Res.string.account_password_save), { save(name.trim(), null) }, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast)
        }
        Spacer(Modifier.height(Tok.Sp5))
        T(stringResource(Res.string.account_color), Type.Label, Tok.TextSecondary)
        Spacer(Modifier.height(Tok.Sp3))
        FlowRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
            Hues.forEachIndexed { i, h ->
                val on = account.color.equals(h, ignoreCase = true)
                val c = accountColor(h) ?: Color.Gray
                Box(
                    Modifier.size(34.dp).clip(Tok.RPill)
                        .then(if (on) Modifier.border(2.dp, Tok.Text, Tok.RPill) else Modifier)
                        .padding(if (on) 3.dp else 0.dp).clip(Tok.RPill).background(c)
                        .press(stringResource(Res.string.account_color_n, i + 1), role = Role.RadioButton) { if (!on) save(null, h) },
                    contentAlignment = Alignment.Center,
                ) {
                    if (on) Icon(Icons.Check, size = 16.dp, tint = Color.White)
                }
            }
        }
    }
}

/** A TV signed in by the code it shows (POST /me/pairings), as the web's /appareil. */
@Composable
private fun Pair(paired: () -> Unit) {
    val api = LocalSession.current.api ?: return
    val scope = rememberCoroutineScope()
    var code by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var done by remember { mutableStateOf<String?>(null) }
    fun send() {
        if (busy || code.length < 8) return
        busy = true
        error = null
        scope.launch {
            try {
                val dev = api.approvePairing(code)
                done = getString(Res.string.account_pair_done, dev.device_name.ifBlank { "TV" })
                code = ""
                paired()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // An unknown or expired code is a 404: said as such, not as a missing title.
                error = if (e is ApiError && e.status == 404) getString(Res.string.account_pair_unknown) else errorMessage(e)
            } finally {
                busy = false
            }
        }
    }
    Heading(stringResource(Res.string.account_pair_title), stringResource(Res.string.account_pair_lead))
    InView(error, done, busy) { Panel {
        Field(
            stringResource(Res.string.account_pair_code), code,
            { v -> code = v.uppercase().filter { it.isLetterOrDigit() }.take(12); error = null; done = null },
            keyboard = KeyboardType.Ascii, error = error, ime = ImeAction.Done, onDone = ::send, leading = Icons.Tv,
        )
        Spacer(Modifier.height(Tok.Sp3))
        Button(stringResource(Res.string.account_pair_action), ::send, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = code.length >= 8, busy = busy)
        done?.let {
            Spacer(Modifier.height(Tok.Sp3))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Icon(Icons.Check, size = 16.dp, tint = Tok.Success)
                Spacer(Modifier.width(Tok.Sp2))
                T(it, Type.Small, Tok.TextSecondary)
            }
        }
    } }
}

/** The password: the current one and a new one; the other devices then sign in again. */
@Composable
private fun Password(changed: () -> Unit) {
    val api = LocalSession.current.api ?: return
    val scope = rememberCoroutineScope()
    var open by remember { mutableStateOf(false) }
    var current by remember { mutableStateOf("") }
    var next by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var done by remember { mutableStateOf(false) }
    val ready = current.isNotEmpty() && next.length >= 8
    fun send() {
        if (busy || !ready) return
        busy = true
        error = null
        scope.launch {
            try {
                api.changePassword(current, next)
                current = ""
                next = ""
                open = false
                done = true
                changed()
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = if (e is ApiError && e.code == "invalid_credentials") getString(Res.string.error_credentials) else errorMessage(e)
            } finally {
                busy = false
            }
        }
    }
    Heading(stringResource(Res.string.account_password_title), stringResource(if (done) Res.string.account_password_changed else Res.string.account_password_rule))
    InView(error, busy) { Panel {
        if (!open) {
            Button(stringResource(Res.string.account_password_change), { open = true; done = false }, Modifier.fillMaxWidth(), icon = Icons.Lock)
        } else {
            Field(stringResource(Res.string.account_password_current), current, { current = it; error = null }, password = true, keyboard = KeyboardType.Password)
            Spacer(Modifier.height(Tok.Sp3))
            Field(
                stringResource(Res.string.account_password_new), next, { next = it; error = null }, password = true, keyboard = KeyboardType.Password,
                error = error, placeholder = stringResource(Res.string.account_password_rule), ime = ImeAction.Done, onDone = ::send,
            )
            Spacer(Modifier.height(Tok.Sp3))
            Button(stringResource(Res.string.account_password_save), ::send, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = ready, busy = busy)
        }
    } }
}

/** One device signed in with the account: what it is, where and when it was last seen. */
@Composable
private fun DeviceRow(d: Device, revoke: () -> Unit) {
    val client = d.client.lowercase()
    val icon = when {
        "tv" in client -> Icons.Tv
        "android" in client || "ios" in client || "mobile" in client -> Icons.Smartphone
        else -> Icons.Monitor
    }
    val where = stringResource(if (d.network == "remote") Res.string.account_device_remote else Res.string.account_device_home)
    val seen = if (d.current) stringResource(Res.string.admin_device_current) else ago(d.last_seen_at)
    Row(Modifier.fillMaxWidth().padding(horizontal = Tok.Gutter, vertical = Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(44.dp).background(if (d.current) Tok.Text.copy(alpha = 0.14f) else Tok.Surface2, Tok.RLg), contentAlignment = Alignment.Center) {
            Icon(icon, size = 20.dp, tint = if (d.current) Tok.Text else Tok.TextSecondary)
        }
        Spacer(Modifier.width(Tok.Sp4))
        Column(Modifier.weight(1f)) {
            T(d.name.ifEmpty { d.client }, Type.Label, maxLines = 1)
            T(listOfNotNull(d.client.takeIf { d.name.isNotEmpty() }, where, seen).joinToString(" · "), Type.Caption, if (d.current) Tok.Success else Tok.TextMuted, maxLines = 2)
        }
        if (!d.current) Button(stringResource(Res.string.admin_device_revoke), revoke, kind = ButtonKind.Ghost)
    }
}
