package dev.protoflix.mobile.music

import dev.protoflix.core.api.playQueuePosition
import dev.protoflix.core.api.transferQueue
import dev.protoflix.core.api.Album
import kotlinx.coroutines.delay
import dev.protoflix.core.api.playQueue
import dev.protoflix.core.api.events
import dev.protoflix.core.api.QueueChange
import dev.protoflix.core.api.AlbumArtist
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.MusicTrack
import dev.protoflix.core.api.PlayQueueItem
import dev.protoflix.core.api.PlaySong
import dev.protoflix.core.api.ServerQueue
import dev.protoflix.core.api.ytPass
import dev.protoflix.core.api.ytPassingAudio
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlin.time.Clock
import kotlin.time.ExperimentalTime

/** The album id of a song of the server's queue, as the player shows it: [QUEUE] and the song's place in the queue. */
const val QUEUE = "queue:"

/**
 * The server's music queue on the phone (ADR 0057, lot 2): an album, a playlist or a song starts there, and what
 * follows is the server's to say (the radio « mêmes goûts » after an album or a song, nothing after the account's own
 * playlist). The phone plays one song at a time, as the TV: each song of the library through its playback session,
 * each passing song of YouTube once the server has it. With an older server, the music plays as before.
 */
@OptIn(ExperimentalTime::class)
object ServerMusic {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main)
    private var queue: ServerQueue? = null
    private var api: Api? = null
    private var music: MusicPlayer? = null
    private var starting: Job? = null
    private var passing: Job? = null
    private val _state = MutableStateFlow<dev.protoflix.core.api.PlayQueue?>(null)
    /** The queue playing, for the player's screen (the radio's reason, « J'aime »); null when the music is not the server's. */
    val state: StateFlow<dev.protoflix.core.api.PlayQueue?> = _state.asStateFlow()
    private var watching: Job? = null
    private var listening: Job? = null
    private var listeningTo: Api? = null

    /**
     * Starts [kind] [id] on the server's queue ([start]: the track or video played first; [song]: what a video alone
     * shows). [fallback] plays as before when the server keeps no queues or refuses; [onStart] is told once it plays.
     */
    fun start(
        api: Api, music: MusicPlayer, key: String, kind: String, id: String, start: String? = null, song: PlaySong? = null,
        onStart: () -> Unit = {}, fallback: () -> Unit,
    ) {
        starting?.cancel()
        starting = scope.launch {
            if (!ServerQueue.keepsQueues(api, key)) return@launch fallback()
            val q = ServerQueue(api, scope) { Clock.System.now().toString() }
            val first = try {
                q.start(kind, id, start, song)
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                null
            } ?: return@launch fallback()
            drive(api, music, q)
            standby(api, music)
            play(first)
            onStart()
        }
    }

    /** [q] becomes the queue the player plays. */
    private fun drive(api: Api, music: MusicPlayer, q: ServerQueue) {
        leave()
        this.api = api
        this.music = music
        queue = q
        q.onPlay = { item -> if (queue === q) play(item) }
        watching = scope.launch { q.queue.collect { if (queue === q) _state.value = it } }
    }

    /**
     * Listens to the account's music on this device for as long as [api] is the session's: another device's change of
     * the queue playing here, the music sent elsewhere, or sent here (« Écouter sur… » of another device), which plays
     * from its song and position even when nothing played. Called once the account is known; again is harmless.
     */
    fun standby(api: Api, music: MusicPlayer) {
        if (listeningTo === api && listening?.isActive == true) return
        listening?.cancel()
        listeningTo = api
        listening = scope.launch {
            // At launch, what this device was listening to waits in pause where it was (lot 5): a touch resumes it.
            if (queue == null && music.now.value == null) runCatching { takeOver(api, music, paused = true) }
            listen(api, music)
        }
    }

    /** The session ended: nothing more is listened to. */
    fun stopListening() {
        listening?.cancel()
        listening = null
        listeningTo = null
    }

    /** This device's queue, read again: played from its song and its position ([paused]: waiting there for a touch). */
    private suspend fun takeOver(api: Api, music: MusicPlayer, paused: Boolean = false) {
        val fresh = api.playQueue() ?: return
        // Something started meanwhile (at launch): it is not taken back.
        if (paused && (queue != null || music.now.value != null)) return
        val q = ServerQueue(api, scope) { Clock.System.now().toString() }
        val first = q.resume(fresh) ?: return
        drive(api, music, q)
        play(first, Start(fresh.position_ms, paused))
    }

    /**
     * An album or a playlist of the library from its track [index]: on the server's queue, or as before. A song only
     * passing (a one-song album of YouTube) plays as before.
     */
    fun startAlbum(api: Api, music: MusicPlayer, key: String, album: Album, index: Int, playlist: Boolean) {
        val before = { music.play(api, album, index, playlist) }
        val track = album.tracks.getOrNull(index)
        if (track == null || album.id.startsWith(YT_SONG) || album.id.startsWith(QUEUE)) return before()
        start(api, music, key, if (playlist) "playlist" else "album", album.id, start = track.id, fallback = before)
    }

    /**
     * The queue's events on this device (`music.queue`): another device's change read again, the music sent elsewhere
     * stopped here, the music sent here played. The stream ends every 15 minutes or with the network: taken again,
     * from the last event.
     */
    private suspend fun listen(api: Api, music: MusicPlayer) {
        var last: String? = null
        while (listeningTo === api) {
            try {
                last = api.events(listOf("music.queue"), last) { e ->
                    val q = queue
                    if (q == null) {
                        if (ServerQueue.transferHere(e)) takeOver(api, music)
                        return@events
                    }
                    when (q.heard(e)) {
                        QueueChange.MovedAway -> if (queue === q) {
                            leave()
                            music.stop()
                        }
                        QueueChange.Newer -> api.playQueue()?.let { if (queue === q) q.adopt(it) }
                        QueueChange.Transferred -> if (queue === q) takeOver(api, music)
                        QueueChange.None -> Unit
                    }
                }
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                delay(5_000)
            }
        }
    }

    /** The music is no longer the server's queue: another album plays, or it stopped. */
    fun leave(positionMs: Long? = null) {
        queue?.leave(positionMs)
        queue = null
        watching?.cancel()
        passing?.cancel()
        _state.value = null
    }

    /** Takes a song yet to come out of the queue (lot 3). */
    fun remove(itemId: String) = queue?.remove(itemId)

    /** Moves a song yet to come one place up (-1) or down (1). */
    fun move(itemId: String, by: Int) = queue?.move(itemId, by)

    /** Empties what comes after the song playing. */
    fun clear() = queue?.clear()

    /**
     * « Écouter là-bas »: this device's music sent to [deviceId], from where the song is now (told first: the server
     * knows it only to the last 10 seconds), and stopped here. [done] says whether it went.
     */
    fun sendTo(api: Api, deviceId: String, done: (Boolean) -> Unit) {
        scope.launch {
            val ok = try {
                val q = queue
                val m = music
                val item = q?.playing
                if (item != null && m != null) runCatching { api.playQueuePosition(item, m.positionMs()) }
                api.transferQueue(to = deviceId)
                if (queue === q) {
                    leave()
                    m?.stop()
                }
                true
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                false
            }
            done(ok)
        }
    }

    /** « Reprendre ici »: [deviceId]'s music copied here, played from its song and position. */
    fun resumeFrom(api: Api, music: MusicPlayer, deviceId: String, done: (Boolean) -> Unit) {
        scope.launch {
            val ok = try {
                val fresh = api.transferQueue(from = deviceId)
                val q = ServerQueue(api, scope) { Clock.System.now().toString() }
                val first = q.resume(fresh)
                if (first != null) {
                    drive(api, music, q)
                    standby(api, music)
                    play(first, Start(fresh.position_ms))
                }
                first != null
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                false
            }
            done(ok)
        }
    }

    /** « J'aime » on the song playing, or taking it back. */
    fun like() = queue?.like()

    /** « Pas ce titre »: never again in this account's radio, and the next song at once. */
    fun notThis() {
        val q = queue ?: return
        val m = music ?: return
        val next = q.notThis(m.positionMs())
        if (next != null) play(next) else m.halt()
    }

    /** Autoplay or shuffle of this listening, kept by the server as the account's too. */
    fun set(autoplay: Boolean? = null, shuffle: Boolean? = null) = queue?.set(autoplay, shuffle)

    /** A song of the queue in the player: from the library through a session, or one that passes once the server has it. */
    private fun play(item: PlayQueueItem, at: Start = Start()) {
        val api = api ?: return
        val music = music ?: return
        val q = queue ?: return
        passing?.cancel()
        val drive = Drive(q)
        val video = item.video_id
        if (item.passing && video != null) {
            val track = MusicTrack(id = YT_SONG + video, title = item.title, artist = item.artist, number = 1,
                duration_ms = item.duration_ms, album_title = item.album, cover_url = item.cover_url)
            val song = albumOf(item, track)
            passing = scope.launch {
                try {
                    // The server brings the next passing song itself; one not there yet is waited for.
                    if (!item.ready) api.ytPass(video)
                    if (queue === q && q.isPlaying(item)) music.playPassing(api, song, item.audio_url?.let { api.absolute(it) } ?: api.ytPassingAudio(video), drive, at)
                } catch (e: CancellationException) {
                    throw e
                } catch (_: Exception) {
                    if (queue === q && q.isPlaying(item)) drive.next()
                }
            }
            return
        }
        val album = libraryAlbum(item) ?: return drive.next()
        music.play(api, album, 0, false, drive, at)
    }

    /** A song of the library in the queue, as the player takes it: an album of its one track. Null for any other. */
    private fun libraryAlbum(item: PlayQueueItem): Album? {
        val trackId = item.track_id ?: return null
        if (item.passing) return null
        val track = MusicTrack(id = trackId, album_id = item.album_id.orEmpty(), title = item.title, artist = item.artist, number = 1,
            duration_ms = item.duration_ms, format = item.format, album_title = item.album, cover_url = item.cover_url,
            replaygain = heardAt(item))
        return albumOf(item, track)
    }

    /**
     * The gain [item] is heard at: within its album played in order, the album's (ReplayGain, lot 4); elsewhere (the
     * radio, a song added by hand) its own. Given as both, since the player then sees a one-song album.
     */
    private fun heardAt(item: PlayQueueItem): dev.protoflix.core.api.ReplayGain? {
        val g = item.replaygain ?: return null
        val inAlbum = item.part == "context" && queue?.queue?.value?.context?.kind == "album"
        val db = g.db(inAlbum) ?: return null
        return dev.protoflix.core.api.ReplayGain(db, db)
    }

    private fun albumOf(item: PlayQueueItem, track: MusicTrack) = Album(
        id = QUEUE + item.id, title = item.album ?: item.title, artist = AlbumArtist(name = item.artist),
        cover_url = item.cover_url, track_count = 1, tracks = listOf(track),
    )

    /** What the player asks of the queue it plays; a queue left meanwhile answers nothing. */
    private class Drive(private val q: ServerQueue) : MusicQueue {
        private val live get() = queue === q

        override fun hasNext(): Boolean = live

        override fun next() = step("skipped")

        override fun ended() = step("ended")

        private fun step(reason: String) {
            if (!live) return
            val m = music ?: return
            val next = q.step(reason, m.positionMs())
            // Nothing held: the music waits at the end; the server's answer may still bring the radio ([ServerQueue.onPlay]).
            if (next != null) play(next) else m.halt()
        }

        override fun upcoming(): Album? {
            if (!live) return null
            val now = q.queue.value ?: return null
            if (now.settings.repeat == "one") return null
            return now.next?.let(::libraryAlbum)
        }

        override fun movedOn(to: Album, playedMs: Long): Boolean {
            if (!live) return false
            val next = q.step("ended", playedMs)
            if (next != null && QUEUE + next.id == to.id && next.track_id == to.tracks.firstOrNull()?.id) return true
            // The server changed what comes (another device, a song gone): its song plays instead.
            if (next != null) play(next) else music?.halt()
            return false
        }

        override fun previous(): Boolean {
            if (!live) return false
            val prev = q.previous(music?.positionMs() ?: 0) ?: return false
            play(prev)
            return true
        }

        override fun position(ms: Long) {
            if (live) q.position(ms)
        }

        override fun left() {
            if (live) leave(music?.positionMs())
        }

        override fun sameAs(other: MusicQueue?): Boolean = other is Drive && other.q === q
    }
}
