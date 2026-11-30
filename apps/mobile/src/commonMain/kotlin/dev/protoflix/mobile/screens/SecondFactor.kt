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
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.error_rate_limited
import dev.protoflix.mobile.res.second_factor_action
import dev.protoflix.mobile.res.second_factor_code
import dev.protoflix.mobile.res.second_factor_invalid
import dev.protoflix.mobile.res.second_factor_lead
import dev.protoflix.mobile.res.second_factor_lead_recovery
import dev.protoflix.mobile.res.second_factor_recovery
import dev.protoflix.mobile.res.second_factor_recovery_code
import dev.protoflix.mobile.res.second_factor_title
import dev.protoflix.mobile.res.second_factor_use_app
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

/**
 * The second step of a sign-in by password, for an account with two-step sign-in (ADR 0060): the 6 digits of its
 * authenticator app, or one of its recovery codes. A wrong code is said and tried again; a challenge gone (5 minutes,
 * or 5 wrong codes) goes back to the password, with why.
 */
@Composable
internal fun SecondFactorStep(challenge: String, onExpired: (ApiError) -> Unit, onBack: () -> Unit) {
    val session = LocalSession.current
    val scope = rememberCoroutineScope()
    var recovery by remember { mutableStateOf(false) }
    var code by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val ready = if (recovery) code.count { it.isLetterOrDigit() } >= 8 else code.length == 6

    val submit: () -> Unit = submit@{
        if (!ready || busy) return@submit
        busy = true
        error = null
        scope.launch {
            try {
                val api = session.api ?: return@launch
                val reply = api.secondFactor(challenge, code)
                forgetReplies()
                session.signedIn(reply)
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiError) {
                when {
                    e.code == "second_factor_expired" -> onExpired(e)
                    e.code == "second_factor_invalid" -> error = getString(Res.string.second_factor_invalid)
                    e.status == 429 -> error = getString(Res.string.error_rate_limited)
                    else -> error = errorMessage(e)
                }
                code = ""
            } catch (e: Exception) {
                error = errorMessage(e)
            }
            busy = false
        }
    }

    T(stringResource(Res.string.second_factor_title), Type.Hero)
    Spacer(Modifier.height(Tok.Sp2))
    T(stringResource(if (recovery) Res.string.second_factor_lead_recovery else Res.string.second_factor_lead), Type.Body, Tok.TextSecondary)
    Spacer(Modifier.height(Tok.Sp6))
    if (recovery) {
        Field(
            stringResource(Res.string.second_factor_recovery_code), code, { code = it.take(20); error = null },
            keyboard = KeyboardType.Ascii, ime = ImeAction.Done, onDone = submit, error = error,
        )
    } else {
        Field(
            stringResource(Res.string.second_factor_code), code, { v -> code = v.filter { it.isDigit() }.take(6); error = null },
            keyboard = KeyboardType.NumberPassword, ime = ImeAction.Done, onDone = submit, error = error,
        )
    }
    Spacer(Modifier.height(Tok.Sp6))
    Button(stringResource(Res.string.second_factor_action), submit, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = ready, busy = busy)
    Spacer(Modifier.height(Tok.Sp2))
    Button(
        stringResource(if (recovery) Res.string.second_factor_use_app else Res.string.second_factor_recovery),
        { recovery = !recovery; code = ""; error = null }, Modifier.fillMaxWidth(),
    )
    Spacer(Modifier.height(Tok.Sp2))
    Button(stringResource(Res.string.back), onBack, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
}
