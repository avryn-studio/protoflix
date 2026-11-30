package dev.protoflix.mobile.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.InvitationInfo
import dev.protoflix.core.api.InvitationRef
import dev.protoflix.core.api.acceptInvitation
import dev.protoflix.core.api.lookupInvitation
import dev.protoflix.core.api.originOf
import dev.protoflix.core.api.parseInvitation
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.account_color_n
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.invite_color
import dev.protoflix.mobile.res.invite_continue
import dev.protoflix.mobile.res.invite_have
import dev.protoflix.mobile.res.invite_join
import dev.protoflix.mobile.res.invite_lead
import dev.protoflix.mobile.res.invite_link
import dev.protoflix.mobile.res.invite_link_lead
import dev.protoflix.mobile.res.invite_link_title
import dev.protoflix.mobile.res.invite_name
import dev.protoflix.mobile.res.invite_need_link
import dev.protoflix.mobile.res.invite_not_found
import dev.protoflix.mobile.res.invite_on
import dev.protoflix.mobile.res.invite_password
import dev.protoflix.mobile.res.invite_title
import dev.protoflix.mobile.res.sign_in_email
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.accountColor
import dev.protoflix.mobile.ui.errorMessage
import dev.protoflix.mobile.ui.forgetReplies
import dev.protoflix.mobile.ui.press
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

/*
 * Joining a server by an invitation (the web's /invitation/:code): its link or code, what it is, then the account it
 * creates, signed in on this phone at once. A link says its server, so it works before any server is chosen; a bare
 * code needs the server already chosen.
 */

/** Opens the invitation step of the sign-in screen; null where the screen does not offer it. */
internal val LocalOpenInvite = staticCompositionLocalOf<(() -> Unit)?> { null }

/** The way in, under the other ways to sign in. */
@Composable
internal fun InviteEntry() {
    val open = LocalOpenInvite.current ?: return
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.invite_have), open, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost, icon = Icons.Users)
}

private val EMAIL = Regex(".+@.+\\..+")

@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun InviteStep(onBack: () -> Unit) {
    val session = LocalSession.current
    val scope = rememberCoroutineScope()
    var text by remember { mutableStateOf("") }
    var found by remember { mutableStateOf<Pair<InvitationRef, InvitationInfo>?>(null) }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }

    val f = found
    if (f == null) {
        val needLink = stringResource(Res.string.invite_need_link)
        val notFound = stringResource(Res.string.invite_not_found)
        val look: () -> Unit = look@{
            if (busy) return@look
            val ref = parseInvitation(text)
            val server = ref?.server ?: session.server
            if (ref == null || server == null) {
                error = needLink
                return@look
            }
            busy = true; error = null
            scope.launch {
                try {
                    found = ref.copy(server = server) to session.api(server).lookupInvitation(ref.code)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    error = if (e is ApiError && e.status in setOf(404, 410)) notFound else errorMessage(e)
                }
                busy = false
            }
        }
        T(stringResource(Res.string.invite_link_title), Type.Hero)
        Spacer(Modifier.height(Tok.Sp2))
        T(stringResource(Res.string.invite_link_lead), Type.Body, Tok.TextSecondary)
        Spacer(Modifier.height(Tok.Sp6))
        Field(
            stringResource(Res.string.invite_link), text, { text = it; error = null },
            keyboard = KeyboardType.Uri, ime = ImeAction.Go, onDone = look, error = error,
        )
        Spacer(Modifier.height(Tok.Sp4))
        Button(stringResource(Res.string.invite_continue), look, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = text.isNotBlank(), busy = busy)
        Spacer(Modifier.height(Tok.Sp2))
        Button(stringResource(Res.string.back), onBack, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
        return
    }

    val (ref, info) = f
    val server = ref.server!!
    var name by remember { mutableStateOf("") }
    var email by remember { mutableStateOf("") }
    var password by remember { mutableStateOf("") }
    var hue by remember { mutableStateOf(Hues[5]) }
    val ready = name.isNotBlank() && EMAIL.matches(email.trim()) && password.length >= 8
    val join: () -> Unit = join@{
        if (!ready || busy) return@join
        busy = true; error = null
        scope.launch {
            try {
                val reply = session.api(server).acceptInvitation(ref.code, name.trim(), email.trim(), password, hue, session.device)
                forgetReplies()
                if (session.server?.let { originOf(it) } != originOf(server)) session.connect(server)
                session.signedIn(reply)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = errorMessage(e)
                busy = false
            }
        }
    }

    // The account as it will look: its initial on its colour, as the web draws it.
    Box(Modifier.size(56.dp).background(accountColor(hue) ?: Tok.Surface3, Tok.RPill), contentAlignment = Alignment.Center) {
        T(name.trim().take(1).uppercase().ifEmpty { "?" }, Type.Heading, Color.White)
    }
    Spacer(Modifier.height(Tok.Sp4))
    T(stringResource(Res.string.invite_on, originOf(server) ?: server, roleName(info.role)), Type.Caption, Tok.TextMuted)
    Spacer(Modifier.height(Tok.Sp1))
    T(stringResource(Res.string.invite_title), Type.Hero)
    Spacer(Modifier.height(Tok.Sp2))
    T(stringResource(Res.string.invite_lead), Type.Body, Tok.TextSecondary)
    info.welcome?.message?.takeIf { it.isNotBlank() }?.let { m ->
        Spacer(Modifier.height(Tok.Sp4))
        // The admin's word to newcomers (the welcome module), as they wrote it.
        T(m, Type.Body, Tok.Text, Modifier.fillMaxWidth().clip(Tok.RMd).background(Tok.Surface2).padding(Tok.Sp3))
    }
    Spacer(Modifier.height(Tok.Sp6))
    Field(stringResource(Res.string.invite_name), name, { name = it.take(64); error = null })
    Spacer(Modifier.height(Tok.Sp4))
    Field(stringResource(Res.string.sign_in_email), email, { email = it; error = null }, keyboard = KeyboardType.Email)
    Spacer(Modifier.height(Tok.Sp4))
    Field(
        stringResource(Res.string.invite_password), password, { password = it; error = null },
        keyboard = KeyboardType.Password, password = true, ime = ImeAction.Done, onDone = join, error = error,
    )
    Spacer(Modifier.height(Tok.Sp5))
    T(stringResource(Res.string.invite_color), Type.Label, Tok.TextSecondary)
    Spacer(Modifier.height(Tok.Sp3))
    FlowRow(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2), verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        Hues.forEachIndexed { i, h ->
            val on = hue == h
            Box(
                Modifier.size(34.dp).clip(Tok.RPill)
                    .then(if (on) Modifier.border(2.dp, Tok.Text, Tok.RPill) else Modifier)
                    .padding(if (on) 3.dp else 0.dp).clip(Tok.RPill).background(accountColor(h) ?: Color.Gray)
                    .press(stringResource(Res.string.account_color_n, i + 1), role = Role.RadioButton) { hue = h },
                contentAlignment = Alignment.Center,
            ) {
                if (on) Icon(Icons.Check, size = 16.dp, tint = Color.White)
            }
        }
    }
    Spacer(Modifier.height(Tok.Sp6))
    Button(stringResource(Res.string.invite_join), join, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = ready, busy = busy)
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.back), { found = null; error = null }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
}
