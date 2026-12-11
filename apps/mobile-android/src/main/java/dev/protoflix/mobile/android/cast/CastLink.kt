package dev.protoflix.mobile.android.cast

import android.annotation.SuppressLint
import android.os.Handler
import android.os.Looper
import java.io.DataInputStream
import java.io.OutputStream
import java.net.InetSocketAddress
import java.security.cert.X509Certificate
import java.util.concurrent.Executors
import java.util.concurrent.ScheduledFuture
import java.util.concurrent.TimeUnit
import javax.net.ssl.SSLContext
import javax.net.ssl.SSLSocket
import javax.net.ssl.X509TrustManager

/**
 * One TLS connection to a Cast device, port 8009. The device shows a certificate of its own, signed by nobody a phone
 * knows: Google's SDK checks it by a challenge its Play services sign, which this app has not. The link is therefore
 * encrypted but the device not proven, as with any sender without the SDK; what goes over it is the film's tokened
 * address, which the TV on the same network is meant to read anyway.
 *
 * Writes and the heartbeat go through one thread; the reader has its own. [onMessage] and [onClosed] run on the main
 * thread; a PING of the device is answered here.
 */
internal class CastLink(
    private val host: String,
    private val port: Int,
    private val onMessage: (CastWire.Message) -> Unit,
    private val onClosed: () -> Unit,
) {
    private val main = Handler(Looper.getMainLooper())
    private val writer = Executors.newSingleThreadScheduledExecutor { Thread(it, "cast-write").apply { isDaemon = true } }
    @Volatile private var socket: SSLSocket? = null
    @Volatile private var out: OutputStream? = null
    @Volatile private var closed = false
    private var beat: ScheduledFuture<*>? = null

    /** Connects in the background; [onOpen] runs on the main thread once the link is up. */
    fun open(onOpen: () -> Unit) {
        writer.execute {
            try {
                val s = trustingContext().socketFactory.createSocket() as SSLSocket
                s.connect(InetSocketAddress(host, port), CONNECT_TIMEOUT_MS)
                s.soTimeout = READ_TIMEOUT_MS
                s.startHandshake()
                socket = s
                out = s.outputStream
                Thread({ read(s) }, "cast-read").apply { isDaemon = true }.start()
                send(PLATFORM, CastWire.CONNECTION, CastMessages.simple("CONNECT"))
                beat = writer.scheduleWithFixedDelay({ send(PLATFORM, CastWire.HEARTBEAT, CastMessages.simple("PING")) }, BEAT_S, BEAT_S, TimeUnit.SECONDS)
                main.post { if (!closed) onOpen() }
            } catch (e: Exception) {
                android.util.Log.w("ProtoFlix", "cast: no link to the device", e)
                close()
            }
        }
    }

    /** Sends [payload] on [namespace] to [destination] (the platform, or an application's transport). */
    fun send(destination: String, namespace: String, payload: String) {
        if (closed) return
        // Refused once the link closed under a concurrent call: nothing to send then.
        runCatching {
            writer.execute {
                val o = out ?: return@execute
                try {
                    o.write(CastWire.frame(CastWire.Message(SENDER, destination, namespace, payload)))
                    o.flush()
                } catch (e: Exception) {
                    close()
                }
            }
        }
    }

    private fun read(s: SSLSocket) {
        try {
            val input = DataInputStream(s.inputStream)
            while (!closed) {
                val n = input.readInt()
                if (n <= 0 || n > CastWire.MAX_SIZE) break
                val bytes = ByteArray(n)
                input.readFully(bytes)
                val m = CastWire.decode(bytes) ?: continue
                if (m.namespace == CastWire.HEARTBEAT) {
                    if (CastMessages.type(m.payload) == "PING") send(m.source, CastWire.HEARTBEAT, CastMessages.simple("PONG"))
                    continue
                }
                main.post { if (!closed) onMessage(m) }
            }
        } catch (_: Exception) {
            // Closed by us, by the device, or silent past the read timeout (the device answers each PING).
        }
        close()
    }

    fun close() {
        if (closed) return
        closed = true
        beat?.cancel(false)
        runCatching { writer.execute { runCatching { socket?.close() } } }
        writer.shutdown()
        main.post(onClosed)
    }

    companion object {
        const val PLATFORM = "receiver-0"
        const val SENDER = "sender-protoflix"
        private const val CONNECT_TIMEOUT_MS = 6_000
        private const val READ_TIMEOUT_MS = 20_000
        private const val BEAT_S = 5L

        /** Accepts the device's own certificate: see the class. Used for this link only, never for the server. */
        @SuppressLint("CustomX509TrustManager", "TrustAllX509TrustManager")
        private fun trustingContext(): SSLContext = SSLContext.getInstance("TLS").apply {
            init(null, arrayOf(object : X509TrustManager {
                override fun checkClientTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit
                override fun checkServerTrusted(chain: Array<out X509Certificate>?, authType: String?) = Unit
                override fun getAcceptedIssuers(): Array<X509Certificate> = emptyArray()
            }), null)
        }
    }
}
