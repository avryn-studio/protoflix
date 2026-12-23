package dev.protoflix.wear

import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.compose.setContent
import androidx.compose.foundation.background
import androidx.compose.foundation.focusable
import android.text.Editable
import android.text.InputType
import android.text.TextWatcher
import android.view.ViewConfiguration
import android.widget.EditText
import androidx.compose.ui.graphics.toArgb
import androidx.compose.ui.viewinterop.AndroidView
import dev.protoflix.core.api.addressCandidates
import dev.protoflix.core.api.firstAnswering
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateListOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.input.rotary.onRotaryScrollEvent
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.wear.compose.foundation.lazy.ScalingLazyColumn
import androidx.wear.compose.foundation.lazy.rememberScalingLazyListState
import androidx.wear.compose.material3.AppScaffold
import androidx.wear.compose.material3.Button
import androidx.wear.compose.material3.FilledIconButton
import androidx.wear.compose.material3.FilledTonalButton
import androidx.wear.compose.material3.FilledTonalIconButton
import androidx.wear.compose.material3.ListHeader
import androidx.wear.compose.material3.MaterialTheme
import androidx.wear.compose.material3.ScreenScaffold
import androidx.wear.compose.material3.Text
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.DeviceInfo
import dev.protoflix.core.api.OkHttpTransport
import dev.protoflix.core.api.PairingStart
import dev.protoflix.core.api.Unreachable
import dev.protoflix.core.discovery.FoundServer
import dev.protoflix.core.discovery.ServerSearch
import dev.protoflix.core.remote.RemoteCommand
import dev.protoflix.core.remote.RemoteEvent
import dev.protoflix.core.remote.RemoteTarget
import dev.protoflix.core.remote.listenRemote
import dev.protoflix.core.remote.remoteTargets
import dev.protoflix.core.remote.sendRemote
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import java.util.concurrent.TimeUnit

/** Without the gate: only for asking addresses that are not the saved server yet, never with a token. */
private val Bare = OkHttpClient.Builder().connectTimeout(6, TimeUnit.SECONDS).readTimeout(30, TimeUnit.SECONDS).build()

/** One screen at a time: the server, the code, the TVs, one TV. Wear's swipe closes the app; buttons go back. */
class WatchActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val store = WatchStore(applicationContext)
        val gate = WatchGate(applicationContext, store, Bare)
        val http = OkHttpTransport(gate.install(Bare.newBuilder()))
        setContent {
            MaterialTheme {
                AppScaffold {
                    Watch(store, gate, http)
                }
            }
        }
    }
}

@Composable
private fun Watch(store: WatchStore, gate: WatchGate, http: OkHttpTransport) {
    var server by remember { mutableStateOf(store.server) }
    var token by remember { mutableStateOf(store.token) }
    var tv by remember { mutableStateOf<String?>(null) }
    val api = remember(server) {
        server?.let { Api(it, { store.token }, { store.deviceSecret }, http, "wearos") }
    }
    val signOut: () -> Unit = {
        store.forget(server = false)
        token = null
        tv = null
    }
    val otherServer: () -> Unit = {
        store.forget(server = true)
        gate.reset()
        token = null
        tv = null
        server = null
    }
    when {
        api == null -> Servers { url, fp ->
            store.announced = fp
            store.server = url
            gate.reset()
            server = url
        }
        gate.changed -> NotTheSame(onOtherServer = otherServer)
        token == null -> Pairing(api, onSigned = { t, secret ->
            secret?.let { store.deviceSecret = it }
            store.token = t
            token = t
        }, onOtherServer = otherServer)
        tv == null -> Tvs(api, store.lastTv, onPick = { store.lastTv = it; tv = it }, onSignOut = signOut)
        else -> RemoteScreen(api, tv!!, onBack = { tv = null }, onSignOut = signOut)
    }
}

/**
 * The servers announcing themselves on the watch's Wi-Fi: nothing to type. An address can still be typed, for a
 * network that does not pass the announcements, as the TV allows.
 */
@Composable
private fun Servers(onPick: (String, String?) -> Unit) {
    var typing by remember { mutableStateOf(false) }
    if (typing) {
        Address(onPick = { onPick(it, null) }, onCancel = { typing = false })
        return
    }
    val context = LocalContext.current
    val found = remember { mutableStateListOf<FoundServer>() }
    DisposableEffect(Unit) {
        val search = ServerSearch(context) { found += it }
        search.start()
        onDispose { search.stop() }
    }
    val list = rememberScalingLazyListState()
    ScreenScaffold(scrollState = list) { padding ->
        ScalingLazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = padding) {
            item { ListHeader { Text(stringResource(R.string.servers_title)) } }
            if (found.isEmpty()) {
                item { Text(stringResource(R.string.servers_searching), textAlign = TextAlign.Center) }
                item { Text(stringResource(R.string.servers_hint), style = MaterialTheme.typography.bodySmall, textAlign = TextAlign.Center) }
            }
            for (s in found) {
                item {
                    Button(
                        onClick = { onPick(s.url, s.fp) },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text(s.name, maxLines = 1) },
                        secondaryLabel = { Text(s.url.substringAfter("://"), maxLines = 1) },
                    )
                }
            }
            item {
                FilledTonalButton(onClick = { typing = true }, modifier = Modifier.fillMaxWidth(), label = { Text(stringResource(R.string.type_address)) })
            }
        }
    }
}

/**
 * The saved address answers with another key than the one pinned (audit V1, 6.6): nothing was sent there. The server
 * may have been reinstalled, or another device took its address; the watch is signed in again from the list.
 */
@Composable
private fun NotTheSame(onOtherServer: () -> Unit) {
    val list = rememberScalingLazyListState()
    ScreenScaffold(scrollState = list) { padding ->
        ScalingLazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = padding) {
            item { ListHeader { Text(stringResource(R.string.changed_title)) } }
            item { Text(stringResource(R.string.changed_lead), style = MaterialTheme.typography.bodySmall, textAlign = TextAlign.Center) }
            item { Button(onClick = onOtherServer, modifier = Modifier.fillMaxWidth(), label = { Text(stringResource(R.string.other_server)) }) }
        }
    }
}

/** An address typed with the watch's keyboard, tried over HTTPS first, then HTTP (core's addressCandidates). */
@Composable
private fun Address(onPick: (String) -> Unit, onCancel: () -> Unit) {
    var text by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf(false) }
    var failed by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()
    val list = rememberScalingLazyListState()
    ScreenScaffold(scrollState = list) { padding ->
        ScalingLazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = padding) {
            item { ListHeader { Text(stringResource(R.string.type_address)) } }
            item {
                // Android's own field, with the watch's full-screen keyboard as Wear OS draws it: checked on Wear OS 6
                // (2026-12-11), its keys and its tick edit the address in place.
                val fg = MaterialTheme.colorScheme.onSurface.toArgb()
                AndroidView(
                    factory = { context ->
                        EditText(context).apply {
                            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI
                            isSingleLine = true
                            setTextColor(fg)
                            addTextChangedListener(object : TextWatcher {
                                override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) = Unit
                                override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) = Unit
                                override fun afterTextChanged(e: Editable?) {
                                    text = e?.toString().orEmpty()
                                    failed = false
                                }
                            })
                        }
                    },
                    modifier = Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surfaceContainer, MaterialTheme.shapes.medium).padding(horizontal = 12.dp),
                )
            }
            item { Text(stringResource(R.string.address_hint), style = MaterialTheme.typography.bodySmall, textAlign = TextAlign.Center) }
            if (failed) item { Text(stringResource(R.string.server_unreachable), color = MaterialTheme.colorScheme.error, textAlign = TextAlign.Center) }
            item {
                Button(
                    onClick = {
                        if (!busy) {
                            busy = true
                            scope.launch {
                                val url = runCatching {
                                    firstAnswering(addressCandidates(text)) { u -> Api(u, { null }, { null }, OkHttpTransport(Bare), "wearos").serverInfo().api_version != null }
                                }.getOrNull()
                                busy = false
                                if (url != null) onPick(url) else failed = true
                            }
                        }
                    },
                    enabled = text.isNotBlank() && !busy,
                    modifier = Modifier.fillMaxWidth(),
                    label = { Text(stringResource(R.string.address_go)) },
                )
            }
            item { FilledTonalButton(onClick = onCancel, modifier = Modifier.fillMaxWidth(), label = { Text(stringResource(R.string.cancel)) }) }
        }
    }
}

/** A code, entered on a phone already signed in; the watch asks the server every few seconds, as the TV does. */
@Composable
private fun Pairing(api: Api, onSigned: (String, String?) -> Unit, onOtherServer: () -> Unit) {
    var pairing by remember { mutableStateOf<PairingStart?>(null) }
    var failed by remember { mutableStateOf(false) }
    var attempt by remember { mutableStateOf(0) }
    LaunchedEffect(attempt) {
        pairing = null
        try {
            val device = DeviceInfo(name = Build.MODEL.trim().ifEmpty { "Wear OS" }, client = "wearos", client_version = BuildConfig.VERSION_NAME)
            val p = api.startPairing(device)
            pairing = p
            failed = false
            while (true) {
                delay(p.interval_ms.coerceAtLeast(1000))
                val reply = try {
                    api.pollPairing(p.poll_token)
                } catch (_: Unreachable) {
                    null
                }
                if (reply != null) {
                    onSigned(reply.token, reply.device_secret)
                    return@LaunchedEffect
                }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: ApiError) {
            // An expired code gives way to a new one; any other refusal waits before asking again.
            if (e.code != "not_found") {
                failed = true
                delay(if (e.retryAfter > 0) e.retryAfter * 1000L else 15_000L)
            }
            attempt++
        } catch (e: Exception) {
            failed = true
            delay(5_000)
            attempt++
        }
    }
    val list = rememberScalingLazyListState()
    ScreenScaffold(scrollState = list) { padding ->
        ScalingLazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = padding) {
            item { ListHeader { Text(stringResource(R.string.pair_title)) } }
            item {
                val code = pairing?.code
                Text(
                    code?.let(::spaced) ?: "· · ·",
                    fontSize = 30.sp,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.semantics { contentDescription = code ?: "" },
                )
            }
            item { Text(stringResource(R.string.pair_lead), style = MaterialTheme.typography.bodySmall, textAlign = TextAlign.Center) }
            item {
                Text(
                    stringResource(R.string.pair_web, api.baseUrl.substringAfter("://").trimEnd('/') + "/appareil"),
                    // Kept off the round edge: the address is long and lies low on the screen.
                    modifier = Modifier.padding(horizontal = 18.dp),
                    style = MaterialTheme.typography.bodySmall,
                    textAlign = TextAlign.Center,
                )
            }
            if (failed) item { Text(stringResource(R.string.server_unreachable), color = MaterialTheme.colorScheme.error, textAlign = TextAlign.Center) }
            item {
                FilledTonalButton(onClick = onOtherServer, modifier = Modifier.fillMaxWidth(), label = { Text(stringResource(R.string.other_server)) })
            }
        }
    }
}

/** The code in two halves, easier to read off a small screen; the server's own dash already does it. */
internal fun spaced(code: String): String =
    if ('-' in code || code.length <= 4) code else code.substring(0, code.length / 2) + " " + code.substring(code.length / 2)

/** The TVs announced to the server, as they change. */
@Composable
private fun rememberTvs(api: Api, onSignedOut: () -> Unit): List<RemoteTarget> {
    var targets by remember(api) { mutableStateOf(emptyList<RemoteTarget>()) }
    LaunchedEffect(api) {
        api.listenRemote { e ->
            when (e) {
                is RemoteEvent.Connected -> try {
                    targets = api.remoteTargets()
                } catch (err: ApiError) {
                    if (err.status == 401) onSignedOut() else throw err
                }
                is RemoteEvent.State -> targets = merged(targets, e.target)
                else -> Unit
            }
        }
    }
    return targets
}

@Composable
private fun Tvs(api: Api, last: String?, onPick: (String) -> Unit, onSignOut: () -> Unit) {
    val tvs = drivable(rememberTvs(api, onSignOut))
    val list = rememberScalingLazyListState()
    ScreenScaffold(scrollState = list) { padding ->
        ScalingLazyColumn(Modifier.fillMaxSize(), state = list, contentPadding = padding) {
            item { ListHeader { Text(stringResource(R.string.tvs_title)) } }
            if (tvs.isEmpty()) item { Text(stringResource(R.string.tvs_none), textAlign = TextAlign.Center) }
            for (t in tvs.sortedByDescending { it.device_id == last }) {
                item {
                    Button(
                        onClick = { onPick(t.device_id) },
                        modifier = Modifier.fillMaxWidth(),
                        label = { Text(t.name.ifBlank { t.device_id }, maxLines = 1) },
                        secondaryLabel = { Text(t.state?.title?.takeIf { t.state?.playingSomething == true } ?: stringResource(R.string.tv_idle), maxLines = 1) },
                    )
                }
            }
            item {
                FilledTonalButton(onClick = onSignOut, modifier = Modifier.fillMaxWidth(), label = { Text(stringResource(R.string.sign_out)) })
            }
        }
    }
}

/** One TV: what it plays, where it is, its keys; the crown sets the volume. */
@Composable
private fun RemoteScreen(api: Api, deviceId: String, onBack: () -> Unit, onSignOut: () -> Unit) {
    val target = rememberTvs(api, onSignOut).firstOrNull { it.device_id == deviceId }
    val state = target?.state
    var heardAt by remember { mutableLongStateOf(System.currentTimeMillis()) }
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    LaunchedEffect(state) { heardAt = System.currentTimeMillis() }
    LaunchedEffect(Unit) {
        while (true) {
            now = System.currentTimeMillis()
            delay(1_000)
        }
    }
    val scope = rememberCoroutineScope()
    val send: (RemoteCommand) -> Unit = { c ->
        scope.launch { runCatching { api.sendRemote(deviceId, c) } }
    }
    // One step per notch of the crown or bezel: the system's own scroll for one unit of the rotary axis (seen on
    // Wear OS 6, 2026-12-11: a fixed 48 px gave five volume steps per notch).
    val notch = ViewConfiguration.get(LocalContext.current).scaledVerticalScrollFactor
    val crown = remember(notch) { Crown(notch) }
    val focus = remember { FocusRequester() }
    LaunchedEffect(Unit) { runCatching { focus.requestFocus() } }
    Column(
        Modifier.fillMaxSize().padding(horizontal = 18.dp, vertical = 24.dp)
            .onRotaryScrollEvent {
                val steps = crown.turn(it.verticalScrollPixels)
                repeat(kotlin.math.abs(steps).coerceAtMost(5)) { send(RemoteCommand.volumeStep(if (steps > 0) "up" else "down")) }
                true
            }
            .focusRequester(focus).focusable(),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
    ) {
        Text(target?.name.orEmpty(), style = MaterialTheme.typography.labelSmall, maxLines = 1)
        Text(
            when {
                target == null -> stringResource(R.string.tv_gone)
                state?.playingSomething == true -> state.title.orEmpty()
                else -> stringResource(R.string.tv_idle)
            },
            style = MaterialTheme.typography.titleMedium,
            maxLines = 2,
            textAlign = TextAlign.Center,
        )
        if (state?.playingSomething == true && state.duration_ms > 0) {
            Text(clock(state.positionAfter(now - heardAt)) + " / " + clock(state.duration_ms), style = MaterialTheme.typography.bodySmall)
        }
        Spacer(Modifier.height(8.dp))
        val playing = state?.playing == true
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp), verticalAlignment = Alignment.CenterVertically) {
            val back = stringResource(R.string.back10)
            val fwd = stringResource(R.string.fwd10)
            val toggle = stringResource(if (playing) R.string.pause else R.string.play)
            FilledTonalIconButton(onClick = { send(RemoteCommand.seekBy(-10_000)) }, modifier = Modifier.semantics { contentDescription = back }) { Text("−10") }
            FilledIconButton(onClick = { send(RemoteCommand.toggle) }, modifier = Modifier.semantics { contentDescription = toggle }) { Text(if (playing) "❚❚" else "▶") }
            FilledTonalIconButton(onClick = { send(RemoteCommand.seekBy(10_000)) }, modifier = Modifier.semantics { contentDescription = fwd }) { Text("+10") }
        }
        Spacer(Modifier.height(6.dp))
        Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
            val down = stringResource(R.string.volume_down)
            val up = stringResource(R.string.volume_up)
            val others = stringResource(R.string.other_tvs)
            FilledTonalIconButton(onClick = { send(RemoteCommand.volumeStep("down")) }, modifier = Modifier.semantics { contentDescription = down }) { Text("−") }
            FilledTonalIconButton(onClick = onBack, modifier = Modifier.semantics { contentDescription = others }) { Text("☰") }
            FilledTonalIconButton(onClick = { send(RemoteCommand.volumeStep("up")) }, modifier = Modifier.semantics { contentDescription = up }) { Text("+") }
        }
    }
}
