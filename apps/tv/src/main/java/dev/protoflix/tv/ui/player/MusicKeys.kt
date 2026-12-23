package dev.protoflix.tv.ui.player

import android.content.Context
import android.media.MediaMetadata
import android.media.session.MediaSession
import android.media.session.PlaybackState
import android.view.KeyEvent

/**
 * The remote's media keys, for the music that plays, wherever the viewer is. Android hands them to the app through a
 * media session: on the TV's own home, in another app, and on the pages of this one that do nothing with them. Before,
 * only the music's own screen heard them, and the music could be stopped from nowhere else (2026-12-22).
 *
 * The session wakes with the first song that plays, never for a song that only waits since the app opened: the Play
 * key must not start a music nobody was listening to.
 */
internal object MusicKeys {
    private var session: MediaSession? = null

    /** What [code] asks of the music. */
    enum class Ask { Toggle, Play, Pause, Next, Previous, Forward, Back, Stop }

    fun ask(code: Int): Ask? = when (code) {
        KeyEvent.KEYCODE_MEDIA_PLAY_PAUSE, KeyEvent.KEYCODE_HEADSETHOOK -> Ask.Toggle
        KeyEvent.KEYCODE_MEDIA_PLAY -> Ask.Play
        KeyEvent.KEYCODE_MEDIA_PAUSE -> Ask.Pause
        KeyEvent.KEYCODE_MEDIA_NEXT -> Ask.Next
        KeyEvent.KEYCODE_MEDIA_PREVIOUS -> Ask.Previous
        KeyEvent.KEYCODE_MEDIA_FAST_FORWARD -> Ask.Forward
        KeyEvent.KEYCODE_MEDIA_REWIND -> Ask.Back
        KeyEvent.KEYCODE_MEDIA_STOP -> Ask.Stop
        else -> null
    }

    /**
     * A key pressed over a screen saver: whether the music takes it, the screen saver then staying. Main thread.
     * Both the press and its release are taken; only the press acts, once however long it is held.
     */
    fun overSaver(event: KeyEvent): Boolean {
        if (session?.isActive != true) return false
        val ask = ask(event.keyCode) ?: return false
        if (event.action == KeyEvent.ACTION_DOWN && event.repeatCount == 0) run(ask)
        return true
    }

    /**
     * The Pause key, or the one key for play and pause, on any page while a song plays: it stops the song. The home
     * would else open its film with it, and the guide its channel.
     */
    fun pauses(event: KeyEvent): Boolean {
        if (event.action != KeyEvent.ACTION_DOWN || event.repeatCount != 0 || MusicPlayback.controller?.playing != true) return false
        val ask = ask(event.keyCode)
        if (ask != Ask.Pause && ask != Ask.Toggle) return false
        run(Ask.Pause)
        return true
    }

    private fun run(ask: Ask) {
        val c = MusicPlayback.controller ?: return
        when (ask) {
            Ask.Toggle -> c.toggle()
            Ask.Play -> c.player.play()
            Ask.Pause -> c.player.pause()
            Ask.Next -> c.next()
            Ask.Previous -> c.previous()
            Ask.Forward -> c.seekBy(SEEK_MS)
            Ask.Back -> c.seekBy(-SEEK_MS)
            Ask.Stop -> MusicPlayback.stop()
        }
    }

    /** The song or its state changed. */
    fun update(context: Context) {
        val c = MusicPlayback.controller ?: return release()
        if (session == null && !c.playing) return
        val s = session ?: open(context)
        val song = c.current
        s.setMetadata(
            MediaMetadata.Builder()
                .putString(MediaMetadata.METADATA_KEY_TITLE, song?.title)
                .putString(MediaMetadata.METADATA_KEY_ARTIST, song?.artist)
                .putString(MediaMetadata.METADATA_KEY_ALBUM, song?.album_title)
                .putLong(MediaMetadata.METADATA_KEY_DURATION, c.duration)
                .build(),
        )
        s.setPlaybackState(
            PlaybackState.Builder()
                .setActions(ACTIONS)
                .setState(if (c.playing) PlaybackState.STATE_PLAYING else PlaybackState.STATE_PAUSED, c.player.currentPosition, if (c.playing) 1f else 0f)
                .build(),
        )
    }

    private fun open(context: Context): MediaSession = MediaSession(context, "ProtoFlix").also {
        it.setCallback(object : MediaSession.Callback() {
            override fun onPlay() = run(Ask.Play)
            override fun onPause() = run(Ask.Pause)
            override fun onSkipToNext() = run(Ask.Next)
            override fun onSkipToPrevious() = run(Ask.Previous)
            override fun onFastForward() = run(Ask.Forward)
            override fun onRewind() = run(Ask.Back)
            override fun onStop() = run(Ask.Stop)
            override fun onSeekTo(pos: Long) { MusicPlayback.controller?.player?.seekTo(pos) }
        })
        it.isActive = true
        session = it
    }

    fun release() {
        session?.release()
        session = null
    }

    private const val SEEK_MS = 15_000L
    private const val ACTIONS = PlaybackState.ACTION_PLAY or PlaybackState.ACTION_PAUSE or PlaybackState.ACTION_PLAY_PAUSE or
        PlaybackState.ACTION_SKIP_TO_NEXT or PlaybackState.ACTION_SKIP_TO_PREVIOUS or PlaybackState.ACTION_FAST_FORWARD or
        PlaybackState.ACTION_REWIND or PlaybackState.ACTION_STOP or PlaybackState.ACTION_SEEK_TO
}
