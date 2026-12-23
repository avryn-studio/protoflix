package dev.protoflix.tv.ui.screens

import android.os.Build
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsFocusedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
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
import androidx.compose.ui.focus.FocusDirection
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.unit.Dp
import dev.protoflix.tv.ui.design.LocalEffects
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.DeviceAccount
import dev.protoflix.core.api.DeviceInfo
import dev.protoflix.core.api.redeemPasswordReset
import dev.protoflix.core.api.lookupPasswordReset
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.api.addressCandidates
import dev.protoflix.core.api.firstAnswering
import kotlin.coroutines.cancellation.CancellationException
import dev.protoflix.tv.BuildConfig
import dev.protoflix.tv.R
import dev.protoflix.tv.app
import dev.protoflix.tv.data.rememberFoundServers
import dev.protoflix.tv.data.tvApi
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Replies
import dev.protoflix.tv.ui.design.BrandMark
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.design.liftFocus
import kotlinx.coroutines.launch

/* Two quiet screens: the room before the film. Dark ground, the logo, one thing to do. */

@Composable
private fun SignInFrame(title: String, detail: String?, width: Dp = 860.dp, content: @Composable () -> Unit) {
    val fx = LocalEffects.current
    // Held to the top: the system keyboard takes the lower half of the screen and must not cover the field.
    Box(
        Modifier.fillMaxSize().background(Tok.Bg).drawWithCache {
            // A low red light from the upper right, the brand's, where the effects allow: the room before the film is not a void.
            val glow = Brush.radialGradient(
                0f to Tok.Accent.copy(alpha = 0.16f), 0.55f to Tok.Accent.copy(alpha = 0.04f), 1f to Color.Transparent,
                center = Offset(size.width * 0.92f, size.height * 0.04f), radius = size.width * 0.62f,
            )
            onDrawBehind { if (fx.ambient) drawRect(glow) }
        },
        contentAlignment = Alignment.TopStart,
    ) {
        Column(Modifier.padding(start = 200.dp, top = 72.dp).width(width)) {
            BrandMark(size = 34.dp)
            Spacer(Modifier.height(40.dp))
            T(title, Type.H1)
            if (detail != null) {
                Spacer(Modifier.height(12.dp))
                T(detail, Type.Body, Tok.TextMuted)
            }
            Spacer(Modifier.height(40.dp))
            content()
        }
    }
}

@Composable
private fun Field(
    value: String,
    onChange: (String) -> Unit,
    label: String,
    modifier: Modifier = Modifier,
    secret: Boolean = false,
    keyboard: KeyboardType = KeyboardType.Text,
    done: Boolean = false,
    onDone: () -> Unit = {},
    /** Where Down goes from here: the form's main button, not whichever control lies straight below. */
    down: FocusRequester? = null,
) {
    val interaction = remember { MutableInteractionSource() }
    val focused by interaction.collectIsFocusedAsState()
    val focus = LocalFocusManager.current
    Column(modifier) {
        T(label, Type.Small, Tok.TextMuted)
        Spacer(Modifier.height(8.dp))
        BasicTextField(
            value = value,
            onValueChange = onChange,
            singleLine = true,
            interactionSource = interaction,
            textStyle = Type.Title.copy(color = Tok.Text),
            cursorBrush = SolidColor(Tok.Text),
            visualTransformation = if (secret) PasswordVisualTransformation() else VisualTransformation.None,
            keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, keyboardType = keyboard, imeAction = if (done) ImeAction.Done else ImeAction.Next),
            keyboardActions = KeyboardActions(onDone = { onDone() }),
            modifier = Modifier
                .fillMaxWidth()
                // A remote never edits by moving a caret up or down: those keys leave the field.
                .onPreviewKeyEvent { e ->
                    if (e.type != KeyEventType.KeyDown) false
                    else when (e.key) {
                        Key.DirectionDown -> if (down != null) runCatching { down.requestFocus() }.isSuccess else focus.moveFocus(FocusDirection.Down)
                        Key.DirectionUp -> focus.moveFocus(FocusDirection.Up)
                        else -> false
                    }
                }
                .clip(Tok.RMd)
                .background(Tok.Surface2)
                .border(if (focused) 4.dp else 1.dp, if (focused) Tok.Text else Tok.Border, Tok.RMd)
                .padding(horizontal = 24.dp, vertical = 18.dp),
        )
    }
}

/** A server error ends with its reference, which the admin finds in Gestion › Serveur › Erreurs récentes (ADR 0053). */
@Composable
fun errorText(e: Throwable): String {
    val text = baseErrorText(e)
    val ref = (e as? ApiError)?.reference ?: return text
    return stringResource(R.string.error_with_reference, text, ref)
}

@Composable
private fun baseErrorText(e: Throwable): String = when {
    e is Unreachable -> stringResource(R.string.error_unreachable)
    e is ApiError -> when (e.code) {
        "invalid_credentials" -> stringResource(R.string.error_credentials)
        "second_factor_invalid" -> stringResource(R.string.error_totp_invalid)
        "second_factor_expired" -> stringResource(R.string.error_totp_expired)
        "rate_limited", "too_many_requests", "http_429" -> stringResource(R.string.error_too_many)
        "session_expired", "session_locked", "unauthenticated" -> stringResource(R.string.error_session)
        "remote_access_denied" -> stringResource(R.string.error_remote)
        "resources_exhausted", "transcoder_unavailable" -> stringResource(R.string.error_busy)
        "storage_offline" -> stringResource(R.string.error_storage)
        "not_found" -> stringResource(R.string.error_not_found)
        "session_stopped" -> stringResource(R.string.error_stopped)
        "no_compatible_plan" -> stringResource(R.string.error_no_plan)
        "tv_stream_no_data" -> stringResource(R.string.error_tv_no_data)
        "tv_stream_failed" -> stringResource(R.string.error_tv_failed)
        "tv_tuner_busy" -> stringResource(R.string.error_tv_busy)
        "tv_unavailable" -> stringResource(R.string.error_tv_unavailable)
        else -> stringResource(R.string.error_generic, e.code)
    }
    // A class name means nothing to a viewer, and less once the build has shortened it.
    else -> stringResource(R.string.error_unexpected)
}

/** The addresses to try for one typed: HTTPS first, then HTTP with the packaged port when none is given. */
internal fun serverCandidates(raw: String): List<String> = addressCandidates(raw, httpPort = 8097)

@Composable
fun ConnectScreen() {
    val session = LocalSession.current
    val scope = rememberCoroutineScope()
    var address by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    var notProtoFlix by remember { mutableStateOf(false) }
    val first = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { first.requestFocus() } }

    val found = rememberFoundServers()
    // The first server found takes focus, once: nothing to type, one press to connect.
    val foundFirst = remember { FocusRequester() }
    LaunchedEffect(found.isNotEmpty()) { if (found.isNotEmpty()) runCatching { foundFirst.requestFocus() } }
    // A typed address is tried over HTTPS first, then plain HTTP; a found server as announced.
    val connectTo: (List<String>) -> Unit = { urls ->
        if (urls.isNotEmpty() && !busy) {
            busy = true; error = null; notProtoFlix = false
            scope.launch {
                try {
                    val url = firstAnswering(urls) { u -> tvApi(u, { null }, { null }).serverInfo().api_version != null }
                    if (url == null) notProtoFlix = true else session.connect(url)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    error = e
                }
                busy = false
            }
        }
    }
    val connect: () -> Unit = { connectTo(serverCandidates(address)) }

    SignInFrame(stringResource(R.string.connect_title), stringResource(R.string.connect_detail)) {
        if (found.isNotEmpty()) {
            T(stringResource(R.string.connect_found), Type.Title)
            Spacer(Modifier.height(14.dp))
            // A name is only what a server says of itself: another on the Wi-Fi can take the same one. Its address
            // shows under it, and two of the same name are pointed out (audit V1, zone 6).
            Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                found.forEachIndexed { i, server ->
                    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        Button(server.name, if (i == 0) Modifier.focusRequester(foundFirst) else Modifier, kind = ButtonKind.Contrast) { connectTo(listOf(server.url)) }
                        T(server.url.substringAfter("://"), Type.Small, Tok.TextMuted, maxLines = 1)
                    }
                }
            }
            if (found.groupBy { it.name.trim().lowercase() }.any { it.value.size > 1 }) {
                Spacer(Modifier.height(14.dp))
                T(stringResource(R.string.connect_same_name), Type.Label, Tok.Danger, maxLines = 2)
            }
            Spacer(Modifier.height(32.dp))
        }
        Field(address, { address = it }, stringResource(R.string.connect_address), Modifier.focusRequester(first), keyboard = KeyboardType.Uri, done = true, onDone = connect)
        Spacer(Modifier.height(28.dp))
        Button(stringResource(if (busy) R.string.connect_busy else R.string.connect_action), kind = ButtonKind.Contrast, onClick = connect)
        error?.let { Spacer(Modifier.height(24.dp)); T(errorText(it), Type.Label, Tok.Danger) }
        if (notProtoFlix) { Spacer(Modifier.height(24.dp)); T(stringResource(R.string.connect_not_protoflix), Type.Label, Tok.Danger) }
    }
}

@Composable
fun LoginScreen() {
    val session = LocalSession.current
    val nav = LocalNav.current
    val context = LocalContext.current
    val store = context.app.store
    val scope = rememberCoroutineScope()
    val api = session.api ?: return

    // Accounts this TV already knows: a face to pick, not an address to retype.
    var known by remember { mutableStateOf<List<DeviceAccount>>(emptyList()) }
    var chosen by remember { mutableStateOf<DeviceAccount?>(null) }
    var typed by remember { mutableStateOf(false) }
    // A code on screen by default: typing a password with a remote is the last resort, one press away.
    var byCode by remember { mutableStateOf(true) }
    var checked by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        if (store.deviceSecret != null) runCatching { known = api.deviceAccounts() }
        typed = known.isEmpty()
        checked = true
    }

    var email by remember { mutableStateOf("") }
    var secret by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<Throwable?>(null) }
    // The second step the account asks for (ADR 0060): its challenge, and whether a backup code is typed instead.
    var challenge by remember { mutableStateOf<String?>(null) }
    var code by remember { mutableStateOf("") }
    var backup by remember { mutableStateOf(false) }
    // A forgotten password (ADR 0056): the code an administrator gave, then the new password.
    var forgot by remember { mutableStateOf(false) }
    val device = DeviceInfo(name = "${Build.MANUFACTURER} ${Build.MODEL}".trim(), client = "androidtv", client_version = BuildConfig.VERSION_NAME)

    val submit: () -> Unit = {
        if (!busy) {
            busy = true; error = null
            scope.launch {
                try {
                    val who = chosen
                    val reply = if (who != null) api.unlock(who.account_id, if ("quick_code" in who.unlock_methods) "quick_code" else "password", secret)
                    else api.login(email.trim(), secret, device)
                    Replies.clear()
                    nav.reset()
                    session.signedIn(reply)
                } catch (e: ApiError) {
                    if (e.code == "second_factor_required" && e.challenge != null) {
                        challenge = e.challenge
                        code = ""
                        backup = false
                    } else error = e
                } catch (e: Exception) {
                    error = e
                }
                busy = false
            }
        }
    }

    val confirm: () -> Unit = {
        val c = challenge
        if (!busy && c != null && code.isNotBlank()) {
            busy = true; error = null
            scope.launch {
                try {
                    val reply = api.secondFactor(c, code)
                    Replies.clear()
                    nav.reset()
                    session.signedIn(reply)
                } catch (e: ApiError) {
                    // Too long: back to the password, which asks for a new challenge. A wrong code: typed again.
                    if (e.code == "second_factor_expired") { challenge = null; secret = "" }
                    code = ""
                    error = e
                } catch (e: Exception) {
                    error = e
                }
                busy = false
            }
        }
    }

    val first = remember { FocusRequester() }
    val action = remember { FocusRequester() }
    when {
        forgot && challenge == null -> ResetPane(
            api, device,
            onSigned = { reply -> Replies.clear(); nav.reset(); session.signedIn(reply) },
            onSecondFactor = { c -> forgot = false; challenge = c; code = ""; backup = false; error = null },
            onBack = { forgot = false; error = null },
        )
        challenge != null -> {
            LaunchedEffect(challenge, backup) { runCatching { first.requestFocus() } }
            SignInFrame(stringResource(R.string.totp_title), stringResource(R.string.totp_detail)) {
                // Digits only, typed straight from the remote; a backup code (xxxx-xxxx) takes the full keyboard.
                Field(code, { v -> code = if (backup) v.take(20) else v.filter { it.isDigit() }.take(6); if (!backup && code.length == 6) confirm() },
                    stringResource(if (backup) R.string.totp_backup else R.string.totp_code), Modifier.focusRequester(first),
                    keyboard = if (backup) KeyboardType.Text else KeyboardType.NumberPassword, done = true, onDone = confirm, down = action)
                Spacer(Modifier.height(28.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                    Button(stringResource(if (busy) R.string.login_busy else R.string.totp_action), Modifier.focusRequester(action), kind = ButtonKind.Contrast, onClick = confirm)
                    Button(stringResource(if (backup) R.string.totp_use_app else R.string.totp_use_backup)) { backup = !backup; code = ""; error = null }
                    Button(stringResource(R.string.totp_back)) { challenge = null; secret = ""; code = ""; error = null }
                }
                error?.let { Spacer(Modifier.height(24.dp)); T(errorText(it), Type.Label, Tok.Danger) }
                Spacer(Modifier.height(32.dp))
                // Pairing from the phone needs no code at all: the easier way on a TV.
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(20.dp)) {
                    T(stringResource(R.string.totp_or_phone), Type.Label, Tok.TextSecondary, maxLines = 2)
                    Button(stringResource(R.string.pair_use_code)) { challenge = null; secret = ""; code = ""; error = null; byCode = true }
                }
            }
        }
        chosen != null -> {
            val who = chosen!!
            LaunchedEffect(who.account_id) { runCatching { first.requestFocus() } }
            SignInFrame(who.display_name, null) {
                val quick = "quick_code" in who.unlock_methods
                Field(secret, { secret = it }, stringResource(if (quick) R.string.login_quick_code else R.string.login_password), Modifier.focusRequester(first),
                    secret = true, keyboard = if (quick) KeyboardType.NumberPassword else KeyboardType.Password, done = true, onDone = submit, down = action)
                Spacer(Modifier.height(28.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                    Button(stringResource(R.string.login_action), Modifier.focusRequester(action), kind = ButtonKind.Contrast, onClick = submit)
                    Button(stringResource(R.string.login_other)) { chosen = null; secret = ""; error = null }
                    Button(stringResource(R.string.reset_forgot)) { forgot = true; secret = ""; error = null }
                }
                error?.let { Spacer(Modifier.height(24.dp)); T(errorText(it), Type.Label, Tok.Danger) }
            }
        }
        !typed -> SignInFrame(stringResource(R.string.login_who), null) {
            Row(horizontalArrangement = Arrangement.spacedBy(28.dp)) {
                known.forEachIndexed { i, a -> AccountFace(a, i == 0) { chosen = a; secret = "" } }
                AccountFace(null, known.isEmpty()) { typed = true }
            }
        }
        !checked -> Unit
        byCode -> SignInFrame(stringResource(R.string.pair_title), stringResource(R.string.pair_detail), width = 1340.dp) {
            PairingPane(api, session.server.orEmpty(), device, onSigned = { reply ->
                Replies.clear()
                nav.reset()
                session.signedIn(reply)
            }, onPassword = { byCode = false })
        }
        else -> {
            LaunchedEffect(Unit) { runCatching { first.requestFocus() } }
            SignInFrame(stringResource(R.string.login_title), session.server) {
                Field(email, { email = it }, stringResource(R.string.login_email), Modifier.focusRequester(first), keyboard = KeyboardType.Email)
                Spacer(Modifier.height(20.dp))
                Field(secret, { secret = it }, stringResource(R.string.login_password), secret = true, keyboard = KeyboardType.Password, done = true, onDone = submit, down = action)
                Spacer(Modifier.height(28.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                    Button(stringResource(if (busy) R.string.login_busy else R.string.login_action), Modifier.focusRequester(action), kind = ButtonKind.Contrast, onClick = submit)
                    Button(stringResource(R.string.pair_use_code)) { byCode = true; error = null }
                    Button(stringResource(R.string.reset_forgot)) { forgot = true; secret = ""; error = null }
                    Button(stringResource(R.string.login_change_server)) { session.forgetServer() }
                }
                error?.let { Spacer(Modifier.height(24.dp)); T(errorText(it), Type.Label, Tok.Danger) }
            }
        }
    }
}

/**
 * A forgotten password (ADR 0056), as the web's /mot-de-passe: who gives a code, the code (dashes, spaces and case do not
 * matter), whose account it opens, then the new password, which signs this TV in.
 */
@Composable
private fun ResetPane(
    api: dev.protoflix.core.api.Api,
    device: DeviceInfo,
    onSigned: (dev.protoflix.core.api.LoginResponse) -> Unit,
    onSecondFactor: (String) -> Unit,
    onBack: () -> Unit,
) {
    val scope = rememberCoroutineScope()
    var code by remember { mutableStateOf("") }
    var info by remember { mutableStateOf<dev.protoflix.core.api.PasswordResetInfo?>(null) }
    var password by remember { mutableStateOf("") }
    var confirm by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    // What went wrong: the server's refusal, or the two passwords that differ (null for the refusal).
    var error by remember { mutableStateOf<Throwable?>(null) }
    var mismatch by remember { mutableStateOf(false) }
    val say: @Composable (Throwable) -> String = { e ->
        if ((e as? ApiError)?.code == "password_reset_invalid") stringResource(R.string.reset_invalid) else errorText(e)
    }
    val first = remember { FocusRequester() }
    val action = remember { FocusRequester() }
    val found = info
    LaunchedEffect(found == null) { runCatching { first.requestFocus() } }
    if (found == null) {
        val check: () -> Unit = check@{
            if (busy || dev.protoflix.core.api.normalizeResetCode(code).length != dev.protoflix.core.api.RESET_CODE_LENGTH) return@check
            busy = true; error = null
            scope.launch {
                try {
                    info = api.lookupPasswordReset(code)
                } catch (e: kotlinx.coroutines.CancellationException) {
                    throw e
                } catch (e: Exception) {
                    error = e
                }
                busy = false
            }
        }
        SignInFrame(stringResource(R.string.reset_title), stringResource(R.string.reset_lead), width = 1100.dp) {
            T(stringResource(R.string.reset_member), Type.Label, Tok.TextSecondary, maxLines = 3)
            Spacer(Modifier.height(12.dp))
            T(stringResource(R.string.reset_admin), Type.Label, Tok.TextSecondary, maxLines = 3)
            T("sudo protoflix account reset-password …", Type.Small, Tok.TextMuted, maxLines = 1)
            Spacer(Modifier.height(28.dp))
            Field(code, { code = it.take(40); error = null }, stringResource(R.string.reset_code), Modifier.focusRequester(first), done = true, onDone = check, down = action)
            Spacer(Modifier.height(28.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                Button(stringResource(if (busy) R.string.login_busy else R.string.reset_check), Modifier.focusRequester(action), kind = ButtonKind.Contrast, onClick = check)
                Button(stringResource(R.string.reset_back), onClick = onBack)
            }
            error?.let { Spacer(Modifier.height(24.dp)); T(say(it), Type.Label, Tok.Danger) }
        }
    } else {
        val save: () -> Unit = save@{
            if (busy || password.length < 8) return@save
            if (password != confirm) { mismatch = true; return@save }
            busy = true; error = null
            scope.launch {
                try {
                    onSigned(api.redeemPasswordReset(code, password, device))
                } catch (e: kotlinx.coroutines.CancellationException) {
                    throw e
                } catch (e: ApiError) {
                    when {
                        e.code == "second_factor_required" && e.challenge != null -> onSecondFactor(e.challenge!!)
                        e.code == "password_reset_invalid" -> { info = null; error = e }
                        else -> error = e
                    }
                } catch (e: Exception) {
                    error = e
                }
                busy = false
            }
        }
        SignInFrame(stringResource(R.string.reset_for, found.display_name.ifBlank { found.email }), stringResource(R.string.reset_lead_new), width = 1100.dp) {
            Field(password, { password = it; error = null; mismatch = false }, stringResource(R.string.reset_password), Modifier.focusRequester(first), secret = true, keyboard = KeyboardType.Password)
            Spacer(Modifier.height(20.dp))
            Field(confirm, { confirm = it; error = null; mismatch = false }, stringResource(R.string.reset_confirm), secret = true, keyboard = KeyboardType.Password, done = true, onDone = save, down = action)
            Spacer(Modifier.height(28.dp))
            Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                Button(stringResource(if (busy) R.string.login_busy else R.string.reset_save), Modifier.focusRequester(action), kind = ButtonKind.Contrast, onClick = save)
                Button(stringResource(R.string.reset_back), onClick = onBack)
            }
            if (mismatch) { Spacer(Modifier.height(24.dp)); T(stringResource(R.string.reset_mismatch), Type.Label, Tok.Danger) }
            error?.let { Spacer(Modifier.height(24.dp)); T(say(it), Type.Label, Tok.Danger) }
        }
    }
}

@Composable
private fun AccountFace(account: DeviceAccount?, default: Boolean, onClick: () -> Unit) {
    val hue = account?.color?.let { runCatching { Color(android.graphics.Color.parseColor(it)) }.getOrNull() } ?: Tok.Surface3
    Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.width(170.dp).liftFocus()) {
        Box(
            Modifier
                .tvPress(if (account != null) "account:${account.account_id}" else "account:other", default, radius = 70.dp, grow = 1.08f, onClick = onClick)
                .size(140.dp)
                .clip(CircleShape)
                .background(hue),
            contentAlignment = Alignment.Center,
        ) { T(account?.display_name?.take(1)?.uppercase() ?: "+", Type.H1) }
        Spacer(Modifier.height(16.dp))
        T(account?.display_name ?: stringResource(R.string.login_other), Type.Label, Tok.TextSecondary, maxLines = 1)
    }
}

/**
 * The server known over HTTPS does not answer there, and its proof came from a plain HTTP address of this network
 * (audit of December 2026, D1). At home it is the server; elsewhere it may be someone relaying to it: the viewer says.
 */
@Composable
fun PlainHttpScreen() {
    val session = LocalSession.current
    val guard = LocalContext.current.app.guard
    val first = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { first.requestFocus() } }
    BackHandler { session.refuseToMove() }
    SignInFrame(stringResource(R.string.plain_http_title), stringResource(R.string.plain_http_detail, session.server.orEmpty(), session.offered.orEmpty())) {
        Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            Button(stringResource(R.string.plain_http_refuse), Modifier.focusRequester(first), kind = ButtonKind.Contrast) { session.refuseToMove() }
            Button(stringResource(R.string.plain_http_agree)) { guard.agreeToMove() }
        }
    }
}

/**
 * Another key answers at the remembered address (audit V1, 6.6): the TV sent it nothing, neither its session nor a
 * password. Trying again, signing in again (the server was reinstalled: its new key is pinned), or forgetting it.
 */
@Composable
fun ServerChangedScreen() {
    val session = LocalSession.current
    val guard = LocalContext.current.app.guard
    val first = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { first.requestFocus() } }
    SignInFrame(stringResource(R.string.server_changed_title), stringResource(R.string.server_changed_detail, session.server?.substringAfter("://").orEmpty())) {
        Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
            Button(stringResource(R.string.server_changed_retry), Modifier.focusRequester(first), kind = ButtonKind.Contrast) { guard.retry() }
            Button(stringResource(R.string.server_changed_sign_in)) { guard.acceptNewServer() }
            Button(stringResource(R.string.login_change_server)) { session.forgetServer() }
        }
    }
}
