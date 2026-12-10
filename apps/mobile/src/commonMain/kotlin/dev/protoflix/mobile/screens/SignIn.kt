package dev.protoflix.mobile.screens

import dev.protoflix.mobile.res.server_changed_trust
import dev.protoflix.mobile.res.server_changed_title
import dev.protoflix.mobile.res.server_changed_retry
import dev.protoflix.mobile.res.server_changed_other
import dev.protoflix.mobile.res.server_changed_lead
import dev.protoflix.mobile.res.second_factor_expired
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.sign_in_wrong_code
import dev.protoflix.mobile.res.sign_in_quick_code
import dev.protoflix.mobile.res.sign_in_other
import dev.protoflix.mobile.res.sign_in_locked
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.draw.clip
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.heightIn
import dev.protoflix.core.api.DeviceAccount
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.PairingStart
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.addressCandidates
import dev.protoflix.core.api.firstAnswering
import dev.protoflix.core.api.originOf
import dev.protoflix.core.discovery.FoundServer
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.ScannerUnavailable
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.error_credentials
import dev.protoflix.mobile.res.error_remote_denied
import dev.protoflix.mobile.res.error_not_protoflix
import dev.protoflix.mobile.res.error_rate_limited
import dev.protoflix.mobile.res.error_setup_required
import dev.protoflix.mobile.res.sign_in_action
import dev.protoflix.mobile.res.sign_in_change_server
import dev.protoflix.mobile.res.sign_in_email
import dev.protoflix.mobile.res.sign_in_lead
import dev.protoflix.mobile.res.sign_in_password
import dev.protoflix.mobile.res.sign_in_pair_lead
import dev.protoflix.mobile.res.sign_in_pair_title
import dev.protoflix.mobile.res.sign_in_scan
import dev.protoflix.mobile.res.sign_in_scan_expired
import dev.protoflix.mobile.res.sign_in_scan_not_code
import dev.protoflix.mobile.res.sign_in_scan_unavailable
import dev.protoflix.mobile.res.sign_in_scan_used
import dev.protoflix.mobile.res.sign_in_scan_where
import dev.protoflix.mobile.res.sign_in_scan_where_server
import dev.protoflix.mobile.res.sign_in_scan_confirm
import dev.protoflix.mobile.res.sign_in_scan_confirm_detail
import dev.protoflix.mobile.res.sign_in_scan_other_server
import dev.protoflix.mobile.res.sign_in_scan_go
import dev.protoflix.mobile.res.cancel
import dev.protoflix.mobile.res.sign_in_title
import dev.protoflix.mobile.res.sign_in_use_code
import dev.protoflix.mobile.res.sign_in_use_password
import dev.protoflix.mobile.res.server_address
import dev.protoflix.mobile.res.retry
import dev.protoflix.mobile.res.server_continue
import dev.protoflix.mobile.res.server_found
import dev.protoflix.mobile.res.server_lead
import dev.protoflix.mobile.res.server_title
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.accountColor
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.errorText
import dev.protoflix.mobile.ui.forgetReplies
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.stringResource
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.graphicsLayer
import dev.protoflix.mobile.ui.Scene

/**
 * Choosing a server, then signing in to it: by password, by a code entered on a device already signed in, or by scanning
 * the QR code that device shows, which also says the server.
 */
@Composable
fun SignInScreen() {
    dev.protoflix.mobile.ui.SecureScreen()
    val session = LocalSession.current
    // The door of the room: a drawn night landscape slowly breathing behind, falling to the dark ground under the form.
    val drift by rememberInfiniteTransition(label = "door").animateFloat(
        1f, 1.08f, infiniteRepeatable(tween(24_000, easing = LinearEasing), RepeatMode.Reverse), label = "door-drift",
    )
    Box(Modifier.fillMaxSize().background(Tok.Bg)) {
        Scene(
            "protoflix-door",
            Modifier.fillMaxWidth().fillMaxHeight(0.42f).graphicsLayer { scaleX = drift; scaleY = drift },
        )
        Box(Modifier.fillMaxSize().background(Brush.verticalGradient(0f to Tok.Bg.copy(alpha = 0.15f), 0.2f to Tok.Bg.copy(alpha = 0.2f), 0.32f to Tok.Bg.copy(alpha = 0.7f), 0.42f to Tok.Bg)))
    Column(
        Modifier
            .fillMaxSize()
            .windowInsetsPadding(WindowInsets.safeDrawing)
            .imePadding()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = Tok.Sp6, vertical = Tok.Sp8),
        horizontalAlignment = Alignment.CenterHorizontally,
    ) {
        Column(Modifier.widthIn(max = 440.dp).fillMaxWidth()) {
            Brand()
            Spacer(Modifier.height(Tok.Sp10))
            val server = session.server
            // An invitation, from any step: its link or code, then the account it creates.
            var inviting by remember { mutableStateOf(false) }
            androidx.compose.runtime.CompositionLocalProvider(LocalOpenInvite provides { inviting = true }) {
                when {
                    inviting -> InviteStep(onBack = { inviting = false })
                    server == null -> ServerStep()
                    session.changed -> ServerChangedStep(server)
                    else -> AccountStep(server)
                }
            }
        }
    }
    }
}

@Composable
private fun Brand() {
    // The logo at the door's scale: the red play triangle, "Proto" in white, "Flix" in red (PRODUCT.md).
    Row(verticalAlignment = Alignment.CenterVertically) {
        androidx.compose.foundation.Canvas(Modifier.size(20.dp, 23.dp)) {
            drawPath(androidx.compose.ui.graphics.Path().apply { moveTo(0f, 0f); lineTo(size.width, size.height / 2); lineTo(0f, size.height); close() }, Tok.Accent)
        }
        Spacer(Modifier.width(Tok.Sp3))
        T("Proto", Type.Display.copy(fontSize = 30.sp))
        T("Flix", Type.Display.copy(fontSize = 30.sp), Tok.Accent)
    }
}

@Composable
private fun ServerStep() {
    val session = LocalSession.current
    val platform = LocalPlatform.current
    val scope = rememberCoroutineScope()
    var address by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    var failure by remember { mutableStateOf<Throwable?>(null) }
    val found = remember { mutableStateListOf<FoundServer>() }

    DisposableEffect(Unit) {
        val stop = platform.findServers { s -> if (found.none { it.url == s.url }) found.add(s) }
        onDispose { stop() }
    }

    val notProtoflix = stringResource(Res.string.error_not_protoflix)
    val setupRequired = stringResource(Res.string.error_setup_required)
    // A typed address is tried over HTTPS first, then plain HTTP (addressCandidates); a found server as announced.
    fun connect(urls: List<String>) {
        if (busy || urls.isEmpty()) return
        busy = true; error = null; failure = null
        scope.launch {
            try {
                var setup = false
                val url = firstAnswering(urls) { u ->
                    val info = session.api(u).serverInfo()
                    setup = info.setup_required
                    info.api_version != null
                }
                when {
                    url == null -> error = notProtoflix
                    setup -> error = setupRequired
                    else -> session.connect(url)
                }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                failure = e
            }
            busy = false
        }
    }

    T(stringResource(Res.string.server_title), Type.Hero)
    Spacer(Modifier.height(Tok.Sp2))
    T(stringResource(Res.string.server_lead), Type.Body, Tok.TextSecondary)
    Spacer(Modifier.height(Tok.Sp6))

    if (found.isNotEmpty()) {
        T(stringResource(Res.string.server_found), Type.Caption, Tok.TextDim)
        Spacer(Modifier.height(Tok.Sp2))
        for (s in found) {
            Row(
                Modifier
                    .fillMaxWidth()
                    .padding(bottom = Tok.Sp2)
                    .background(Tok.Surface2, Tok.RLg)
                    .border(1.dp, Tok.BorderSubtle, Tok.RLg)
                    .clickable(enabled = !busy, role = Role.Button) { connect(listOf(s.url)) }
                    .padding(Tok.Sp4),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Icon(Icons.Server, size = 22.dp, tint = Tok.TextSecondary)
                Spacer(Modifier.width(Tok.Sp3))
                Column(Modifier.weight(1f)) {
                    T(s.name, Type.Label, maxLines = 1)
                    T(s.url, Type.Small, Tok.TextMuted, maxLines = 1)
                }
                Icon(Icons.ChevronRight, size = 18.dp, tint = Tok.TextDim)
            }
        }
        Spacer(Modifier.height(Tok.Sp4))
    }

    val submit = { connect(addressCandidates(address)) }
    Field(
        stringResource(Res.string.server_address), address, { address = it; error = null; failure = null },
        keyboard = KeyboardType.Uri, placeholder = "192.168.1.20:8096", ime = ImeAction.Go, onDone = submit,
        error = error ?: failure?.let { errorText(it) },
    )
    Spacer(Modifier.height(Tok.Sp4))
    Button(
        stringResource(Res.string.server_continue), submit, Modifier.fillMaxWidth(),
        kind = ButtonKind.Contrast, enabled = addressCandidates(address).isNotEmpty(), busy = busy,
    )
    ScanSignIn()
    InviteEntry()
}

/**
 * The server at the saved address did not prove it is the one this phone first signed in to (audit V1, 6.6): nothing
 * was sent to it, neither the session nor a password. Try again (a passing device on the network), accept the server
 * now there (reinstalled: sign in again), or choose another.
 */
@Composable
private fun ServerChangedStep(server: String) {
    val session = LocalSession.current
    T(stringResource(Res.string.server_changed_title), Type.Hero)
    Spacer(Modifier.height(Tok.Sp2))
    T(stringResource(Res.string.server_changed_lead, server.substringAfter("://")), Type.Body, Tok.TextSecondary)
    Spacer(Modifier.height(Tok.Sp6))
    Button(stringResource(Res.string.server_changed_retry), { session.recheck() }, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast)
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.server_changed_trust), { session.trustAnew() }, Modifier.fillMaxWidth())
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.server_changed_other), { session.forgetServer() }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
}

@Composable
private fun AccountStep(server: String) {
    val session = LocalSession.current
    var byCode by remember { mutableStateOf(false) }
    var other by remember { mutableStateOf(false) }
    // The accounts already signed in on this phone: a touch and their quick code, no email to type.
    var known by remember(server) { mutableStateOf<List<DeviceAccount>>(emptyList()) }
    LaunchedEffect(server) {
        val api = session.api ?: return@LaunchedEffect
        if (session.hasDeviceSecret) known = runCatching { api.deviceAccounts() }.getOrDefault(emptyList())
    }
    when {
        byCode -> PairingStep(server, onPassword = { byCode = false })
        known.isNotEmpty() && !other -> KnownAccounts(server, known, onOther = { other = true })
        else -> PasswordStep(server, onCode = { byCode = true })
    }
}

/**
 * The accounts of this phone; one touched asks its quick code, or its password when it has none. The server marks
 * them all `locked` once signed out (the session waits to be unlocked): that is the normal state here, never a reason
 * to refuse the touch.
 */
@Composable
private fun KnownAccounts(server: String, known: List<DeviceAccount>, onOther: () -> Unit) {
    val session = LocalSession.current
    val scope = rememberCoroutineScope()
    var who by remember { mutableStateOf<DeviceAccount?>(null) }
    // The password instead of the quick code: asked for, or forced once the code is spent after too many tries.
    var byPassword by remember { mutableStateOf(false) }
    var secret by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<Throwable?>(null) }
    var forgot by remember { mutableStateOf(false) }
    if (forgot) {
        PasswordResetStep(onBack = { forgot = false })
        return
    }
    T(stringResource(Res.string.sign_in_title), Type.Hero)
    Spacer(Modifier.height(Tok.Sp2))
    T(stringResource(Res.string.sign_in_lead, server), Type.Body, Tok.TextSecondary)
    Spacer(Modifier.height(Tok.Sp6))
    val chosen = who
    if (chosen == null) {
        known.forEach { a ->
            Row(
                Modifier.fillMaxWidth().heightIn(min = 56.dp).clip(Tok.RMd).clickable(role = Role.Button, onClickLabel = a.display_name) { who = a; secret = ""; failure = null; byPassword = false }
                    .padding(horizontal = Tok.Sp2),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(Modifier.size(36.dp).background(accountColor(a.color) ?: Tok.Surface3, Tok.RPill), contentAlignment = Alignment.Center) {
                    // White on the account's colour, as the web draws it: the colours are all dark enough.
                    T(a.display_name.take(1).uppercase(), Type.Label, Color.White)
                }
                Spacer(Modifier.width(Tok.Sp3))
                Column(Modifier.weight(1f)) {
                    T(a.display_name, Type.Body, maxLines = 1)
                    // How this one comes back: its quick code when it has one, else its password.
                    T(stringResource(if ("quick_code" in a.unlock_methods) Res.string.sign_in_quick_code else Res.string.sign_in_password), Type.Caption, Tok.TextMuted)
                }
                Icon(Icons.ChevronRight, size = 18.dp, tint = Tok.TextMuted)
            }
        }
        Spacer(Modifier.height(Tok.Sp4))
        Button(stringResource(Res.string.sign_in_other), onOther, Modifier.fillMaxWidth())
        // Or the QR code a signed-in screen shows: no password to type on the phone.
        ScanSignIn()
        InviteEntry()
        return
    }
    val byCode = "quick_code" in chosen.unlock_methods && !byPassword
    val submit: () -> Unit = {
        if (!busy && secret.isNotEmpty()) {
            busy = true; failure = null
            scope.launch {
                try {
                    val api = session.api ?: return@launch
                    forgetReplies()
                    session.signedIn(api.unlock(chosen.account_id, if (byCode) "quick_code" else "password", secret))
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    failure = e
                    secret = ""
                    // The server has dropped the code: the password is the only way left, so ask for it at once.
                    if ((e as? ApiError)?.code == "quick_code_locked") byPassword = true
                }
                busy = false
            }
        }
    }
    T(chosen.display_name, Type.Heading)
    Spacer(Modifier.height(Tok.Sp3))
    Field(
        stringResource(if (byCode) Res.string.sign_in_quick_code else Res.string.sign_in_password), secret,
        { v -> secret = if (byCode) v.filter { it.isDigit() }.take(4) else v; failure = null; if (byCode && secret.length == 4) submit() },
        keyboard = if (byCode) KeyboardType.NumberPassword else KeyboardType.Password, password = true, ime = ImeAction.Done, onDone = submit,
        error = failure?.let { unlockError(it) },
    )
    Spacer(Modifier.height(Tok.Sp4))
    Button(stringResource(Res.string.sign_in_action), submit, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = secret.isNotEmpty(), busy = busy)
    Spacer(Modifier.height(Tok.Sp2))
    if (byCode) {
        Spacer(Modifier.height(Tok.Sp2))
        Button(stringResource(Res.string.sign_in_use_password), { byPassword = true; secret = ""; failure = null }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
    }
    // Also from the quick code's view: a forgotten password is no reason to go through the password first (ADR 0056).
    ForgotButton { forgot = true; failure = null }
    ScanSignIn()
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.back), { who = null }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
}

@Composable
private fun unlockError(e: Throwable): String = when ((e as? ApiError)?.code) {
    "invalid_credentials", "invalid_quick_code" -> stringResource(Res.string.sign_in_wrong_code)
    "quick_code_locked", "account_locked" -> stringResource(Res.string.sign_in_locked)
    else -> signInError(e)
}

@Composable
private fun PasswordStep(server: String, onCode: () -> Unit) {
    val session = LocalSession.current
    val scope = rememberCoroutineScope()
    var email by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<Throwable?>(null) }
    // The account asks for its authenticator's code too (ADR 0060): the challenge the server gave.
    var challenge by remember { mutableStateOf<String?>(null) }
    var forgot by remember { mutableStateOf(false) }

    challenge?.let { c ->
        SecondFactorStep(c, onExpired = { e -> challenge = null; failure = e }, onBack = { challenge = null })
        return
    }
    if (forgot) {
        PasswordResetStep(onBack = { forgot = false })
        return
    }

    val submit: () -> Unit = {
        if (!busy && email.isNotBlank() && password.isNotEmpty()) {
            busy = true; failure = null
            scope.launch {
                try {
                    val api = session.api ?: return@launch
                    forgetReplies()
                    session.signedIn(api.login(email.trim(), password, session.device))
                } catch (e: CancellationException) {
                    throw e
                } catch (e: ApiError) {
                    if (e.code == "second_factor_required" && e.challenge != null) challenge = e.challenge else failure = e
                    password = ""
                } catch (e: Exception) {
                    failure = e
                    password = ""
                }
                busy = false
            }
        }
    }

    T(stringResource(Res.string.sign_in_title), Type.Hero)
    Spacer(Modifier.height(Tok.Sp2))
    T(stringResource(Res.string.sign_in_lead, server), Type.Body, Tok.TextSecondary)
    Spacer(Modifier.height(Tok.Sp6))
    Field(stringResource(Res.string.sign_in_email), email, { email = it; failure = null }, keyboard = KeyboardType.Email)
    Spacer(Modifier.height(Tok.Sp4))
    Field(
        stringResource(Res.string.sign_in_password), password, { password = it; failure = null },
        keyboard = KeyboardType.Password, password = true, ime = ImeAction.Done, onDone = submit,
        error = failure?.let { signInError(it) },
    )
    Spacer(Modifier.height(Tok.Sp6))
    Button(
        stringResource(Res.string.sign_in_action), submit, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast,
        enabled = email.isNotBlank() && password.isNotEmpty(), busy = busy,
    )
    ForgotButton { forgot = true; failure = null }
    ScanSignIn()
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.sign_in_use_code), onCode, Modifier.fillMaxWidth())
    InviteEntry()
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.sign_in_change_server), { session.forgetServer() }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
}

@Composable
private fun signInError(e: Throwable): String = when ((e as? ApiError)?.code) {
    "invalid_credentials" -> stringResource(Res.string.error_credentials)
    "second_factor_expired" -> stringResource(Res.string.second_factor_expired)
    "rate_limited" -> stringResource(Res.string.error_rate_limited)
    else -> errorText(e)
}

/** A code shown here, entered on a device already signed in (the web's /appareil page): no password typed on the phone. */
@Composable
private fun PairingStep(server: String, onPassword: () -> Unit) {
    val session = LocalSession.current
    var pairing by remember { mutableStateOf<PairingStart?>(null) }
    var failure by remember { mutableStateOf<Throwable?>(null) }
    var attempt by remember { mutableIntStateOf(0) }

    LaunchedEffect(attempt) {
        if (attempt > 0) delay(PAIR_RETRY_MS)
        pairing = null
        val api = session.api ?: return@LaunchedEffect
        try {
            val p = api.startPairing(session.device)
            pairing = p
            failure = null
            while (true) {
                delay(p.interval_ms.coerceAtLeast(1000))
                val reply = try {
                    api.pollPairing(p.poll_token)
                } catch (_: Unreachable) {
                    null // a server that restarts is back within seconds: keep waiting
                }
                if (reply != null) {
                    forgetReplies()
                    session.signedIn(reply)
                    return@LaunchedEffect
                }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: ApiError) {
            if (e.code == "not_found") attempt++ else failure = e // an expired code: a new one, with no fuss
        } catch (e: Exception) {
            failure = e
        }
    }

    T(stringResource(Res.string.sign_in_pair_title), Type.Hero)
    Spacer(Modifier.height(Tok.Sp6))
    Column(
        Modifier.fillMaxWidth().background(Tok.Surface2, Tok.RXl).border(1.dp, Tok.BorderSubtle, Tok.RXl).padding(Tok.Sp6),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        val p = pairing
        val f = failure
        when {
            f != null -> T(errorText(f), Type.Body, Tok.Danger, align = TextAlign.Center)
            p == null -> Spinner()
            else -> T(p.code, Type.Display.copy(fontSize = 34.sp, letterSpacing = 3.sp), maxLines = 1)
        }
    }
    Spacer(Modifier.height(Tok.Sp4))
    T(stringResource(Res.string.sign_in_pair_lead, server.trimEnd('/') + "/appareil"), Type.Body, Tok.TextSecondary)
    Spacer(Modifier.height(Tok.Sp6))
    if (failure != null) {
        Button(stringResource(Res.string.retry), { attempt++ }, Modifier.fillMaxWidth(), icon = Icons.RotateCw)
        Spacer(Modifier.height(Tok.Sp2))
    }
    Button(stringResource(Res.string.sign_in_use_password), onPassword, Modifier.fillMaxWidth())
}

/** What a sign-in QR code says (the web's lib/phoneSignIn.ts): `protoflix://signin?server=…&token=…`. */
internal data class SignInCode(val server: String, val token: String)

internal fun parseSignInCode(text: String): SignInCode? {
    val t = text.trim()
    val prefix = "protoflix://signin?"
    if (!t.startsWith(prefix, ignoreCase = true)) return null
    val params = t.substring(prefix.length).split('&').mapNotNull { p ->
        val i = p.indexOf('=')
        if (i <= 0) null else p.substring(0, i) to (percentDecode(p.substring(i + 1)) ?: return null)
    }.toMap()
    val server = params["server"]?.trimEnd('/') ?: return null
    val token = params["token"]?.takeIf { it.isNotEmpty() } ?: return null
    if (!server.startsWith("http://", ignoreCase = true) && !server.startsWith("https://", ignoreCase = true)) return null
    return SignInCode(server, token)
}

/** "%C3%A9" → "é"; null for a malformed escape. */
internal fun percentDecode(s: String): String? {
    val out = ArrayList<Byte>(s.length)
    var i = 0
    while (i < s.length) {
        val c = s[i]
        if (c == '%') {
            if (i + 2 >= s.length) return null
            out.add(s.substring(i + 1, i + 3).toIntOrNull(16)?.toByte() ?: return null)
            i += 3
        } else {
            out.addAll(c.toString().encodeToByteArray().toList())
            i++
        }
    }
    return out.toByteArray().decodeToString()
}

/**
 * Scanning the QR code a signed-in account shows on the web (its account page): the phone joins that server, signed in
 * to that account. Not offered where the platform has no scanner.
 */
@Composable
private fun ScanSignIn() {
    val scan = LocalPlatform.current.scanQrCode ?: return
    val session = LocalSession.current
    val scope = rememberCoroutineScope()
    var busy by remember { mutableStateOf(false) }
    var failure by remember { mutableStateOf<Throwable?>(null) }
    var notACode by remember { mutableStateOf(false) }
    // A scanned code is not used at once: the person sees which server it signs in to, and says yes. A code on a
    // poster or in a message cannot move the phone to another server unnoticed.
    var pending by remember { mutableStateOf<SignInCode?>(null) }

    val start: () -> Unit = {
        if (!busy) {
            failure = null; notACode = false; pending = null
            scope.launch {
                busy = true
                try {
                    val text = scan()
                    val code = text?.let { parseSignInCode(it) }
                    if (text != null && code == null) notACode = true
                    pending = code
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    failure = e
                } finally {
                    busy = false
                }
            }
        }
    }
    // The question stays open, its button turning, until the server answers: on success the whole sign-in screen
    // gives way; on a refusal the question closes and the reason shows under the scan button.
    val redeem: (SignInCode) -> Unit = { code ->
        scope.launch {
            busy = true
            try {
                val reply = session.api(code.server).redeemSignInLink(code.token, session.device)
                forgetReplies()
                session.connect(code.server)
                session.signedIn(reply)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                failure = e
                pending = null
            } finally {
                busy = false
            }
        }
    }

    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.sign_in_scan), start, Modifier.fillMaxWidth(), icon = Icons.ScanLine, busy = busy && pending == null)
    // Where the code is: the account page of the web, on a computer.
    val where = session.server?.trimEnd('/')
    T(
        if (where != null) stringResource(Res.string.sign_in_scan_where_server, "$where/compte") else stringResource(Res.string.sign_in_scan_where),
        Type.Small, Tok.TextMuted, Modifier.padding(top = Tok.Sp2),
    )
    pending?.let { code ->
        val target = originOf(code.server) ?: code.server
        val other = session.server?.let { originOf(it) }?.let { it != target } == true
        ScanConfirm(target, other, busy, onConfirm = { redeem(code) }, onDismiss = { if (!busy) pending = null })
    }
    val f = failure
    val message = when {
        notACode -> stringResource(Res.string.sign_in_scan_not_code)
        f is ScannerUnavailable -> stringResource(Res.string.sign_in_scan_unavailable)
        f is ApiError && f.code == "sign_in_link_expired" -> stringResource(Res.string.sign_in_scan_expired)
        f is ApiError && f.code == "sign_in_link_used" -> stringResource(Res.string.sign_in_scan_used)
        f is ApiError && f.code == "remote_access_denied" -> stringResource(Res.string.error_remote_denied)
        f != null -> errorText(f)
        else -> null
    }
    if (message != null) {
        Spacer(Modifier.height(Tok.Sp2))
        T(message, Type.Small, Tok.Danger)
    }
}

/**
 * The question after a scan, over the whole screen: which server the code signs in to, and a clear yes or no. The
 * server is named by its host, large, the scheme left out; a code from another server than the one chosen says so.
 */
@Composable
private fun ScanConfirm(origin: String, otherServer: Boolean, busy: Boolean, onConfirm: () -> Unit, onDismiss: () -> Unit) {
    Dialog(onDismissRequest = onDismiss, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Column(
            Modifier.widthIn(max = 420.dp).padding(Tok.Sp6).fillMaxWidth().background(Tok.FloatBg, Tok.RXl).padding(Tok.Sp6),
        ) {
            Box(Modifier.size(48.dp).background(Tok.Surface3, Tok.RLg), contentAlignment = Alignment.Center) {
                Icon(Icons.ScanLine, size = 24.dp)
            }
            Spacer(Modifier.height(Tok.Sp4))
            T(stringResource(Res.string.sign_in_scan_confirm), Type.Heading)
            Spacer(Modifier.height(Tok.Sp3))
            T(
                origin.substringAfter("://"), Type.Label, Tok.Text,
                Modifier.fillMaxWidth().background(Tok.Surface3, Tok.RMd).padding(horizontal = Tok.Sp3, vertical = Tok.Sp2), maxLines = 2,
            )
            Spacer(Modifier.height(Tok.Sp3))
            T(stringResource(Res.string.sign_in_scan_confirm_detail), Type.Body, Tok.TextSecondary)
            if (otherServer) {
                Spacer(Modifier.height(Tok.Sp3))
                T(
                    stringResource(Res.string.sign_in_scan_other_server), Type.Small, Tok.Danger,
                    Modifier.fillMaxWidth().background(Tok.Danger.copy(alpha = 0.12f), Tok.RMd).padding(Tok.Sp3),
                )
            }
            Spacer(Modifier.height(Tok.Sp6))
            Button(stringResource(Res.string.sign_in_scan_go), onConfirm, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, busy = busy)
            Spacer(Modifier.height(Tok.Sp2))
            Button(stringResource(Res.string.cancel), onDismiss, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost, enabled = !busy)
        }
    }
}

/** A pairing code that expired is replaced after this pause: a server answering "not found" is not asked in a loop. */
private const val PAIR_RETRY_MS = 2_000L
