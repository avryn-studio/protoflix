package dev.protoflix.tv.ui

import android.content.Context
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.focus.focusProperties
import androidx.compose.foundation.focusGroup
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.UpdateStatus
import dev.protoflix.core.api.applyUpdate
import dev.protoflix.core.api.updates
import dev.protoflix.tv.R
import dev.protoflix.tv.data.AppUpdate
import dev.protoflix.tv.ui.design.Button
import dev.protoflix.tv.ui.design.ButtonKind
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalFocusMemory
import dev.protoflix.tv.ui.design.ProgressFoot
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.saver.Saver
import kotlinx.coroutines.launch

/*
 * The window that says a new version is there, as the error reports' window asks about an error: the app's own
 * version for everyone, the server's for its admin. « Plus tard » puts that version off for three days on this TV;
 * a newer one asks at once. Never over a film, a channel, the music player or the screen saver: it waits for them.
 */

private const val PUT_OFF_MS = 3L * 24 * 3600 * 1000
private const val LATER_APP = "update_later_app"
private const val LATER_SERVER = "update_later_server"

private fun Context.later() = getSharedPreferences("protoflix", Context.MODE_PRIVATE)

/** Whether [version] was put off here less than three days ago: the setting holds "version@millis". */
private fun putOff(saved: String?, version: String): Boolean {
    val (v, at) = saved?.split('@', limit = 2)?.takeIf { it.size == 2 } ?: return false
    return v == version && (at.toLongOrNull() ?: 0L) + PUT_OFF_MS > System.currentTimeMillis()
}

@Composable
fun UpdatePromptHost() {
    val session = LocalSession.current
    val api = session.api ?: return
    val account = session.account
    val admin = account != null && account.isAdmin && !account.admin_password_required
    val context = LocalContext.current
    val prefs = remember { context.later() }
    val scope = rememberCoroutineScope()
    var server by remember(session.server, session.token, admin) { mutableStateOf<UpdateStatus?>(null) }
    // Bumped by « Plus tard », so the window reads the settings again and goes.
    var later by remember { mutableStateOf(0) }
    var serverBusy by remember { mutableStateOf(false) }
    var serverFailed by remember { mutableStateOf(false) }

    // Keyed on the server and the token, not on api: each read of session.api is a new object.
    LaunchedEffect(session.server, session.token, admin) {
        if (admin) server = runCatching { api.updates() }.getOrNull()
    }

    val watching = when (LocalNav.current.current.screen) {
        is Screen.Player, is Screen.LivePlayer, is Screen.MusicPlayer -> true
        else -> false
    }
    if (watching || Saver.showing) return

    val build = AppUpdate.available
    val step = AppUpdate.step
    val u = server
    val serverNew = u?.latest?.takeIf { u.managed && u.enabled && u.state == "available" }
    when {
        later >= 0 && build != null && step !is AppUpdate.Step.Confirming && !putOff(prefs.getString(LATER_APP, null), build.version_code.toString()) -> {
            val status = when (step) {
                is AppUpdate.Step.Downloading -> stringResource(R.string.update_downloading, (step.fraction * 100).toInt())
                is AppUpdate.Step.Failed -> stringResource(if (step.reason == AppUpdate.SIGNER) R.string.update_failed_signer else R.string.update_failed)
                else -> null
            }
            UpdateWindow(
                key = "app-${build.version_code}",
                icon = Icons.Download,
                title = stringResource(R.string.update_prompt_app_title, build.version_name),
                text = stringResource(R.string.update_prompt_app_text),
                status = status,
                failed = step is AppUpdate.Step.Failed,
                progress = (step as? AppUpdate.Step.Downloading)?.fraction,
                action = stringResource(R.string.update_install),
                onLater = { prefs.edit().putString(LATER_APP, "${build.version_code}@${System.currentTimeMillis()}").apply(); later++ },
                onAction = { if (step !is AppUpdate.Step.Downloading) scope.launch { AppUpdate.install(context, api) } },
            )
        }
        later >= 0 && serverNew != null && !putOff(prefs.getString(LATER_SERVER, null), serverNew.version) -> {
            UpdateWindow(
                key = "server-${serverNew.version}",
                icon = Icons.Server,
                title = stringResource(R.string.update_prompt_server_title, serverNew.version),
                text = stringResource(R.string.update_prompt_server_text),
                status = if (serverFailed) stringResource(R.string.update_failed) else stringResource(R.string.update_prompt_server_from, u.current_version),
                failed = serverFailed,
                notes = serverNew.notes?.trim()?.takeIf { it.isNotEmpty() },
                action = stringResource(R.string.update_prompt_server_action),
                onLater = { prefs.edit().putString(LATER_SERVER, "${serverNew.version}@${System.currentTimeMillis()}").apply(); later++ },
                onAction = {
                    if (!serverBusy) {
                        serverBusy = true
                        scope.launch {
                            runCatching { api.applyUpdate() }
                                .onSuccess { server = u.copy(state = "downloading"); serverFailed = false }
                                .onFailure { serverFailed = true }
                            serverBusy = false
                        }
                    }
                },
            )
        }
    }
}

@Composable
private fun UpdateWindow(
    key: String,
    icon: ImageVector,
    title: String,
    text: String,
    status: String?,
    action: String,
    onLater: () -> Unit,
    onAction: () -> Unit,
    notes: String? = null,
    failed: Boolean = false,
    progress: Float? = null,
) {
    // Over a page whose focus is already placed: the window takes it, keeps it while it stands, and gives it back
    // where it stood when it goes (the page's FocusMemory).
    val memory = LocalFocusMemory.current
    val buttons = remember { List(2) { FocusRequester() } }
    var at by remember { mutableStateOf(0) }
    fun focus(i: Int) {
        at = i.coerceIn(0, buttons.lastIndex)
        runCatching { buttons[at].requestFocus() }
    }
    LaunchedEffect(key) {
        withFrameNanos { }
        focus(0)
    }
    // The page behind may place its own focus after the window opened (the home once its rows load, the app coming
    // back to the front): the window takes it back at once, or the remote would act on a page it cannot see.
    var holds by remember { mutableStateOf(false) }
    LaunchedEffect(holds) {
        if (!holds) {
            withFrameNanos { }
            focus(at)
        }
    }
    DisposableEffect(Unit) {
        onDispose { memory.restore() }
    }
    BackHandler(onBack = onLater)
    Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.6f)), contentAlignment = Alignment.Center) {
        Column(
            Modifier.width(860.dp).clip(Tok.RLg).background(Tok.FloatBg).padding(48.dp)
                .onFocusChanged { holds = it.hasFocus }
                // Focus stays inside until the window goes, as in the side panels.
                .focusProperties { onExit = { cancelFocusChange() } }
                .focusGroup()
                // The arrows move between the window's two buttons and never leave it for the page behind.
                .onPreviewKeyEvent { e ->
                    if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                    when (e.key) {
                        Key.DirectionLeft -> { focus(at - 1); true }
                        Key.DirectionRight -> { focus(at + 1); true }
                        Key.DirectionUp, Key.DirectionDown -> true
                        else -> false
                    }
                },
            verticalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            Box(Modifier.size(64.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.08f)), contentAlignment = Alignment.Center) {
                Icon(icon, size = 30.dp)
            }
            T(title, Type.H2)
            T(text, Type.Body, Tok.TextSecondary)
            if (notes != null) {
                T(notes, Type.Small, Tok.TextSecondary, maxLines = 6,
                    modifier = Modifier.fillMaxWidth().clip(Tok.RMd).background(Color.White.copy(alpha = 0.05f)).padding(20.dp))
            }
            if (status != null) T(status, Type.Small, if (failed) Tok.Warning else Tok.TextMuted)
            if (progress != null) Box(Modifier.fillMaxWidth()) { ProgressFoot(progress) }
            Row(Modifier.padding(top = 12.dp), horizontalArrangement = Arrangement.spacedBy(16.dp)) {
                Button(action, Modifier.focusRequester(buttons[0]), icon = Icons.Download, kind = ButtonKind.Primary, onClick = onAction)
                Button(stringResource(R.string.update_later), Modifier.focusRequester(buttons[1]), onClick = onLater)
            }
        }
    }
}
