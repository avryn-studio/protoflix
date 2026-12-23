package dev.protoflix.mobile

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.plain_http_agree
import dev.protoflix.mobile.res.plain_http_detail
import dev.protoflix.mobile.res.plain_http_refuse
import dev.protoflix.mobile.res.plain_http_title
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import org.jetbrains.compose.resources.stringResource

/**
 * The server known over HTTPS does not answer there, and its proof came from a plain HTTP address of this network
 * (audit of December 2026, D1). At home it is the server; elsewhere it may be someone relaying to it: the person says.
 * Over every page, the player too: nothing more comes from the server until the answer.
 */
@Composable
internal fun MoveQuestion() {
    val session = LocalSession.current
    val to = session.offered ?: return
    SystemBack(enabled = true, onBack = session::refuseToMove)
    Box(
        Modifier.fillMaxSize().background(Tok.Bg.copy(alpha = 0.7f)).clickable(remember { MutableInteractionSource() }, null) {}
            .windowInsetsPadding(WindowInsets.safeDrawing),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            Modifier.widthIn(max = 440.dp).padding(Tok.Sp4).fillMaxWidth().background(Tok.FloatBg, Tok.RXl).padding(Tok.Sp6)
                .verticalScroll(rememberScrollState()),
        ) {
            T(stringResource(Res.string.plain_http_title), Type.Heading)
            Spacer(Modifier.height(Tok.Sp2))
            T(stringResource(Res.string.plain_http_detail, session.server.orEmpty(), to), Type.Body, Tok.TextSecondary)
            Spacer(Modifier.height(Tok.Sp6))
            Button(stringResource(Res.string.plain_http_refuse), session::refuseToMove, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast)
            Spacer(Modifier.height(Tok.Sp2))
            Button(stringResource(Res.string.plain_http_agree), session::agreeToMove, Modifier.fillMaxWidth())
        }
    }
}
