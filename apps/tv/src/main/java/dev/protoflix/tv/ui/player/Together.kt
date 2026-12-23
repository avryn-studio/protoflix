package dev.protoflix.tv.ui.player

import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.Key
import android.content.Context
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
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
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalResources
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardCapitalization
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.together.TogetherCalls
import dev.protoflix.core.together.TogetherFollower
import dev.protoflix.core.together.TogetherMedia
import dev.protoflix.core.together.TogetherNotice
import dev.protoflix.core.together.TogetherPlayer
import dev.protoflix.core.together.joinAndHold
import dev.protoflix.tv.R
import dev.protoflix.tv.data.ServerModules
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.screens.formatClock
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/*
 * Synced playback on the TV (ADR 0064): the player follows the room through the core's TogetherFollower; here, what
 * the TV shows of it (the panel of the player, the line that says what others did) and the page that joins a room.
 */

internal const val TOGETHER_MODULE = "playback.together"

/** Whether the server's synced playback is on; an older server that does not say has none. */
internal fun togetherOn(): Boolean = ServerModules.has(TOGETHER_MODULE) == true

/** The TV's player as the follower sees it. */
internal fun PlaybackController.togetherPlayer(media: () -> TogetherMedia?): TogetherPlayer {
    val c = this
    return object : TogetherPlayer {
        override val media get() = media()
        override fun positionMs() = c.aimedPosition()
        override fun wantsPlay() = c.player.playWhenReady
        override fun waiting() = c.buffering
        override fun play() = c.player.play()
        override fun pause() = c.player.pause()
        override fun seekTo(ms: Long) = c.seekExactly(ms)
        // Tunnelled (lip-sync on the reference TV), the player ignores speeds: the follower jumps, exactly, instead.
        override val changesSpeed = false
        override fun setSpeed(speed: Float) = c.player.setPlaybackSpeed(speed)
    }
}

internal fun togetherList(context: Context, names: List<String>): String =
    if (names.size <= 1) names.joinToString("") else names.dropLast(1).joinToString(", ") + " " + context.getString(R.string.together_and) + " " + names.last()

internal fun togetherNoticeText(context: Context, n: TogetherNotice): String = when (n) {
    is TogetherNotice.Paused -> context.getString(R.string.together_paused, n.who)
    is TogetherNotice.Played -> context.getString(R.string.together_played, n.who)
    is TogetherNotice.Seeked -> context.getString(R.string.together_seeked, n.who, formatClock(n.toMs))
    is TogetherNotice.Joined -> context.getString(R.string.together_joined, n.who)
    is TogetherNotice.Left -> context.getString(R.string.together_left, n.who)
    is TogetherNotice.Waiting -> context.getString(R.string.together_waiting, togetherList(context, n.names))
    TogetherNotice.Ready -> context.getString(R.string.together_ready)
}

/** What others did: a line at the top of the picture, for a few seconds. */
@Composable
internal fun TogetherLine(text: String?, serial: Int, modifier: Modifier) {
    var shown by remember { mutableStateOf<String?>(null) }
    LaunchedEffect(serial) {
        if (text == null) return@LaunchedEffect
        shown = text
        delay(3500)
        shown = null
    }
    AnimatedVisibility(shown != null, modifier, enter = fadeIn(), exit = fadeOut()) {
        Box(
            Modifier.padding(top = Tok.SafeY).clip(Tok.RPill).background(Color.Black.copy(alpha = 0.62f))
                .border(1.dp, Color.White.copy(alpha = 0.12f), Tok.RPill).padding(horizontal = 28.dp, vertical = 14.dp),
        ) { T(shown.orEmpty(), Type.Label, Tok.Text, maxLines = 1) }
    }
}

/** « Regarder ensemble » in the player's side panel: open a room, or who is in it. */
@Composable
internal fun TogetherPanel(follower: TogetherFollower) {
    val context = LocalContext.current
    val resources = LocalResources.current
    val scope = rememberCoroutineScope()
    val reply by follower.reply.collectAsState()
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val focus = remember { FocusRequester() }
    val room = reply?.room
    LaunchedEffect(room == null) { runCatching { focus.requestFocus() } }
    Column(Modifier.width(560.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
        T(stringResource(R.string.together_title), Type.H2)
        if (room == null) {
            T(stringResource(R.string.together_lead), Type.Small, Tok.TextSecondary)
            error?.let { T(it, Type.Small, Tok.Warning) }
            Spacer(Modifier.height(6.dp))
            Button(stringResource(R.string.together_open), Modifier.focusRequester(focus), icon = Icons.Users, kind = ButtonKind.Contrast) {
                if (busy) return@Button
                busy = true
                error = null
                scope.launch {
                    try {
                        follower.open()
                    } catch (e: CancellationException) {
                        throw e
                    } catch (e: Exception) {
                        error = resources.getString(if (e is ApiError && e.code == "module_disabled") R.string.together_off else R.string.together_failed)
                    } finally {
                        busy = false
                    }
                }
            }
            return@Column
        }
        T(stringResource(R.string.together_code), Type.Small, Tok.TextMuted)
        T(room.code, Type.Display.copy(letterSpacing = 10.sp), Tok.Text, maxLines = 1)
        val server = LocalSession.current.api?.baseUrl.orEmpty().trimEnd('/')
        T(stringResource(R.string.together_code_where, "$server/ensemble/${room.code}"), Type.Small, Tok.TextMuted)
        Spacer(Modifier.height(6.dp))
        T(stringResource(R.string.together_members), Type.Small, Tok.TextMuted)
        room.members.forEach { m ->
            Row(Modifier.fillMaxWidth(), verticalAlignment = Alignment.CenterVertically) {
                T(if (m.you) "${m.name} · ${stringResource(R.string.together_you)}" else m.name, Type.Label, Tok.Text, Modifier.weight(1f), maxLines = 1)
                when {
                    m.buffering -> T(stringResource(R.string.together_loading), Type.Small, Tok.Warning)
                    m.creator -> T(stringResource(R.string.together_creator), Type.Small, Tok.TextMuted)
                }
            }
        }
        if (room.waiting_for.isNotEmpty()) T(stringResource(R.string.together_waiting, togetherList(context, room.waiting_for)), Type.Small, Tok.Warning)
        Spacer(Modifier.height(6.dp))
        Button(stringResource(R.string.together_leave), Modifier.focusRequester(focus), icon = Icons.LogOut) { scope.launch { follower.leave() } }
    }
}

/** Réglages › Lecture › Rejoindre un salon: the code, then the player where the room is. */
@Composable
fun JoinTogetherScreen() {
    val context = LocalContext.current
    val resources = LocalResources.current
    val api = LocalSession.current.api ?: return
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    var code by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val field = remember { FocusRequester() }
    val action = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { field.requestFocus() } }
    fun send() {
        if (busy || code.length != 6) return
        busy = true
        error = null
        scope.launch {
            try {
                val calls = TogetherCalls(api)
                val r = calls.joinAndHold(code)
                val m = r.room.media
                val at = dev.protoflix.core.together.TogetherSums.expectedMs(r.room, calls.serverNow())
                nav.replace(Screen.Player(m.item_id, m.title_id.takeIf { it != m.item_id }, fromStart = false, atMs = at))
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = resources.getString(
                    when {
                        e is ApiError && e.status == 404 -> R.string.together_join_unknown
                        e is ApiError && e.code == "room_full" -> R.string.together_join_full
                        e is ApiError && e.status == 429 -> R.string.together_join_rate
                        e is ApiError && e.code == "module_disabled" -> R.string.together_off
                        else -> R.string.together_failed
                    },
                )
            } finally {
                busy = false
            }
        }
    }
    Box(Modifier.fillMaxSize().background(Tok.Bg).padding(start = Tok.PageStart, top = 96.dp)) {
        Column(Modifier.width(720.dp), verticalArrangement = Arrangement.spacedBy(18.dp)) {
            T(stringResource(R.string.together_join_title), Type.H1)
            T(stringResource(R.string.together_join_detail), Type.Body, Tok.TextSecondary)
            val interaction = remember { MutableInteractionSource() }
            val focused by interaction.collectIsFocusedAsState()
            val type: (String) -> Unit = { v -> code = v.uppercase().filter { it.isLetterOrDigit() }.take(6); error = null }
            dev.protoflix.tv.remote.PhoneTyping.Offer(stringResource(R.string.together_join_title), code, onDone = { send() }, set = type)
            BasicTextField(
                value = code,
                onValueChange = type,
                singleLine = true,
                interactionSource = interaction,
                textStyle = Type.Display.copy(color = Tok.Text, letterSpacing = 10.sp),
                cursorBrush = SolidColor(Tok.Text),
                keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, capitalization = KeyboardCapitalization.Characters, keyboardType = KeyboardType.Ascii, imeAction = ImeAction.Done),
                keyboardActions = KeyboardActions(onDone = { send(); runCatching { action.requestFocus() } }),
                modifier = Modifier
                    .width(420.dp)
                    .focusRequester(field)
                    // A remote never edits by moving a caret up or down: Down goes to the button, as on the sign-in page.
                    .onPreviewKeyEvent { e ->
                        e.type == KeyEventType.KeyDown && e.key == Key.DirectionDown && runCatching { action.requestFocus() }.isSuccess
                    }
                    .clip(Tok.RMd)
                    .background(Tok.Surface2)
                    .border(if (focused) 4.dp else 1.dp, if (focused) Tok.Text else Tok.Border, Tok.RMd)
                    .padding(horizontal = 28.dp, vertical = 14.dp),
            )
            error?.let { T(it, Type.Label, Tok.Warning) }
            Button(stringResource(R.string.together_join_action), Modifier.focusRequester(action), icon = Icons.Users, kind = ButtonKind.Contrast) { send() }
        }
    }
}

/** Builds the follower of a TV player: [goTo] opens another title or episode when the room moves on. */
internal fun togetherFollower(
    calls: TogetherCalls,
    controller: PlaybackController,
    parentId: String?,
    notify: (TogetherNotice) -> Unit,
    goTo: (TogetherMedia, Long) -> Unit,
) = TogetherFollower(
    calls, calls.api, controller.togetherPlayer {
        val d = controller.detail ?: return@togetherPlayer null
        TogetherMedia(d.id, parentId ?: d.id, name = d.title)
    },
    notify, goTo,
)
