package dev.protoflix.mobile.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Detail
import dev.protoflix.core.api.Library
import dev.protoflix.core.api.copyFromLink
import dev.protoflix.core.api.itemSource
import dev.protoflix.core.api.libraries
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.back
import dev.protoflix.mobile.res.links_copy
import dev.protoflix.mobile.res.links_copy_denied
import dev.protoflix.mobile.res.links_copy_failed
import dev.protoflix.mobile.res.links_copy_into
import dev.protoflix.mobile.res.links_copy_no_library
import dev.protoflix.mobile.res.links_copy_no_room
import dev.protoflix.mobile.res.links_copy_started
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.rememberLoad
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.stringResource

/**
 * « Copier sur mon serveur », round, for a title another ProtoFlix shares and
 * lets copy (ADR 0050): the libraries that take it, one touch. The other
 * server decides; a refusal is said. A series is copied whole from here.
 */
@Composable
internal fun CopyFromLinkAction(d: Detail) {
    if (d.origin == null) return
    val api = LocalSession.current.api ?: return
    val source = rememberLoad("source:${d.id}") { api.itemSource(d.id) }
    val can = (source.state as? Load.Ready)?.value?.can_copy ?: return
    if (!can) return
    var open by remember { mutableStateOf(false) }
    Action(Icons.Server, stringResource(Res.string.links_copy), { open = true })
    if (open) CopyDialog(d) { open = false }
}

@Composable
private fun CopyDialog(d: Detail, onClose: () -> Unit) {
    val api = LocalSession.current.api ?: return
    val scope = rememberCoroutineScope()
    val kind = if (d.kind == "series") "series" else "movies"
    val libs = rememberLoad("copy-libraries") { api.libraries() }
    var busy by remember { mutableStateOf(false) }
    var said by remember { mutableStateOf<String?>(null) }
    val started = stringResource(Res.string.links_copy_started)
    val denied = stringResource(Res.string.links_copy_denied)
    val noRoom = stringResource(Res.string.links_copy_no_room)
    val failed = stringResource(Res.string.links_copy_failed)
    Dialog(onDismissRequest = onClose, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Column(Modifier.widthIn(max = 420.dp).padding(Tok.Sp6).fillMaxWidth().background(Tok.FloatBg, Tok.RXl).padding(Tok.Sp6)) {
            T(stringResource(Res.string.links_copy), Type.Heading)
            Spacer(Modifier.height(Tok.Sp3))
            val fit = ((libs.state as? Load.Ready)?.value ?: emptyList<Library>()).filter { it.kind == kind && (it.accepts_downloads || it.admin != null) }
            val message = said
            when {
                message != null -> T(message, Type.Body, Tok.TextSecondary)
                libs.state is Load.Ready && fit.isEmpty() -> T(stringResource(Res.string.links_copy_no_library), Type.Body, Tok.TextSecondary)
                else -> {
                    T(stringResource(Res.string.links_copy_into), Type.Caption, Tok.TextSecondary)
                    Spacer(Modifier.height(Tok.Sp2))
                    fit.forEach { l ->
                        Button(l.name, {
                            busy = true
                            scope.launch {
                                said = try {
                                    api.copyFromLink(d.id, l.id)
                                    started
                                } catch (e: ApiError) {
                                    when (e.code) {
                                        "federation_copy_denied" -> denied
                                        "no_room" -> noRoom
                                        else -> failed
                                    }
                                } catch (_: Exception) {
                                    failed
                                }
                                busy = false
                            }
                        }, Modifier.fillMaxWidth().padding(vertical = Tok.Sp1), busy = busy)
                    }
                }
            }
            Spacer(Modifier.height(Tok.Sp4))
            Button(stringResource(Res.string.back), onClose, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
        }
    }
}
