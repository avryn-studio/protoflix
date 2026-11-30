package dev.protoflix.mobile

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.UpdateStatus
import dev.protoflix.core.api.applyUpdate
import dev.protoflix.core.api.originOf
import dev.protoflix.core.api.updates
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.admin_update_apply
import dev.protoflix.mobile.res.admin_update_started
import dev.protoflix.mobile.res.update_bad_file
import dev.protoflix.mobile.res.update_bad_signer
import dev.protoflix.mobile.res.update_confirm
import dev.protoflix.mobile.res.update_downloading
import dev.protoflix.mobile.res.update_failed
import dev.protoflix.mobile.res.update_install
import dev.protoflix.mobile.res.update_later
import dev.protoflix.mobile.res.update_prompt_app_text
import dev.protoflix.mobile.res.update_prompt_app_title
import dev.protoflix.mobile.res.update_prompt_server_from
import dev.protoflix.mobile.res.update_prompt_server_text
import dev.protoflix.mobile.res.update_prompt_server_title
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.SystemBack
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.errorMessage
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.stringResource
import kotlin.time.Clock
import kotlin.time.ExperimentalTime

/*
 * The window that says a new version is there, as the error reports' window asks about an error: the app's own
 * version for everyone, the server's for its admin. « Plus tard » puts that version off for three days on this
 * phone; a newer one asks at once. Never over the player: the host sits in the pages, which the player replaces.
 */

private const val PUT_OFF_MS = 3L * 24 * 3600 * 1000
private const val LATER_APP = "update_later_app"
private const val LATER_SERVER = "update_later_server"

@OptIn(ExperimentalTime::class)
private fun now() = Clock.System.now().toEpochMilliseconds()

/** Whether [version] was put off here less than three days ago: the setting holds "version@millis". */
private fun putOff(saved: String?, version: String): Boolean {
    val (v, at) = saved?.split('@', limit = 2)?.takeIf { it.size == 2 } ?: return false
    return v == version && (at.toLongOrNull() ?: 0L) + PUT_OFF_MS > now()
}

@Composable
fun UpdatePromptHost(admin: Boolean) {
    val session = LocalSession.current
    val api = session.api ?: return
    val settings = LocalPlatform.current.settings
    val notice = remember { Notice() }
    val serverKey = "$LATER_SERVER@${originOf(session.server.orEmpty()).orEmpty()}"
    var server by remember(session.server, session.token, admin) { mutableStateOf<UpdateStatus?>(null) }
    // Bumped by « Plus tard », so the window reads the settings again and goes.
    var later by remember { mutableStateOf(0) }

    // Keyed on the server and the token, not on api: each read of session.api is a new object.
    // The server's version, read when the app comes back to the front: the server checks on its own every few hours.
    LaunchedEffect(session.server, session.token, admin, session.foreground) {
        if (admin && session.foreground) server = runCatching { api.updates() }.getOrNull()
    }

    val updates = session.updates
    val build = updates.available
    val u = server
    val serverNew = u?.latest?.takeIf { u.managed && u.enabled && u.state == "available" }
    when {
        later >= 0 && build != null && updates.step !is AppUpdates.Step.Confirming && !putOff(settings[LATER_APP], build.version_code.toString()) -> {
            val step = updates.step
            val line = when (step) {
                is AppUpdates.Step.Downloading -> stringResource(Res.string.update_downloading, (step.fraction * 100).toInt())
                is AppUpdates.Step.Failed -> stringResource(when (step.reason) { "fingerprint" -> Res.string.update_bad_file; "signer" -> Res.string.update_bad_signer; else -> Res.string.update_failed })
                else -> null
            }
            UpdateWindow(
                icon = Icons.Smartphone,
                title = stringResource(Res.string.update_prompt_app_title, build.version_name),
                text = stringResource(Res.string.update_prompt_app_text),
                status = line,
                failed = step is AppUpdates.Step.Failed,
                progress = (step as? AppUpdates.Step.Downloading)?.fraction,
                action = stringResource(Res.string.update_install),
                busy = step is AppUpdates.Step.Downloading,
                onLater = { settings[LATER_APP] = "${build.version_code}@${now()}"; later++ },
                onAction = { updates.install(api) },
            )
        }
        later >= 0 && serverNew != null && !putOff(settings[serverKey], serverNew.version) -> {
            val scope = rememberCoroutineScope()
            var busy by remember { mutableStateOf(false) }
            UpdateWindow(
                icon = Icons.Server,
                title = stringResource(Res.string.update_prompt_server_title, serverNew.version),
                text = stringResource(Res.string.update_prompt_server_text),
                status = stringResource(Res.string.update_prompt_server_from, u.current_version),
                notes = serverNew.notes?.trim()?.takeIf { it.isNotEmpty() },
                action = stringResource(Res.string.admin_update_apply),
                busy = busy,
                onLater = { settings[serverKey] = "${serverNew.version}@${now()}"; later++ },
                onAction = {
                    busy = true
                    scope.launch {
                        runCatching { api.applyUpdate() }
                            .onSuccess { server = u.copy(state = "downloading"); notice.show(getString(Res.string.admin_update_started)) }
                            .onFailure { notice.show(errorMessage(it)) }
                        busy = false
                    }
                },
            )
        }
    }
    // What an answer did, at the bottom, above the tab bar and inside the safe area.
    Box(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.safeDrawing).padding(bottom = 72.dp), contentAlignment = Alignment.BottomCenter) {
        notice.Host()
    }
}

@Composable
private fun UpdateWindow(
    icon: ImageVector,
    title: String,
    text: String,
    status: String?,
    action: String,
    busy: Boolean,
    onLater: () -> Unit,
    onAction: () -> Unit,
    notes: String? = null,
    failed: Boolean = false,
    progress: Float? = null,
) {
    SystemBack(enabled = true, onBack = onLater)
    Box(
        Modifier.fillMaxSize().background(Tok.Bg.copy(alpha = 0.7f)).clickable(remember { MutableInteractionSource() }, null) {}
            .windowInsetsPadding(WindowInsets.safeDrawing),
        contentAlignment = Alignment.Center,
    ) {
        Column(
            Modifier.widthIn(max = 440.dp).padding(Tok.Sp4).fillMaxWidth().background(Tok.FloatBg, Tok.RXl)
                .clickable(remember { MutableInteractionSource() }, null) {}.padding(Tok.Sp6)
                .verticalScroll(rememberScrollState()),
        ) {
            Box(Modifier.size(48.dp).background(Tok.Surface2, Tok.RPill), contentAlignment = Alignment.Center) {
                Icon(icon, size = 22.dp, tint = Tok.Text)
            }
            Spacer(Modifier.height(Tok.Sp4))
            T(title, Type.Heading)
            Spacer(Modifier.height(Tok.Sp2))
            T(text, Type.Body, Tok.TextSecondary)
            if (notes != null) {
                Spacer(Modifier.height(Tok.Sp4))
                T(notes, Type.Small, Tok.TextSecondary, Modifier.fillMaxWidth().background(Tok.Surface2, Tok.RMd).padding(Tok.Sp3), maxLines = 8)
            }
            if (status != null) {
                Spacer(Modifier.height(Tok.Sp3))
                T(status, Type.Small, if (failed) Tok.Danger else Tok.TextMuted)
            }
            if (progress != null) {
                Spacer(Modifier.height(Tok.Sp2))
                ProgressLine(progress)
            }
            Spacer(Modifier.height(Tok.Sp6))
            Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(Tok.Sp2, Alignment.End)) {
                Button(stringResource(Res.string.update_later), onLater, kind = ButtonKind.Ghost)
                Button(action, onAction, kind = ButtonKind.Contrast, icon = Icons.Download, busy = busy)
            }
        }
    }
}
