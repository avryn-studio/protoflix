package dev.protoflix.core.remote

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.OkHttpTransport
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.OkHttpClient
import java.net.ServerSocket
import java.net.Socket
import java.util.Collections
import java.util.concurrent.TimeUnit
import kotlin.concurrent.thread
import kotlin.test.Test
import kotlin.test.assertEquals

/** What a TV hears when its event stream breaks: each command once, none lost (ADR 0044). */
class ListenRemoteTest {
    /**
     * The server's event stream, as internal/events replays it: the commands after Last-Event-ID, none without one.
     * [script] gives, for each connection in turn, how many events to have published by then and how it ends.
     */
    private class Stream(private val script: List<Pair<Int, End>>) {
        enum class End { Break, Close, Stay }

        val asked: MutableList<String?> = Collections.synchronizedList(mutableListOf())
        private val socket = ServerSocket(0)
        val url = "http://127.0.0.1:${socket.localPort}"

        init {
            thread(isDaemon = true) {
                var n = 0
                while (true) {
                    val s = runCatching { socket.accept() }.getOrNull() ?: break
                    thread(isDaemon = true) { runCatching { serve(s, script[(n++).coerceAtMost(script.lastIndex)]) } }
                }
            }
        }

        private fun serve(s: Socket, step: Pair<Int, End>) {
            val head = s.getInputStream().bufferedReader().let { r -> generateSequence { r.readLine()?.ifEmpty { null } }.toList() }
            val last = head.firstOrNull { it.startsWith("Last-Event-ID:", ignoreCase = true) }?.substringAfter(":")?.trim()
            asked += last
            val out = s.getOutputStream()
            fun chunk(t: String) { out.write("${t.length.toString(16)}\r\n$t\r\n".toByteArray()); out.flush() }
            out.write("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nTransfer-Encoding: chunked\r\n\r\n".toByteArray())
            chunk("retry: 3000\n\n")
            // The first connection sees events as they come; a later one only what its Last-Event-ID entitles it to.
            val from = last?.toInt() ?: if (asked.size == 1) 0 else step.first
            for (i in from + 1..step.first) chunk("id: $i\nevent: remote.command\ndata: {\"id\":\"c$i\",\"type\":\"toggle\"}\n\n")
            chunk("id: ${step.first}\n\n")
            when (step.second) {
                End.Break -> { Thread.sleep(100); s.setSoLinger(true, 0); s.close() }
                End.Close -> { out.write("0\r\n\r\n".toByteArray()); out.flush(); s.close() }
                End.Stay -> Thread.sleep(20_000)
            }
        }

        fun close() = socket.close()
    }

    private fun heard(script: List<Pair<Int, Stream.End>>, until: Int): Pair<List<String>, List<String?>> = runBlocking {
        val server = Stream(script)
        val http = OkHttpClient.Builder().readTimeout(30, TimeUnit.SECONDS).build()
        val api = Api(server.url, { "t" }, { null }, OkHttpTransport(http), "tv")
        val got = Collections.synchronizedList(mutableListOf<String>())
        val job = launch(Dispatchers.IO) { api.listenRemote { e -> if (e is RemoteEvent.Command) got += e.command.id } }
        withTimeoutOrNull(12_000) { while (server.asked.size < script.size || got.size < until) delay(50) }
        delay(300)
        job.cancel()
        server.close()
        http.dispatcher.cancelAll()
        got.toList() to server.asked.toList()
    }

    @Test
    fun aCommandSentWhileTheStreamWasDownIsHeardAfter() {
        val (got, asked) = heard(listOf(1 to Stream.End.Break, 2 to Stream.End.Stay), until = 2)
        assertEquals(listOf(null, "1"), asked)
        assertEquals(listOf("c1", "c2"), got)
    }

    @Test
    fun aStreamCutBeforeItsFirstEventLosesNothing() {
        val (got, asked) = heard(listOf(0 to Stream.End.Break, 1 to Stream.End.Stay), until = 1)
        assertEquals(listOf(null, "0"), asked)
        assertEquals(listOf("c1"), got)
    }

    @Test
    fun aCommandIsNeverHeardTwice() {
        // Closed by the server (15 minutes), then broken: the second loss must not go back to the first one's place.
        val (got, _) = heard(listOf(1 to Stream.End.Close, 2 to Stream.End.Break, 2 to Stream.End.Stay), until = 2)
        assertEquals(listOf("c1", "c2"), got)
    }
}
