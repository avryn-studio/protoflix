package dev.protoflix.tv.data

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.OkHttpTransport
import dev.protoflix.core.away.AwayRoute
import dev.protoflix.core.discovery.ProofWindow
import okhttp3.Dispatcher
import okhttp3.Dns
import okhttp3.OkHttpClient
import java.net.InetAddress
import java.net.Socket
import java.util.concurrent.TimeUnit
import javax.net.SocketFactory

/** The way to the saved server, at home or through the boxes (ADR 0067); set by ProtoFlixApp at its start. */
@Volatile var Away: AwayRoute? = null

/** Sockets and names go through [Away] once it is set; before (or in another process), as usual. */
private val RoutedSockets = object : SocketFactory() {
    private fun f() = Away?.socketFactory ?: getDefault()
    override fun createSocket(): Socket = f().createSocket()
    override fun createSocket(host: String?, port: Int): Socket = f().createSocket(host, port)
    override fun createSocket(host: String?, port: Int, localHost: InetAddress?, localPort: Int): Socket = f().createSocket(host, port, localHost, localPort)
    override fun createSocket(host: InetAddress?, port: Int): Socket = f().createSocket(host, port)
    override fun createSocket(address: InetAddress?, port: Int, localAddress: InetAddress?, localPort: Int): Socket =
        f().createSocket(address, port, localAddress, localPort)
}

/**
 * Without the proof's window: only for asking `/server/info` (ServerGuard), never with a credential. Through [Away]
 * too, so that the server proves itself from away as at home; [SharedHttp] is built on it and goes the same ways.
 */
private val Unguarded: OkHttpClient = OkHttpClient.Builder()
    .socketFactory(RoutedSockets)
    .dns { host -> (Away?.dns ?: Dns.SYSTEM).lookup(host) }
    .connectTimeout(6, TimeUnit.SECONDS)
    .readTimeout(30, TimeUnit.SECONDS)
    .retryOnConnectionFailure(true)
    .dispatcher(Dispatcher().apply { maxRequestsPerHost = 8 })
    .build()

/**
 * How long the server's proof counts (core's window, audit V1, 6.6): one network, no broken connection to it, five
 * minutes at most. ServerGuard marks it, [Session] reads it, and the app sets what it guards.
 */
val Proof = ProofWindow()

/** The server the window guards, and how to prove it at once (ServerGuard); set by the app. */
@Volatile var proofOrigin: () -> String? = { null }
@Volatile var proveNow: () -> Boolean = { false }

/** One client for the app: images, API and media share its connections, under the proof's window. */
val SharedHttp: OkHttpClient = Proof.install(Unguarded.newBuilder(), { proofOrigin() }, { proveNow() }).build()

/** The public route of a server, through the client without the window: what ServerGuard proves with. */
fun probeApi(baseUrl: String) = Api(baseUrl, { null }, { null }, OkHttpTransport(Unguarded), "tv")

private val Transport = OkHttpTransport(SharedHttp)

/** The API as the TV speaks it: over [SharedHttp], announcing itself as `tv` where the server chooses what to show. */
fun tvApi(baseUrl: String, token: () -> String?, deviceSecret: () -> String?, ready: (suspend () -> Unit)? = null) =
    Api(baseUrl, token, deviceSecret, Transport, "tv", ready)
