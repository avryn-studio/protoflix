package dev.protoflix.tv.ui.screens

import android.view.KeyEvent as NativeKey
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.focusGroup
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyRow
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.focus.onFocusChanged
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.core.api.Album
import dev.protoflix.core.api.PlayQueue
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.Load
import dev.protoflix.tv.ui.LocalEntry
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.LocalSession
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Artwork
import dev.protoflix.tv.ui.design.Icon
import dev.protoflix.tv.ui.design.Icons
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalTone
import dev.protoflix.tv.ui.design.Menu
import dev.protoflix.tv.ui.design.MenuItem
import dev.protoflix.tv.ui.design.SolidIcons
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Tone
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.design.bleed
import dev.protoflix.tv.ui.design.rememberTitleColor
import dev.protoflix.tv.ui.design.tvPress
import dev.protoflix.tv.ui.player.MusicController
import dev.protoflix.tv.ui.player.MusicPlayback
import dev.protoflix.tv.ui.player.clock
import dev.protoflix.tv.ui.rememberLoad
import kotlinx.coroutines.delay

private val Decimal = java.text.DecimalFormatSymbols.getInstance().decimalSeparator

/** Left alone this long while it plays, the player keeps only the cover, the song and its line. */
private const val REST_MS = 12_000L

/** A press on the line of the song, and once the key has been held a while. */
private const val STEP_MS = 10_000L
private const val FAST_STEP_MS = 30_000L
private const val FAST_AFTER = 8

/**
 * Now playing. Every control is on screen and under the arrows, play and pause under the finger at once: before, left
 * and right changed song without a word, and the options ran past the edge of the screen (2026-12-23). From top to
 * bottom: the song, its line (left and right move within it), the keys, the songs to come (OK plays one). Back leaves
 * the music playing.
 */
@Composable
fun MusicPlayerScreen(args: Screen.MusicPlayer) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val context = LocalContext.current
    val fx = LocalEffects.current
    val entry = LocalEntry.current
    // The server's queue (ADR 0057) shows the song it plays now, whichever it is: nothing to load.
    val ofQueue = args.albumId.startsWith(MusicPlayback.QUEUE)
    val loaded by rememberLoad(if (args.playlist) "playlist:${args.albumId}" else "album:${args.albumId}") {
        // A song that only passes is in no library: what plays says what it is.
        if (ofQueue) Unit
        else if (args.albumId.startsWith(MusicPlayback.PASSING)) MusicPlayback.album?.takeIf { it.id == args.albumId } ?: error("passed")
        else session.api!!.albumOrPlaylist(args.albumId, args.playlist)
    }
    val shown = remember { booleanArrayOf(false) }
    val a = if (ofQueue) MusicPlayback.album?.takeIf { it.id.startsWith(MusicPlayback.QUEUE) } else (loaded as? Load.Ready)?.value as? Album
    if (a == null) {
        if (ofQueue) {
            if (shown[0]) LaunchedEffect(Unit) { nav.back() }
            Box(Modifier.fillMaxSize().background(Color.Black))
        } else (loaded as? Load.Failed)?.let { ErrorPage(it.error) } ?: Box(Modifier.fillMaxSize().background(Color.Black))
        return
    }
    // The music belongs to the app: this screen starts it or shows it, and leaving it lets it play on. With the
    // server's queue, an album, a playlist or a song alone starts there, and the radio follows as the server says.
    LaunchedEffect(a.id, args.index, args.trackId) {
        if (ofQueue) return@LaunchedEffect
        val api = session.api!!
        val from = args.trackId?.let { id -> a.tracks.indexOfFirst { it.id == id }.takeIf { it >= 0 } } ?: args.index
        if (from >= 0 || MusicPlayback.album?.id != a.id) {
            val at = if (args.shuffle && a.tracks.isNotEmpty()) a.tracks.indices.random() else from.coerceAtLeast(0)
            val before = { MusicPlayback.play(context, api, a, at, args.playlist) }
            val start = a.tracks.getOrNull(at)
            if (start == null || a.id.startsWith(MusicPlayback.PASSING)) before()
            else {
                val (kind, id) = when {
                    args.trackId != null -> "track" to start.id
                    args.playlist -> "playlist" to a.id
                    else -> "album" to a.id
                }
                MusicPlayback.startServer(
                    context, api, "${session.server}|${session.account?.id}", kind, id, start = if (kind == "track" || args.shuffle) null else start.id,
                    shuffle = if (args.shuffle) true else null,
                    onStart = { screen -> if (nav.current === entry) nav.replace(Screen.MusicPlayer(screen, -1)) },
                    fallback = before,
                )
            }
        }
    }
    // Chained YouTube songs land in albums of their own: the screen follows the one that plays now.
    val playingId = MusicPlayback.album?.id
    LaunchedEffect(playingId) {
        if (playingId != null && playingId != a.id && MusicPlayback.queue != null) nav.replace(Screen.MusicPlayer(playingId, -1))
    }
    val c = MusicPlayback.controller?.takeIf { MusicPlayback.album?.id == a.id }
    // Once it has played here, music stopped (a quarter of an hour in pause, a film started elsewhere) leaves nothing to
    // show: the screen goes back to where the viewer came from, instead of standing black (2026-11-29).
    if (c != null) shown[0] = true
    if (c == null) {
        // Only once nothing plays at all: a queue moving on to its next song is followed above instead.
        if (shown[0] && MusicPlayback.controller == null) LaunchedEffect(Unit) { nav.back() }
        Box(Modifier.fillMaxSize().background(Color.Black))
        return
    }
    val colour = rememberTitleColor(a.id, null)
    val tone = if (fx.ambient) Tone.of(colour) else Tone.Neutral
    CompositionLocalProvider(LocalTone provides tone) { NowPlaying(a, c, MusicPlayback.server?.takeIf { ofQueue }, args.playlist) }
}

@Composable
private fun NowPlaying(a: Album, c: MusicController, q: PlayQueue?, playlist: Boolean) {
    val session = LocalSession.current
    val nav = LocalNav.current
    val entry = LocalEntry.current
    val fx = LocalEffects.current
    val tone = LocalTone.current
    val t = c.current
    // Between two songs nothing sounds for an instant: the key does not flicker.
    val on = c.playing || c.waiting
    val play = remember { FocusRequester() }
    var panel by remember { mutableStateOf(false) }
    var lyrics by remember { mutableStateOf(entry.memo["lyrics"] == true) }
    val lyricsOf = q?.current?.let { if (it.passing) it.video_id?.let { v -> MusicPlayback.PASSING + v } else it.track_id } ?: t?.id?.takeIf { q == null }

    // What the key under the finger does, in words, under the row.
    var hint by remember { mutableStateOf("") }
    var touched by remember { mutableIntStateOf(0) }
    var resting by remember { mutableStateOf(false) }
    LaunchedEffect(touched, c.playing, panel, Menu.open) {
        resting = false
        if (!c.playing || panel || Menu.open) return@LaunchedEffect
        delay(REST_MS)
        resting = true
    }
    val rest by animateFloatAsState(if (resting) 1f else 0f, tween(fx.dur(700), easing = Tok.EaseCine), label = "rest")

    // The song chosen leaves the row of those to come, and the focus with it: back to play and pause.
    var holds by remember { mutableStateOf(true) }
    LaunchedEffect(holds, panel, Menu.open) {
        if (!holds && !panel && !Menu.open) {
            withFrameNanos { }
            runCatching { play.requestFocus() }
        }
    }

    // The queue closed, the focus goes back to its key; it fell on the song's line, where OK pauses (2026-12-23).
    val wasOpen = remember { booleanArrayOf(false) }
    LaunchedEffect(panel) {
        if (wasOpen[0] && !panel) {
            withFrameNanos { }
            runCatching { (entry.focus.requesters["mp:queue"] ?: play).requestFocus() }
        }
        wasOpen[0] = panel
    }

    Box(
        Modifier.fillMaxSize().background(Color.Black)
            .onFocusChanged { holds = it.hasFocus }
            .onPreviewKeyEvent { e ->
                if (e.type != KeyEventType.KeyDown) return@onPreviewKeyEvent false
                val code = e.nativeKeyEvent.keyCode
                val slept = resting
                touched++
                when (code) {
                    NativeKey.KEYCODE_MEDIA_PLAY_PAUSE -> { c.toggle(); true }
                    NativeKey.KEYCODE_MEDIA_PLAY -> { if (!c.playing) c.toggle(); true }
                    NativeKey.KEYCODE_MEDIA_PAUSE -> { if (c.playing) c.toggle(); true }
                    NativeKey.KEYCODE_MEDIA_NEXT -> { c.next(); true }
                    NativeKey.KEYCODE_MEDIA_PREVIOUS -> { c.previous(); true }
                    NativeKey.KEYCODE_MEDIA_FAST_FORWARD -> { c.seekBy(15_000); true }
                    NativeKey.KEYCODE_MEDIA_REWIND -> { c.seekBy(-15_000); true }
                    NativeKey.KEYCODE_MEDIA_STOP -> { MusicPlayback.stop(); nav.back(); true }
                    NativeKey.KEYCODE_BACK -> if (panel) { panel = false; true } else false
                    // At rest, an arrow only brings the keys back: nothing unseen is pressed. OK pauses at once.
                    NativeKey.KEYCODE_DPAD_CENTER, NativeKey.KEYCODE_ENTER -> if (slept) { runCatching { play.requestFocus() }; c.toggle(); true } else false
                    NativeKey.KEYCODE_DPAD_UP, NativeKey.KEYCODE_DPAD_DOWN, NativeKey.KEYCODE_DPAD_LEFT, NativeKey.KEYCODE_DPAD_RIGHT ->
                        if (slept) { runCatching { play.requestFocus() }; true } else false
                    else -> false
                }
            },
    ) {
        Scene(SceneImage(a.id, a.cover_url), tone.ground, Shade(leftStop = 0.9f, bottom = 0.9f), Modifier.fillMaxSize().graphicsLayer { alpha = 0.45f }, settleMs = 0)
        Column(Modifier.fillMaxSize().padding(start = 96.dp, end = 96.dp, top = 56.dp)) {
            // The song and its line; at rest they come down to the middle of the screen.
            Column(Modifier.graphicsLayer { translationY = rest * 160.dp.toPx() }) {
                Row(Modifier.height(COVER), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(64.dp)) {
                    val breath by animateFloatAsState(if (on && fx.focusMotion) 1f else 0.95f, tween(fx.dur(700), easing = Tok.EaseCine), label = "cover")
                    Box(
                        Modifier.size(COVER)
                            .drawBehind {
                                val o = Offset(size.width / 2, size.height * 0.6f)
                                drawCircle(Brush.radialGradient(0f to tone.mark.copy(alpha = 0.34f), 1f to Color.Transparent, center = o, radius = size.width * 0.9f), radius = size.width * 0.9f, center = o)
                            }
                            .graphicsLayer { scaleX = breath; scaleY = breath }
                            .clip(Tok.RLg).background(Tok.Surface2),
                    ) { Artwork(a.cover_url, a.id, ArtWidth.Large, Modifier.fillMaxSize()) }
                    val by = listOf(t?.artist ?: a.artist.name, t?.album_title ?: a.title).filter { it.isNotBlank() }.joinToString(" · ")
                    val api = session.api
                    if (lyrics && lyricsOf != null && api != null) Column(Modifier.weight(1f)) {
                        T(t?.title.orEmpty(), Type.H2, maxLines = 1)
                        T(by, Type.Small, Tok.TextSecondary, Modifier.padding(top = 2.dp, bottom = 14.dp), maxLines = 1)
                        LyricsView(api, lyricsOf, Modifier.weight(1f).fillMaxWidth())
                    } else Column(Modifier.weight(1f)) {
                        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                            Bars(c.playing && !c.waiting, if (fx.flourish) tone.mark else Tok.TextSecondary)
                            T(
                                stringResource(if (on) R.string.music_now else R.string.music_paused).uppercase(),
                                Type.Small.copy(letterSpacing = 2.sp, fontWeight = FontWeight.SemiBold), if (fx.flourish) tone.mark else Tok.TextMuted, maxLines = 1,
                            )
                        }
                        T(t?.title.orEmpty(), Type.Display.copy(letterSpacing = 1.sp), modifier = Modifier.padding(top = 12.dp), maxLines = 2)
                        T(by, Type.H2, Tok.TextSecondary, Modifier.padding(top = 10.dp), maxLines = 2)
                        // Why the radio chose it, said as the server words it.
                        q?.current?.reason?.takeIf { it.text.isNotBlank() && it.code != "seed" }?.text?.let { why ->
                            Row(Modifier.padding(top = 16.dp), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                                Icon(Icons.Sparkles, 18.dp, if (fx.flourish) tone.mark else Tok.TextMuted)
                                T(why, Type.Small, Tok.TextSecondary, maxLines = 1)
                            }
                        }
                        val said = when {
                            c.failed -> stringResource(R.string.music_failed)
                            c.waiting -> stringResource(R.string.player_loading)
                            else -> listOfNotNull(
                                if (q == null) stringResource(R.string.music_position, c.index + 1, c.tracks.size) else null,
                                t?.format?.label(Decimal),
                            ).joinToString(" · ")
                        }
                        T(said, Type.Small, if (c.failed) Tok.Warning else Tok.TextMuted, Modifier.padding(top = 16.dp), maxLines = 1)
                    }
                }
                val lineHint = stringResource(R.string.music_hint_line)
                SongLine(c, Modifier.padding(top = 34.dp)) { hint = lineHint }
            }
            Column(Modifier.graphicsLayer { alpha = 1f - rest }) {
                Keys(
                    c, q, on, lyrics, play, lyricsShown = lyricsOf != null, Modifier.padding(top = 14.dp),
                    say = { hint = it },
                    onLyrics = { lyrics = !lyrics; entry.memo["lyrics"] = lyrics },
                    onQueue = { panel = true },
                    onStop = { MusicPlayback.stop(); nav.back() },
                )
                T(hint, Type.Small, Tok.TextSecondary, Modifier.padding(top = 14.dp, start = 4.dp), maxLines = 1)
                Coming(c, q, playlist, Modifier.padding(top = 26.dp)) { hint = it }
            }
        }
        val api = session.api
        if (panel && api != null) Box(Modifier.align(Alignment.CenterEnd)) { QueuePanel(api) { panel = false } }
    }
}

private val COVER = 480.dp

/** The song's line: where it is, and, under the finger, where left and right take it; applied once the key rests. */
@Composable
private fun SongLine(c: MusicController, modifier: Modifier, onFocus: () -> Unit) {
    val tone = LocalTone.current
    val total = c.duration
    var asked by remember { mutableLongStateOf(-1L) }
    var focused by remember { mutableStateOf(false) }
    LaunchedEffect(asked) {
        if (asked >= 0) {
            delay(350)
            c.seekTo(asked)
            asked = -1L
        }
    }
    val at = if (asked >= 0) asked else c.position
    val done = if (total > 0) (at.toFloat() / total).coerceIn(0f, 1f) else 0f
    Column(modifier) {
        Box(
            Modifier.fillMaxWidth()
                .onFocusChanged { focused = it.hasFocus }
                .onPreviewKeyEvent { e ->
                    val code = e.nativeKeyEvent.keyCode
                    if (code != NativeKey.KEYCODE_DPAD_LEFT && code != NativeKey.KEYCODE_DPAD_RIGHT) return@onPreviewKeyEvent false
                    if (e.type == KeyEventType.KeyDown && total > 0) {
                        asked = seekTarget(at, total, forward = code == NativeKey.KEYCODE_DPAD_RIGHT, repeats = e.nativeKeyEvent.repeatCount)
                    }
                    true
                }
                .tvPress("mp:line", radius = 12.dp, grow = 1f, onFocus = onFocus) { c.toggle() }
                .height(24.dp).padding(horizontal = 8.dp),
            contentAlignment = Alignment.CenterStart,
        ) {
            Box(Modifier.fillMaxWidth().height(if (focused) 10.dp else 6.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.18f))) {
                Box(Modifier.fillMaxSize().graphicsLayer { scaleX = done; transformOrigin = TransformOrigin(0f, 0.5f) }.background(tone.mark))
            }
        }
        Row(Modifier.fillMaxWidth().padding(top = 14.dp, start = 8.dp, end = 8.dp), horizontalArrangement = Arrangement.SpaceBetween) {
            T(clock(at), Type.Numbers.copy(fontWeight = FontWeight.SemiBold), maxLines = 1)
            T("−" + clock((total - at).coerceAtLeast(0)), Type.Numbers, Tok.TextSecondary, maxLines = 1)
        }
    }
}

/** Where a press of left or right on the line leads: ten seconds, thirty once the key is held. */
internal fun seekTarget(at: Long, total: Long, forward: Boolean, repeats: Int): Long {
    val step = if (repeats >= FAST_AFTER) FAST_STEP_MS else STEP_MS
    // Short of the end by a second: holding right does not leave the song.
    return (at + if (forward) step else -step).coerceIn(0, (total - 1_000).coerceAtLeast(0))
}

/** A round key of the player: a setting that is on is lit in the song's colour, with a dot under it, never colour alone. */
@Composable
private fun RoundKey(icon: ImageVector, label: String, key: String, say: (String) -> Unit, modifier: Modifier = Modifier, on: Boolean = false, size: Dp = 68.dp, onClick: () -> Unit) {
    val tone = LocalTone.current
    var focused by remember { mutableStateOf(false) }
    // The label changes under the finger, as the setting does.
    LaunchedEffect(focused, label) { if (focused) say(label) }
    Box(
        modifier.onFocusChanged { focused = it.isFocused }
            .tvPress(key, radius = size / 2, grow = 1.08f, onClick = onClick)
            .clip(CircleShape).background(Color.White.copy(alpha = if (on) 0.24f else 0.1f)).size(size),
        contentAlignment = Alignment.Center,
    ) {
        Icon(icon, size * 0.42f, if (on) tone.mark else Tok.Text)
        if (on) Box(Modifier.align(Alignment.BottomCenter).padding(bottom = 8.dp).size(6.dp).clip(CircleShape).background(tone.mark))
    }
}

/** The keys: those of the song around play and pause, then what the viewer decides about the listening (ADR 0057). */
@Composable
private fun Keys(
    c: MusicController, q: PlayQueue?, on: Boolean, lyrics: Boolean, play: FocusRequester, lyricsShown: Boolean, modifier: Modifier,
    say: (String) -> Unit, onLyrics: () -> Unit, onQueue: () -> Unit, onStop: () -> Unit,
) {
    val s = q?.settings
    val context = LocalContext.current
    val yes = stringResource(R.string.music_state_on)
    val no = stringResource(R.string.music_state_off)
    val state = { label: String, set: Boolean -> label + " : " + if (set) yes else no }
    Row(modifier.fillMaxWidth().focusGroup(), verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(18.dp)) {
        if (s != null) RoundKey(Icons.Shuffle, state(stringResource(R.string.music_shuffle), s.shuffle), "mp:shuffle", say, on = s.shuffle) { MusicPlayback.serverSet(shuffle = !s.shuffle) }
        RoundKey(Icons.SkipBack, stringResource(R.string.music_previous), "mp:previous", say) { c.previous() }
        val playLabel = stringResource(if (on) R.string.music_pause else R.string.action_play)
        var held by remember { mutableStateOf(false) }
        LaunchedEffect(held, playLabel) { if (held) say(playLabel) }
        Box(
            Modifier.focusRequester(play).onFocusChanged { held = it.isFocused }
                .tvPress("mp:play", default = true, radius = 48.dp, grow = 1.06f) { c.toggle() }
                .clip(CircleShape).background(Tok.Text).size(96.dp),
            contentAlignment = Alignment.Center,
        ) { Icon(if (on) SolidIcons.Pause else SolidIcons.Play, 42.dp, Tok.OnContrast) }
        RoundKey(Icons.SkipForward, stringResource(R.string.music_next), "mp:next", say) { c.next() }
        if (s != null) RoundKey(
            if (s.repeat == "one") Icons.Repeat1 else Icons.Repeat,
            stringResource(when (s.repeat) { "all" -> R.string.music_repeat_all; "one" -> R.string.music_repeat_one; else -> R.string.music_repeat_off }),
            "mp:repeat", say, on = s.repeat != "off",
        ) { MusicPlayback.serverSet(repeat = when (s.repeat) { "off" -> "all"; "all" -> "one"; else -> "off" }) }

        Box(Modifier.weight(1f))

        if (q != null && s != null) {
            val liked = q.current?.liked == true
            RoundKey(Icons.Heart, stringResource(if (liked) R.string.music_liked else R.string.music_like), "mp:like", say, on = liked) { MusicPlayback.serverLike() }
            RoundKey(Icons.ThumbsDown, stringResource(R.string.music_not_this_line), "mp:notthis", say) { MusicPlayback.serverNotThis() }
        }
        if (lyricsShown) RoundKey(Icons.MicVocal, state(stringResource(R.string.lyrics_title), lyrics), "mp:lyrics", say, on = lyrics, onClick = onLyrics)
        if (q != null && s != null) {
            RoundKey(Icons.Infinity, state(stringResource(R.string.music_autoplay), s.autoplay), "mp:autoplay", say, on = s.autoplay) { MusicPlayback.serverSet(autoplay = !s.autoplay) }
            RoundKey(Icons.ListMusic, stringResource(R.string.queue_and_devices), "mp:queue", say, onClick = onQueue)
        }
        val sleepAt = MusicPlayback.sleepAt
        val atEnd = MusicPlayback.sleepAtEnd
        val now by produceState(System.currentTimeMillis(), sleepAt) { while (true) { value = System.currentTimeMillis(); delay(15_000) } }
        val sleepTitle = stringResource(R.string.music_sleep)
        val sleepLabel = when {
            atEnd -> stringResource(R.string.music_sleep_song_set)
            sleepAt != null -> stringResource(R.string.music_sleep_left, ((sleepAt - now + 59_999) / 60_000).toInt().coerceAtLeast(1))
            else -> sleepTitle
        }
        RoundKey(Icons.Moon, sleepLabel, "mp:sleep", say, on = sleepAt != null || atEnd) {
            Menu.show(sleepTitle, sleepLabel.takeIf { it != sleepTitle }, items = listOf(15, 30, 60, 90).map { m ->
                MenuItem(context.getString(R.string.music_sleep_minutes, m), Icons.Moon) { MusicPlayback.setSleep(m) }
            } + MenuItem(context.getString(R.string.music_sleep_song), Icons.Music, on = atEnd) { MusicPlayback.setSleep(atEnd = true) } +
                listOfNotNull(MenuItem(context.getString(R.string.music_sleep_off), Icons.X) { MusicPlayback.setSleep() }.takeIf { sleepAt != null || atEnd }))
        }
        RoundKey(Icons.Square, stringResource(R.string.music_stop_line), "mp:stop", say, onClick = onStop)
    }
}

/** A song to come, as the row under the keys shows it. */
private class ComingSong(val id: String, val title: String, val artist: String, val cover: String?, val seed: String, val play: () -> Unit, val hold: (() -> Unit)?)

/** The songs to come, their covers in a row: OK plays one, OK held moves or removes it. */
@Composable
private fun Coming(c: MusicController, q: PlayQueue?, playlist: Boolean, modifier: Modifier, say: (String) -> Unit) {
    val context = LocalContext.current
    val songs = if (q != null) q.upcoming.filter { it.unavailable == null }.map { it ->
        ComingSong(it.id, it.title, it.artist, it.cover_url, it.album_id ?: it.id, { MusicPlayback.serverJump(it.id) }) { queueSongMenu(context, q, it) }
    } else c.tracks.withIndex().drop(c.index + 1).filter { it.value.available }.take(30).map { (i, t) ->
        ComingSong(t.id, t.title, t.artist, t.cover_url ?: MusicPlayback.album?.cover_url?.takeIf { !playlist }, t.album_id, { c.play(i) }, null)
    }
    Column(modifier) {
        T(stringResource(R.string.queue_next), Type.Title, maxLines = 1)
        if (songs.isEmpty()) {
            T(stringResource(if (q?.settings?.autoplay == true) R.string.queue_end_radio else R.string.queue_end), Type.Body, Tok.TextMuted, Modifier.padding(top = 18.dp), maxLines = 1)
            return@Column
        }
        val hint = stringResource(if (q != null) R.string.music_hint_coming else R.string.music_hint_coming_simple)
        LazyRow(
            Modifier.padding(top = 2.dp).bleed(start = 16.dp, end = 96.dp),
            contentPadding = PaddingValues(start = 16.dp, end = 96.dp, top = Tok.RingRoom, bottom = Tok.RingRoom),
            horizontalArrangement = Arrangement.spacedBy(20.dp),
        ) {
            items(songs, key = { it.id }) { s ->
                Row(
                    Modifier.width(390.dp)
                        .tvPress("mp:next:${s.id}", radius = 12.dp, grow = 1.03f, onFocus = { say(hint) }, onHold = s.hold, onClick = s.play)
                        .clip(Tok.RMd).background(Color.White.copy(alpha = 0.08f)).padding(12.dp),
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(16.dp),
                ) {
                    Box(Modifier.size(80.dp).clip(Tok.RSm).background(Tok.Surface3)) { Artwork(s.cover, s.seed, ArtWidth.Large, Modifier.fillMaxSize()) }
                    Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                        T(s.title, Type.Label, maxLines = 1)
                        T(s.artist, Type.Small, Tok.TextMuted, maxLines = 1)
                    }
                }
            }
        }
    }
}
