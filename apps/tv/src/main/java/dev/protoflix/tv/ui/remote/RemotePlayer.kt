package dev.protoflix.tv.ui.remote

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.platform.LocalContext
import dev.protoflix.core.remote.DeliveredCommand
import dev.protoflix.core.remote.RemoteState
import dev.protoflix.core.remote.RemoteTrack
import dev.protoflix.tv.remote.RemoteHub
import dev.protoflix.tv.remote.RemotePlayable
import dev.protoflix.tv.ui.LocalNav
import dev.protoflix.tv.ui.Nav
import dev.protoflix.tv.ui.Screen
import dev.protoflix.tv.ui.player.PlaybackController
import dev.protoflix.tv.ui.player.trackName

/**
 * The film player as the phone drives it (ADR 0044): read and acted on through the controller's own functions,
 * the ones its buttons call. Registered while the player shows.
 */
@Composable
fun RemotePlayer(controller: PlaybackController, args: Screen.Player) {
    val context = LocalContext.current
    val nav = LocalNav.current
    DisposableEffect(controller) {
        val playable = PlayerRemote(controller, args, nav, context)
        RemoteHub.player = playable
        RemoteHub.changed()
        onDispose {
            if (RemoteHub.player === playable) RemoteHub.player = null
            RemoteHub.changed()
        }
    }
    // Each change the phone shows: play or pause, tracks, the title, the end.
    LaunchedEffect(controller) {
        snapshotFlow {
            listOf(controller.isPlaying, controller.phase, controller.detail?.id, controller.audioTrack?.id,
                controller.subtitleTrack?.id, controller.nextEpisode?.id, controller.session?.id)
        }.collect {
            // A title this TV's account does not see, or cannot play: the phone that sent it says so.
            if (controller.phase is PlaybackController.Phase.Failed) RemoteHub.failed("cannot_play") else RemoteHub.changed()
        }
    }
}

private class PlayerRemote(
    private val c: PlaybackController,
    private val args: Screen.Player,
    private val nav: Nav,
    private val context: Context,
) : RemotePlayable {

    override fun state(): RemoteState {
        val d = c.detail
        val v = c.version
        val audio = named(v?.audio.orEmpty()).map { (t, name) -> RemoteTrack(t.id, name, t.id == c.audioTrack?.id) }
        val subs = listOf(RemoteTrack("off", context.getString(dev.protoflix.tv.R.string.remote_subtitles_off), c.subtitleTrack == null)) +
            named(v?.subtitles.orEmpty()).map { (t, name) -> RemoteTrack(t.id, name, t.id == c.subtitleTrack?.id) }
        val series = c.series
        return RemoteState(
            screen = "player",
            item_id = d?.id ?: args.itemId,
            title = series?.title ?: d?.title,
            subtitle = if (series != null) d?.title else d?.year?.toString(),
            image = d?.backdrop?.url,
            playing = c.isPlaying,
            position_ms = runCatching { c.filmPosition() }.getOrDefault(c.position),
            duration_ms = c.duration,
            audio = audio,
            subtitles = subs,
            can_next = c.nextEpisode != null,
            can_previous = previous() != null,
        )
    }

    /** Names a phone can tell apart: two "Français" become "Français · Forcés" and "Français · SRT" when the file says so, else numbered. */
    private fun named(tracks: List<dev.protoflix.core.api.Track>): List<Pair<dev.protoflix.core.api.Track, String>> {
        val base = tracks.map { it to (trackName(it, context) ?: it.label ?: it.id) }
        val counts = base.groupingBy { it.second }.eachCount()
        val seen = HashMap<String, Int>()
        return base.map { (t, name) ->
            if ((counts[name] ?: 0) < 2) return@map t to name
            val n = (seen[name] ?: 0) + 1
            seen[name] = n
            val extra = context.getString(dev.protoflix.tv.R.string.remote_forced).takeIf { t.forced } ?: t.label?.takeIf { it.isNotBlank() && !name.contains(it, ignoreCase = true) } ?: t.codec?.uppercase() ?: "$n"
            t to "$name · $extra"
        }
    }

    private fun previous(): String? {
        val all = c.episodes
        val i = all.indexOfFirst { it.id == (c.detail?.id ?: args.itemId) }
        return if (i > 0) all[i - 1].id else null
    }

    override fun handle(command: DeliveredCommand): Boolean {
        when (command.type) {
            "pause" -> if (c.player.isPlaying) c.togglePause()
            "resume" -> if (!c.player.isPlaying) {
                if (c.phase is PlaybackController.Phase.Ended) c.replay() else c.togglePause()
            }
            "toggle" -> c.togglePause()
            "seek" -> command.delta_ms?.let { c.seekBy(it) } ?: command.position_ms?.let { c.seekTo(it) }
            "audio" -> c.version?.audio?.firstOrNull { it.id == command.track }?.let { c.chooseAudio(it) } ?: return false
            "subtitles" -> {
                if (command.track == "off") c.chooseSubtitle(null)
                else c.version?.subtitles?.firstOrNull { it.id == command.track }?.let { c.chooseSubtitle(it) } ?: return false
            }
            "next" -> {
                val n = c.nextEpisode ?: return false
                nav.replace(Screen.Player(n.id, args.parentId, fromStart = true, chained = true, pass = args.pass))
            }
            "previous" -> {
                // Within the first seconds, the episode before; later, back to this one's start, as a player does.
                val p = previous()
                if (c.filmPosition() < 10_000 && p != null) nav.replace(Screen.Player(p, args.parentId, fromStart = true, pass = args.pass))
                else c.seekTo(0)
            }
            "stop" -> nav.back()
            else -> return false
        }
        return true
    }
}
