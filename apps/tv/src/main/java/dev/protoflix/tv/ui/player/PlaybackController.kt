package dev.protoflix.tv.ui.player

import android.content.Context
import androidx.annotation.OptIn
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.media3.common.C
import androidx.media3.common.MimeTypes
import androidx.media3.common.Player
import androidx.media3.common.TrackSelectionOverride
import androidx.media3.common.Tracks
import androidx.media3.common.text.CueGroup
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.SeekParameters
import dev.protoflix.core.api.Api
import dev.protoflix.core.api.Detail
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.Marker
import dev.protoflix.core.api.PlaybackSession
import dev.protoflix.core.api.SubtitleResult
import dev.protoflix.core.api.SubtitleSearch
import dev.protoflix.core.api.Track
import dev.protoflix.core.api.Version
import dev.protoflix.core.playback.Cue
import dev.protoflix.core.playback.DeviceCaps
import dev.protoflix.core.playback.Lowered
import dev.protoflix.core.playback.Media3Options
import dev.protoflix.core.playback.Media3Player
import dev.protoflix.core.playback.MemoryBudget
import dev.protoflix.core.playback.Playback
import dev.protoflix.core.playback.sameLanguage
import dev.protoflix.tv.data.SharedHttp
import dev.protoflix.tv.data.Store
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.launch

/**
 * One playback on the TV, as the screen reads it: the shared [Playback] (core) under it, which keeps the session with
 * the server and follows what it decides, on the shared [Media3Player] set up as a TV (tunneling, keyframe start, the
 * sound's delay and its retries here, no video decoder of the app's). This class only turns its state into Compose
 * state, and adds what is the TV's alone: the sitting's choices, the delay setting, picture subtitles read from the file.
 */
@OptIn(UnstableApi::class)
class PlaybackController(
    context: Context,
    api: Api,
    private val store: Store,
    private val scope: CoroutineScope,
) {
    sealed interface Phase {
        data object Loading : Phase
        data object Playing : Phase
        data class Failed(val error: Throwable) : Phase
        data object Ended : Phase
    }

    private val caps = DeviceCaps.detect(context)

    /** This set shows Dolby Vision itself; otherwise it shows the file's HDR10 base. */
    val showsDolbyVision get() = "dolby_vision" in caps.hdrDisplay

    /** The picture's wait for the sound (Store.audioDelayMs), read by the audio sink on the playback thread. */
    @Volatile private var audioDelayUs = store.audioDelayMs * 1000L

    private val media = Media3Player(
        context, SharedHttp,
        // The buffer is counted in bytes as well as seconds, the bytes from the heap Android gives the app.
        bufferBytes = MemoryBudget.playerBufferBytes(context),
        options = Media3Options(
            tunneling = true,
            videoExtensions = false,
            keyframeStart = true,
            audioDelayUs = { audioDelayUs },
            localAudioRetry = true,
            seekIncrementMs = 10_000,
        ),
    )

    /** The platform player itself: the screen draws it, and reads its formats. */
    val player: ExoPlayer = media.exo

    private val playback = Playback(
        api, media, { without -> tvCapabilities(caps, without) }, scope,
        options = Playback.Options(
            retryInRemux = true,
            watchNoPicture = true,
            watchStallAtEnd = true,
            // The chain starts each episode from its beginning; no first seconds in memory, the TV is short of RAM.
            nextFromStart = true,
            prefetchNext = false,
            skipIntro = { store.skipIntro },
            preferences = Sitting::over,
        ),
    )

    var phase by mutableStateOf<Phase>(Phase.Loading)
        private set
    var session by mutableStateOf<PlaybackSession?>(null)
        private set
    var detail by mutableStateOf<Detail?>(null)
        private set
    var version by mutableStateOf<Version?>(null)
        private set
    var audioTrack by mutableStateOf<Track?>(null)
        private set
    var subtitleTrack by mutableStateOf<Track?>(null)
        private set
    var quality by mutableStateOf(store.quality)
        private set
    var audioDelayMs by mutableStateOf(store.audioDelayMs)
        private set
    /** Where a film picked up again began, for the few seconds the player offers to start over; null otherwise. */
    var resumedFrom by mutableStateOf<Long?>(null)
        private set
    var cues by mutableStateOf<List<Cue>>(emptyList())
        private set
    /** Picture subtitles (PGS, DVB, DVD) the player reads from the file itself, when the server left them in it. */
    var pictureCues by mutableStateOf<List<androidx.media3.common.text.Cue>>(emptyList())
        private set
    var isPlaying by mutableStateOf(false)
        private set
    var buffering by mutableStateOf(true)
        private set
    /** The session the server said the player waits for: its processor does not keep up with the conversion. */
    var serverBehind by mutableStateOf<String?>(null)
        private set
    /** « Jamais de pause » lowered this session's picture, to this height: said once per height. */
    var lowered by mutableStateOf<Lowered?>(null)
        private set
    /** The film's first picture has been on the surface: the opening is over, whatever a later stall does. */
    var pictured by mutableStateOf(false)
        private set
    /** Whether this media has played once: the opening curtain waits for it, not for the first picture alone. */
    var started by mutableStateOf(false)
        private set
    /** The film's position, twice a second: read only by the small parts of the screen that show it. */
    var position by mutableLongStateOf(0L)
        private set
    var marker by mutableStateOf<Marker?>(null)
        private set
    var nextEpisode by mutableStateOf<Item?>(null)
        private set
    var episodes by mutableStateOf<List<Item>>(emptyList())
        private set
    /** An episode's series and season: the logo and the numbers belong to them, not to the episode. */
    var series by mutableStateOf<Detail?>(null)
        private set
    var season by mutableStateOf<Item?>(null)
        private set
    val logo get() = series?.logo ?: detail?.logo

    /**
     * The server does not keep up with this session: it said so before the start (its forecast) or during it (the
     * player waited for the conversion). A wait then gets its reason on screen.
     */
    val serverSlow: Boolean
        get() = session.let { s -> s != null && (serverBehind == s.id || s.reasons.any { it.code == "server_too_slow" }) }

    val duration: Long get() = playback.duration

    init {
        mirror(playback.phase) {
            phase = when (it) {
                Playback.Phase.Loading -> Phase.Loading
                Playback.Phase.Playing -> Phase.Playing
                Playback.Phase.Ended -> Phase.Ended
                is Playback.Phase.Failed -> Phase.Failed(it.error)
            }
        }
        mirror(playback.session) { session = it }
        mirror(playback.detail) { detail = it }
        mirror(playback.version) { version = it }
        mirror(playback.audioTrack) { audioTrack = it }
        mirror(playback.subtitleTrack) { subtitleTrack = it }
        mirror(playback.quality) { quality = it }
        mirror(playback.resumedFrom) { resumedFrom = it }
        mirror(playback.cues) { cues = it }
        mirror(playback.isPlaying) {
            isPlaying = it
            if (it) started = true
        }
        mirror(playback.buffering) { buffering = it }
        mirror(playback.serverBehind) { serverBehind = it }
        mirror(playback.lowered) { lowered = it }
        mirror(playback.pictured) { pictured = it }
        mirror(playback.position) { position = it }
        mirror(playback.marker) { marker = it }
        mirror(playback.nextEpisode) { nextEpisode = it }
        mirror(playback.episodes) { episodes = it }
        mirror(playback.series) { series = it }
        mirror(playback.season) { season = it }
        player.addListener(object : Player.Listener {
            override fun onTracksChanged(tracks: Tracks) = selectSubtitleInFile(tracks)

            override fun onCues(cueGroup: CueGroup) {
                pictureCues = cueGroup.cues.filter { it.bitmap != null }
            }
        })
    }

    private fun <T> mirror(flow: StateFlow<T>, set: (T) -> Unit) {
        scope.launch { flow.collect { set(it) } }
    }

    /**
     * A picture subtitle the server left in the file sent as it is: the player decodes it and this app draws it.
     * Any other case keeps the player's own subtitles off, as the app reads and draws text ones itself.
     */
    private fun selectSubtitleInFile(tracks: Tracks) {
        val params = player.trackSelectionParameters
        val s = playback.session.value
        val inFile = s?.mode == "direct_play" && s.selected?.subtitle_delivery == "in_stream"
        val wanted = playback.subtitleTrack.value
        if (!inFile || wanted == null) {
            if (C.TRACK_TYPE_TEXT !in params.disabledTrackTypes) {
                player.trackSelectionParameters = params.buildUpon().clearOverridesOfType(C.TRACK_TYPE_TEXT).setTrackTypeDisabled(C.TRACK_TYPE_TEXT, true).build()
            }
            pictureCues = emptyList()
            return
        }
        // The file's own subtitle tracks, in its order: the player lists them the same way.
        val listed = playback.version.value?.subtitles.orEmpty().filter { !it.external && !it.saved }
        val groups = tracks.groups.filter { it.type == C.TRACK_TYPE_TEXT }
        val group = groups.takeIf { it.size == listed.size }?.getOrNull(listed.indexOfFirst { it.id == wanted.id })
            ?: groups.firstOrNull { g -> g.getTrackFormat(0).let { isPicture(it.sampleMimeType) || isPicture(it.codecs) } && sameLanguage(g.getTrackFormat(0).language, wanted.language) }
            ?: return
        if (group.isSelected && C.TRACK_TYPE_TEXT !in params.disabledTrackTypes) return
        player.trackSelectionParameters = params.buildUpon()
            .setTrackTypeDisabled(C.TRACK_TYPE_TEXT, false)
            .setOverrideForType(TrackSelectionOverride(group.mediaTrackGroup, 0))
            .build()
    }

    private fun isPicture(mime: String?): Boolean = mime == MimeTypes.APPLICATION_PGS || mime == MimeTypes.APPLICATION_DVBSUBS || mime == MimeTypes.APPLICATION_VOBSUB

    /** Steps of 25 ms, from the sound ahead by 300 ms to the sound late by 500 ms. */
    fun setAudioDelay(ms: Int) {
        val v = ms.coerceIn(-300, 500)
        audioDelayMs = v
        audioDelayUs = v * 1000L
        store.audioDelayMs = v
    }

    /** Where the film is going: a jump the server is still preparing counts already (synced playback, ADR 0064). */
    fun aimedPosition(): Long = playback.aimedPosition()

    fun filmPosition(): Long = playback.filmPosition()

    /** The player's own clock, the one subtitle cues are written on. */
    fun playerClock(): Long = playback.playerClock()

    /** A quality chosen in the player holds for the episodes chained after it, as on the web. */
    fun start(itemId: String, parentId: String?, fromStart: Boolean, atMs: Long? = null) =
        playback.start(itemId, parentId, fromStart, atMs, quality = Sitting.quality ?: store.quality)

    /** Opens the next episode's session now, beside the one playing: the server converts it during the countdown. */
    fun prepareNext() = playback.prepareNext()

    /** The countdown refused, or the player left elsewhere: what was prepared is closed. */
    fun dropNext() = playback.dropNext()

    /** From the top, after the end: the same session, the file or its finished conversion. */
    fun replay() = playback.replay()

    /** The season an episode of this series belongs to, once the episodes are known. */
    fun seasonOf(itemId: String): Item? = playback.seasonOf(itemId)

    fun togglePause() = playback.togglePause()

    /** A jump counted from where the film is going, not where it still is. */
    fun seekBy(deltaMs: Long) = playback.seekBy(deltaMs)

    /** From the very beginning, as from the title page's button. */
    fun startOver() = playback.startOver()

    fun dismissResume() = playback.dismissResume()

    /** A jump to the very frame, not the nearest keyframe: synced playback's catch-ups (ADR 0064). */
    fun seekExactly(targetMs: Long) {
        val before = player.seekParameters
        player.setSeekParameters(SeekParameters.EXACT)
        seekTo(targetMs)
        player.setSeekParameters(before)
    }

    fun seekTo(targetMs: Long) = playback.seekTo(targetMs)

    fun chooseAudio(track: Track) {
        if (track.id == playback.audioTrack.value?.id) return
        Sitting.choseAudio(track.language)
        playback.chooseAudio(track)
    }

    fun chooseSubtitle(track: Track?) {
        Sitting.choseSubtitle(track?.language)
        playback.chooseSubtitle(track)
    }

    /** The languages to look for online: the account's subtitle languages, else the interface's. */
    fun subtitleLanguages(fallback: String): List<String> = playback.subtitleLanguages(fallback)

    suspend fun searchSubtitles(languages: List<String>): SubtitleSearch = playback.searchSubtitles(languages)

    /** Fetched and kept by the server, then shown at once: a new session lists its file. */
    suspend fun addSubtitle(r: SubtitleResult) = playback.addSubtitle(r)

    fun chooseQuality(value: String) {
        if (value == playback.quality.value) return
        Sitting.quality = value
        playback.chooseQuality(value)
    }

    /** Leaving the app: the conversion's slot must not wait five minutes to come free. */
    fun suspendPlayback() = playback.suspendPlayback()

    fun resumePlayback() = playback.resumePlayback()

    fun release() = playback.release()
}
