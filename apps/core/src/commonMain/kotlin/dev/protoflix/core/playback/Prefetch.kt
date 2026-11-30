package dev.protoflix.core.playback

import dev.protoflix.core.api.Api
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlin.concurrent.Volatile
import kotlin.concurrent.atomics.AtomicReference
import kotlin.concurrent.atomics.ExperimentalAtomicApi

/*
 * The first seconds of the next episode, downloaded during the countdown (NextUp) and held in memory: its playlist, its
 * init segment and its first media segments, as the web does (web/src/features/player/prefetch.ts). The next player
 * reads them from here instead of the network (Media3Player's data source asks [claim] first), so its picture comes
 * at once.
 *
 * The server's HLS files cannot be cached by HTTP (no-store: a seek rewrites the same names). Each held response is
 * handed over once; whatever was not used is let go with the prepared session ([drop]), or a minute after the
 * hand-over.
 */
@OptIn(ExperimentalAtomicApi::class)
object Prefetch {
    /** How much is downloaded ahead: enough to start and play while the player takes over. */
    const val AHEAD_SECONDS = 10.0
    /** At most this much in memory (a 4K file copied as is weighs some 15 MB per 2 s segment). */
    const val AHEAD_BYTES = 64L * 1024 * 1024
    /** Between two readings of a playlist the server has not written far enough yet. */
    private const val POLL_MS = 300L
    /** What was not claimed is let go this long after the hand-over. */
    private const val KEEP_AFTER_MS = 60_000L

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)

    /** Responses by address, the bytes when they have come (null for a refusal). Read by the player's threads. */
    private val held = AtomicReference<Map<String, Deferred<ByteArray?>>>(emptyMap())

    private fun hold(url: String, d: Deferred<ByteArray?>) {
        while (true) {
            val m = held.load()
            if (held.compareAndSet(m, m + (url to d))) return
        }
    }

    private class Run(val owner: String, val job: Job)

    @Volatile
    private var run: Run? = null

    /**
     * The response held for [url], handed over once (later asks go to the network); null when none is. Called from the
     * player's loading threads: it waits for a download already on its way rather than ask the server a second time.
     */
    fun claim(url: String): Deferred<ByteArray?>? {
        while (true) {
            val m = held.load()
            val d = m[url] ?: return null
            if (held.compareAndSet(m, m - url)) return d
        }
    }

    /** Stops what is being downloaded and lets go of what is held; with an [owner], only if held for that session. */
    fun drop(owner: String? = null) {
        val r = run
        if (owner != null && r?.owner != owner) return
        r?.job?.cancel()
        run = null
        held.store(emptyMap())
    }

    /** The next player took the prepared session: nothing more is asked, the rest goes in a minute. */
    fun handOver() {
        val r = run ?: return
        r.job.cancel()
        scope.launch {
            delay(KEEP_AFTER_MS)
            if (run === r) drop()
        }
    }

    /**
     * Downloads the start of a stream: its playlist (asked again until the server has written enough), then its init
     * segment and segments up to [AHEAD_SECONDS]. One stream at a time: a new one lets the previous go.
     */
    fun stream(api: Api, playlistUrl: String, owner: String) {
        drop()
        val job = scope.launch {
            val asked = HashSet<String>()
            var seconds = 0.0
            var bytes = 0L
            fun take(url: String): CompletableDeferred<ByteArray?> {
                asked += url
                val d = CompletableDeferred<ByteArray?>()
                hold(url, d)
                return d
            }
            while (isActive) {
                val text = api.fetchBytes(playlistUrl)?.decodeToString()
                if (text != null) {
                    // The latest copy: the player's first reading of the playlist is served from it.
                    hold(playlistUrl, CompletableDeferred(text.encodeToByteArray()))
                    val p = parsePlaylist(text, playlistUrl)
                    p.init?.takeIf { it !in asked }?.let { url -> take(url).complete(api.fetchBytes(url)) }
                    // One segment after the other: the bytes held are counted before the next is asked.
                    for (s in p.segments) {
                        if (seconds >= AHEAD_SECONDS || bytes >= AHEAD_BYTES || !isActive) break
                        if (s.url in asked) continue
                        seconds += s.seconds
                        val d = take(s.url)
                        val b = api.fetchBytes(s.url)
                        d.complete(b)
                        bytes += b?.size ?: 0
                    }
                    if (seconds >= AHEAD_SECONDS || bytes >= AHEAD_BYTES || p.complete) return@launch
                }
                delay(POLL_MS)
            }
        }
        run = Run(owner, job)
    }

    class Segment(val url: String, val seconds: Double)
    class Playlist(val init: String?, val segments: List<Segment>, val complete: Boolean)

    /** A media playlist as far as it is written: its init segment, its segments and whether it is complete. */
    fun parsePlaylist(text: String, base: String): Playlist {
        var init: String? = null
        val segments = ArrayList<Segment>()
        var complete = false
        var seconds = 0.0
        for (raw in text.lineSequence()) {
            val line = raw.trim()
            when {
                line.startsWith("#EXT-X-MAP:") -> Regex("URI=\"([^\"]+)\"").find(line)?.groupValues?.get(1)?.let { init = resolve(base, it) }
                line.startsWith("#EXTINF:") -> seconds = line.removePrefix("#EXTINF:").substringBefore(',').toDoubleOrNull() ?: 0.0
                line == "#EXT-X-ENDLIST" -> complete = true
                line.isNotEmpty() && !line.startsWith("#") -> {
                    segments += Segment(resolve(base, line), seconds)
                    seconds = 0.0
                }
            }
        }
        return Playlist(init, segments, complete)
    }

    /** [ref] against [base], as a player resolves a playlist's entries: absolute, from the root, or beside it. */
    fun resolve(base: String, ref: String): String {
        if (Regex("^[a-zA-Z][a-zA-Z0-9+.-]*:").containsMatchIn(ref)) return ref
        val noQuery = base.substringBefore('?').substringBefore('#')
        if (ref.startsWith("/")) {
            val scheme = noQuery.indexOf("://")
            val rootEnd = noQuery.indexOf('/', if (scheme >= 0) scheme + 3 else 0)
            return (if (rootEnd >= 0) noQuery.substring(0, rootEnd) else noQuery) + ref
        }
        return noQuery.substring(0, noQuery.lastIndexOf('/') + 1) + ref
    }
}
