package dev.protoflix.mobile.android.cast

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.Handler
import android.os.Looper
import dev.protoflix.core.playback.MediaPlayer
import dev.protoflix.mobile.cast.CastDevice
import dev.protoflix.mobile.cast.Casting
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/**
 * Cast receivers found by Android's NSD (`_googlecast._tcp`), as the app finds its servers: no Play services. Each
 * announces its id, its name (fn) and its model (md). The list is capped, as the server search's (audit V1, zone 6).
 */
class AndroidCasting(context: Context) : Casting {
    private val nsd = context.getSystemService(Context.NSD_SERVICE) as NsdManager
    private val main = Handler(Looper.getMainLooper())
    private val found = LinkedHashMap<String, CastDevice>()
    private val waiting = ArrayDeque<NsdServiceInfo>()
    private var resolving = false
    private var lookers = 0
    private val _devices = MutableStateFlow<List<CastDevice>>(emptyList())
    override val devices: StateFlow<List<CastDevice>> = _devices.asStateFlow()

    private val listener = object : NsdManager.DiscoveryListener {
        override fun onServiceFound(info: NsdServiceInfo) = main.post { if (waiting.size < MAX_WAITING) waiting.addLast(info); resolveNext() }.let { }
        override fun onServiceLost(info: NsdServiceInfo) = main.post {
            val gone = found.entries.firstOrNull { it.value.name == info.serviceName || it.key == info.serviceName }?.key
            if (gone != null) { found.remove(gone); publish() }
        }.let { }
        override fun onDiscoveryStarted(type: String) = Unit
        override fun onDiscoveryStopped(type: String) = Unit
        override fun onStartDiscoveryFailed(type: String, code: Int) = Unit
        override fun onStopDiscoveryFailed(type: String, code: Int) = Unit
    }

    @Suppress("DEPRECATION")
    private fun resolveNext() {
        if (resolving) return
        val info = waiting.removeFirstOrNull() ?: return
        resolving = true
        nsd.resolveService(info, object : NsdManager.ResolveListener {
            override fun onResolveFailed(info: NsdServiceInfo, code: Int) = main.post { resolving = false; resolveNext() }.let { }
            override fun onServiceResolved(r: NsdServiceInfo) = main.post {
                resolving = false
                val host = r.host?.hostAddress
                val attrs = runCatching { r.attributes }.getOrNull().orEmpty()
                fun attr(k: String) = attrs[k]?.decodeToString()?.trim()?.takeIf { it.isNotEmpty() }
                if (host != null && lookers > 0 && found.size < MAX_FOUND) {
                    val id = attr("id") ?: r.serviceName
                    found[id] = CastDevice(id, (attr("fn") ?: r.serviceName).take(80), attr("md").orEmpty().take(80), host, r.port)
                    publish()
                }
                resolveNext()
            }.let { }
        })
    }

    private fun publish() {
        _devices.value = found.values.sortedBy { it.name.lowercase() }
    }

    override fun look(): () -> Unit {
        if (lookers++ == 0) {
            runCatching { nsd.discoverServices("_googlecast._tcp.", NsdManager.PROTOCOL_DNS_SD, listener) }
                .onFailure { android.util.Log.w("ProtoFlix", "cast search not started", it) }
        }
        var stopped = false
        return {
            if (!stopped) {
                stopped = true
                if (--lookers == 0) {
                    runCatching { nsd.stopServiceDiscovery(listener) }
                    waiting.clear()
                }
            }
        }
    }

    override fun player(device: CastDevice, title: () -> String?): MediaPlayer = CastPlayer(device, title)

    override fun setVolume(player: MediaPlayer, level: Double) {
        (player as? CastPlayer)?.setVolume(level)
    }

    override fun volume(player: MediaPlayer): StateFlow<Double?>? = (player as? CastPlayer)?.volume

    private companion object {
        const val MAX_WAITING = 32
        const val MAX_FOUND = 16
    }
}
