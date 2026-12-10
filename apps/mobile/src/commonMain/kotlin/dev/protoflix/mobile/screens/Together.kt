package dev.protoflix.mobile.screens

import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.runtime.Composable
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.together.TogetherFollower
import dev.protoflix.core.together.TogetherNotice
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.together_and
import dev.protoflix.mobile.res.together_code
import dev.protoflix.mobile.res.together_creator
import dev.protoflix.mobile.res.together_failed
import dev.protoflix.mobile.res.together_joined
import dev.protoflix.mobile.res.together_lead
import dev.protoflix.mobile.res.together_leave
import dev.protoflix.mobile.res.together_left
import dev.protoflix.mobile.res.together_loading
import dev.protoflix.mobile.res.together_members
import dev.protoflix.mobile.res.together_off
import dev.protoflix.mobile.res.together_open
import dev.protoflix.mobile.res.together_paused
import dev.protoflix.mobile.res.together_played
import dev.protoflix.mobile.res.together_ready
import dev.protoflix.mobile.res.together_seeked
import dev.protoflix.mobile.res.together_share
import dev.protoflix.mobile.res.together_share_text
import dev.protoflix.mobile.res.together_title
import dev.protoflix.mobile.res.together_waiting
import dev.protoflix.mobile.res.together_you
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.rememberLoad
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource

/*
 * Synced playback on the phone (ADR 0064): the panel of the player that opens a room or shows it, and the words for
 * what others do. The following itself is the core's (TogetherFollower).
 */

internal const val TOGETHER_MODULE = "playback.together"

/** Whether the server's synced playback is on, as the modules list says. */
@Composable
internal fun togetherOn(): Boolean {
    val api = LocalSession.current.api ?: return false
    val modules = rememberLoad("server:modules") { api.modules() }
    return (modules.state as? Load.Ready)?.value?.contains(TOGETHER_MODULE) == true
}

/** « Alice, Bob et Chloé ». */
internal suspend fun togetherList(names: List<String>): String =
    if (names.size <= 1) names.joinToString("") else names.dropLast(1).joinToString(", ") + " " + getString(Res.string.together_and) + " " + names.last()

/** What others did, in words. */
internal suspend fun togetherNoticeText(n: TogetherNotice): String = when (n) {
    is TogetherNotice.Paused -> getString(Res.string.together_paused, n.who)
    is TogetherNotice.Played -> getString(Res.string.together_played, n.who)
    is TogetherNotice.Seeked -> getString(Res.string.together_seeked, n.who, clock(n.toMs))
    is TogetherNotice.Joined -> getString(Res.string.together_joined, n.who)
    is TogetherNotice.Left -> getString(Res.string.together_left, n.who)
    is TogetherNotice.Waiting -> getString(Res.string.together_waiting, togetherList(n.names))
    TogetherNotice.Ready -> getString(Res.string.together_ready)
}

/** « Regarder ensemble » in the player's side sheet: open a room, or who is in it. */
@Composable
internal fun TogetherSheet(follower: TogetherFollower, title: String) {
    val platform = LocalPlatform.current
    val scope = rememberCoroutineScope()
    val reply by follower.reply.collectAsState()
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    T(stringResource(Res.string.together_title), Type.Heading)
    Spacer(Modifier.height(Tok.Sp3))
    val room = reply?.room
    if (room == null) {
        T(stringResource(Res.string.together_lead), Type.Body, Tok.TextSecondary)
        error?.let {
            Spacer(Modifier.height(Tok.Sp3))
            T(it, Type.Small, Tok.Warning)
        }
        Spacer(Modifier.height(Tok.Sp4))
        Button(
            stringResource(Res.string.together_open),
            {
                busy = true
                error = null
                scope.launch {
                    try {
                        follower.open()
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        error = getString(if (e is ApiError && e.code == "module_disabled") Res.string.together_off else Res.string.together_failed)
                    } finally {
                        busy = false
                    }
                }
            },
            Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.Users, busy = busy,
        )
        return
    }
    T(stringResource(Res.string.together_code), Type.Caption, Tok.TextDim)
    T(room.code, Type.Hero)
    Spacer(Modifier.height(Tok.Sp3))
    val server = LocalSession.current.server.orEmpty().trimEnd('/')
    Button(
        stringResource(Res.string.together_share),
        { scope.launch { platform.share(getString(Res.string.together_share_text, title, room.code, "$server/ensemble/${room.code}")) } },
        Modifier.fillMaxWidth(), icon = Icons.Users,
    )
    Spacer(Modifier.height(Tok.Sp5))
    T(stringResource(Res.string.together_members), Type.Caption, Tok.TextDim)
    Spacer(Modifier.height(Tok.Sp1))
    Column(verticalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
        room.members.forEach { m ->
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                T(if (m.you) "${m.name} · ${stringResource(Res.string.together_you)}" else m.name, Type.Body, modifier = Modifier.weight(1f), maxLines = 1)
                when {
                    m.buffering -> T(stringResource(Res.string.together_loading), Type.Small, Tok.Warning)
                    m.creator -> T(stringResource(Res.string.together_creator), Type.Small, Tok.TextMuted)
                }
            }
        }
    }
    if (room.waiting_for.isNotEmpty()) {
        var names by remember(room.waiting_for) { mutableStateOf("") }
        androidx.compose.runtime.LaunchedEffect(room.waiting_for) { names = togetherList(room.waiting_for) }
        Spacer(Modifier.height(Tok.Sp3))
        T(stringResource(Res.string.together_waiting, names), Type.Small, Tok.Warning)
    }
    Spacer(Modifier.height(Tok.Sp5))
    Button(stringResource(Res.string.together_leave), { scope.launch { follower.leave() } }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost, icon = Icons.LogOut)
}
