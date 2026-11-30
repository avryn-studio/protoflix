package dev.protoflix.mobile.screens

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.licenses_lead
import dev.protoflix.mobile.res.licenses_title
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import org.jetbrains.compose.resources.stringResource

/**
 * What the app carries from others (ADR 0042): FFmpeg's audio and video decoders under the LGPL, which asks that its notice
 * and its licence travel with it, and that it can be built again (the build is in the ProtoFlix repository).
 */
@Composable
fun LicensesScreen() {
    val nav = LocalNav.current
    val platform = LocalPlatform.current
    val texts = remember { platform.licenses() }
    LazyColumn(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars), contentPadding = PaddingValues(bottom = Tok.Sp10)) {
        item(key = "head") {
            Row(Modifier.padding(start = Tok.Sp2, top = Tok.Sp2, end = Tok.Gutter), verticalAlignment = Alignment.CenterVertically) {
                IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
                T(stringResource(Res.string.licenses_title), Type.Title)
            }
            T(stringResource(Res.string.licenses_lead), Type.Body, Tok.TextSecondary, Modifier.padding(horizontal = Tok.Gutter, vertical = Tok.Sp3))
        }
        texts.forEach { (name, text) ->
            item(key = name) {
                var open by remember { mutableStateOf(name.endsWith("-build")) }
                Column(Modifier.fillMaxWidth().clickable(role = Role.Button) { open = !open }.padding(horizontal = Tok.Gutter, vertical = Tok.Sp3)) {
                    // "ffmpeg-build" says what was built and where its sources are; "ffmpeg" is the licence's text.
                    T(if (name.endsWith("-build")) "FFmpeg" else "Licence (${name.uppercase()})", Type.Label)
                    Spacer(Modifier.height(Tok.Sp1))
                    T(text, Type.Caption, Tok.TextMuted, maxLines = if (open) Int.MAX_VALUE else 3)
                }
            }
        }
    }
}
