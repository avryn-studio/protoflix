package dev.protoflix.mobile.screens

import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.PasswordResetInfo
import dev.protoflix.core.api.RESET_CODE_LENGTH
import dev.protoflix.core.api.lookupPasswordReset
import dev.protoflix.core.api.normalizeResetCode
import dev.protoflix.core.api.redeemPasswordReset
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.error_rate_limited
import dev.protoflix.mobile.res.reset_admin_command
import dev.protoflix.mobile.res.reset_admin_text
import dev.protoflix.mobile.res.reset_admin_title
import dev.protoflix.mobile.res.reset_back
import dev.protoflix.mobile.res.reset_check
import dev.protoflix.mobile.res.reset_code
import dev.protoflix.mobile.res.reset_confirm
import dev.protoflix.mobile.res.reset_invalid
import dev.protoflix.mobile.res.reset_lead
import dev.protoflix.mobile.res.reset_lead_new
import dev.protoflix.mobile.res.reset_member_text
import dev.protoflix.mobile.res.reset_member_title
import dev.protoflix.mobile.res.reset_mismatch
import dev.protoflix.mobile.res.reset_password
import dev.protoflix.mobile.res.reset_save
import dev.protoflix.mobile.res.reset_title
import dev.protoflix.mobile.res.reset_for
import dev.protoflix.mobile.res.sign_in_forgot
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.errorMessage
import dev.protoflix.mobile.ui.forgetReplies
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

/** The link under a password field: « Mot de passe oublié ? ». */
@Composable
internal fun ForgotButton(onClick: () -> Unit) {
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.sign_in_forgot), onClick, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
}

/**
 * A forgotten password (ADR 0056), as the web's /mot-de-passe: who gives a code (the administrator for a member, the
 * server's command for the administrator), the code, whose account it opens, then the new password, which signs in.
 */
@Composable
internal fun PasswordResetStep(onBack: () -> Unit) {
    val session = LocalSession.current
    val scope = rememberCoroutineScope()
    var code by remember { mutableStateOf("") }
    var info by remember { mutableStateOf<PasswordResetInfo?>(null) }
    var password by remember { mutableStateOf("") }
    var confirm by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    // The account asks for its authenticator's code too: the new password is saved, the second step signs in.
    var challenge by remember { mutableStateOf<String?>(null) }

    challenge?.let { c ->
        SecondFactorStep(c, onExpired = { onBack() }, onBack = onBack)
        return
    }

    suspend fun say(e: Throwable): String = when {
        e is ApiError && e.code == "password_reset_invalid" -> getString(Res.string.reset_invalid)
        e is ApiError && e.status == 429 -> getString(Res.string.error_rate_limited)
        else -> errorMessage(e)
    }

    val found = info
    if (found == null) {
        val ready = normalizeResetCode(code).length == RESET_CODE_LENGTH
        val check: () -> Unit = check@{
            if (!ready || busy) return@check
            busy = true; error = null
            scope.launch {
                try {
                    info = session.api?.lookupPasswordReset(code)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    error = say(e)
                }
                busy = false
            }
        }
        T(stringResource(Res.string.reset_title), Type.Hero)
        Spacer(Modifier.height(Tok.Sp2))
        T(stringResource(Res.string.reset_lead), Type.Body, Tok.TextSecondary)
        Spacer(Modifier.height(Tok.Sp5))
        T(stringResource(Res.string.reset_member_title), Type.Label)
        T(stringResource(Res.string.reset_member_text), Type.Body, Tok.TextSecondary)
        Spacer(Modifier.height(Tok.Sp4))
        T(stringResource(Res.string.reset_admin_title), Type.Label)
        T(stringResource(Res.string.reset_admin_text), Type.Body, Tok.TextSecondary)
        T(stringResource(Res.string.reset_admin_command), Type.Caption, Tok.TextMuted)
        Spacer(Modifier.height(Tok.Sp6))
        Field(
            stringResource(Res.string.reset_code), code, { code = it.take(40); error = null },
            keyboard = KeyboardType.Ascii, ime = ImeAction.Done, onDone = check, error = error, placeholder = "K7QM-2XPA-9RTV",
        )
        Spacer(Modifier.height(Tok.Sp6))
        Button(stringResource(Res.string.reset_check), check, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = ready, busy = busy)
    } else {
        val ready = password.length >= 8 && confirm.isNotEmpty()
        val save: () -> Unit = save@{
            if (!ready || busy) return@save
            if (password != confirm) {
                scope.launch { error = getString(Res.string.reset_mismatch) }
                return@save
            }
            busy = true; error = null
            scope.launch {
                try {
                    val api = session.api ?: return@launch
                    val reply = api.redeemPasswordReset(code, password, session.device)
                    forgetReplies()
                    session.signedIn(reply)
                } catch (e: CancellationException) {
                    throw e
                } catch (e: ApiError) {
                    if (e.code == "second_factor_required" && e.challenge != null) challenge = e.challenge
                    else if (e.code == "password_reset_invalid") { info = null; error = say(e) }
                    else error = say(e)
                } catch (e: Exception) {
                    error = say(e)
                }
                busy = false
            }
        }
        T(found.email, Type.Caption, Tok.TextMuted)
        T(stringResource(Res.string.reset_for, found.display_name.ifBlank { found.email }), Type.Hero)
        Spacer(Modifier.height(Tok.Sp2))
        T(stringResource(Res.string.reset_lead_new), Type.Body, Tok.TextSecondary)
        Spacer(Modifier.height(Tok.Sp6))
        Field(stringResource(Res.string.reset_password), password, { password = it; error = null }, keyboard = KeyboardType.Password, password = true)
        Spacer(Modifier.height(Tok.Sp4))
        Field(
            stringResource(Res.string.reset_confirm), confirm, { confirm = it; error = null },
            keyboard = KeyboardType.Password, password = true, ime = ImeAction.Done, onDone = save, error = error,
        )
        Spacer(Modifier.height(Tok.Sp6))
        Button(stringResource(Res.string.reset_save), save, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = ready, busy = busy)
    }
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.reset_back), onBack, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
}
