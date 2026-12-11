package dev.protoflix.mobile.android

import dev.protoflix.mobile.music.Sleep
import dev.protoflix.core.api.MusicTrack
import dev.protoflix.mobile.music.Start
import android.app.PendingIntent
import android.content.ComponentName
import android.content.Intent
import android.content.Context
import android.net.Uri
import android.os.Handler
import android.os.Looper
import androidx.annotation.OptIn
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.ForwardingPlayer
import androidx.media3.common.MediaItem
import androidx.media3.common.MediaMetadata
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.session.MediaController
import androidx.media3.session.MediaLibraryService
import androidx.media3.session.MediaSession
import androidx.media3.session.SessionToken
import com.google.common.util.concurrent.ListenableFuture
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Capabilities
import dev.protoflix.core.api.PlaybackSession
import dev.protoflix.core.api.ProgressReport
import dev.protoflix.core.api.SessionRequest
import dev.protoflix.mobile.music.MusicPlayer
import dev.protoflix.mobile.music.MusicQueue
import dev.protoflix.mobile.music.NowPlaying
import dev.protoflix.mobile.music.YT_SONG
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChangedBy
import kotlinx.coroutines.async
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import java.time.Instant

/**
 * Music on Android, as the TV plays it (apps/tv MusicController) with Android's media session around it: the
 * notification, the lock screen and the headphones' buttons drive it. One track at a time is a playback session of
 * the server; next and previous go through this class, which opens the next session, so the session sees them too.
 * It stops after a quarter of an hour in pause.
 */
@OptIn(UnstableApi::class)
class AndroidMusic(
    private val context: Context,
    http: OkHttpClient,
    private val caps: () -> Capabilities,
) : MusicPlayer {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    /** Outlives a change of track: a session is closed even as the next one opens. */
    private val closer = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    private val state = MutableStateFlow<NowPlaying?>(null)
    override val now: StateFlow<NowPlaying?> = state.asStateFlow()

    private val exo: ExoPlayer = ExoPlayer.Builder(
        context,
        // The app's own audio decoders (ADR 0042), where Android has none, in their isolated process.
        dev.protoflix.core.playback.CarriedRenderers(context).setExtensionRendererMode(DefaultRenderersFactory.EXTENSION_RENDERER_MODE_ON),
    )
        .setMediaSourceFactory(DefaultMediaSourceFactory(OkHttpDataSource.Factory(http)))
        .setAudioAttributes(AudioAttributes.Builder().setUsage(C.USAGE_MEDIA).setContentType(C.AUDIO_CONTENT_TYPE_MUSIC).build(), true)
        .setHandleAudioBecomingNoisy(true)
        .setWakeMode(C.WAKE_MODE_NETWORK)
        .build()

    /** What the system's controls see: next and previous are always offered, and come back here. */
    private val forwarding = object : ForwardingPlayer(exo) {
        override fun getAvailableCommands(): Player.Commands = super.getAvailableCommands().buildUpon()
            .addAll(Player.COMMAND_SEEK_TO_NEXT, Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM, Player.COMMAND_SEEK_TO_PREVIOUS, Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM)
            .build()

        override fun isCommandAvailable(command: Int): Boolean = availableCommands.contains(command)

        // What another app asks to play (Android Auto, a car, Waze): only this library's own ids (MusicLibrary),
        // played as the app plays them. An address of the other app's own is never read.
        override fun setMediaItem(mediaItem: MediaItem) = take(listOf(mediaItem), 0)
        override fun setMediaItem(mediaItem: MediaItem, startPositionMs: Long) = take(listOf(mediaItem), 0)
        override fun setMediaItem(mediaItem: MediaItem, resetPosition: Boolean) = take(listOf(mediaItem), 0)
        override fun setMediaItems(mediaItems: MutableList<MediaItem>) = take(mediaItems, 0)
        override fun setMediaItems(mediaItems: MutableList<MediaItem>, resetPosition: Boolean) = take(mediaItems, 0)
        override fun setMediaItems(mediaItems: MutableList<MediaItem>, startIndex: Int, startPositionMs: Long) = take(mediaItems, startIndex)
        override fun addMediaItem(mediaItem: MediaItem) = Unit
        override fun addMediaItem(index: Int, mediaItem: MediaItem) = Unit
        override fun addMediaItems(mediaItems: MutableList<MediaItem>) = Unit
        override fun addMediaItems(index: Int, mediaItems: MutableList<MediaItem>) = Unit
        override fun seekToNext() = next()
        override fun seekToNextMediaItem() = next()
        override fun seekToPrevious() = previous()
        override fun seekToPreviousMediaItem() = previous()

        // A stop from the headphones or a watch arrives while the session dispatches it: released just after.
        override fun stop() {
            main.post { this@AndroidMusic.stop() }
        }

        // No wrapping of the session's listeners: Kotlin's "by" delegation does not forward Player.Listener's default
        // methods, and the session then heard nothing (stuck on "buffering", tried on the Pixel 9 Pro). The session
        // reads the commands above when it builds its state.
    }

    private val main = Handler(Looper.getMainLooper())

    /**
     * The session Android's controls and other apps talk to, made by [MusicService] when one connects: it also lets
     * them browse the music (MusicLibrary). Kept for the life of the service.
     */
    internal var session: MediaLibraryService.MediaLibrarySession? = null
        private set
    private var binding: ListenableFuture<MediaController>? = null

    private var api: Api? = null
    /** What follows instead of the album's next track; null: the album. */
    private var queue: MusicQueue? = null
    /** The album first chosen: the library played on from it stops when it comes back to it. */
    private var origin: String? = null
    private var playback: PlaybackSession? = null
    private var seq = 0L
    private var opening: Job? = null
    private var idle: Job? = null

    /** The song after this one, its session opened and in the player's list (lot 4): it starts without a blank. */
    private class Ready(val album: Album, val index: Int, val session: PlaybackSession, val viaQueue: Boolean)
    private var ready: Ready? = null
    /** The track a next song was asked for: once per track. */
    private var readyFor: String? = null
    private var readying: Job? = null

    private val _sleep = MutableStateFlow<Sleep?>(null)
    override val sleep: StateFlow<Sleep?> = _sleep.asStateFlow()
    private var sleeping: Job? = null
    /** The volume the song plays at, out of a fade: the fade comes back to it. */
    private var level = 1f

    init {
        instance = this
        exo.addListener(object : Player.Listener {
            override fun onIsPlayingChanged(isPlaying: Boolean) {
                update { it.copy(playing = isPlaying) }
                report(if (isPlaying) "playing" else "paused")
                // At a pause, the queue's position: another device resumes there.
                if (!isPlaying && exo.playbackState == Player.STATE_READY) queue?.position(exo.currentPosition.coerceAtLeast(0))
            }

            override fun onPlaybackStateChanged(s: Int) {
                update { it.copy(waiting = s == Player.STATE_BUFFERING) }
                if (s == Player.STATE_ENDED) ended()
            }

            override fun onMediaItemTransition(mediaItem: MediaItem?, reason: Int) {
                if (reason == Player.MEDIA_ITEM_TRANSITION_REASON_AUTO) movedOn()
            }

            override fun onPlayerError(error: PlaybackException) {
                // One track the phone cannot read does not stop the album, nor the queue.
                if (queue?.hasNext() == true) return next()
                val n = state.value ?: return
                if (n.index < n.album.tracks.lastIndex) next() else update { it.copy(failed = true, waiting = false) }
            }
        })
        scope.launch {
            // The home screen's music widget: the song and play or pause, told at each change of either.
            state.distinctUntilChangedBy { n -> n?.let { Triple(it.album.id, it.index, it.playing) } }
                .collect { MusicWidget.show(context, it) }
        }
        scope.launch {
            // Some 30 seconds before the end, the next song is made ready.
            while (true) {
                delay(1_000)
                val left = exo.duration - exo.currentPosition
                if (exo.isPlaying && exo.duration != C.TIME_UNSET && left in 1..READY_BEFORE_MS) getReady()
            }
        }
        scope.launch {
            var beat = 0
            while (true) {
                delay(10_000)
                beat++
                // Playing: every 10 seconds. Paused: once a minute, so the server keeps the session (it ends one
                // that says nothing for 5 minutes) and the track resumes where it was instead of being skipped.
                if (exo.isPlaying) {
                    report("playing")
                    queue?.position(exo.currentPosition.coerceAtLeast(0))
                } else if (playback != null && beat % 6 == 0) report("paused")
            }
        }
    }

    /**
     * The sleep timer (lot 5): at its time the music fades out over 8 seconds and pauses, the volume coming back for
     * next time; « À la fin du titre » lets the song end and nothing more starts.
     */
    override fun setSleep(s: Sleep?) {
        sleeping?.cancel()
        exo.volume = level
        _sleep.value = s
        when (s) {
            is Sleep.At -> sleeping = scope.launch {
                delay((s.epochMs - System.currentTimeMillis() - SLEEP_FADE_MS).coerceAtLeast(0))
                val t0 = System.currentTimeMillis()
                while (true) {
                    val k = (1f - (System.currentTimeMillis() - t0).toFloat() / SLEEP_FADE_MS).coerceAtLeast(0f)
                    exo.volume = level * k
                    if (k <= 0f) break
                    delay(100)
                }
                exo.pause()
                exo.volume = level
                _sleep.value = null
            }
            // The next song made ready would start by itself: taken out.
            Sleep.EndOfSong -> dropReady()
            null -> Unit
        }
    }

    /** The song is at its end and the timer says to stop there: true when it did. */
    private fun sleepsNow(): Boolean {
        if (_sleep.value != Sleep.EndOfSong) return false
        _sleep.value = null
        halt()
        return true
    }

    /** The song's gain (ReplayGain), the volume from now on. */
    private fun setLevel(v: Float) {
        level = v
        if (sleeping?.isActive != true) exo.volume = v
    }

    private fun update(f: (NowPlaying) -> NowPlaying) {
        state.value = state.value?.let(f)
    }

    override fun positionMs(): Long = exo.currentPosition.coerceAtLeast(0)

    override fun durationMs(): Long = exo.duration.takeIf { it != C.TIME_UNSET && it > 0 } ?: state.value?.track?.duration_ms ?: 0

    /** The signed-in account's API, for another app that browses or plays before the app was opened. */
    /** The album's cover for what plays, readable by the session's controllers and Android Auto (CoverProvider). */
    private fun cover(album: Album): Uri? {
        val uri = CoverProvider.uriFor(context, album.cover_url) ?: return null
        session?.connectedControllers?.forEach { CoverProvider.grant(context, it.packageName, uri) }
        CoverProvider.grant(context, MusicLibrary.ANDROID_AUTO, uri)
        return uri
    }

    private fun accountApi(): Api? = api ?: (context.applicationContext as? MobileApp)?.session?.api

    /** The session, made for [service] at its first connection. */
    internal fun sessionFor(service: MediaLibraryService): MediaLibraryService.MediaLibrarySession {
        session?.let { return it }
        // A touch on the notification or the lock screen's player opens the app.
        val open = PendingIntent.getActivity(
            context, 0, Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_SINGLE_TOP),
            PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT,
        )
        return MediaLibraryService.MediaLibrarySession.Builder(service, forwarding, MusicLibrary(context, ::accountApi))
            .setSessionActivity(open).build().also { session = it }
    }

    internal fun released() {
        session?.release()
        session = null
    }

    /** An album, a playlist or one of their tracks, chosen in another app from the library. */
    private fun take(items: List<MediaItem>, startIndex: Int) {
        val chosen = items.getOrNull(startIndex) ?: items.firstOrNull() ?: return
        val pick = MusicLibrary.parse(chosen.mediaId) ?: return
        val api = accountApi() ?: return
        scope.launch {
            val album = runCatching { MusicLibrary.load(api, pick.id, pick.playlist) }.getOrNull() ?: return@launch
            play(api, album, pick.indexIn(album) ?: return@launch, pick.playlist)
        }
    }

    /** The player takes [next] as its queue: the one it had is left, unless both drive the same listening. */
    private fun follow(next: MusicQueue?) {
        val was = queue
        if (was != null && !was.sameAs(next)) was.left()
        queue = next
    }

    override fun playPassing(api: Api, song: Album, url: String, queue: MusicQueue?, at: Start) {
        this.api = api
        follow(queue)
        dropReady()
        val track = song.tracks.firstOrNull() ?: return
        state.value = NowPlaying(song, false, 0, playing = false, waiting = true, failed = false)
        bind()
        watchIdle()
        opening?.cancel()
        opening = scope.launch {
            // The song before it, if it was the library's, ends its session; this one has none.
            close()
            val meta = MediaMetadata.Builder().setTitle(track.title).setArtist(track.artist).setAlbumTitle(track.album_title ?: song.title).build()
            setLevel(dev.protoflix.core.api.gainFactor(track.replaygain?.db(inAlbum = false)))
            exo.setMediaItem(MediaItem.Builder().setUri(Uri.parse(url)).setMimeType(MimeTypes.AUDIO_OGG).setMediaMetadata(meta).build(), at.ms)
            exo.prepare()
            exo.playWhenReady = !at.paused
        }
    }

    override fun play(api: Api, album: Album, index: Int, fromPlaylist: Boolean, queue: MusicQueue?, at: Start) {
        origin = album.id
        start(api, album, index, fromPlaylist, queue, at)
    }

    private fun start(api: Api, album: Album, index: Int, fromPlaylist: Boolean, queue: MusicQueue?, at: Start = Start()) {
        this.api = api
        follow(queue)
        val n = state.value
        if (n != null && n.album.id == album.id && n.album.tracks.map { it.id } == album.tracks.map { it.id }) {
            if (n.index != index || n.failed) open(index, at)
            else if (!exo.isPlaying) resume()
            return
        }
        state.value = NowPlaying(album, fromPlaylist, index, playing = false, waiting = true, failed = false)
        bind()
        open(index, at)
        watchIdle()
    }

    /** From this track ([at] its place, or its start); tracks the server lost are passed over. */
    private fun open(from: Int, at: Start = Start()) {
        val n = state.value ?: return
        val api = api ?: return
        dropReady()
        val target = (from until n.album.tracks.size).firstOrNull { n.album.tracks[it].available } ?: return
        val track = n.album.tracks[target]
        state.value = n.copy(index = target, failed = false, waiting = true)
        opening?.cancel()
        opening = scope.launch {
            close()
            try {
                // Once asked, the answer is awaited even by a change of mind: a session the server made is used or closed.
                val asked = closer.async { api.startSession(SessionRequest(item_id = track.id, capabilities = caps())) }
                val s = try {
                    asked.await()
                } catch (e: CancellationException) {
                    closer.launch { runCatching { api.endSession(asked.await().id) } }
                    throw e
                }
                if (state.value?.track?.id != track.id) {
                    closer.launch { runCatching { api.endSession(s.id) } }
                    return@launch
                }
                playback = s
                seq = 0
                // Every song as loud as the others, never louder than chosen (ReplayGain, lot 4); within an album, its gain.
                setLevel(dev.protoflix.core.api.gainFactor(track.replaygain?.db(inAlbum = true)))
                exo.setMediaItem(itemFor(api, s, track, n.album), at.ms)
                exo.prepare()
                exo.playWhenReady = !at.paused
            } catch (e: CancellationException) {
                throw e
            } catch (_: Exception) {
                update { it.copy(failed = true, waiting = false) }
            }
        }
    }

    private fun itemFor(api: Api, s: PlaybackSession, track: MusicTrack, album: Album): MediaItem {
        val meta = MediaMetadata.Builder()
            .setTitle(track.title)
            .setArtist(track.artist)
            .setAlbumTitle(track.album_title ?: album.title)
            .setTrackNumber(track.number.takeIf { it > 0 })
            .setArtworkUri(cover(album))
            .build()
        val item = MediaItem.Builder().setUri(Uri.parse(api.absolute(s.delivery.url))).setMediaMetadata(meta)
        if (s.delivery.protocol.startsWith("hls")) item.setMimeType(MimeTypes.APPLICATION_M3U8)
        return item.build()
    }

    /**
     * The next song, its session opened now and put after this one in the player's list: the queue's next song of the
     * library, or the album's next track. Nothing for a song only passing, nor at the end of an album.
     */
    private fun getReady() {
        val api = api ?: return
        val n = state.value ?: return
        val current = n.track?.id ?: return
        if (readyFor == current || exo.mediaItemCount != 1 || _sleep.value == Sleep.EndOfSong) return
        readyFor = current
        val q = queue
        val album: Album
        val index: Int
        if (q != null) {
            album = q.upcoming() ?: return
            index = 0
        } else {
            index = (n.index + 1 until n.album.tracks.size).firstOrNull { n.album.tracks[it].available } ?: return
            album = n.album
        }
        val track = album.tracks[index]
        readying = scope.launch {
            val asked = closer.async { api.startSession(SessionRequest(item_id = track.id, capabilities = caps())) }
            val s = try {
                asked.await()
            } catch (e: CancellationException) {
                // Dropped meanwhile: a session the server made anyway is closed once it comes.
                closer.launch { runCatching { api.endSession(asked.await().id) } }
                throw e
            } catch (_: Exception) {
                return@launch
            }
            if (state.value?.track?.id != current || exo.mediaItemCount != 1 || ready != null) {
                closer.launch { runCatching { api.endSession(s.id) } }
                return@launch
            }
            ready = Ready(album, index, s, q != null)
            exo.addMediaItem(itemFor(api, s, track, album))
        }
    }

    /** What was made ready no longer follows (a jump, another album, a stop): taken out, its session closed. */
    private fun dropReady() {
        readying?.cancel()
        readying = null
        readyFor = null
        val r = ready ?: return
        ready = null
        val at = exo.currentMediaItemIndex
        if (exo.mediaItemCount > at + 1) exo.removeMediaItems(at + 1, exo.mediaItemCount)
        api?.let { a -> closer.launch { runCatching { a.endSession(r.session.id) } } }
    }

    /** The player went on by itself to the song made ready: the one before ends its session, told as played whole. */
    private fun movedOn() {
        val r = ready ?: return
        ready = null
        readyFor = null
        val before = playback
        val played = state.value?.track?.duration_ms ?: 0
        playback = r.session
        seq = 0
        if (exo.currentMediaItemIndex > 0) exo.removeMediaItems(0, exo.currentMediaItemIndex)
        val track = r.album.tracks[r.index]
        setLevel(dev.protoflix.core.api.gainFactor(track.replaygain?.db(inAlbum = true)))
        val n = state.value
        state.value = NowPlaying(r.album, if (r.viaQueue) false else n?.fromPlaylist ?: false, r.index, playing = exo.isPlaying, waiting = false, failed = false)
        val a = api
        if (before != null && a != null) {
            val last = ProgressReport(played, "paused", seq + 1, Instant.now().toString())
            closer.launch {
                runCatching { a.reportProgress(before.id, last) }
                runCatching { a.endSession(before.id) }
            }
        }
        if (r.viaQueue) queue?.movedOn(r.album, played)
    }

    override fun toggle() {
        if (exo.isPlaying) exo.pause() else resume()
    }

    /** Ended at the last track, the player only starts again from the start of it. */
    private fun resume() {
        if (exo.playbackState == Player.STATE_ENDED) exo.seekTo(0)
        exo.play()
    }

    override fun next() {
        // A queue's next song, or the end of it: never the rest of the album the song landed in.
        queue?.let { q ->
            if (q.hasNext()) q.next() else halt()
            return
        }
        afterTrack()
    }

    /** The track came to its end: the queue's next song, told as played whole; or the album's next track. */
    private fun ended() {
        if (sleepsNow()) return
        queue?.let { q ->
            if (q.hasNext()) q.ended() else halt()
            return
        }
        afterTrack()
    }

    private fun afterTrack() {
        val n = state.value ?: return
        val after = (n.index + 1 until n.album.tracks.size).firstOrNull { n.album.tracks[it].available }
        if (after != null) open(after) else followOn(n)
    }

    /**
     * An album over, the music goes on with the library's next album, in the music tab's order (newest first), round
     * to the first: most albums of a library filled from YouTube hold one song (ADR 0051), and one played in the car
     * stopped there. A playlist ends where it ends, a song only passing too, and the album first chosen once come back to.
     */
    private fun followOn(n: NowPlaying) {
        val api = api
        if (api == null || n.fromPlaylist || n.album.id.startsWith(YT_SONG)) return halt()
        val from = n.album.id
        opening?.cancel()
        update { it.copy(waiting = true) }
        opening = scope.launch {
            val next = runCatching { albumAfter(api, from) }.getOrNull()
            if (state.value?.album?.id != from) return@launch
            if (next == null) halt() else start(api, next, 0, false, null)
        }
    }

    /** The first album after [from] with a track to hear, or null: none, or back to the one first chosen. */
    private suspend fun albumAfter(api: Api, from: String): Album? {
        val all = api.allAlbums()
        if (all.isEmpty()) return null
        val at = all.indexOfFirst { it.id == from }
        for (k in 1..all.size) {
            val id = all[(at + k).mod(all.size)].id
            if (id == origin || id == from) return null
            val a = runCatching { api.album(id) }.getOrNull() ?: continue
            if (a.tracks.any { it.available }) return a
        }
        return null
    }

    /** Nothing follows: the player waits in pause at the end. */
    override fun halt() {
        update { it.copy(waiting = false) }
        exo.pause()
        report("paused")
    }

    override fun previous() {
        // Within the first 3 seconds, the queue's song before; after them, this one from its start.
        if (exo.currentPosition <= 3000 && queue?.previous() == true) return
        val n = state.value ?: return
        if (exo.currentPosition > 3000 || n.index == 0) exo.seekTo(0) else open(n.index - 1)
    }

    override fun seekTo(ms: Long) {
        val end = durationMs().takeIf { it > 0 } ?: Long.MAX_VALUE
        exo.seekTo(ms.coerceIn(0, end))
    }

    override fun stop() {
        setSleep(null)
        dropReady()
        follow(null)
        idle?.cancel()
        opening?.cancel()
        val s = playback
        playback = null
        exo.stop()
        exo.clearMediaItems()
        state.value = null
        s?.let { p -> api?.let { a -> closer.launch { runCatching { a.endSession(p.id) } } } }
        binding?.let { MediaController.releaseFuture(it) }
        binding = null
    }

    /** Starts the service: Android keeps the app alive while the session plays, and shows its controls. */
    private fun bind() {
        if (binding == null) {
            val future = MediaController.Builder(context, SessionToken(context, ComponentName(context, MusicService::class.java))).buildAsync()
            binding = future
            future.addListener({ if (runCatching { future.get() }.isFailure && binding === future) binding = null }, { main.post(it) })
        }
    }

    private fun report(state: String) {
        val s = playback ?: return
        val a = api ?: return
        seq++
        val r = ProgressReport(exo.currentPosition.coerceAtLeast(0), state, seq, Instant.now().toString())
        closer.launch { runCatching { a.reportProgress(s.id, r) } }
    }

    /** Ends the track's session on the server, from [closer]: a next track asked meanwhile does not cancel it. */
    private fun close() {
        val s = playback ?: return
        val a = api ?: return
        playback = null
        val at = exo.currentPosition.coerceAtLeast(0)
        exo.stop()
        val last = ProgressReport(at, "paused", seq + 1, Instant.now().toString())
        closer.launch {
            runCatching { a.reportProgress(s.id, last) }
            runCatching { a.endSession(s.id) }
        }
    }

    private fun watchIdle() {
        idle?.cancel()
        idle = scope.launch {
            var paused = 0
            while (true) {
                delay(30_000)
                val n = state.value ?: break
                paused = if (n.playing || n.waiting) 0 else paused + 30
                if (paused >= 15 * 60) { stop(); break }
            }
        }
    }

    internal companion object {
        /** How long before the end of a song the next one is made ready. */
        const val READY_BEFORE_MS = 30_000L
        /** How long the music fades out when the sleep timer ends. */
        const val SLEEP_FADE_MS = 8_000L

        /** The one player of the app, for the service Android starts. */
        var instance: AndroidMusic? = null
    }
}

/**
 * Android's side of the music: it lends the session to the system, which keeps the app alive and shows the controls,
 * and to the apps that browse the phone's music (MusicLibrary). One that connects before the app was opened starts
 * the player.
 */
class MusicService : MediaLibraryService() {
    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaLibrarySession? {
        val music = AndroidMusic.instance ?: ((application as? MobileApp)?.platform?.music as? AndroidMusic)
        return music?.sessionFor(this)
    }

    override fun onDestroy() {
        AndroidMusic.instance?.released()
        super.onDestroy()
    }

    override fun onTaskRemoved(rootIntent: android.content.Intent?) {
        // The app swiped away while nothing plays: nothing to keep.
        val s = AndroidMusic.instance?.session
        if (s == null || !s.player.playWhenReady) stopSelf()
    }
}
