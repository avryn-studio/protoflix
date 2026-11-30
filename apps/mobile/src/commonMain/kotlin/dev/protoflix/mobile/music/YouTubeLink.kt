package dev.protoflix.mobile.music

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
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
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.YtLink
import dev.protoflix.core.api.ytLink
import dev.protoflix.core.api.ytLinkStart
import dev.protoflix.core.api.ytUnlink
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.cancel
import dev.protoflix.mobile.res.yt_connect
import dev.protoflix.mobile.res.yt_link
import dev.protoflix.mobile.res.yt_link_again
import dev.protoflix.mobile.res.yt_link_asking
import dev.protoflix.mobile.res.yt_link_failed
import dev.protoflix.mobile.res.yt_link_open
import dev.protoflix.mobile.res.yt_link_resume
import dev.protoflix.mobile.res.yt_link_steps
import dev.protoflix.mobile.res.yt_link_terms
import dev.protoflix.mobile.res.yt_link_title
import dev.protoflix.mobile.res.yt_link_tv_name
import dev.protoflix.mobile.res.yt_link_until
import dev.protoflix.mobile.res.yt_link_what
import dev.protoflix.mobile.res.yt_no_account
import dev.protoflix.mobile.res.yt_unlink
import dev.protoflix.mobile.res.yt_unlink_text
import dev.protoflix.mobile.res.yt_unlink_title
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Confirm
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.stringResource
import kotlin.time.Clock
import kotlin.time.ExperimentalTime
import kotlin.time.Instant

/*
 * The account's own YouTube account (ADR 0059), as the web offers it: linked by a code typed on google.com/device,
 * for the account's own suggestions, history, liked songs and playlists only. The sound still comes through the
 * module's account, and nothing is written to theirs. With a module that does not know it (before 1.0.9), the
 * administrator keeps the way to the module's own sign-in, as before.
 */

private const val DEVICE_PAGE = "https://www.google.com/device"

/** Under the suggestions' intro: link, or unlink; [openModule] opens the module's own sign-in page. */
@Composable
internal fun OwnAccount(api: Api, admin: Boolean, account: Boolean, openModule: () -> Unit) {
    var link by remember { mutableStateOf<YtLink?>(null) }
    var old by remember { mutableStateOf(false) }
    var open by remember { mutableStateOf(false) }
    var unlinking by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    LaunchedEffect(Unit) {
        runCatching { api.ytLink() }.onSuccess {
            link = it
            old = it == null
        }
    }
    val st = link
    val under = st != null && !st.linked && (st.asking || st.code != null || st.error != null)
    val waiting = st != null && !st.linked && (st.asking || (st.code != null && st.error == null))
    // Read again while a link is under way; once linked, the suggestions are drawn from it.
    LaunchedEffect(open, waiting) {
        if (!open && !waiting) return@LaunchedEffect
        while (true) {
            delay(3000)
            val now = runCatching { api.ytLink() }.getOrNull() ?: continue
            if (now.linked && link?.linked == false) {
                open = false
                YtGetting.fresh++
            }
            link = now
        }
    }

    if (old) {
        if (admin && !account) {
            Spacer(Modifier.height(Tok.Sp4))
            Column(Modifier.padding(horizontal = Tok.Gutter).fillMaxWidth().clip(Tok.RLg).background(Tok.Surface2).padding(Tok.Sp4)) {
                T(stringResource(Res.string.yt_no_account), Type.Small, Tok.TextSecondary)
                Spacer(Modifier.height(Tok.Sp3))
                Button(stringResource(Res.string.yt_connect), openModule, icon = Icons.User)
            }
        }
        return
    }
    if (st == null) return
    Spacer(Modifier.height(Tok.Sp3))
    Row(Modifier.padding(horizontal = Tok.Gutter)) {
        if (st.linked) {
            Button(stringResource(Res.string.yt_unlink), { unlinking = true }, kind = ButtonKind.Ghost, icon = Icons.LogOut)
        } else {
            Button(stringResource(if (under) Res.string.yt_link_resume else Res.string.yt_link), {
                open = true
                if (!under) scope.launch { runCatching { api.ytLinkStart() }.onSuccess { link = it } }
            }, icon = Icons.User)
        }
    }
    if (open && !st.linked) {
        LinkDialog(st, onAgain = { scope.launch { runCatching { api.ytLinkStart() }.onSuccess { link = it } } }) {
            open = false
            scope.launch { runCatching { api.ytUnlink() }.onSuccess { link = it } }
        }
    }
    if (unlinking) {
        Confirm(
            stringResource(Res.string.yt_unlink_title), stringResource(Res.string.yt_unlink_text), stringResource(Res.string.yt_unlink),
            onConfirm = {
                scope.launch {
                    runCatching { api.ytUnlink() }.onSuccess {
                        link = it
                        YtGetting.fresh++
                    }
                }
            },
            onDismiss = { unlinking = false },
        )
    }
}

@OptIn(ExperimentalTime::class)
@Composable
private fun LinkDialog(st: YtLink, onAgain: () -> Unit, onCancel: () -> Unit) {
    val uri = LocalUriHandler.current
    Dialog(onDismissRequest = onCancel, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Column(Modifier.widthIn(max = 420.dp).padding(Tok.Sp6).fillMaxWidth().background(Tok.FloatBg, Tok.RXl).padding(Tok.Sp6)) {
            T(stringResource(Res.string.yt_link_title), Type.Heading)
            Spacer(Modifier.height(Tok.Sp2))
            T(stringResource(Res.string.yt_link_what), Type.Small, Tok.TextSecondary)
            Spacer(Modifier.height(Tok.Sp4))
            val code = st.code
            when {
                // An expired code comes back with its error (the module says so).
                code != null && st.error == null -> {
                    val url = st.url ?: DEVICE_PAGE
                    T(stringResource(Res.string.yt_link_steps, url), Type.Body)
                    Spacer(Modifier.height(Tok.Sp4))
                    T(
                        code, TextStyle(fontSize = 30.sp, lineHeight = 36.sp, fontWeight = FontWeight.SemiBold, fontFamily = FontFamily.Monospace, letterSpacing = 4.sp),
                        Tok.Text,
                        Modifier.align(Alignment.CenterHorizontally).clip(Tok.RMd).background(Tok.Surface2).padding(horizontal = Tok.Sp5, vertical = Tok.Sp3),
                    )
                    Spacer(Modifier.height(Tok.Sp3))
                    val left = st.until?.let { runCatching { (Instant.parse(it) - Clock.System.now()).inWholeMinutes.toInt() }.getOrNull() }
                    if (left != null && left > 0) T(stringResource(Res.string.yt_link_until, left), Type.Caption, Tok.TextMuted)
                    T(stringResource(Res.string.yt_link_tv_name), Type.Caption, Tok.TextMuted)
                    Spacer(Modifier.height(Tok.Sp4))
                    // On this very phone: the page opens in the browser, the code stays here.
                    Button(stringResource(Res.string.yt_link_open), { runCatching { uri.openUri(url) } }, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.ExternalLink)
                }
                st.error != null -> {
                    T(stringResource(Res.string.yt_link_failed, st.error.orEmpty()), Type.Body, Tok.Danger)
                    Spacer(Modifier.height(Tok.Sp4))
                    Button(stringResource(Res.string.yt_link_again), onAgain, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast)
                }
                else -> Row(verticalAlignment = Alignment.CenterVertically) {
                    Spinner(Modifier.size(20.dp))
                    Spacer(Modifier.width(Tok.Sp3))
                    T(stringResource(Res.string.yt_link_asking), Type.Body, Tok.TextSecondary)
                }
            }
            Spacer(Modifier.height(Tok.Sp4))
            T(stringResource(Res.string.yt_link_terms), Type.Caption, Tok.TextMuted)
            Spacer(Modifier.height(Tok.Sp4))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.End) {
                Button(stringResource(Res.string.cancel), onCancel, kind = ButtonKind.Ghost)
            }
        }
    }
}
