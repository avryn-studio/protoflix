package dev.protoflix.tv.remote

import android.content.Context
import android.content.Intent
import android.media.AudioManager
import android.provider.Settings
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.protoflix.core.api.ApiError
import dev.protoflix.core.remote.DeliveredCommand
import dev.protoflix.core.remote.RemoteEvent
import dev.protoflix.core.remote.RemoteFrom
import dev.protoflix.core.remote.RemoteRequest
import dev.protoflix.core.remote.RemoteState
import dev.protoflix.core.remote.announceRemote
import dev.protoflix.core.remote.answerRemote
import dev.protoflix.core.remote.leaveRemote
import dev.protoflix.core.remote.listenRemote
import android.widget.Toast
import dev.protoflix.tv.MainActivity
import dev.protoflix.tv.R
import dev.protoflix.tv.app
import dev.protoflix.tv.ui.player.MusicPlayback
import dev.protoflix.tv.ui.saver.Saver
import dev.protoflix.tv.ui.saver.SaverDream
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/**
 * What a player on screen lets the phone do (ADR 0044). The film player, the music player: whichever is in front
 * registers itself while it shows.
 */
interface RemotePlayable {
    fun state(): RemoteState
    /** True when done; false when this player cannot (the command then tries the next one, or is dropped). */
    fun handle(command: DeliveredCommand): Boolean
}

/**
 * The TV's side of "the phone as a remote" (ADR 0044), for the whole process: it listens to the server, announces
 * the TV and what it shows, and hands each command to whoever can run it. Started by [RemoteService], which keeps
 * it alive while the TV is on; the screens only read and feed it.
 */
object RemoteHub {
    /** Another account asks to drive this TV: the screen asks "Accept / Refuse". */
    var request by mutableStateOf<RemoteRequest?>(null)

    /** Who drove the TV last, and when: a discreet banner says so for a few seconds. */
    var banner by mutableStateOf<RemoteFrom?>(null)
    var bannerAt by mutableLongStateOf(0L)
    /** What was sent plays with that person's own account: the banner says so. */
    var bannerLent by mutableStateOf(false)

    /** Commands for the screens: only heard while the app is in front. */
    private val _commands = MutableSharedFlow<DeliveredCommand>(extraBufferCapacity = 32)
    val commands = _commands.asSharedFlow()

    /** A command that opened the app from the background, run once its screens are up. */
    @Volatile var pendingLaunch: DeliveredCommand? = null

    /** Screens collecting [commands] (the app in front). */
    @Volatile var front = 0

    /** The player in front, if any. */
    @Volatile var player: RemotePlayable? = null

    /** What the TV shows when no player is in front. */
    @Volatile var screen: RemoteState = RemoteState(screen = "other")

    /** The server's stream has opened: it may send what waits for this app to be ready. */
    @Volatile private var hears = false
    @Volatile private var lastController: String? = null
    @Volatile private var lastError: String? = null
    @Volatile private var lastCommand: String? = null

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var job: Job? = null
    private val nudges = Channel<Unit>(Channel.CONFLATED)

    /** Something the phone shows changed: announced within a moment. */
    fun changed() {
        nudges.trySend(Unit)
    }

    fun enabled(context: Context) = prefs(context).getBoolean("enabled", true)

    fun setEnabled(context: Context, on: Boolean) {
        prefs(context).edit().putBoolean("enabled", on).apply()
        if (on) RemoteService.start(context) else RemoteService.stop(context)
    }

    private fun prefs(context: Context) = context.getSharedPreferences("remote", Context.MODE_PRIVATE)

    /** Android lets the app open itself from the background only with "display over other apps". */
    fun canLaunch(context: Context) = Settings.canDrawOverlays(context)

    /** Starts listening and announcing; again after a sign-in, with the new session. */
    @Synchronized
    fun start(context: Context) {
        val app = context.app
        followScreen(app)
        job?.cancel()
        job = scope.launch {
            val api = app.session.api ?: return@launch
            val server = app.session.server
            val token = app.session.token ?: return@launch
            hears = false
            launch { api.listenRemote { e -> heard(app, e) } }
            var retry = RETRY_MIN_MS
            // Announced every 30 s, every 5 s while something plays, and at once (or nearly) after a change.
            while (true) {
                // The server followed to another address (ServerGuard), or another session, while only the service runs: no
                // screen starts this again, and the old address would be asked for ever.
                if (app.session.server != server || app.session.token != token) {
                    start(app)
                    return@launch
                }
                var announced = false
                // Read on the main thread: the players (ExoPlayer) refuse any other, and the app died after a few
                // seconds of music (2026-11-11, MusicController.duration from Dispatchers.Default).
                val state = withContext(Dispatchers.Main) { current(app) }
                try {
                    api.announceRemote(canLaunch(app), state)
                    announced = true
                    retry = RETRY_MIN_MS
                    // An error is said once: the next announcements no longer carry it.
                    if (state.error != null && lastError == state.error) lastError = null
                } catch (e: ApiError) {
                    if (e.status == 401) return@launch // signed out: started again at the next sign-in
                } catch (_: Exception) {
                }
                // Not heard by the server: soon again, or the phones lose this TV for half a minute.
                val wait = if (!announced) retry.also { retry = (retry * 2).coerceAtMost(30_000L) } else if (state.playing) 5_000L else 30_000L
                withTimeoutOrNull(wait) { nudges.receive() }
                delay(300) // a burst of changes is one announcement
            }
        }
    }

    private var following = false

    /** Told at once when the TV goes to sleep or wakes: its remote on a phone says so. */
    private fun followScreen(app: Context) {
        if (following) return
        following = true
        val told = object : android.content.BroadcastReceiver() {
            override fun onReceive(context: Context, intent: Intent) = changed()
        }
        // The system's own broadcasts: heard without being exported.
        androidx.core.content.ContextCompat.registerReceiver(
            app, told, android.content.IntentFilter(Intent.ACTION_SCREEN_OFF).apply { addAction(Intent.ACTION_SCREEN_ON) },
            androidx.core.content.ContextCompat.RECEIVER_NOT_EXPORTED,
        )
    }

    @Synchronized
    fun stop(context: Context) {
        job?.cancel()
        job = null
        val api = context.app.session.api ?: return
        scope.launch { runCatching { api.leaveRemote() } }
    }

    private fun current(context: Context): RemoteState {
        val base = player?.state() ?: musicState() ?: screen
        val audio = context.getSystemService(AudioManager::class.java)
        val max = audio.getStreamMaxVolume(AudioManager.STREAM_MUSIC).coerceAtLeast(1)
        return base.copy(
            volume = audio.getStreamVolume(AudioManager.STREAM_MUSIC) * 100 / max,
            muted = audio.isStreamMute(AudioManager.STREAM_MUSIC),
            controller = lastController,
            error = lastError,
            last_command = lastCommand,
            passes = true,
            front = front > 0,
            asleep = !context.getSystemService(android.os.PowerManager::class.java).isInteractive,
            keyboard = true,
            typing = if (front > 0) PhoneTyping.state() else null,
            address = homeAddress(context),
            hears = hears,
        )
    }

    /**
     * This TV's address on the home network, when it carries Google's remote service: the server, paired with it once,
     * then drives the other apps too. No app may do it from the TV itself.
     */
    private fun homeAddress(context: Context): String? {
        if (runCatching { context.packageManager.getPackageInfo("com.google.android.tv.remote.service", 0) }.isFailure) return null
        val net = context.getSystemService(android.net.ConnectivityManager::class.java)
        return net.getLinkProperties(net.activeNetwork)?.linkAddresses
            ?.firstOrNull { it.address is java.net.Inet4Address && it.address.isSiteLocalAddress }?.address?.hostAddress
    }

    /** Music playing in the background, its screen closed. */
    private fun musicState(): RemoteState? {
        val c = MusicPlayback.controller ?: return null
        val t = c.current
        val q = MusicPlayback.server
        return RemoteState(screen = "music", item_id = MusicPlayback.album?.id, title = t?.title, subtitle = t?.artist, image = MusicPlayback.album?.cover_url,
            playing = c.playing, position_ms = c.position, duration_ms = c.duration,
            // The server's queue holds one song here: what follows is its own to say.
            can_next = if (q != null) q.next != null else MusicPlayback.queue != null || c.index < c.tracks.size - 1, can_previous = true)
    }

    private suspend fun heard(context: Context, e: RemoteEvent) {
        when (e) {
            // A server that restarted has forgotten this TV: announced at once, not in half a minute.
            is RemoteEvent.Connected -> {
                hears = true
                serverAhead = clockAhead(e.date, System.currentTimeMillis()) ?: serverAhead
                changed()
            }
            is RemoteEvent.Command -> if (seen.first(e.command.id)) run(context, e.command)
            is RemoteEvent.Request -> {
                // Asked while the stream was down, and over since.
                if (older(e.request.expires_at, System.currentTimeMillis() + serverAhead, 0)) return
                // One request at a time: a second one cannot take the place of the one the viewer is about to answer,
                // and change the account just before OK (audit V1, zone 6).
                if (request != null) return
                val r = e.request
                request = r
                // Unanswered, the request ends with the server's wait, shown or not.
                scope.launch {
                    delay(REQUEST_WAIT_MS)
                    if (request?.id == r.id) request = null
                }
                // Another app in front keeps the screen: a short message says it, and ProtoFlix opened shows the
                // question. The app no longer comes to the front by itself for it.
                if (front == 0) withContext(Dispatchers.Main) {
                    val who = r.from.account_name.ifBlank { "?" }
                    runCatching {
                        Toast.makeText(context, context.getString(R.string.remote_request_toast, who), Toast.LENGTH_LONG).show()
                    }
                }
            }
            else -> Unit
        }
    }

    private suspend fun run(context: Context, c: DeliveredCommand) {
        // A command replayed after a reconnection is old news: the viewer has moved on.
        if (older(c.at, System.currentTimeMillis() + serverAhead, MAX_AGE_MS)) return
        // Said back to the phone with the next announcement: « envoyé » becomes « reçu ».
        lastCommand = c.id
        // While another account's request is on screen, a phone's keys would answer it in the owner's place: they
        // wait until it is answered (audit V1, zone 6).
        if ((c.type == "key" || c.type == "text") && request != null) return changed()
        // Android's screen saver shows and the app may not wake the screen: the film would play under it. The phone
        // says to press a key on the TV's remote first.
        if (c.type != "volume" && SaverDream.dreaming && !SaverDream.canWake(context)) {
            lastController = c.from.label
            failed("screen_saver")
            return
        }
        // Driven from the phone, the TV wakes as with a key: Android's screen saver and the app's own leave, unless
        // only the volume changes.
        if (c.type != "volume") withContext(Dispatchers.Main) {
            SaverDream.wake(context)
            Saver.showing = false
            Saver.touched()
        }
        banner = c.from
        bannerLent = c.pass != null
        bannerAt = System.currentTimeMillis()
        lastController = c.from.label
        lastError = null
        when {
            c.type == "volume" -> withContext(Dispatchers.Main) { volume(context, c) }
            front > 0 && _commands.subscriptionCount.value > 0 -> _commands.emit(c)
            c.type == "play" || c.type == "play_channel" || c.type == "play_music" ||
                // Home, or a search, sent to a TV whose ProtoFlix is closed: it opens.
                (c.type == "key" && c.key == "home") || (c.type == "text" && c.submit == true) -> {
                // Opened by the app, it runs the command once its screens are up. Android allows it with "display
                // over other apps", or while one of the app's windows shows (its screen saver): it is always tried,
                // and given up if the app has not taken it after a few seconds.
                pendingLaunch = c
                open(context)
                scope.launch {
                    delay(LAUNCH_WAIT_MS)
                    if (pendingLaunch === c) {
                        pendingLaunch = null
                        failed("cannot_launch")
                    }
                }
            }
            // The app closed but its music plays: the phone can still drive it.
            MusicPlayback.controller != null -> withContext(Dispatchers.Main) { music(c) }
            else -> Unit
        }
        changed()
    }

    /** The film or music player's commands, for music playing without its screen. */
    fun music(c: DeliveredCommand): Boolean {
        val m = MusicPlayback.controller ?: return false
        when (c.type) {
            "pause" -> if (m.playing) m.toggle()
            "resume" -> if (!m.playing) m.toggle()
            "toggle" -> m.toggle()
            "next" -> m.next()
            "previous" -> m.previous()
            "stop" -> MusicPlayback.stop()
            "seek" -> c.delta_ms?.let { m.seekBy(it) } ?: c.position_ms?.let { m.seekBy(it - m.position) }
            else -> return false
        }
        return true
    }

    /** Media volume: what the TV's own buttons change, unless the sound goes out to a bar over HDMI-CEC. */
    fun volume(context: Context, c: DeliveredCommand) {
        val audio = context.getSystemService(AudioManager::class.java)
        val stream = AudioManager.STREAM_MUSIC
        when {
            c.level != null -> {
                val max = audio.getStreamMaxVolume(stream)
                audio.setStreamVolume(stream, (c.level!! * max + 50) / 100, AudioManager.FLAG_SHOW_UI)
            }
            c.step == "up" -> audio.adjustStreamVolume(stream, AudioManager.ADJUST_RAISE, AudioManager.FLAG_SHOW_UI)
            c.step == "down" -> audio.adjustStreamVolume(stream, AudioManager.ADJUST_LOWER, AudioManager.FLAG_SHOW_UI)
            c.step == "mute" -> audio.adjustStreamVolume(stream, AudioManager.ADJUST_MUTE, AudioManager.FLAG_SHOW_UI)
            c.step == "unmute" -> audio.adjustStreamVolume(stream, AudioManager.ADJUST_UNMUTE, AudioManager.FLAG_SHOW_UI)
        }
    }

    /** The last command could not be run: the phone says why. */
    fun failed(code: String) {
        lastError = code
        changed()
    }

    /** Brings the app to the front; false when Android does not allow it from the background. */
    private fun open(context: Context): Boolean {
        return runCatching {
            context.startActivity(Intent(context, MainActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_REORDER_TO_FRONT))
        }.isSuccess
    }

    /** The TV's answer to another account. */
    fun answer(context: Context, accept: Boolean) {
        val r = request ?: return
        request = null
        val api = context.app.session.api ?: return
        scope.launch { runCatching { api.answerRemote(r.id, accept) } }
    }

    /** How far the server's clock is ahead of the TV's: a TV set to the wrong time must not find every command too old. */
    @Volatile private var serverAhead = 0L
    private val seen = Seen()

    private const val RETRY_MIN_MS = 2_000L
    private const val MAX_AGE_MS = 30_000L
    private const val REQUEST_WAIT_MS = 60_000L
    private const val LAUNCH_WAIT_MS = 6_000L
}
