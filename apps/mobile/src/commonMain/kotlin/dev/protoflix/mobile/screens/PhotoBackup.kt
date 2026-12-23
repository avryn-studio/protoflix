package dev.protoflix.mobile.screens

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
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
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.MyLibrary
import dev.protoflix.core.backup.BackupPlan
import dev.protoflix.core.backup.BackupStatus
import dev.protoflix.core.backup.BackupStop
import dev.protoflix.core.backup.DeviceAlbum
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.PhotoAccess
import dev.protoflix.mobile.res.*
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Confirm
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.Load
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.ago
import dev.protoflix.mobile.ui.bytes
import dev.protoflix.mobile.ui.press
import dev.protoflix.mobile.ui.rememberLoad
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource
import kotlin.time.ExperimentalTime
import kotlin.time.Instant

/** The way to the backup from « Ma bibliothèque », with where it stands; nothing on a platform without it. */
@Composable
fun PhotoBackupRow(onOpen: () -> Unit) {
    val photos = LocalPlatform.current.photos ?: return
    val status by photos.status.collectAsState()
    val title = stringResource(Res.string.photos_title)
    // Read again when the backup moves, or when its page is left.
    val on = remember(status) { photos.plan.on }
    Row(
        Modifier.padding(start = Tok.Gutter, end = Tok.Gutter, bottom = Tok.Sp5).fillMaxWidth().background(Tok.Surface1, Tok.RLg)
            .border(1.dp, Tok.BorderSubtle, Tok.RLg).press(title, onClick = onOpen).padding(Tok.Sp4),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        Icon(Icons.Upload, size = 20.dp, tint = Tok.TextSecondary)
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(title, Type.Label)
            T(
                if (on) stringResource(Res.string.photos_row_on, headline(status, photos.waitsForWifi())) else stringResource(Res.string.photos_row_off),
                Type.Caption, if (on && problem(status) != null) Tok.Danger else Tok.TextMuted, maxLines = 1,
            )
        }
        Icon(Icons.ChevronRight, size = 18.dp, tint = Tok.TextDim)
    }
}

/**
 * The backup of the phone's photos: off until turned on here. The system's question comes when the person asks for the
 * albums, never before; nothing leaves until « Activer la sauvegarde ». Once on, each change applies at once.
 */
@Composable
fun PhotoBackupScreen() {
    dev.protoflix.mobile.ui.SecureScreen()
    val photos = LocalPlatform.current.photos ?: return
    val session = LocalSession.current
    val api = session.api ?: return
    val nav = LocalNav.current
    val scope = rememberCoroutineScope()
    val status by photos.status.collectAsState()
    var plan by remember(session.accountId) { mutableStateOf(photos.plan) }
    var access by remember { mutableStateOf(photos.access()) }
    var denied by remember { mutableStateOf(false) }
    var albums by remember { mutableStateOf<List<DeviceAlbum>?>(null) }
    var waiting by remember { mutableStateOf(photos.waitsForWifi()) }
    var stopping by remember { mutableStateOf(false) }
    val space = rememberLoad("mylibrary") { api.myLibrary() }
    // The room left moves with what is copied.
    LaunchedEffect(status.saved, status.running) { if (space.state is Load.Ready && !status.running) space.retry() }
    var room by remember { mutableStateOf<MyLibrary?>(null) }
    (space.state as? Load.Ready)?.value?.let { room = it }

    // Back from the phone's settings, or on another network: what is allowed is read again.
    LaunchedEffect(session.foreground) {
        while (session.foreground) {
            access = photos.access()
            waiting = photos.waitsForWifi()
            delay(3000)
        }
    }
    // Looked at again when the screen opens and when the Wi-Fi is back: « À jour » is then true.
    LaunchedEffect(access, session.foreground, waiting) {
        if (plan.on && session.foreground && !waiting && access != PhotoAccess.NONE && !status.running) photos.runNow()
    }
    LaunchedEffect(access, session.foreground, status.running) {
        if (access == PhotoAccess.NONE) return@LaunchedEffect
        val found = photos.albums()
        albums = found
        // The camera's album is proposed; nothing is copied before the person says so.
        if (!plan.on && plan.albums.isEmpty()) plan = plan.copy(albums = found.filter { it.camera }.map { it.id }.toSet())
    }

    /** Off, the choices are only prepared; on, they apply. */
    fun choose(p: BackupPlan) {
        plan = p
        if (p.on) photos.plan = p
    }
    val ask: () -> Unit = {
        scope.launch {
            access = photos.askAccess()
            denied = access == PhotoAccess.NONE
        }
    }
    val noSpace = room?.quota_bytes == 0L

    Box(Modifier.fillMaxSize()) {
        LazyColumn(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars), contentPadding = PaddingValues(bottom = Tok.Sp10)) {
            item(key = "head") {
                Row(Modifier.fillMaxWidth().padding(start = Tok.Sp2, end = Tok.Gutter, top = Tok.Sp2), verticalAlignment = Alignment.CenterVertically) {
                    IconButton(Icons.ArrowLeft, stringResource(Res.string.back), { nav.back() })
                    T(stringResource(Res.string.photos_title), Type.Title)
                }
                T(stringResource(Res.string.photos_lead), Type.Body, Tok.TextSecondary, Modifier.padding(horizontal = Tok.Gutter, vertical = Tok.Sp3))
            }
            if (noSpace) {
                item(key = "no-space") { Card { T(stringResource(Res.string.photos_no_space), Type.Body, Tok.TextSecondary) } }
                if (!plan.on) return@LazyColumn
            }
            if (plan.on) item(key = "status") { Standing(status, waiting, room) { photos.runNow() } }
            if (access == PhotoAccess.NONE) {
                item(key = "access") {
                    Card {
                        T(stringResource(if (denied || plan.on) Res.string.photos_denied else Res.string.photos_choose_why), Type.Body, Tok.TextSecondary)
                        Spacer(Modifier.height(Tok.Sp4))
                        if (denied || plan.on) Button(stringResource(Res.string.photos_open_settings), { photos.openSettings() }, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast)
                        else Button(stringResource(Res.string.photos_choose), ask, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.Image)
                    }
                }
            } else {
                if (access == PhotoAccess.SOME) {
                    item(key = "some") {
                        Card {
                            T(stringResource(Res.string.photos_some), Type.Body, Tok.TextSecondary)
                            Spacer(Modifier.height(Tok.Sp4))
                            // Asked again, Android 14 only reopens its picker: the whole access is given in its settings.
                            Button(stringResource(Res.string.photos_open_settings), { photos.openSettings() }, Modifier.fillMaxWidth())
                        }
                    }
                }
                item(key = "albums") { Albums(albums, plan, ::choose) }
                item(key = "choices") {
                    Column(Modifier.padding(horizontal = Tok.Gutter)) {
                        Toggle(stringResource(Res.string.photos_wifi), stringResource(Res.string.photos_wifi_lead), plan.wifiOnly) { choose(plan.copy(wifiOnly = it)) }
                        Toggle(
                            stringResource(Res.string.photos_older), stringResource(if (plan.on) Res.string.photos_older_lead_on else Res.string.photos_older_lead),
                            plan.older,
                        ) { choose(plan.copy(older = it)) }
                    }
                }
            }
            item(key = "switch") {
                Column(Modifier.padding(horizontal = Tok.Gutter, vertical = Tok.Sp5)) {
                    if (plan.on) {
                        Button(stringResource(Res.string.photos_stop), { stopping = true }, Modifier.fillMaxWidth(), kind = ButtonKind.Ghost)
                    } else if (access != PhotoAccess.NONE) {
                        Button(
                            stringResource(Res.string.photos_start), { choose(plan.copy(on = true, since = photos.nowSeconds())) },
                            Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, icon = Icons.Upload, enabled = plan.albums.isNotEmpty(),
                        )
                    }
                }
            }
        }
        if (stopping) {
            Confirm(
                stringResource(Res.string.photos_stop), stringResource(Res.string.photos_stop_detail), stringResource(Res.string.photos_stop),
                onConfirm = { plan = plan.copy(on = false); photos.plan = plan }, onDismiss = { stopping = false },
            )
        }
    }
}

@Composable
private fun Card(content: @Composable ColumnScope.() -> Unit) {
    Column(
        Modifier.padding(horizontal = Tok.Gutter, vertical = Tok.Sp2).fillMaxWidth().background(Tok.Surface1, Tok.RLg)
            .border(1.dp, Tok.BorderSubtle, Tok.RLg).padding(Tok.Sp4),
        content = content,
    )
}

/** What stopped the copy and needs saying in full; null when nothing did, or it only waits for Wi-Fi. */
private fun problem(s: BackupStatus) = when (s.stop.takeIf { !s.running }) {
    BackupStop.QUOTA -> Res.string.photos_stop_quota
    BackupStop.SERVER_FULL -> Res.string.photos_stop_disk
    BackupStop.NETWORK -> Res.string.photos_stop_network
    BackupStop.SERVER -> Res.string.photos_stop_server
    BackupStop.SIGNED_OUT -> Res.string.photos_stop_signed_out
    BackupStop.NO_SPACE -> Res.string.photos_no_space
    BackupStop.NO_ACCESS -> Res.string.photos_denied
    BackupStop.WIFI, null -> null
}

/** Where it stands, in a few words. */
@Composable
private fun headline(s: BackupStatus, waitsForWifi: Boolean): String {
    val why = problem(s)
    return when {
        s.running && s.total > 0 -> stringResource(Res.string.photos_running, minOf(s.done + 1, s.total), s.total)
        s.running -> stringResource(Res.string.photos_looking)
        waitsForWifi || s.stop == BackupStop.WIFI -> stringResource(Res.string.photos_wait_wifi)
        why != null -> stringResource(why)
        s.endedAt > 0 && s.done >= s.total -> stringResource(Res.string.photos_up_to_date)
        else -> stringResource(Res.string.photos_wait_next)
    }
}

@OptIn(ExperimentalTime::class)
@Composable
private fun Standing(s: BackupStatus, waitsForWifi: Boolean, room: MyLibrary?, onNow: () -> Unit) {
    Card {
        T(headline(s, waitsForWifi), Type.Label, if (!waitsForWifi && problem(s) != null) Tok.Danger else Tok.Text)
        if (s.running && s.total > 0) {
            if (s.name.isNotEmpty()) T(s.name, Type.Caption, Tok.TextMuted, maxLines = 1)
            Spacer(Modifier.height(Tok.Sp3))
            ProgressLine((s.done + s.fraction) / s.total)
            Spacer(Modifier.height(Tok.Sp1))
        }
        Spacer(Modifier.height(Tok.Sp2))
        if (s.saved > 0) T(pluralStringResource(Res.plurals.photos_saved, s.saved, s.saved), Type.Small, Tok.TextSecondary)
        room?.takeIf { it.quota_bytes > 0 }?.let { T(stringResource(Res.string.photos_space, bytes(it.used_bytes), bytes(it.quota_bytes)), Type.Small, Tok.TextSecondary) }
        if (!s.running && s.endedAt > 0) {
            ago(Instant.fromEpochMilliseconds(s.endedAt).toString())?.let { T(stringResource(Res.string.photos_last, it), Type.Small, Tok.TextMuted) }
        }
        if (s.refused.isNotEmpty()) {
            val names = s.refused.take(3).joinToString(", ") + if (s.refused.size > 3) "…" else ""
            Spacer(Modifier.height(Tok.Sp2))
            T(pluralStringResource(Res.plurals.photos_refused, s.refused.size, s.refused.size, names), Type.Small, Tok.Danger)
        }
        if (s.unsupported > 0) T(pluralStringResource(Res.plurals.photos_unsupported, s.unsupported, s.unsupported), Type.Small, Tok.TextMuted)
        if (!s.running) {
            Spacer(Modifier.height(Tok.Sp4))
            Button(stringResource(Res.string.photos_now), onNow, Modifier.fillMaxWidth(), icon = Icons.Upload, enabled = !waitsForWifi)
        }
    }
}

/** The phone's albums, the camera first; a touch adds or removes one. */
@Composable
private fun Albums(albums: List<DeviceAlbum>?, plan: BackupPlan, choose: (BackupPlan) -> Unit) {
    Column(Modifier.padding(horizontal = Tok.Gutter)) {
        Spacer(Modifier.height(Tok.Sp5))
        T(stringResource(Res.string.photos_albums), Type.Section)
        Spacer(Modifier.height(Tok.Sp2))
        if (albums == null) return@Column
        if (albums.isEmpty()) T(stringResource(Res.string.photos_albums_none), Type.Body, Tok.TextMuted)
        if (plan.albums.isEmpty() && albums.isNotEmpty()) T(stringResource(Res.string.photos_no_album), Type.Small, if (plan.on) Tok.Danger else Tok.TextMuted)
        for (a in albums) {
            val on = a.id in plan.albums
            val name = a.name.ifBlank { stringResource(Res.string.photos_album_unnamed) }
            Row(
                Modifier.fillMaxWidth().clip(Tok.RMd).semantics { selected = on }
                    .clickable(role = Role.Checkbox, onClickLabel = name) { choose(plan.copy(albums = if (on) plan.albums - a.id else plan.albums + a.id)) }
                    .padding(vertical = Tok.Sp3),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Box(
                    Modifier.size(24.dp).background(if (on) Tok.Text else Tok.Surface2, Tok.RSm).border(1.dp, if (on) Tok.Text else Tok.BorderSubtle, Tok.RSm),
                    contentAlignment = Alignment.Center,
                ) { if (on) Icon(Icons.Check, size = 16.dp, tint = Tok.OnContrast) }
                Spacer(Modifier.width(Tok.Sp3))
                T(name, Type.Label, modifier = Modifier.weight(1f), maxLines = 1)
                T(pluralStringResource(Res.plurals.photos_count, a.count, a.count), Type.Small, Tok.TextMuted)
            }
        }
    }
}
