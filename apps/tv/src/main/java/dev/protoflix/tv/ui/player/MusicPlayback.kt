package dev.protoflix.tv.ui.player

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
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.api.PlayQueue
import dev.protoflix.core.api.PlayQueueItem
import dev.protoflix.core.api.PlayReport
import dev.protoflix.core.api.PlaySong
import dev.protoflix.core.api.advancePlayQueue
import dev.protoflix.core.api.musicFeedback
import dev.protoflix.core.api.playQueue
import dev.protoflix.core.api.playQueuePosition
import dev.protoflix.core.api.setPlayQueue
import dev.protoflix.core.api.startPlayQueue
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
        server = null
        playingItem = null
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
        serverPosition(controller?.player?.currentPosition ?: 0)
        server = null
        playingItem = null
        queue = null
        idle?.cancel()
        controller?.release()
        controller = null
        album = null
        app?.let { it.stopService(Intent(it, MusicService::class.java)) }
    }

    /** A track changed or the music paused: the notification says it. */
    internal fun changed() {
        app?.let { MusicService.show(it) }
    }

    /* The server's queue (ADR 0057): what follows is the server's to say, the radio « mêmes goûts » after an album or a
     * song, nothing after the account's own playlist. The TV plays one song at a time and tells what it played. */

    /** The screen of what the server's queue plays: [QUEUE] and the song's place in the queue. */
    const val QUEUE = "queue:"

    /** The server's queue for this TV, while it is what plays; null with an older server, which plays as before. */
    var server by mutableStateOf<PlayQueue?>(null)
        private set
    /** The song of the queue that plays now. */
    private var playingItem: String? = null
    private var starting: Job? = null
    /** Only the answer to the last report counts: songs passed quickly get their answers in any order. */
    private var reports = 0
    /** Whether the server keeps queues, asked once for each server and account. */
    private var keeps: Pair<String, Boolean>? = null

    private suspend fun keepsQueues(api: Api, key: String): Boolean {
        keeps?.takeIf { it.first == key }?.let { return it.second }
        val yes = try {
            api.playQueue(1)
            true
        } catch (e: ApiError) {
            // A server from before ADR 0057 has no such route; a child account has no music player of its own.
            if (e.status in 400..499) false else return false
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (_: Exception) {
            return false
        }
        keeps = key to yes
        return yes
    }

    /**
     * Starts [kind] [id] on the server's queue, from [start] (a track or a video of it); [onStart] is told once it
     * plays, with the screen to open. When the server keeps no queues or refuses, [fallback] plays as before.
     */
    fun startServer(
        context: Context, api: Api, key: String, kind: String, id: String, start: String? = null, song: PlaySong? = null,
        onStart: (String) -> Unit, fallback: () -> Unit,
    ) {
        app = context.applicationContext
        this.api = api
        starting?.cancel()
        starting = scope.launch {
            if (!keepsQueues(api, key)) { fallback(); return@launch }
            val q = try {
                api.startPlayQueue(kind, id, start, song)
            } catch (e: kotlinx.coroutines.CancellationException) {
                throw e
            } catch (_: Exception) {
                fallback()
                return@launch
            }
            val first = q.current?.takeIf { it.unavailable == null } ?: q.next ?: run { fallback(); return@launch }
            queue = null
            server = q
            reports++
            playItem(first)
            onStart(QUEUE + first.id)
        }
    }

    /** A song of the queue, in the player: from the library through a session, or one that passes once ready. */
    private fun playItem(item: PlayQueueItem) {
        val context = app ?: return
        val api = api ?: return
        val video = item.video_id
        val trackId = if (item.passing) video?.let { PASSING + it } else item.track_id
        if (trackId == null) { serverStep("skipped", from = item); return }
        val track = MusicTrack(id = trackId, album_id = item.album_id.orEmpty(), title = item.title, artist = item.artist, number = 1,
            duration_ms = item.duration_ms, format = item.format, album_title = item.album, cover_url = item.cover_url)
        playingItem = item.id
        album = Album(id = QUEUE + item.id, title = item.album ?: item.title, artist = AlbumArtist(name = item.artist),
            cover_url = item.cover_url, track_count = 1, tracks = listOf(track))
        fromPlaylist = false
        val c = controller ?: MusicController(context.applicationContext, api, scope, listOf(track)).also { controller = it }
        c.repeatOne(server?.settings?.repeat == "one")
        if (item.passing && !item.ready && video != null) {
            // The server brings the next passing song itself; one not there yet is waited for, never two asked at once.
            c.hold()
            scope.launch {
                try {
                    api.ytPass(video)
                    if (playingItem == item.id) c.playSong(track)
                } catch (e: kotlinx.coroutines.CancellationException) {
                    throw e
                } catch (_: Exception) {
                    if (playingItem == item.id) serverStep("skipped", from = item)
                }
            }
        } else {
            c.playSong(track)
        }
        MusicService.show(context)
        watchIdle()
    }

    /** The song after: played at once from what the TV holds, then told to the server, whose answer prevails. */
    fun serverStep(reason: String, from: PlayQueueItem? = null) {
        val q = server ?: return
        val cur = from ?: q.current
        val played = controller?.player?.currentPosition ?: 0
        val upcoming = q.upcoming.dropWhile { it.id == cur?.id }
        val next = upcoming.firstOrNull { it.unavailable == null }
        if (next != null) {
            server = q.copy(previous = cur, current = next, upcoming = upcoming.dropWhile { it.id != next.id }.drop(1))
            playItem(next)
        } else {
            // Nothing held: the music waits at the end; the server's answer may still bring the radio.
            controller?.endHere()
        }
        if (cur != null) report(PlayReport(cur.id, reason, played, Instant.now().toString(), next?.id))
    }

    /** The song before, within the first seconds of this one; false when there is none. */
    fun serverPrevious(): Boolean {
        val q = server ?: return false
        val prev = q.previous ?: return false
        val cur = q.current
        val played = controller?.player?.currentPosition ?: 0
        server = q.copy(previous = null, current = prev, upcoming = listOfNotNull(cur) + q.upcoming)
        playItem(prev)
        if (cur != null) report(PlayReport(cur.id, "previous", played, Instant.now().toString(), prev.id))
        return true
    }

    private fun report(r: PlayReport) {
        val api = api ?: return
        val n = ++reports
        scope.launch {
            val q = runCatching { api.advancePlayQueue(listOf(r)) }.getOrNull() ?: return@launch
            if (n != reports || server == null) return@launch
            server = q
            val now = q.current
            if (!q.ended && now != null && now.unavailable == null && now.id != playingItem) playItem(now)
        }
    }

    /** Where the song is, every ten seconds while it plays and at a pause: another device resumes there. */
    fun serverPosition(ms: Long) {
        val api = api ?: return
        val item = playingItem ?: return
        if (server == null) return
        scope.launch { runCatching { api.playQueuePosition(item, ms) } }
    }

    /** Autoplay, shuffle or repeat (`off`, `all`, `one`), shown at once and kept by the server. */
    fun serverSet(autoplay: Boolean? = null, shuffle: Boolean? = null, repeat: String? = null) {
        val q = server ?: return
        val api = api ?: return
        server = q.copy(settings = q.settings.copy(autoplay = autoplay ?: q.settings.autoplay, shuffle = shuffle ?: q.settings.shuffle, repeat = repeat ?: q.settings.repeat))
        repeat?.let { controller?.repeatOne(it == "one") }
        val n = ++reports
        scope.launch {
            val next = runCatching { api.setPlayQueue(autoplay, shuffle, repeat) }.getOrNull() ?: return@launch
            if (n == reports && server != null && next.current?.id == playingItem) server = next
        }
    }

    /** « J'aime » on the song playing, or taking it back. */
    fun serverLike() {
        val q = server ?: return
        val api = api ?: return
        val cur = q.current ?: return
        val liked = !cur.liked
        server = q.copy(current = cur.copy(liked = liked))
        scope.launch { runCatching { api.musicFeedback(if (liked) "like" else "unlike", cur) } }
    }

    /** « Pas ce titre »: never again in this account's radio, and the next song at once. */
    fun serverNotThis() {
        val q = server ?: return
        val api = api ?: return
        val cur = q.current ?: return
        scope.launch { runCatching { api.musicFeedback("not_this", cur) } }
        serverStep("skipped")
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
        val n = notification()
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) startForeground(ID, n, ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK)
        else startForeground(ID, n)
        if (MusicPlayback.controller == null) stopSelf()
        return START_NOT_STICKY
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

        fun show(context: Context) {
            context.startForegroundService(Intent(context, MusicService::class.java))
        }
    }
}
