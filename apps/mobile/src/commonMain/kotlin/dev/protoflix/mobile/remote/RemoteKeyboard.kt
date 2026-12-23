package dev.protoflix.mobile.remote

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.Api
import dev.protoflix.core.remote.RemoteCommand
import dev.protoflix.core.remote.RemoteTyping
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.remote_type_any
import dev.protoflix.mobile.res.remote_type_clear
import dev.protoflix.mobile.res.remote_type_in
import dev.protoflix.mobile.res.remote_type_search
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalFont
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.conflate
import org.jetbrains.compose.resources.stringResource

/**
 * This phone's keyboard in any app of the TV: what is typed here goes at once into the field open there, letters taken
 * back included. [pressed] counts the remote's keys: after one, the field may be another, and typing starts afresh.
 */
@Composable
internal fun TypeAnywhere(api: Api, deviceId: String, waiting: Boolean, search: String?, pressed: Int, onClose: () -> Unit) {
    val keys = LocalSoftwareKeyboardController.current
    val focus = remember { FocusRequester() }
    var text by remember(pressed) { mutableStateOf(TextFieldValue("")) }
    val sending = remember { kotlinx.coroutines.channels.Channel<RemoteCommand>(kotlinx.coroutines.channels.Channel.CONFLATED) }
    // One after the other: the server works out what changed since the last.
    LaunchedEffect(deviceId) { for (c in sending) { Cast.send(api, deviceId, c); delay(100) } }
    // The field closed on the TV: so does this one, unless an app's own search takes its place.
    LaunchedEffect(waiting, search) { text = TextFieldValue(""); if (!waiting && search == null) onClose() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus(); keys?.show() } }
    TypingRow(if (!waiting && search != null) stringResource(Res.string.remote_type_in, search) else stringResource(Res.string.remote_type_any), text, focus,
        if (waiting) ImeAction.Done else ImeAction.Search, { v ->
        val changed = v.text != text.text
        text = v
        if (changed && waiting) sending.trySend(RemoteCommand("text", text = v.text, system = true))
    }) {
        keys?.hide()
        val said = text.text
        sending.tryReceive() // the last letters go with Enter
        Cast.push(api, deviceId, RemoteCommand("text", text = said, submit = true, system = true)) // the row closes meanwhile
        text = TextFieldValue("")
        onClose()
    }
}

/**
 * This phone's keyboard, for the TV: into the field open there as it is typed; when none is, a search once confirmed
 * (a film that plays is not left for a letter).
 */
@Composable
internal fun TypeOnTv(api: Api, deviceId: String, typing: RemoteTyping?, asked: Boolean, onClose: () -> Unit) {
    val keys = LocalSoftwareKeyboardController.current
    val focus = remember { FocusRequester() }
    var text by remember { mutableStateOf(TextFieldValue("")) }
    var typedAt by remember { mutableLongStateOf(0L) }
    val field by rememberUpdatedState(typing)
    // A field opened on the TV shows here at once; another one, or letters added there, replace what is shown.
    LaunchedEffect(typing?.id, typing?.text) {
        val t = typing?.text ?: return@LaunchedEffect
        if (t != text.text && Cast.now() - typedAt > 1_500) text = TextFieldValue(t, TextRange(t.length))
    }
    // One after the other, the last wins: letters sent side by side could arrive in another order.
    LaunchedEffect(deviceId) {
        snapshotFlow { text.text to typedAt }.conflate().collect { (now, at) ->
            val f = field
            if (at > 0L && f != null && f.text != now) Cast.send(api, deviceId, RemoteCommand.text(now))
            delay(150)
        }
    }
    LaunchedEffect(asked) { if (asked) runCatching { focus.requestFocus(); keys?.show() } }
    val submit = {
        keys?.hide()
        val said = text.text.trim()
        if (said.isNotEmpty()) Cast.push(api, deviceId, RemoteCommand.text(said, submit = true))
        onClose()
    }
    TypingRow(typing?.label?.ifBlank { null } ?: stringResource(Res.string.remote_type_search), text, focus, ImeAction.Search, { v -> text = v; typedAt = Cast.now() }, submit)
}

@Composable
private fun TypingRow(hint: String, text: TextFieldValue, focus: FocusRequester, ime: ImeAction, onChange: (TextFieldValue) -> Unit, onDone: () -> Unit) {
    Row(
        Modifier.fillMaxWidth().clip(Tok.RLg).background(Tok.Surface2).padding(start = Tok.Sp3),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(RemoteIcons.Keyboard, size = 22.dp, tint = Tok.TextSecondary)
        Spacer(Modifier.width(Tok.Sp3))
        Box(Modifier.weight(1f).padding(vertical = Tok.Sp4), contentAlignment = Alignment.CenterStart) {
            if (text.text.isEmpty()) T(hint, Type.Large, Tok.TextDim, maxLines = 1)
            BasicTextField(
                text, { v -> onChange(v.copy(text = v.text.take(500))) },
                Modifier.fillMaxWidth().focusRequester(focus),
                singleLine = true,
                textStyle = Type.Large.copy(color = Tok.Text, fontFamily = LocalFont.current),
                cursorBrush = SolidColor(Tok.ToneMark),
                keyboardOptions = KeyboardOptions(imeAction = ime),
                keyboardActions = KeyboardActions(onAny = { onDone() }),
            )
        }
        if (text.text.isNotEmpty()) IconButton(Icons.X, stringResource(Res.string.remote_type_clear), { onChange(TextFieldValue("")) })
    }
}
