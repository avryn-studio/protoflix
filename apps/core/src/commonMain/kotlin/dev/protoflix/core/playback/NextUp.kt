package dev.protoflix.core.playback

import dev.protoflix.core.api.Api
import dev.protoflix.core.api.PlaybackSession
import dev.protoflix.core.api.SessionRequest
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlin.math.abs

/*
 * The next episode, prepared while the current one ends, so that it starts at once (the web's nextUp.ts).
 *
 * When the countdown to the next episode begins, its playback session is opened on the server exactly as its player
 * will open it (same version, tracks, start, quality): the server converts it during those seconds. It "follows" the
 * session still playing here, which the server keeps beside it (its limit of conversions per account would otherwise
 * stop it during the credits). The next player takes that session instead of asking for one. Whatever is not taken is
 * closed: at once when the countdown is cancelled or the player is left otherwise, after LEASE_MS in any case.
 *
 * One episode at a time. Called from the main thread only.
 */
object NextUp {
    /** How long a prepared session waits for its player before it is closed. */
    const val LEASE_MS = 30_000L

    /** What a player asks for: a prepared session is handed over only if it is exactly that. */
    data class Wish(val itemId: String, val versionId: String?, val audioId: String?, val burnId: String?, val quality: String, val startMs: Long,
        /** Played as the person who lent the title (ADR 0044): their session is not the TV's account's. */
        val pass: String? = null)

    private class Slot(val api: Api, val itemId: String) {
        lateinit var job: Deferred<Pair<PlaybackSession, Wish>?>
        var lease: Job? = null
        var taken = false
        var dropped = false
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var slot: Slot? = null

    /**
     * The automatic quality's limit learned during this sitting (ADR 0026): the next episode starts under it instead
     * of measuring the link again. Null: nothing learned; 0: no limit.
     */
    var carriedLimit: Long? = null
        internal set

    /** Opens [itemId]'s session with what [open] works out (its request and the wish it answers); kept if already there. */
    /**
     * [prefetch]: also download its first seconds into memory (Prefetch), for a player that reads them (Media3Player's
     * MemoryFirst). A player that does not (the TV's own ExoPlayer) passes false: the memory would be spent for nothing.
     */
    fun prepare(api: Api, itemId: String, limit: Long?, prefetch: Boolean = true, open: suspend () -> Pair<SessionRequest, Wish>?) {
        val known = slot
        if (known != null && known.itemId == itemId && known.api.pass == api.pass && !known.dropped && !known.taken) {
            renew(known)
            return
        }
        drop()
        carriedLimit = limit
        val s = Slot(api, itemId)
        s.job = scope.async {
            try {
                val (request, wish) = open() ?: return@async null
                if (s.dropped) return@async null
                val session = api.startSession(request)
                // Dropped while the server answered: closed at once.
                if (s.dropped) {
                    close(api, session.id)
                    null
                } else {
                    // Its first seconds come into memory now, so its picture shows at once (Prefetch).
                    if (prefetch && session.delivery.protocol.startsWith("hls")) Prefetch.stream(api, api.absolute(session.delivery.url), session.id)
                    session to wish
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                // Refused (no room for a conversion…): the next player asks for itself, as without this.
                null
            }
        }
        slot = s
        renew(s)
    }

    private fun renew(s: Slot) {
        s.lease?.cancel()
        s.lease = scope.launch {
            delay(LEASE_MS)
            if (slot === s) drop()
        }
    }

    /**
     * The prepared session for [wish], handed over once; null when there is none or it differs (then closed). One being
     * opened is waited for: asking the server again would open a second.
     */
    suspend fun take(wish: Wish): PlaybackSession? {
        val s = slot ?: return null
        if (s.itemId != wish.itemId) {
            // Another episode was chosen: the one prepared is closed now.
            drop()
            return null
        }
        if (s.dropped || s.taken) return null
        s.taken = true
        s.lease?.cancel()
        if (slot === s) slot = null
        val got = runCatching { s.job.await() }.getOrNull() ?: return null
        if (!same(got.second, wish)) {
            Prefetch.drop(got.first.id)
            close(s.api, got.first.id)
            return null
        }
        Prefetch.handOver()
        return got.first
    }

    /** Closes what was prepared and not taken (only for [itemId] when one is named). */
    fun drop(itemId: String? = null) {
        val s = slot ?: return
        if (itemId != null && s.itemId != itemId) return
        slot = null
        s.lease?.cancel()
        if (s.taken || s.dropped) return
        s.dropped = true
        scope.launch {
            runCatching { s.job.await() }.getOrNull()?.let {
                Prefetch.drop(it.first.id)
                close(s.api, it.first.id)
            }
        }
    }

    /** Whether [itemId] is being prepared: the player leaving towards it keeps it. */
    fun preparing(itemId: String): Boolean = slot?.let { it.itemId == itemId && !it.dropped && !it.taken } == true

    private fun same(a: Wish, b: Wish) =
        a.itemId == b.itemId && a.versionId == b.versionId && a.audioId == b.audioId && a.burnId == b.burnId &&
            a.quality == b.quality && a.pass == b.pass && abs(a.startMs - b.startMs) < 1000

    private fun close(api: Api, id: String) {
        scope.launch { runCatching { api.endSession(id) } }
    }
}
