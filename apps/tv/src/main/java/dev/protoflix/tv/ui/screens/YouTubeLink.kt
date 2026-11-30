package dev.protoflix.tv.ui.screens

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.YtLink
import dev.protoflix.core.api.ytLink
import dev.protoflix.core.api.ytLinkStart
import dev.protoflix.core.api.ytUnlink
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.time.Duration
import java.time.Instant
import java.time.OffsetDateTime

/*
 * The account's own YouTube account (ADR 0059), as the web and the phone offer it: linked by a code typed on
 * google.com/device, from a phone or a computer (the QR opens that page), for the account's own suggestions,
 * history, liked songs and playlists only. The sound still comes through the module's account, and nothing is
 * written to theirs.
 */

private const val DEVICE_PAGE = "https://www.google.com/device"

/** The link changed: the YouTube page reads its suggestions and the link again. */
object YtLinkChanges {
    var count by mutableIntStateOf(0)
}

/**
 * The button of the YouTube page's head: link, finish linking, or unlink. Nothing with a module that does not know
 * it (before 1.0.9).
 */
@Composable
internal fun YtLinkButton(api: Api) {
    val nav = LocalNav.current
    var link by remember { mutableStateOf<YtLink?>(null) }
    LaunchedEffect(YtLinkChanges.count) { link = runCatching { api.ytLink() }.getOrNull() }
    val st = link ?: return
    val under = !st.linked && (st.asking || st.code != null || st.error != null)
    Button(
        stringResource(if (st.linked) R.string.yt_unlink else if (under) R.string.yt_link_resume else R.string.yt_link),
        icon = if (st.linked) Icons.LogOut else Icons.User, kind = ButtonKind.Secondary, key = "yt:link",
    ) { nav.push(Screen.YouTubeLink) }
}

/** Linking, or unlinking, the account's own YouTube account. */
@Composable
fun YouTubeLinkScreen() {
    val api = LocalSession.current.api!!
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    var link by remember { mutableStateOf<YtLink?>(null) }
    var failed by remember { mutableStateOf(false) }
    var done by remember { mutableStateOf(false) }
    // Read, and a code asked when none is under way; then read every 3 s until the code is typed.
    LaunchedEffect(Unit) {
        try {
            var st = api.ytLink() ?: run { nav.back(); return@LaunchedEffect }
            if (!st.linked && !st.asking && (st.code == null || st.error != null)) st = api.ytLinkStart()
            link = st
            if (st.linked) return@LaunchedEffect
            while (true) {
                delay(3000)
                val now = runCatching { api.ytLink() }.getOrNull() ?: continue
                link = now
                if (now.linked) {
                    done = true
                    YtLinkChanges.count++
                    return@LaunchedEffect
                }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (_: Exception) {
            failed = true
        }
    }
    val st = link
    Column(
        Modifier.fillMaxSize().background(Tok.Bg).padding(start = Tok.PageStart, end = 96.dp, top = 72.dp, bottom = 64.dp),
        verticalArrangement = Arrangement.spacedBy(24.dp),
    ) {
        T(stringResource(if (st?.linked == true && !done) R.string.yt_unlink_title else R.string.yt_link_title), Type.H1, maxLines = 1)
        when {
            failed -> {
                T(stringResource(R.string.yt_failed), Type.Body, Tok.TextSecondary)
                Button(stringResource(R.string.yt_link_back), icon = Icons.ArrowLeft, key = "yt:link:back", default = true) { nav.back() }
            }
            st == null -> T(stringResource(R.string.yt_link_asking), Type.Body, Tok.TextMuted)
            done -> {
                T(stringResource(R.string.yt_link_done), Type.Body, Tok.TextSecondary)
                Button(stringResource(R.string.yt_link_back), icon = Icons.ArrowLeft, kind = ButtonKind.Primary, key = "yt:link:back", default = true) { nav.back() }
            }
            st.linked -> {
                T(stringResource(R.string.yt_unlink_text), Type.Body, Tok.TextSecondary, Modifier.width(1200.dp))
                Row(horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                    Button(stringResource(R.string.yt_link_back), icon = Icons.ArrowLeft, key = "yt:link:back", default = true) { nav.back() }
                    Button(stringResource(R.string.yt_unlink), icon = Icons.LogOut, kind = ButtonKind.Secondary, key = "yt:unlink") {
                        scope.launch {
                            runCatching { api.ytUnlink() }.onSuccess {
                                YtLinkChanges.count++
                                nav.back()
                            }
                        }
                    }
                }
            }
            st.code != null && st.error == null -> Code(st)
            st.error != null -> {
                T(stringResource(R.string.yt_link_failed, st.error.orEmpty()), Type.Body, Tok.Danger, Modifier.width(1200.dp))
                Button(stringResource(R.string.yt_link_again), icon = Icons.RotateCw, kind = ButtonKind.Primary, key = "yt:link:again", default = true) {
                    scope.launch { runCatching { api.ytLinkStart() }.onSuccess { link = it } }
                }
            }
            else -> T(stringResource(R.string.yt_link_asking), Type.Body, Tok.TextMuted)
        }
    }
}

/** The code to type, and a QR that opens Google's page on a phone. */
@Composable
private fun Code(st: YtLink) {
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val api = LocalSession.current.api!!
    val url = st.url ?: DEVICE_PAGE
    Row(horizontalArrangement = Arrangement.spacedBy(64.dp), verticalAlignment = Alignment.CenterVertically) {
        val qr = remember(url) { qrImage(url) }
        Box(Modifier.size(300.dp).clip(Tok.RXl).background(Color.White).border(1.dp, Tok.Border, Tok.RXl).padding(22.dp)) {
            Image(qr, null, Modifier.fillMaxSize(), contentScale = ContentScale.FillBounds, filterQuality = FilterQuality.None)
        }
        Column(Modifier.width(900.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            T(stringResource(R.string.yt_link_what), Type.Small, Tok.TextSecondary)
            Spacer(Modifier.height(6.dp))
            T(stringResource(R.string.yt_link_steps, url), Type.Body)
            T(
                st.code.orEmpty(), Type.Display.copy(fontFamily = FontFamily.Monospace, letterSpacing = 8.sp), Tok.Text,
                Modifier.clip(Tok.RXl).background(Tok.Surface2).padding(horizontal = 32.dp, vertical = 12.dp), maxLines = 1,
            )
            val left = st.until?.let { runCatching { Duration.between(Instant.now(), OffsetDateTime.parse(it).toInstant()).toMinutes().toInt() }.getOrNull() }
            if (left != null && left > 0) T(stringResource(R.string.yt_link_until, left), Type.Small, Tok.TextMuted)
            T(stringResource(R.string.yt_link_tv_name), Type.Small, Tok.TextMuted)
            T(stringResource(R.string.yt_link_terms), Type.Small, Tok.TextMuted)
            Spacer(Modifier.height(8.dp))
            Button(stringResource(R.string.yt_link_cancel), icon = Icons.X, key = "yt:link:cancel", default = true) {
                scope.launch { runCatching { api.ytUnlink() } }
                nav.back()
            }
        }
    }
}
