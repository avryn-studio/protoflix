package dev.protoflix.mobile.screens

import dev.protoflix.mobile.res.admin_invite_qr
import dev.protoflix.mobile.ui.reasonLine
import dev.protoflix.core.api.PASSWORD_REQUIRED
import dev.protoflix.core.api.WelcomeCheck
import dev.protoflix.core.api.welcomeChecks
import dev.protoflix.mobile.res.admin_account_link
import dev.protoflix.core.api.events
import dev.protoflix.core.api.deleteAccount
import dev.protoflix.mobile.res.admin_account_delete
import dev.protoflix.mobile.res.admin_reset_share
import dev.protoflix.mobile.res.admin_reset_message
import dev.protoflix.mobile.res.admin_reset_message_link
import dev.protoflix.mobile.res.admin_reset_lead
import dev.protoflix.mobile.res.admin_reset_done
import dev.protoflix.mobile.res.admin_reset_create
import dev.protoflix.mobile.res.admin_account_delete_detail
import dev.protoflix.mobile.res.admin_account_deleted
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBars
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.LazyListScope
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import dev.protoflix.core.api.AccountAdminView
import dev.protoflix.core.api.AdminSession
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.Device
import dev.protoflix.core.api.GuardianDisk
import dev.protoflix.core.api.GuardianEvent
import dev.protoflix.core.api.GuardianOverview
import dev.protoflix.core.api.Invitation
import dev.protoflix.core.api.createPasswordReset
import dev.protoflix.core.api.Job
import dev.protoflix.core.api.Library
import dev.protoflix.core.api.ServerHealth
import dev.protoflix.core.api.UpdateStatus
import dev.protoflix.core.api.acknowledgeAlert
import dev.protoflix.core.api.accounts
import dev.protoflix.core.api.adminServer
import dev.protoflix.core.api.applyUpdate
import dev.protoflix.core.api.cancelJob
import dev.protoflix.core.api.checkUpdates
import dev.protoflix.core.api.confirmPassword
import dev.protoflix.core.api.guardian
import dev.protoflix.core.api.invite
import dev.protoflix.core.api.jobs
import dev.protoflix.core.api.libraries
import dev.protoflix.core.api.liveSessions
import dev.protoflix.core.api.myDevices
import dev.protoflix.core.api.retryJob
import dev.protoflix.core.api.revokeDevice
import dev.protoflix.core.api.scanLibrary
import dev.protoflix.core.api.stopSession
import dev.protoflix.core.api.updates
import dev.protoflix.core.api.catalogReview
import dev.protoflix.mobile.res.identify_title
import dev.protoflix.mobile.res.identify_waiting
import dev.protoflix.mobile.res.identify_waiting_text
import dev.protoflix.mobile.LocalPlatform
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.admin_accounts
import dev.protoflix.mobile.res.admin_alert_seen
import dev.protoflix.mobile.res.admin_alerts
import dev.protoflix.mobile.res.admin_alerts_none
import dev.protoflix.mobile.res.admin_devices
import dev.protoflix.mobile.res.admin_device_current
import dev.protoflix.mobile.res.admin_device_revoke
import dev.protoflix.mobile.res.admin_device_revoke_detail
import dev.protoflix.mobile.res.admin_disk_absent
import dev.protoflix.mobile.res.admin_disk_free
import dev.protoflix.mobile.res.admin_disks
import dev.protoflix.mobile.res.admin_downloads
import dev.protoflix.mobile.res.admin_engine_missing
import dev.protoflix.mobile.res.admin_invite
import dev.protoflix.mobile.res.admin_invite_as
import dev.protoflix.mobile.res.admin_invite_done
import dev.protoflix.mobile.res.admin_invite_lead
import dev.protoflix.mobile.res.admin_library_items
import dev.protoflix.mobile.res.admin_invite_share
import dev.protoflix.mobile.res.admin_jobs
import dev.protoflix.mobile.res.admin_jobs_none
import dev.protoflix.mobile.res.admin_job_cancel
import dev.protoflix.mobile.res.admin_job_cancel_detail
import dev.protoflix.mobile.res.admin_job_cancelled
import dev.protoflix.mobile.res.admin_job_retried
import dev.protoflix.mobile.res.admin_job_retry
import dev.protoflix.mobile.res.admin_libraries
import dev.protoflix.mobile.res.admin_library_line
import dev.protoflix.mobile.res.admin_scan
import dev.protoflix.mobile.res.admin_scan_started
import dev.protoflix.mobile.res.admin_session_stop
import dev.protoflix.mobile.res.admin_session_stop_detail
import dev.protoflix.mobile.res.admin_session_stopped
import dev.protoflix.mobile.res.admin_sessions
import dev.protoflix.mobile.res.admin_sessions_none
import dev.protoflix.mobile.res.admin_title
import dev.protoflix.mobile.res.admin_unlock
import dev.protoflix.mobile.res.admin_unlock_action
import dev.protoflix.mobile.res.admin_unlock_lead
import dev.protoflix.mobile.res.admin_update_apply
import dev.protoflix.mobile.res.admin_update_apply_detail
import dev.protoflix.mobile.res.admin_update_available
import dev.protoflix.mobile.res.admin_update_check
import dev.protoflix.mobile.res.admin_update_current
import dev.protoflix.mobile.res.admin_update_disabled
import dev.protoflix.mobile.res.admin_update_failed
import dev.protoflix.mobile.res.admin_update_progress
import dev.protoflix.mobile.res.admin_update_started
import dev.protoflix.mobile.res.admin_update_unmanaged
import dev.protoflix.mobile.res.admin_update_waiting
import dev.protoflix.mobile.res.admin_updates
import dev.protoflix.mobile.res.admin_uptime
import dev.protoflix.mobile.res.error_credentials
import dev.protoflix.mobile.res.guardian_corrupted
import dev.protoflix.mobile.res.guardian_disk_absent
import dev.protoflix.mobile.res.guardian_low_space
import dev.protoflix.mobile.res.guardian_other
import dev.protoflix.mobile.res.guardian_read_only
import dev.protoflix.mobile.res.guardian_smart_degrading
import dev.protoflix.mobile.res.guardian_smart_failing
import dev.protoflix.mobile.res.guardian_unreadable
import dev.protoflix.mobile.res.guardian_unstable
import dev.protoflix.mobile.res.job_cancelled
import dev.protoflix.mobile.res.job_failed
import dev.protoflix.mobile.res.job_queued
import dev.protoflix.mobile.res.job_retry_wait
import dev.protoflix.mobile.res.job_running
import dev.protoflix.mobile.res.account_password_current
import dev.protoflix.mobile.res.admin_invite_admin
import dev.protoflix.mobile.res.admin_password_lead
import dev.protoflix.mobile.res.role_admin
import dev.protoflix.mobile.res.role_admin_short
import dev.protoflix.mobile.res.role_adult
import dev.protoflix.mobile.res.role_child
import dev.protoflix.mobile.res.sign_in_password
import dev.protoflix.mobile.ui.Button
import dev.protoflix.mobile.ui.ButtonKind
import dev.protoflix.mobile.ui.Confirm
import dev.protoflix.mobile.ui.Field
import dev.protoflix.mobile.ui.Icon
import dev.protoflix.mobile.ui.IconButton
import dev.protoflix.mobile.ui.Icons
import dev.protoflix.mobile.ui.LocalNav
import dev.protoflix.mobile.ui.LocalSession
import dev.protoflix.mobile.ui.Notice
import dev.protoflix.mobile.ui.ProgressLine
import dev.protoflix.mobile.ui.Route
import dev.protoflix.mobile.ui.Spinner
import dev.protoflix.mobile.ui.T
import dev.protoflix.mobile.ui.Tok
import dev.protoflix.mobile.ui.Type
import dev.protoflix.mobile.ui.ago
import dev.protoflix.mobile.ui.bytes
import dev.protoflix.mobile.ui.duration
import dev.protoflix.mobile.ui.errorMessage
import dev.protoflix.mobile.ui.errorText
import dev.protoflix.mobile.ui.modeText
import dev.protoflix.mobile.ui.reasonText
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.coroutineScope
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull
import org.jetbrains.compose.resources.StringResource
import org.jetbrains.compose.resources.getString
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource

/** What the page shows, read together: a section the server refuses is left out, never the whole page. */
private class AdminData(
    val server: ServerHealth?,
    val guardian: GuardianOverview?,
    val sessions: List<AdminSession>,
    val updates: UpdateStatus?,
    val libraries: List<Library>,
    val jobs: List<Job>,
    val accounts: List<AccountAdminView>,
    val devices: List<Device>,
    val checks: List<WelcomeCheck> = emptyList(),
)

/** An action the server does only with the administrator's own password, given again (audit 2026-12, D4). */
private class Asked(val action: String, val run: suspend (String) -> Unit)

/** A question waiting for its answer before an action. */
private class Pending(val title: String, val detail: String?, val action: String, val run: suspend () -> String?)

/**
 * The server from the phone (ADR 0033): what is wrong, who is watching, what runs, what to update, who comes in.
 * Read again every five seconds while it is shown; every gesture is the server's own route, its rights checked there.
 */
@Composable
fun AdminScreen() {
    val session = LocalSession.current
    val api = session.api ?: return
    val account = session.account
    if (account?.admin_password_required == true) {
        Unlock()
        return
    }
    var data by remember { mutableStateOf<AdminData?>(null) }
    var failure by remember { mutableStateOf<Throwable?>(null) }
    var reload by remember { mutableIntStateOf(0) }
    val notice = remember { Notice() }
    var pending by remember { mutableStateOf<Pending?>(null) }
    var openSession by remember { mutableStateOf<AdminSession?>(null) }
    var invitation by remember { mutableStateOf<Invitation?>(null) }
    // A code for a forgotten password, given once by the server (ADR 0056): for whom, and the code.
    var resetCode by remember { mutableStateOf<Pair<String, dev.protoflix.core.api.PasswordResetIssued>?>(null) }
    var asked by remember { mutableStateOf<Asked?>(null) }
    val scope = rememberCoroutineScope()

    // The page is read when it opens, after an action, and when the server says something changed (its event
    // stream); without the stream, once a minute. The stream also says nothing of updates: the minute covers them.
    var dirty by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        var last: String? = null
        // A stream that ends (a proxy closing idle connections, a server restarting) is opened again after a wait that
        // doubles up to half a minute; an event heard sets it back to a second.
        var wait = STREAM_RETRY_MIN_MS
        while (true) {
            var heard = false
            try {
                last = api.events(listOf("sessions", "jobs", "libraries", "guardian", "modules"), last) { dirty = true; heard = true }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
            }
            dirty = true
            if (heard) wait = STREAM_RETRY_MIN_MS
            delay(wait)
            wait = (wait * 2).coerceAtMost(STREAM_RETRY_MAX_MS)
        }
    }

    // One read at a time, never cut short: what is asked meanwhile (an action, an event) is read right after it.
    // A read cancelled at each event would never end on a slow server, and the page would stay as it was.
    LaunchedEffect(Unit) {
        var loaded = -1
        while (true) {
            // Woken by an event or an action; without either, once a minute.
            withTimeoutOrNull(RELOAD_EVERY_MS) { snapshotFlow { dirty || reload != loaded }.first { it } }
            dirty = false
            loaded = reload
            try {
                data = coroutineScope {
                    val server = async { runCatching { api.adminServer() }.getOrNull() }
                    val guardian = async { runCatching { api.guardian() }.getOrNull() }
                    val sessions = async { api.liveSessions() }
                    val updates = async { runCatching { api.updates() }.getOrNull() }
                    val libraries = async { runCatching { api.libraries() }.getOrDefault(emptyList()) }
                    val jobs = async { runCatching { api.jobs(limit = 40).items }.getOrDefault(emptyList()) }
                    val accounts = async { runCatching { api.accounts() }.getOrDefault(emptyList()) }
                    val checks = async { runCatching { api.welcomeChecks() }.getOrDefault(emptyList()) }
                    val devices = async { runCatching { api.myDevices() }.getOrDefault(emptyList()) }
                    AdminData(server.await(), guardian.await(), sessions.await(), updates.await(), libraries.await(), jobs.await(), accounts.await(), devices.await(), checks.await())
                }
                failure = null
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                // A quick-code session lost its rights, or another account signed in: read who we are again.
                if (e is ApiError && e.status == 403) runCatching { session.account = api.me() }
                failure = e
            }
        }
    }

    /** Runs an action, says what it did, and reads the page again at once. */
    fun act(run: suspend () -> String?) {
        scope.launch {
            try {
                run()?.let(notice::show)
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                notice.show(actionError(e))
            }
            reload++
        }
    }

    /** Runs an action, and again with the password when the server asks for it. */
    fun actAs(action: String, run: suspend (String?) -> Unit) = act {
        try {
            run(null)
        } catch (e: ApiError) {
            if (e.code != PASSWORD_REQUIRED) throw e
            asked = Asked(action) { run(it) }
        }
        null
    }

    Box(Modifier.fillMaxSize()) {
        val d = data
        val list = rememberLazyListState()
        val inviteAction = stringResource(Res.string.admin_invite_admin)
        val resetAction = stringResource(Res.string.admin_reset_create)
        LazyColumn(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars), list, contentPadding = PaddingValues(bottom = Tok.Sp10)) {
            item(key = "head") { Header(d?.server) }
            if (d == null) {
                item(key = "wait") {
                    Box(Modifier.fillMaxWidth().padding(Tok.Sp10), contentAlignment = Alignment.Center) {
                        failure?.let { T(errorText(it), Type.Body, Tok.TextSecondary) } ?: Spinner()
                    }
                }
                return@LazyColumn
            }
            alerts(d.guardian) { e -> act { api.acknowledgeAlert(e.id); null } }
            disks(d.guardian)
            sessions(d.sessions) { openSession = it }
            item(key = "updates") {
                d.updates?.let { u ->
                    Updates(u, onCheck = { act { api.checkUpdates(); null } }, onApply = {
                        pending = Pending(getString(Res.string.admin_update_apply), getString(Res.string.admin_update_apply_detail, u.latest?.version.orEmpty()), getString(Res.string.admin_update_apply)) {
                            api.applyUpdate(); getString(Res.string.admin_update_started)
                        }
                    })
                }
            }
            libraries(d.libraries) { l -> act { api.scanLibrary(l.id); getString(Res.string.admin_scan_started, l.name) } }
            jobs(d.jobs, onRetry = { j -> act { api.retryJob(j.id); getString(Res.string.admin_job_retried) } }, onCancel = { j ->
                pending = Pending(getString(Res.string.admin_job_cancel), getString(Res.string.admin_job_cancel_detail, j.label), getString(Res.string.admin_job_cancel)) {
                    api.cancelJob(j.id); getString(Res.string.admin_job_cancelled)
                }
            })
            accounts(
                d.accounts, d.checks, self = account?.id,
                onInvite = { role -> actAs(inviteAction) { invitation = api.invite(role, it) } },
                onReset = { a -> actAs(resetAction) { resetCode = a.display_name.ifEmpty { a.email.orEmpty() } to api.createPasswordReset(a.id, it) } },
            ) { a ->
                val name = a.display_name.ifEmpty { a.email.orEmpty() }
                pending = Pending(getString(Res.string.admin_account_delete), getString(Res.string.admin_account_delete_detail, name), getString(Res.string.admin_account_delete)) {
                    api.deleteAccount(a.id); getString(Res.string.admin_account_deleted, name)
                }
            }
            devices(d.devices) { dev ->
                pending = Pending(getString(Res.string.admin_device_revoke), getString(Res.string.admin_device_revoke_detail, dev.name), getString(Res.string.admin_device_revoke)) {
                    api.revokeDevice(dev.id); null
                }
            }
            item(key = "identify") { IdentifyLink() }
            item(key = "downloads") { DownloadsLink() }
        }
        notice.Host(Modifier.align(Alignment.BottomCenter))

        openSession?.let { s ->
            SessionSheet(s, onClose = { openSession = null }, onStop = {
                pending = Pending(getString(Res.string.admin_session_stop), getString(Res.string.admin_session_stop_detail, s.account.display_name, s.title), getString(Res.string.admin_session_stop)) {
                    api.stopSession(s.id); openSession = null; getString(Res.string.admin_session_stopped)
                }
            })
        }
        asked?.let { a -> PasswordSheet(a) { asked = null; reload++ } }
        invitation?.let { InvitationSheet(it) { invitation = null } }
        resetCode?.let { (who, issued) -> ResetCodeSheet(who, issued) { resetCode = null } }
        pending?.let { p -> Confirm(p.title, p.detail, p.action, onConfirm = { act(p.run) }, onDismiss = { pending = null }) }
    }
}

/** What went wrong with an action: a wrong password said as such, the rest as everywhere else. */
private suspend fun actionError(e: Exception): String =
    if (e is ApiError && e.code == "invalid_credentials") getString(Res.string.error_credentials) else errorMessage(e)

@Composable
private fun Header(server: ServerHealth?) {
    Column(Modifier.fillMaxWidth().padding(start = Tok.Gutter + 2.dp, end = Tok.Gutter, top = Tok.Sp6)) {
        T(stringResource(Res.string.admin_title), Type.Hero)
        if (server != null) {
            val up = stringResource(Res.string.admin_uptime, duration(server.uptime_ms))
            T(listOf("ProtoFlix ${server.version}", up).joinToString(" · "), Type.Body, Tok.TextMuted)
            if (server.engine.state != "ok") {
                Spacer(Modifier.height(Tok.Sp2))
                T(stringResource(Res.string.admin_engine_missing), Type.Small, Tok.Warning)
            }
        }
    }
}

@Composable
private fun Section(title: String, count: Int? = null) {
    Row(Modifier.fillMaxWidth().padding(start = Tok.Gutter + 2.dp, end = Tok.Gutter, top = Tok.Sp8, bottom = Tok.Sp3), verticalAlignment = Alignment.CenterVertically) {
        T(title, Type.Section, modifier = Modifier.weight(1f))
        count?.let { T(it.toString(), Type.Label, Tok.TextMuted) }
    }
}

/** A row of the page: a surface with its content, touched when it leads somewhere. */
@Composable
private fun Card(onClick: (() -> Unit)? = null, content: @Composable () -> Unit) {
    Box(
        Modifier
            .fillMaxWidth()
            .padding(horizontal = Tok.Gutter, vertical = 4.dp)
            .background(Tok.Surface1, Tok.RLg)
            .border(1.dp, Tok.BorderSubtle, Tok.RLg)
            .then(if (onClick != null) Modifier.clickable(role = Role.Button, onClick = onClick) else Modifier)
            .padding(Tok.Sp4),
    ) { content() }
}

private fun severityColor(severity: String) = when (severity) {
    "critical" -> Tok.Danger
    "warning" -> Tok.Warning
    else -> Tok.Info
}

private fun guardianKind(kind: String): StringResource = when (kind) {
    "corrupted" -> Res.string.guardian_corrupted
    "unreadable" -> Res.string.guardian_unreadable
    "unstable" -> Res.string.guardian_unstable
    "disk_absent" -> Res.string.guardian_disk_absent
    "read_only" -> Res.string.guardian_read_only
    "low_space" -> Res.string.guardian_low_space
    "smart_failing" -> Res.string.guardian_smart_failing
    "smart_degrading" -> Res.string.guardian_smart_degrading
    else -> Res.string.guardian_other
}

private fun LazyListScope.alerts(g: GuardianOverview?, onSeen: (GuardianEvent) -> Unit) {
    if (g == null) return
    item(key = "alerts-title") { Section(stringResource(Res.string.admin_alerts), g.alerts.size.takeIf { it > 0 }) }
    if (g.alerts.isEmpty()) {
        item(key = "alerts-none") { Card { T(stringResource(Res.string.admin_alerts_none), Type.Body, Tok.TextSecondary) } }
        return
    }
    items(g.alerts, key = { "alert-" + it.id }) { e ->
        Card {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Box(Modifier.size(10.dp).background(severityColor(e.severity), Tok.RPill))
                Spacer(Modifier.width(Tok.Sp3))
                Column(Modifier.weight(1f)) {
                    T(stringResource(guardianKind(e.kind)), Type.Label)
                    listOfNotNull(e.path ?: e.disk_label, ago(e.at)).joinToString(" · ").takeIf { it.isNotEmpty() }?.let {
                        T(it, Type.Caption, Tok.TextMuted, maxLines = 2)
                    }
                }
                Button(stringResource(Res.string.admin_alert_seen), { onSeen(e) }, kind = ButtonKind.Ghost)
            }
        }
    }
}

private fun LazyListScope.disks(g: GuardianOverview?) {
    if (g == null || g.disks.isEmpty()) return
    item(key = "disks-title") { Section(stringResource(Res.string.admin_disks)) }
    items(g.disks, key = { "disk-" + it.id }) { disk -> Card { Disk(disk) } }
}

@Composable
private fun Disk(disk: GuardianDisk) {
    val volume = disk.health.volumes.firstOrNull { it.total_bytes != null }
    Row(verticalAlignment = Alignment.CenterVertically) {
        Icon(Icons.Server, size = 20.dp, tint = if (disk.state == "absent") Tok.Danger else Tok.TextSecondary)
        Spacer(Modifier.width(Tok.Sp3))
        Column(Modifier.weight(1f)) {
            T(disk.label, Type.Label, maxLines = 1)
            when {
                disk.state == "absent" -> T(stringResource(Res.string.admin_disk_absent), Type.Caption, Tok.Danger)
                volume != null -> {
                    val total = volume.total_bytes ?: 0
                    val free = volume.free_bytes ?: 0
                    T(stringResource(Res.string.admin_disk_free, bytes(free), bytes(total)), Type.Caption, Tok.TextMuted)
                    Spacer(Modifier.height(Tok.Sp2))
                    ProgressLine(if (total > 0) 1f - free.toFloat() / total else 0f)
                }
            }
        }
    }
}

private fun LazyListScope.sessions(list: List<AdminSession>, onOpen: (AdminSession) -> Unit) {
    item(key = "sessions-title") { Section(stringResource(Res.string.admin_sessions), list.size.takeIf { it > 0 }) }
    if (list.isEmpty()) {
        item(key = "sessions-none") { Card { T(stringResource(Res.string.admin_sessions_none), Type.Body, Tok.TextSecondary) } }
        return
    }
    items(list, key = { "session-" + it.id }) { s ->
        Card(onClick = { onOpen(s) }) {
            Column {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        T(sessionTitle(s), Type.Label, maxLines = 1)
                        T(listOf(s.account.display_name, s.device.ifEmpty { s.client }).filter { it.isNotEmpty() }.joinToString(" · "), Type.Caption, Tok.TextMuted, maxLines = 1)
                    }
                    ModeChip(s.mode)
                }
                if (s.duration_ms > 0) {
                    Spacer(Modifier.height(Tok.Sp3))
                    ProgressLine(s.position_ms.toFloat() / s.duration_ms)
                }
            }
        }
    }
}

private fun sessionTitle(s: AdminSession): String = s.episode?.let { "${s.title} · S${it.season}E${it.number}" } ?: s.title

@Composable
private fun ModeChip(mode: String) {
    val (title, _) = modeText(mode)
    val tone = if (mode == "direct_play") Tok.Success else if (mode == "transcode") Tok.Warning else Tok.Info
    T(
        stringResource(title), Type.Tiny, tone,
        Modifier.border(1.dp, tone.copy(alpha = 0.5f), Tok.RSm).padding(horizontal = 6.dp, vertical = 2.dp),
        maxLines = 1,
    )
}

@Composable
private fun SessionSheet(s: AdminSession, onClose: () -> Unit, onStop: suspend () -> Unit) {
    val scope = rememberCoroutineScope()
    BottomSheet(onClose) {
        T(sessionTitle(s), Type.Heading)
        T(listOf(s.account.display_name, s.device.ifEmpty { s.client }).filter { it.isNotEmpty() }.joinToString(" · "), Type.Small, Tok.TextMuted)
        Spacer(Modifier.height(Tok.Sp4))
        val (title, detail) = modeText(s.mode)
        T(stringResource(title), Type.Label)
        T(stringResource(detail), Type.Body, Tok.TextSecondary)
        s.reasons.distinctBy { it.code }.forEach { r ->
            Row(Modifier.padding(top = Tok.Sp1)) {
                T("•", Type.Body, Tok.TextDim)
                Spacer(Modifier.width(Tok.Sp2))
                T(reasonLine(r), Type.Body, Tok.TextSecondary)
            }
        }
        s.transcode_speed?.let { T("× ${(it * 10).toInt() / 10.0}" + (s.encoder?.let { e -> " · $e" } ?: ""), Type.Caption, Tok.TextMuted, Modifier.padding(top = Tok.Sp2)) }
        Spacer(Modifier.height(Tok.Sp6))
        Button(stringResource(Res.string.admin_session_stop), { scope.launch { onStop() } }, Modifier.fillMaxWidth(), kind = ButtonKind.Secondary, icon = Icons.X)
    }
}

@Composable
private fun Updates(u: UpdateStatus, onCheck: () -> Unit, onApply: suspend () -> Unit) {
    val scope = rememberCoroutineScope()
    Section(stringResource(Res.string.admin_updates))
    Card {
        Column {
            T(stringResource(Res.string.admin_update_current, u.current_version), Type.Label)
            val latest = u.latest
            when {
                !u.managed -> T(stringResource(Res.string.admin_update_unmanaged), Type.Small, Tok.TextMuted)
                !u.enabled -> T(stringResource(Res.string.admin_update_disabled), Type.Small, Tok.TextMuted)
                u.state == "downloading" -> {
                    T(stringResource(Res.string.admin_update_progress, latest?.version.orEmpty()), Type.Small, Tok.TextSecondary)
                    Spacer(Modifier.height(Tok.Sp2))
                    ProgressLine(u.progress.toFloat())
                }
                u.state == "waiting_for_playback" -> T(stringResource(Res.string.admin_update_waiting, latest?.version.orEmpty()), Type.Small, Tok.TextSecondary)
                latest != null -> T(stringResource(Res.string.admin_update_available, latest.version), Type.Small, Tok.Success)
            }
            u.last_result?.takeIf { !it.ok }?.let { T(stringResource(Res.string.admin_update_failed, it.to), Type.Small, Tok.Danger) }
            if (u.managed && u.enabled) {
                Spacer(Modifier.height(Tok.Sp3))
                Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                    Button(stringResource(Res.string.admin_update_check), onCheck, icon = Icons.RotateCw)
                    if (latest != null && u.state == "available") {
                        Button(stringResource(Res.string.admin_update_apply), { scope.launch { onApply() } }, kind = ButtonKind.Contrast)
                    }
                }
            }
        }
    }
}

private fun LazyListScope.libraries(list: List<Library>, onScan: (Library) -> Unit) {
    if (list.isEmpty()) return
    item(key = "libraries-title") { Section(stringResource(Res.string.admin_libraries)) }
    items(list, key = { "library-" + it.id }) { l ->
        Card {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    T(l.name, Type.Label, maxLines = 1)
                    val line = stringResource(Res.string.admin_library_line, pluralStringResource(Res.plurals.admin_library_items, l.item_count, l.item_count), ago(l.admin?.last_scan_at) ?: "—")
                    T(line, Type.Caption, if (l.admin?.sources?.any { it.state != "online" } == true) Tok.Warning else Tok.TextMuted)
                }
                Button(stringResource(Res.string.admin_scan), { onScan(l) }, kind = ButtonKind.Ghost, icon = Icons.RotateCw)
            }
        }
    }
}

private val ACTIVE = setOf("running", "queued", "retry_wait")
private val BROKEN = setOf("failed", "dead_letter")

private fun jobState(state: String): StringResource = when (state) {
    "running" -> Res.string.job_running
    "queued" -> Res.string.job_queued
    "retry_wait" -> Res.string.job_retry_wait
    "cancelled" -> Res.string.job_cancelled
    else -> Res.string.job_failed
}

private fun LazyListScope.jobs(all: List<Job>, onRetry: (Job) -> Unit, onCancel: suspend (Job) -> Unit) {
    // What runs and what failed: finished work needs nothing from the administrator.
    val list = all.filter { it.state in ACTIVE || it.state in BROKEN }.take(15)
    item(key = "jobs-title") { Section(stringResource(Res.string.admin_jobs), list.size.takeIf { it > 0 }) }
    if (list.isEmpty()) {
        item(key = "jobs-none") { Card { T(stringResource(Res.string.admin_jobs_none), Type.Body, Tok.TextSecondary) } }
        return
    }
    items(list, key = { "job-" + it.id }) { j ->
        val scope = rememberCoroutineScope()
        Card {
            Column {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Column(Modifier.weight(1f)) {
                        T(j.label.ifEmpty { j.type }, Type.Label, maxLines = 2)
                        val tone = if (j.state in BROKEN) Tok.Danger else Tok.TextMuted
                        T(listOfNotNull(stringResource(jobState(j.state)), j.error?.message?.takeIf { j.state in BROKEN }).joinToString(" · "), Type.Caption, tone, maxLines = 2)
                    }
                    when {
                        j.state in BROKEN -> Button(stringResource(Res.string.admin_job_retry), { onRetry(j) }, kind = ButtonKind.Ghost, icon = Icons.RotateCw)
                        j.state in ACTIVE && !j.cancelling -> IconButton(Icons.X, stringResource(Res.string.admin_job_cancel), { scope.launch { onCancel(j) } })
                    }
                }
                j.progress?.takeIf { j.state == "running" }?.let {
                    Spacer(Modifier.height(Tok.Sp2))
                    ProgressLine(it.toFloat())
                }
            }
        }
    }
}

@Composable
internal fun roleName(role: String): String = stringResource(
    when (role) {
        "admin" -> Res.string.role_admin
        "child" -> Res.string.role_child
        else -> Res.string.role_adult
    },
)

private fun LazyListScope.accounts(
    list: List<AccountAdminView>,
    checks: List<WelcomeCheck>,
    self: String?,
    onInvite: (String) -> Unit,
    onReset: (AccountAdminView) -> Unit,
    onDelete: suspend (AccountAdminView) -> Unit,
) {
    item(key = "accounts-title") { Section(stringResource(Res.string.admin_accounts), list.size.takeIf { it > 0 }) }
    items(list, key = { "account-" + it.id }) { a ->
        val scope = rememberCoroutineScope()
        Card {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    T(a.display_name.ifEmpty { a.email.orEmpty() }, Type.Label, if (a.state == "disabled") Tok.TextDim else Tok.Text, maxLines = 1)
                    T(listOfNotNull(roleName(a.role), a.last_device_name, ago(a.last_active_at)).joinToString(" · "), Type.Caption, Tok.TextMuted, maxLines = 1)
                    // Its connection, as measured on arrival (ADR 0040), when the welcome module is on.
                    checks.firstOrNull { it.account_id == a.id }?.let { c ->
                        T(stringResource(Res.string.admin_account_link, c.down_bps / 1_000_000, c.rtt_ms), Type.Caption, Tok.TextDim, maxLines = 1)
                    }
                }
                // A code for a forgotten password: not for oneself (one's own page changes it), not for a disabled account.
                if (a.id != self && a.state != "disabled") IconButton(Icons.Lock, stringResource(Res.string.admin_reset_create), { onReset(a) })
                // Never one's own account; the server also keeps the last administrator.
                if (a.id != self) IconButton(Icons.Trash, stringResource(Res.string.admin_account_delete), { scope.launch { onDelete(a) } })
            }
        }
    }
    item(key = "invite") {
        var choosing by remember { mutableStateOf(false) }
        Column(Modifier.padding(horizontal = Tok.Gutter, vertical = Tok.Sp2)) {
            if (!choosing) {
                Button(stringResource(Res.string.admin_invite), { choosing = true }, Modifier.fillMaxWidth(), icon = Icons.Plus)
            } else {
                T(stringResource(Res.string.admin_invite_as), Type.Small, Tok.TextSecondary)
                Spacer(Modifier.height(Tok.Sp2))
                Row(horizontalArrangement = Arrangement.spacedBy(Tok.Sp2)) {
                    for (role in listOf("adult", "child", "admin")) {
                        val label = if (role == "admin") stringResource(Res.string.role_admin_short) else roleName(role)
                        Button(label, { choosing = false; onInvite(role) }, Modifier.weight(1f))
                    }
                }
            }
        }
    }
}

private fun LazyListScope.devices(list: List<Device>, onRevoke: suspend (Device) -> Unit) {
    if (list.isEmpty()) return
    item(key = "devices-title") { Section(stringResource(Res.string.admin_devices)) }
    items(list, key = { "device-" + it.id }) { dev ->
        val scope = rememberCoroutineScope()
        Card {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    T(dev.name.ifEmpty { dev.client }, Type.Label, maxLines = 1)
                    val line = if (dev.current) stringResource(Res.string.admin_device_current) else ago(dev.last_seen_at)
                    line?.let { T(it, Type.Caption, Tok.TextMuted) }
                }
                if (!dev.current) Button(stringResource(Res.string.admin_device_revoke), { scope.launch { onRevoke(dev) } }, kind = ButtonKind.Ghost)
            }
        }
    }
}

/** The titles waiting for a choice of record: shown only when there are some, with their number. */
@Composable
private fun IdentifyLink() {
    val api = LocalSession.current.api ?: return
    val nav = LocalNav.current
    var count by remember { mutableStateOf(0) }
    LaunchedEffect(Unit) { count = runCatching { api.catalogReview().size }.getOrDefault(0) }
    if (count == 0) return
    Section(stringResource(Res.string.identify_title), count)
    Card(onClick = { nav.open(Route.Identify) }) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Column(Modifier.weight(1f)) {
                T(pluralStringResource(Res.plurals.identify_waiting, count, count), Type.Label)
                T(stringResource(Res.string.identify_waiting_text), Type.Caption, Tok.TextMuted)
            }
            Icon(Icons.ChevronRight, size = 18.dp, tint = Tok.TextDim)
        }
    }
}

@Composable
private fun DownloadsLink() {
    val nav = LocalNav.current
    Section(stringResource(Res.string.admin_downloads))
    Card(onClick = { nav.open(Route.Downloads(null)) }) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            T(stringResource(Res.string.admin_downloads), Type.Label, modifier = Modifier.weight(1f))
            Icon(Icons.ChevronRight, size = 18.dp, tint = Tok.TextDim)
        }
    }
}

/** The code and address, given once by the server: shown, and handed to the system's share sheet. */
@Composable
private fun InvitationSheet(inv: Invitation, onClose: () -> Unit) {
    val platform = LocalPlatform.current
    val api = LocalSession.current.api
    // The server gives its own path: the link is whole only with the server's address, as this phone reaches it.
    val link = inv.url?.let { api?.absolute(it) ?: it }
    BottomSheet(onClose) {
        T(stringResource(Res.string.admin_invite_done, roleName(inv.role)), Type.Heading)
        Spacer(Modifier.height(Tok.Sp2))
        T(stringResource(Res.string.admin_invite_lead), Type.Small, Tok.TextMuted)
        Spacer(Modifier.height(Tok.Sp4))
        link?.let { T(it, Type.Body, Tok.Text, Modifier.fillMaxWidth().background(Tok.Surface2, Tok.RMd).padding(Tok.Sp3), maxLines = 3) }
        // The same link as a QR code (ADR 0040), for the person beside you to scan from this screen.
        val qr = remember(link) { link?.let { runCatching { platform.qrCode(it) }.getOrNull() } }
        if (qr != null) {
            Spacer(Modifier.height(Tok.Sp4))
            Box(Modifier.fillMaxWidth(), contentAlignment = Alignment.Center) {
                Box(Modifier.size(200.dp).background(Color.White, Tok.RMd).padding(Tok.Sp3)) {
                    androidx.compose.foundation.Image(
                        qr, stringResource(Res.string.admin_invite_qr), Modifier.fillMaxSize(),
                        contentScale = androidx.compose.ui.layout.ContentScale.FillBounds, filterQuality = androidx.compose.ui.graphics.FilterQuality.None,
                    )
                }
            }
        }
        Spacer(Modifier.height(Tok.Sp5))
        val text = link ?: inv.code.orEmpty()
        Button(stringResource(Res.string.admin_invite_share), { platform.share(text) }, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast)
    }
}

/**
 * A code for a forgotten password (ADR 0056), shown once: in groups of four, to read on the phone or send, with the
 * server's page that opens it. Good once, for 24 hours; a restart of the server cancels it.
 */
@Composable
private fun ResetCodeSheet(who: String, issued: dev.protoflix.core.api.PasswordResetIssued, onClose: () -> Unit) {
    val platform = LocalPlatform.current
    val api = LocalSession.current.api
    val code = dev.protoflix.core.api.groupResetCode(issued.code)
    val link = issued.path.takeIf { it.isNotBlank() }?.let { api?.absolute(it) ?: it }
    BottomSheet(onClose) {
        T(stringResource(Res.string.admin_reset_done, who), Type.Heading)
        Spacer(Modifier.height(Tok.Sp2))
        T(stringResource(Res.string.admin_reset_lead), Type.Small, Tok.TextMuted)
        Spacer(Modifier.height(Tok.Sp4))
        T(code, Type.Hero, Tok.Text, Modifier.fillMaxWidth().background(Tok.Surface2, Tok.RMd).padding(Tok.Sp3), maxLines = 1)
        Spacer(Modifier.height(Tok.Sp5))
        val message = if (link != null) stringResource(Res.string.admin_reset_message_link, code, link) else stringResource(Res.string.admin_reset_message, code)
        Button(stringResource(Res.string.admin_reset_share), { platform.share(message) }, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast)
    }
}

/** The administrator's own password, before what opens the server's administration. A wrong one keeps the sheet. */
@Composable
private fun PasswordSheet(asked: Asked, onClose: () -> Unit) {
    val scope = rememberCoroutineScope()
    var password by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val submit: () -> Unit = {
        if (password.isNotEmpty() && !busy) {
            busy = true; error = null
            scope.launch {
                try {
                    asked.run(password)
                    onClose()
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    password = ""
                    error = actionError(e)
                }
                busy = false
            }
        }
    }
    BottomSheet(onClose) {
        T(asked.action, Type.Heading)
        Spacer(Modifier.height(Tok.Sp2))
        T(stringResource(Res.string.admin_password_lead), Type.Body, Tok.TextSecondary)
        Spacer(Modifier.height(Tok.Sp4))
        Field(stringResource(Res.string.account_password_current), password, { password = it; error = null }, keyboard = KeyboardType.Password, password = true, ime = ImeAction.Done, onDone = submit, error = error)
        Spacer(Modifier.height(Tok.Sp4))
        Button(stringResource(Res.string.admin_unlock_action), submit, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = password.isNotEmpty(), busy = busy)
    }
}

/** A quick-code session: watching is open, administering asks for the password once (as on the web). */
@Composable
private fun Unlock() {
    val session = LocalSession.current
    val scope = rememberCoroutineScope()
    var password by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val wrong = stringResource(Res.string.error_credentials)
    val submit: () -> Unit = {
        val api = session.api
        if (api != null && password.isNotEmpty() && !busy) {
            busy = true; error = null
            scope.launch {
                try {
                    api.confirmPassword(password)
                    session.account = api.me()
                } catch (e: CancellationException) {
                    throw e
                } catch (e: Exception) {
                    password = ""
                    error = if (e is ApiError && e.code == "invalid_credentials") wrong else errorMessage(e)
                }
                busy = false
            }
        }
    }
    Column(Modifier.fillMaxSize().windowInsetsPadding(WindowInsets.statusBars).padding(Tok.Sp6)) {
        T(stringResource(Res.string.admin_unlock), Type.Title)
        Spacer(Modifier.height(Tok.Sp2))
        T(stringResource(Res.string.admin_unlock_lead), Type.Body, Tok.TextSecondary)
        Spacer(Modifier.height(Tok.Sp6))
        Field(stringResource(Res.string.sign_in_password), password, { password = it; error = null }, keyboard = KeyboardType.Password, password = true, ime = ImeAction.Done, onDone = submit, error = error)
        Spacer(Modifier.height(Tok.Sp4))
        Button(stringResource(Res.string.admin_unlock_action), submit, Modifier.fillMaxWidth(), kind = ButtonKind.Contrast, enabled = password.isNotEmpty(), busy = busy)
    }
}

/** A panel from the bottom, over the page; a touch outside or the system's back closes it. */
@Composable
internal fun BottomSheet(onClose: () -> Unit, content: @Composable () -> Unit) {
    dev.protoflix.mobile.ui.SystemBack(enabled = true, onBack = onClose)
    Box(
        Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.55f)).clickable(remember { androidx.compose.foundation.interaction.MutableInteractionSource() }, null, onClick = onClose),
        contentAlignment = Alignment.BottomCenter,
    ) {
        Column(
            Modifier.fillMaxWidth().background(Tok.FloatBg, Tok.RXl)
                .clickable(remember { androidx.compose.foundation.interaction.MutableInteractionSource() }, null) {}
                .windowInsetsPadding(WindowInsets.navigationBars).padding(Tok.Sp6),
        ) { content() }
    }
}

/** How the admin page follows the server: its event stream, opened again with a growing wait; a read at least each minute. */
private const val STREAM_RETRY_MIN_MS = 1_000L
private const val STREAM_RETRY_MAX_MS = 30_000L
private const val RELOAD_EVERY_MS = 60_000L
