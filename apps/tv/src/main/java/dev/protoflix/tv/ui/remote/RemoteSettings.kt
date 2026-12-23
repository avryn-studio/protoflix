package dev.protoflix.tv.ui.remote

import android.content.Intent
import android.net.Uri
import android.provider.Settings
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.unit.dp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.lifecycle.repeatOnLifecycle
import dev.protoflix.core.remote.RemoteGrant
import dev.protoflix.core.remote.remoteGrants
import dev.protoflix.core.remote.revokeRemote
import dev.protoflix.core.remote.welcomeRemote
import dev.protoflix.tv.R
import dev.protoflix.tv.remote.RemoteHub
import dev.protoflix.tv.ui.saver.SaverDream
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.design.SettingRow
import dev.protoflix.tv.ui.design.Switch
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/** "Drive from the phone" in the settings (ADR 0044): on or off, opening from the background, accounts accepted. */
@Composable
fun RemoteSettings() {
    val context = LocalContext.current
    val api = LocalSession.current.api
    val scope = rememberCoroutineScope()
    var on by remember { mutableStateOf(RemoteHub.enabled(context)) }
    var canLaunch by remember { mutableStateOf(RemoteHub.canLaunch(context)) }
    var canWake by remember { mutableStateOf(SaverDream.canWake(context)) }
    var grants by remember { mutableStateOf<List<RemoteGrant>>(emptyList()) }
    var adding by remember { mutableStateOf(false) }
    var noScreen by remember { mutableStateOf(false) }
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    // Back from Android's settings: the permission may have changed.
    LaunchedEffect(Unit) {
        lifecycle.repeatOnLifecycle(Lifecycle.State.RESUMED) {
            canLaunch = RemoteHub.canLaunch(context)
            canWake = SaverDream.canWake(context)
            grants = runCatching { api?.remoteGrants() }.getOrNull().orEmpty()
        }
    }

    Column(Modifier.padding(top = 32.dp), verticalArrangement = Arrangement.spacedBy(12.dp)) {
        T(stringResource(R.string.remote_settings_title), Type.H2)
        SettingRow(stringResource(R.string.remote_settings_on), detail = stringResource(R.string.remote_settings_on_detail),
            key = "remote:on", trailing = { Switch(on) }) {
            on = !on
            RemoteHub.setEnabled(context, on)
        }
        if (on) {
            SettingRow(
                stringResource(R.string.remote_settings_launch),
                detail = stringResource(if (canLaunch) R.string.remote_settings_launch_on else if (noScreen) R.string.remote_settings_launch_adb else R.string.remote_settings_launch_off),
                key = "remote:launch",
                trailing = { Switch(canLaunch) },
            ) {
                val intent = Intent(Settings.ACTION_MANAGE_OVERLAY_PERMISSION, Uri.parse("package:" + context.packageName))
                // Many TVs have no such screen: the permission is then given over ADB, as the row says.
                noScreen = runCatching { context.startActivity(intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }.isFailure
            }
            // Android 14's "turn screen on" access: without it, a title sent during the screen saver waits for a key.
            SettingRow(
                stringResource(R.string.remote_settings_wake),
                detail = stringResource(if (canWake) R.string.remote_settings_wake_on else R.string.remote_settings_wake_off),
                key = "remote:wake",
                trailing = { Switch(canWake) },
            ) {
                // The app's page in Android's settings: where the access is, on a TV that shows it.
                runCatching { context.startActivity(Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + context.packageName)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)) }
            }
            // Someone else on this TV: their phone asks, this TV accepts, once. Those refused lately may ask again.
            SettingRow(stringResource(R.string.remote_settings_add), detail = stringResource(if (adding) R.string.remote_settings_add_steps else R.string.remote_settings_add_detail), key = "remote:add") {
                adding = !adding
                if (adding) scope.launch { runCatching { api?.welcomeRemote() } }
            }
            // Accepted just now, over this page: listed at once.
            LaunchedEffect(RemoteHub.request) {
                if (RemoteHub.request == null && adding) {
                    delay(700)
                    grants = runCatching { api?.remoteGrants() }.getOrNull() ?: grants
                }
            }
            if (grants.isNotEmpty()) {
                T(stringResource(R.string.remote_settings_grants), Type.Body, Tok.TextMuted, Modifier.padding(top = 8.dp))
                grants.forEach { g ->
                    SettingRow(g.account_name, detail = stringResource(R.string.remote_settings_revoke), key = "remote:grant:${g.account_id}") {
                        scope.launch {
                            runCatching { api?.revokeRemote(g.account_id) }
                            grants = runCatching { api?.remoteGrants() }.getOrNull().orEmpty()
                        }
                    }
                }
            }
        }
    }
}
