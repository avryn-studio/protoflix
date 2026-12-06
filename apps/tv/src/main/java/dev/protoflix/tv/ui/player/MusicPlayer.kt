package dev.protoflix.tv.ui.player

import android.content.Context
import android.net.Uri
import androidx.annotation.OptIn
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.media3.common.C
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.PlaybackException
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.MusicTrack
import dev.protoflix.core.api.PlaybackSession
import dev.protoflix.core.api.ProgressReport
import dev.protoflix.core.api.SessionRequest
import dev.protoflix.core.api.ytPassingAudio
import dev.protoflix.core.playback.DeviceCaps
import dev.protoflix.tv.data.SharedHttp
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.Instant

/**
 * An album played track after track. Each track is a playback session like a film's, sent as it is whenever the TV
 * reads it; the session is told how far it got every ten seconds and closed as soon as the track changes.
 */
@OptIn(UnstableApi::class)
/**
 * The media addresses carry their own token; a passing song of YouTube Music (ADR 0051) asks for the account's, sent
 * to that address of the server alone.
 */
private fun passingHttp(context: Context): okhttp3.OkHttpClient {
    val session = (context.applicationContext as dev.protoflix.tv.ProtoFlixApp).session
    return SharedHttp.newBuilder().addInterceptor { chain ->
        val r = chain.request()
        val base = session.server?.toHttpUrlOrNull()
        val ours = base != null && base.host == r.url.host && base.port == r.url.port && r.url.encodedPath.startsWith("/api/v1/music/youtube/passing/")
        // Not before the server proved its key (audit V1, 6.6).
        val token = if (ours) session.server?.let { session.bearer(it) } else null
        chain.proceed(if (ours && token != null) r.newBuilder().header("Authorization", "Bearer $token").build() else r)
    }.build()
}

class MusicController(context: Context, private val api: Api, parent: CoroutineScope, initial: List<MusicTrack>) {
    /** The album's tracks; with the server's queue (ADR 0057), the one song it plays now. */
    var tracks by mutableStateOf(initial)
        private set

    private val job = SupervisorJob(parent.coroutineContext[Job])
    private val scope = CoroutineScope(parent.coroutineContext + job)

    private val caps = DeviceCaps.detect(context)
    // With Android's audio focus: a film here, YouTube or a cast to the TV takes it, and the music pauses (it played on
    // under them, 2026-11-17).
    val player: ExoPlayer = ExoPlayer.Builder(context)
        .setMediaSourceFactory(DefaultMediaSourceFactory(OkHttpDataSource.Factory(passingHttp(context))))
        .setAudioAttributes(
            androidx.media3.common.AudioAttributes.Builder().setUsage(androidx.media3.common.C.USAGE_MEDIA)
                .setContentType(androidx.media3.common.C.AUDIO_CONTENT_TYPE_MUSIC).build(),
            true,
        )
        .setHandleAudioBecomingNoisy(true)
        .build()

    var index by mutableIntStateOf(0)
        private set
    var playing by mutableStateOf(false)
        private set
    var waiting by mutableStateOf(true)
        private set
    var failed by mutableStateOf(false)
        private set
    var position by mutableLongStateOf(0L)
        private set

    val current: MusicTrack? get() = tracks.getOrNull(index)
    val duration: Long get() = player.duration.takeIf { it != C.TIME_UNSET && it > 0 } ?: current?.duration_ms ?: 0

    private var session: PlaybackSession? = null
    private var seq = 0L
    private var opening: Job? = null
    private var released = false
    /** Outlives the screen: a session is closed even as the screen goes. */
    private val closer = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    init {
        player.addListener(object : Player.Listener {
            override fun onIsPlayingChanged(isPlaying: Boolean) {
                playing = isPlaying
                report(if (isPlaying) "playing" else "paused")
                if (!isPlaying) MusicPlayback.serverPosition(player.currentPosition)
                MusicPlayback.changed()
            }

            override fun onMediaItemTransition(mediaItem: androidx.media3.common.MediaItem?, reason: Int) {
                MusicPlayback.changed()
            }

            override fun onPlaybackStateChanged(state: Int) {
                waiting = state == Player.STATE_BUFFERING
                if (state == Player.STATE_ENDED) next("ended")
            }

            override fun onPlayerError(error: PlaybackException) {
                // One track the TV cannot read does not stop the album, nor the queue of YouTube songs.
                if (MusicPlayback.server != null) MusicPlayback.serverStep("skipped")
                else if (MusicPlayback.queue != null) { if (!MusicPlayback.step(1)) failed = true }
                else if (index < tracks.lastIndex) next() else failed = true
            }
        })
        scope.launch {
            var beat = 0
            while (true) {
                delay(500)
                position = player.currentPosition.coerceAtLeast(0)
                if (++beat % 20 == 0 && player.isPlaying) {
                    report("playing")
                    MusicPlayback.serverPosition(position)
                }
            }
        }
    }

    /** One song of the server's queue, in place of what played. */
    fun playSong(track: MusicTrack) {
        tracks = listOf(track)
        play(0)
    }

    /** Repeat one song: the player takes it again by itself, the queue does not move. */
    fun repeatOne(on: Boolean) {
        player.repeatMode = if (on) Player.REPEAT_MODE_ONE else Player.REPEAT_MODE_OFF
    }

    /** From this track of the album; tracks the server lost are passed over. */
    fun play(from: Int) {
        val target = (from until tracks.size).firstOrNull { tracks[it].available } ?: return
        index = target
        failed = false
        opening?.cancel()
        opening = scope.launch {
            close()
            waiting = true
            // A song that only passes (ADR 0051) is read as it is, without a session nor a place in the history.
            val passing = tracks[target].id.removePrefix(MusicPlayback.PASSING).takeIf { tracks[target].id.startsWith(MusicPlayback.PASSING) }
            if (passing != null) {
                player.setMediaItem(MediaItem.Builder().setUri(Uri.parse(api.ytPassingAudio(passing))).setMimeType(MimeTypes.AUDIO_OGG).build())
                player.prepare()
                player.playWhenReady = true
                return@launch
            }
            try {
                // Once asked, the answer is awaited even by a change of mind: a session the server made is used or closed.
                val s = withContext(NonCancellable) { api.startSession(SessionRequest(item_id = tracks[target].id, capabilities = caps.declare(TV_PROFILE))) }
                if (!currentCoroutineContext().isActive || released) {
                    closer.launch { runCatching { api.endSession(s.id) } }
                    return@launch
                }
                session = s
                seq = 0
                val item = MediaItem.Builder().setUri(Uri.parse(api.absolute(s.delivery.url)))
                if (s.delivery.protocol.startsWith("hls")) item.setMimeType(MimeTypes.APPLICATION_M3U8)
                player.setMediaItem(item.build())
                player.prepare()
                player.playWhenReady = true
            } catch (e: Exception) {
                if (e is kotlinx.coroutines.CancellationException) throw e
                failed = true
                waiting = false
            }
        }
    }

    /** The next track: the server's queue says which, else the chained YouTube songs, else the album. */
    fun next(reason: String = "skipped") {
        if (MusicPlayback.server != null) { MusicPlayback.serverStep(reason); return }
        if (MusicPlayback.queue != null) { if (!MusicPlayback.step(1)) endHere(); return }
        if (index < tracks.lastIndex) play(index + 1) else endHere()
    }

    /** Waits for the queue's next song, fetched before it plays. */
    internal fun hold() {
        opening?.cancel()
        player.pause()
        waiting = true
        failed = false
    }

    /** Nothing comes after: the music stays paused at the end. */
    internal fun endHere() {
        waiting = false
        player.pause()
        report("paused")
    }

    /** Back to the start of the track, or to the one before it within its first seconds, as players do. */
    fun previous() {
        if (player.currentPosition > 3000) player.seekTo(0)
        else if (MusicPlayback.server != null) { if (!MusicPlayback.serverPrevious()) player.seekTo(0) }
        else if (MusicPlayback.queue != null) { if (!MusicPlayback.step(-1)) player.seekTo(0) }
        else if (index == 0) player.seekTo(0) else play(index - 1)
    }

    fun toggle() {
        if (player.isPlaying) player.pause() else player.play()
    }

    fun seekBy(deltaMs: Long) {
        val end = duration.takeIf { it > 0 } ?: Long.MAX_VALUE
        player.seekTo((player.currentPosition + deltaMs).coerceIn(0, end))
    }

    private fun report(state: String) {
        val s = session ?: return
        seq++
        val r = ProgressReport(player.currentPosition.coerceAtLeast(0), state, seq, Instant.now().toString())
        scope.launch { runCatching { api.reportProgress(s.id, r) } }
    }

    private suspend fun close() {
        val s = session ?: return
        session = null
        player.stop()
        runCatching { api.reportProgress(s.id, ProgressReport(player.currentPosition.coerceAtLeast(0), "paused", seq + 1, Instant.now().toString())) }
        runCatching { api.endSession(s.id) }
    }

    /** Leaving the screen: the session is closed at once, not left for the server to expire. */
    fun release() {
        released = true
        val s = session
        session = null
        player.release()
        if (s != null) closer.launch { runCatching { api.endSession(s.id) } }
        job.cancel()
    }
}
