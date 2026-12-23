package dev.protoflix.tv.ui.player

import dev.protoflix.core.api.transferQueue
import dev.protoflix.core.api.events
import dev.protoflix.core.api.QueueChange
import dev.protoflix.core.api.ServerQueue
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.Api
import dev.protoflix.tv.MainActivity
import dev.protoflix.core.api.AlbumArtist
import dev.protoflix.core.api.MusicTrack
import dev.protoflix.core.api.YtItem
import dev.protoflix.core.api.PlayQueue
import dev.protoflix.core.api.PlayQueueItem
import dev.protoflix.core.api.PlaySong
import dev.protoflix.core.api.playQueue
import dev.protoflix.core.api.playQueuePosition
import java.time.Instant
import dev.protoflix.core.api.ytPass
import dev.protoflix.core.api.ytPassing
import dev.protoflix.core.api.ytTrackIndex
import dev.protoflix.tv.R
import dev.protoflix.tv.data.YtGets
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/**
 * The music that plays, for the whole app: it goes on while the viewer browses, and behind the screen saver, held by
 * a foreground service as Android asks. It stops when a film or a channel starts, when the account signs out, after
 * the viewer stops it, or after a quarter of an hour in pause.
 */
object MusicPlayback {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    private var app: Context? = null
    private var idle: Job? = null

    var controller by mutableStateOf<MusicController?>(null)
        private set
    var album by mutableStateOf<Album?>(null)
        private set

    /** Whether something plays or waits in pause: what the rail and the music page say. */
    val active: Boolean get() = controller != null

    /**
     * Songs of YouTube Music played one after another (ADR 0051, « L'enchaînement »): the song chosen comes into the
     * library; those after it only pass (the server keeps them outside every library), unless already there.
     */
    class YtQueue(val items: List<YtItem>, val account: String?, internal val chosen: Int) {
        internal var at = -1
        /** Told once, with the album the first song became: the page that asked opens the player. */
        internal var onStart: ((Album) -> Unit)? = null
    }

    var queue: YtQueue? = null
        private set
    private var api: Api? = null

    /** Plays [items] from [from], one after another, each fetched in its turn and only the next one ahead. */
    fun playQueue(context: Context, api: Api, account: String?, items: List<YtItem>, from: Int, onStart: (Album) -> Unit) {
        app = context.applicationContext
        this.api = api
        val q = YtQueue(items, account, from).also { it.at = from - 1; it.onStart = onStart }
        queue = q
        if (!step(1)) queue = null
    }

    /** The prefix of a song that passes: its album and its track are made up from what YouTube Music says of it. */
    const val PASSING = "yt:"

    private fun passingAlbum(item: YtItem): Album {
        val id = PASSING + item.id
        val artist = item.artist ?: item.subtitle.orEmpty()
        val track = MusicTrack(id = id, album_id = id, title = item.title, artist = artist, number = 1,
            duration_ms = (item.seconds ?: 0) * 1000L, album_title = item.album, cover_url = item.image)
        return Album(id = id, title = item.album ?: item.title, artist = AlbumArtist(name = artist), cover_url = item.image, track_count = 1, tracks = listOf(track))
    }

    /**
     * Moves the queue by [by] songs, skipping those that cannot be fetched; false when there is none, the music then
     * stops at the end of the one playing.
     */
    fun step(by: Int): Boolean {
        val q = queue ?: return false
        val context = app ?: return false
        val api = api ?: return false
        var i = q.at + by
        while (i in q.items.indices && q.items[i].link == null) i += by
        if (i !in q.items.indices) return false
        q.at = i
        val item = q.items[i]
        controller?.hold()
        val skip = { if (queue === q && q.at == i && !step(if (by < 0) -1 else 1)) controller?.endHere() }
        fun start(album: Album, index: Int) {
            if (queue !== q || q.at != i || album.tracks.isEmpty()) return
            play(context, api, album, index, false, fromQueue = q)
            q.onStart?.invoke(album)
            q.onStart = null
        }
        if (i == q.chosen || YtGets.known(context, q.account, item.link!!) != null) {
            // The song chosen, or one already in the library: played from the library.
            YtGets.get(context, api, q.account, item.link!!, failed = skip) { album -> start(album, ytTrackIndex(album, item.title)) }
        } else {
            scope.launch {
                try {
                    api.ytPass(item.id)
                    start(passingAlbum(item), 0)
                } catch (e: kotlinx.coroutines.CancellationException) {
                    throw e
                } catch (_: Exception) {
                    skip()
                }
            }
        }
        return true
    }

    /** Only the next song is prepared ahead, to spare YouTube: one ask, the server brings it meanwhile. */
    private fun ahead(q: YtQueue) {
        val context = app ?: return
        val api = api ?: return
        val next = (q.at + 1 until q.items.size).firstOrNull { q.items[it].link != null } ?: return
        val item = q.items[next]
        if (YtGets.known(context, q.account, item.link!!) != null) return
        scope.launch { runCatching { api.ytPassing(item.id) } }
    }

    /** This album from this track; the same album already playing only moves to the track. */
    fun play(context: Context, api: Api, a: Album, index: Int, playlist: Boolean, fromQueue: YtQueue? = null) {
        app = context.applicationContext
        this.api = api
        leaveServer()
        // An album played for itself leaves the queue; the player opened on the song the queue plays keeps it.
        if (fromQueue != null) queue = fromQueue else if (album?.id != a.id) queue = null
        val c = controller
        if (c != null && album?.id == a.id && c.tracks.map { it.id } == a.tracks.map { it.id }) {
            if (c.index != index || c.failed) c.play(index)
        } else {
            c?.release()
            album = a
            fromPlaylist = playlist
            controller = MusicController(context.applicationContext, api, scope, a.tracks).also { it.play(index) }
        }
        MusicService.show(context)
        watchIdle()
        fromQueue?.let { ahead(it) }
    }

    /** Whether the album playing is one of the account's playlists, to open it again as one. */
    var fromPlaylist = false
        private set

    fun stop() {
        sleeping?.cancel()
        sleepAt = null
        sleepAtEnd = false
        leaveServer(controller?.player?.currentPosition ?: 0)
        queue = null
        idle?.cancel()
        controller?.release()
        controller = null
        album = null
        MusicKeys.release()
        MusicService.hide()
    }

    /** A track changed or the music paused: the notification says it. */
    internal fun changed() {
        app?.let { MusicService.show(it); MusicKeys.update(it) }
    }

    /* The server's queue (ADR 0057), driven by core's ServerQueue as on the phone: what follows is the server's to say,
     * the radio « mêmes goûts » after an album or a song, nothing after the account's own playlist. The TV plays one
     * song at a time, tells what it played, and hears the account's other devices (`music.queue`). */

    /** How long the music fades out when the sleep timer ends. */
    private const val SLEEP_FADE_MS = 8_000L

    /** The screen of what the server's queue plays: [QUEUE] and the song's place in the queue. */
    const val QUEUE = "queue:"

    /** The server's queue for this TV, while it is what plays; null with an older server, which plays as before. */
    var server by mutableStateOf<PlayQueue?>(null)
        private set
    /** The song of the queue that plays now. */
    private var playingItem: PlayQueueItem? = null
    private var starting: Job? = null
    private var sq: ServerQueue? = null
    private var mirroring: Job? = null
    private var listening: Job? = null
    private var listeningTo: Api? = null

    /**
     * Starts [kind] [id] on the server's queue, from [start] (a track or a video of it); [onStart] is told once it
     * plays, with the screen to open. When the server keeps no queues or refuses, [fallback] plays as before.
     */
    fun startServer(
        context: Context, api: Api, key: String, kind: String, id: String, start: String? = null, song: PlaySong? = null, shuffle: Boolean? = null,
        onStart: (String) -> Unit, fallback: () -> Unit,
    ) {
        app = context.applicationContext
        this.api = api
        starting?.cancel()
        starting = scope.launch {
            if (!ServerQueue.keepsQueues(api, key)) { fallback(); return@launch }
            val q = ServerQueue(api, scope) { Instant.now().toString() }
            val first = try {
                q.start(kind, id, start, song, shuffle)
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (_: Exception) {
                null
            } ?: run { fallback(); return@launch }
            drive(q)
            standby(context, api)
            playItem(first)
            onStart(QUEUE + first.id)
        }
    }

    /** [q] becomes what plays: the songs it says, its state shown. */
    private fun drive(q: ServerQueue) {
        leaveServer()
        queue = null
        sq = q
        q.onPlay = { item -> if (sq === q) playItem(item) }
        mirroring = scope.launch { q.queue.collect { if (sq === q) server = it } }
    }

    /** The music is no longer the server's queue: another album plays, or it stopped. */
    private fun leaveServer(positionMs: Long? = null) {
        sq?.leave(positionMs)
        sq = null
        mirroring?.cancel()
        server = null
        playingItem = null
    }

    /**
     * Listens to the account's music on this TV for as long as [api] is the session's: another device's change of the
     * queue playing here, the music sent elsewhere (it stops), or sent here (« Écouter sur… » of a phone or the web),
     * which plays from its song and position even when nothing played. At the first call, what the TV was listening to
     * waits in pause where it was (lot 5).
     */
    fun standby(context: Context, api: Api) {
        app = context.applicationContext
        if (listeningTo === api && listening?.isActive == true) return
        listening?.cancel()
        listeningTo = api
        listening = scope.launch {
            if (sq == null && controller == null) runCatching { takeOver(api, paused = true) }
            var last: String? = null
            while (listeningTo === api) {
                try {
                    last = api.events(listOf("music.queue"), last) { e ->
                        val q = sq
                        if (q == null) {
                            if (ServerQueue.transferHere(e)) takeOver(api)
                            return@events
                        }
                        when (q.heard(e)) {
                            QueueChange.MovedAway -> if (sq === q) stop()
                            QueueChange.Newer -> api.playQueue()?.let { if (sq === q) q.adopt(it) }
                            QueueChange.Transferred -> if (sq === q) takeOver(api)
                            QueueChange.None -> Unit
                        }
                    }
                } catch (e: kotlinx.coroutines.CancellationException) {
                    throw e
                } catch (_: Exception) {
                    delay(5_000)
                }
            }
        }
    }

    /** The session ended: nothing more is listened to. */
    fun stopListening() {
        listening?.cancel()
        listening = null
        listeningTo = null
    }

    /** This TV's queue, read again: played from its song and its position ([paused]: waiting there for a key). */
    private suspend fun takeOver(api: Api, paused: Boolean = false) {
        this.api = api
        val fresh = api.playQueue() ?: return
        if (paused && (sq != null || controller != null)) return
        val q = ServerQueue(api, scope) { Instant.now().toString() }
        val first = q.resume(fresh) ?: return
        drive(q)
        playItem(first, fresh.position_ms, paused)
    }

    /** A song of the queue, in the player: from the library through a session, or one that passes once ready. */
    private fun playItem(item: PlayQueueItem, atMs: Long = 0, paused: Boolean = false) {
        val context = app ?: return
        val api = api ?: return
        val video = item.video_id
        val trackId = if (item.passing) video?.let { PASSING + it } else item.track_id
        if (trackId == null) { serverStep("skipped", from = item); return }
        val track = (if (item.passing) null else trackOf(item)) ?: MusicTrack(id = trackId, album_id = item.album_id.orEmpty(), title = item.title,
            artist = item.artist, number = 1, duration_ms = item.duration_ms, format = item.format, album_title = item.album, cover_url = item.cover_url)
        playingItem = item
        album = Album(id = QUEUE + item.id, title = item.album ?: item.title, artist = AlbumArtist(name = item.artist),
            cover_url = item.cover_url, track_count = 1, tracks = listOf(track))
        fromPlaylist = false
        val c = controller ?: MusicController(context.applicationContext, api, scope, listOf(track)).also { controller = it }
        c.repeatOne(server?.settings?.repeat == "one")
        if (item.passing && !item.ready && video != null) {
            // The server brings the next passing song itself; one not there yet is waited for, never two asked at once.
            c.hold(track)
            scope.launch {
                try {
                    api.ytPass(video)
                    if (playingItem === item) c.playSong(track, atMs, paused)
                } catch (e: kotlinx.coroutines.CancellationException) {
                    throw e
                } catch (_: Exception) {
                    if (playingItem === item) serverStep("skipped", from = item)
                }
            }
        } else {
            c.playSong(track, atMs, paused)
        }
        MusicService.show(context)
        watchIdle()
    }

    /** The song after: played at once from what the TV holds, then told to the server, whose answer prevails. */
    fun serverStep(reason: String, from: PlayQueueItem? = null) {
        val q = sq ?: return
        val next = q.step(reason, controller?.player?.currentPosition ?: 0, from)
        // Nothing held: the music waits at the end; the server's answer may still bring the radio.
        if (next != null) playItem(next) else controller?.endHere()
    }

    /** The song before, within the first seconds of this one; false when there is none. */
    fun serverPrevious(): Boolean {
        val q = sq ?: return false
        val prev = q.previous(controller?.player?.currentPosition ?: 0) ?: return false
        playItem(prev)
        return true
    }

    /** Where the song is, every ten seconds while it plays and at a pause: another device resumes there. */
    fun serverPosition(ms: Long) {
        sq?.position(ms)
    }

    /** Autoplay, shuffle or repeat (`off`, `all`, `one`), shown at once and kept by the server. */
    fun serverSet(autoplay: Boolean? = null, shuffle: Boolean? = null, repeat: String? = null) {
        sq?.set(autoplay, shuffle, repeat)
        repeat?.let { controller?.repeatOne(it == "one") }
    }

    /** « J'aime » on the song playing, or taking it back. */
    fun serverLike() {
        sq?.like()
    }

    /** « Pas ce titre »: never again in this account's radio, and the next song at once. */
    fun serverNotThis() {
        val q = sq ?: return
        val next = q.notThis(controller?.player?.currentPosition ?: 0)
        if (next != null) playItem(next) else controller?.endHere()
    }

    /** The queue's next song of the library, to have ready before this one ends; null when none is sure. */
    internal fun upcomingTrack(): MusicTrack? {
        val q = server ?: return null
        if (q.settings.repeat == "one") return null
        val n = q.next ?: return null
        if (n.passing) return null
        return trackOf(n)
    }

    /** The player went on by itself to [track], the song [upcomingTrack] gave: told to the queue as ended. */
    internal fun movedOn(track: MusicTrack, playedMs: Long) {
        val q = sq ?: return
        val next = q.step("ended", playedMs)
        if (next != null && next.track_id == track.id) {
            playingItem = next
            album = Album(id = QUEUE + next.id, title = next.album ?: next.title, artist = AlbumArtist(name = next.artist),
                cover_url = next.cover_url, track_count = 1, tracks = listOf(track))
            changed()
            return
        }
        // The server changed what comes (another device, a song gone): its song plays instead.
        if (next != null) playItem(next) else controller?.endHere()
    }

    /** A song of the library in the queue, as the player takes it, with the gain it is heard at. */
    private fun trackOf(item: PlayQueueItem): MusicTrack? {
        val trackId = item.track_id ?: return null
        val inAlbum = item.part == "context" && server?.context?.kind == "album"
        val gain = item.replaygain?.db(inAlbum)?.let { dev.protoflix.core.api.ReplayGain(it, it) }
        return MusicTrack(id = trackId, album_id = item.album_id.orEmpty(), title = item.title, artist = item.artist, number = 1,
            duration_ms = item.duration_ms, format = item.format, album_title = item.album, cover_url = item.cover_url, replaygain = gain)
    }

    /* The sleep timer (lot 5): at its time the music fades out over 8 seconds and pauses, the volume coming back for
     * next time; « À la fin du titre » lets the song end and nothing more starts. */

    /** When the music fades out, ms since the epoch; null when not set. */
    var sleepAt by mutableStateOf<Long?>(null)
        private set
    /** Whether the music stops at the end of the song. */
    var sleepAtEnd by mutableStateOf(false)
        private set
    private var sleeping: Job? = null

    /** [minutes] from now, or [atEnd] of the song, or off (neither). */
    fun setSleep(minutes: Int? = null, atEnd: Boolean = false) {
        sleeping?.cancel()
        controller?.let { it.fading = false; it.player.volume = it.level }
        sleepAtEnd = atEnd
        sleepAt = minutes?.let { System.currentTimeMillis() + it * 60_000L }
        if (atEnd) controller?.dropReady()
        val at = sleepAt ?: return
        sleeping = scope.launch {
            delay((at - System.currentTimeMillis() - SLEEP_FADE_MS).coerceAtLeast(0))
            val t0 = System.currentTimeMillis()
            controller?.fading = true
            while (true) {
                val c = controller ?: break
                val k = (1f - (System.currentTimeMillis() - t0).toFloat() / SLEEP_FADE_MS).coerceAtLeast(0f)
                c.player.volume = c.level * k
                if (k <= 0f) {
                    c.player.pause()
                    c.fading = false
                    c.player.volume = c.level
                    break
                }
                delay(100)
            }
            sleepAt = null
        }
    }

    /** The song is at its end and the timer says to stop there: true once, then the timer is off. */
    internal fun sleepsNow(): Boolean {
        if (!sleepAtEnd) return false
        sleepAtEnd = false
        return true
    }

    /** A song chosen among those yet to come, played at once. */
    fun serverJump(itemId: String) {
        sq?.jump(itemId, controller?.player?.currentPosition ?: 0)?.let { playItem(it) }
    }

    /** Songs of the library put right after the one playing, or at the end of those added by hand. */
    fun serverAdd(trackIds: List<String>, next: Boolean, done: (Boolean) -> Unit) {
        val q = sq ?: return done(false)
        scope.launch {
            val ok = try {
                q.add(trackIds, next)
                true
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (_: Exception) {
                false
            }
            done(ok)
        }
    }

    /** Takes a song yet to come out of the queue (lot 3). */
    fun serverRemove(itemId: String) = sq?.remove(itemId)

    /** Moves a song yet to come one place up (-1) or down (1). */
    fun serverMove(itemId: String, by: Int) = sq?.move(itemId, by)

    /** Empties what comes after the song playing. */
    fun serverClear() = sq?.clear()

    /** « Écouter là-bas »: this TV's music sent to [deviceId] from where the song is now, and stopped here. */
    fun sendTo(api: Api, deviceId: String, done: (Boolean) -> Unit) {
        scope.launch {
            val ok = try {
                val item = sq?.playing
                if (item != null) runCatching { api.playQueuePosition(item, controller?.player?.currentPosition ?: 0) }
                api.transferQueue(to = deviceId)
                stop()
                true
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (_: Exception) {
                false
            }
            done(ok)
        }
    }

    /** « Reprendre ici »: [deviceId]'s music copied to this TV, played from its song and position. */
    fun resumeFrom(context: Context, api: Api, deviceId: String, done: (Boolean) -> Unit) {
        app = context.applicationContext
        this.api = api
        scope.launch {
            val ok = try {
                val fresh = api.transferQueue(from = deviceId)
                val q = ServerQueue(api, scope) { Instant.now().toString() }
                val first = q.resume(fresh)
                if (first != null) {
                    drive(q)
                    standby(context, api)
                    playItem(first, fresh.position_ms)
                }
                first != null
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (_: Exception) {
                false
            }
            done(ok)
        }
    }

    private fun watchIdle() {
        idle?.cancel()
        idle = scope.launch {
            var paused = 0
            while (true) {
                delay(30_000)
                val c = controller ?: break
                paused = if (c.playing || c.waiting) 0 else paused + 30
                if (paused >= 15 * 60) { stop(); break }
            }
        }
    }
}

/** Keeps the app alive while music plays, with the notification Android requires; it plays nothing itself. */
class MusicService : Service() {
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        asked = false
        present()
        // Stopped before Android got here: only now may the service end.
        if (MusicPlayback.controller == null) stopSelf(startId) else running = this
        return START_NOT_STICKY
    }

    override fun onDestroy() {
        if (running === this) running = null
        super.onDestroy()
    }

    private fun present() {
        val n = notification()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) startForeground(ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK)
        else startForeground(ID, n)
    }

    private fun notification(): Notification {
        val manager = getSystemService(NotificationManager::class.java)
        if (manager.getNotificationChannel(CHANNEL) == null) {
            manager.createNotificationChannel(NotificationChannel(CHANNEL, getString(R.string.nav_music), NotificationManager.IMPORTANCE_LOW))
        }
        val t = MusicPlayback.controller?.current
        val open = PendingIntent.getActivity(this, 0, Intent(this, MainActivity::class.java), PendingIntent.FLAG_IMMUTABLE)
        return Notification.Builder(this, CHANNEL)
            .setSmallIcon(android.R.drawable.ic_media_play)
            .setContentTitle(t?.title ?: getString(R.string.nav_music))
            .setContentText(listOfNotNull(t?.artist, t?.album_title ?: MusicPlayback.album?.title).filter { it.isNotBlank() }.joinToString(" · "))
            .setContentIntent(open)
            .setOngoing(true)
            .build()
    }

    companion object {
        private const val CHANNEL = "music"
        private const val ID = 7

        // Main thread only, as the player.
        private var running: MusicService? = null
        private var asked = false

        /**
         * Android closes the app when a service it was asked to start is stopped before saying it is in the foreground
         * (a film opened right after a song): one start at a time, and [hide] never stops one still on its way.
         */
        fun show(context: Context) {
            running?.let { return it.present() }
            if (asked) return
            try {
                context.startForegroundService(Intent(context, MusicService::class.java))
                asked = true
            } catch (_: IllegalStateException) {
                // Refused from the background (Android 12): the music plays on without its notification.
            }
        }

        fun hide() {
            val s = running ?: return
            running = null
            s.stopSelf()
        }
    }
}
