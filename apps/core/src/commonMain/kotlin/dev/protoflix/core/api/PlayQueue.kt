package dev.protoflix.core.api

import kotlinx.serialization.Serializable
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/*
 * The music queue the server keeps, one per device of the account (ADR 0057): what follows what was started, the radio
 * « mêmes goûts » after it, and the settings of the listening. The client plays it and says what it played.
 */

/** Why the radio chose a song, ready to show: [code] `seed`, `same_artist`, `listened_after`, `same_genre`, `taste`, `youtube_radio`. */
@Serializable
data class PlayReason(val code: String = "", val text: String = "")

/**
 * A song of the queue. One of the library ([source] `library`) is read through a playback session for [track_id]; a
 * passing one of YouTube ([source] `youtube`) through [audio_url] once [ready], the server bringing the next of them.
 */
@Serializable
data class PlayQueueItem(
    val id: String = "",
    /** `next_up` (added by hand), `context` (the album, the playlist), `auto` (the radio). */
    val part: String = "",
    val source: String = "",
    val track_id: String? = null,
    val album_id: String? = null,
    val video_id: String? = null,
    val title: String = "",
    val artist: String = "",
    val album: String? = null,
    val duration_ms: Long = 0,
    val cover_url: String? = null,
    val format: AudioFormat? = null,
    val reason: PlayReason? = null,
    val liked: Boolean = false,
    /** Set when it cannot be heard (`gone`, `offline`, `refused`): passed over without a word. */
    val unavailable: String? = null,
    val ready: Boolean = false,
    val audio_url: String? = null,
    val replaygain: ReplayGain? = null,
) {
    val passing: Boolean get() = source == "youtube"
}

@Serializable
data class PlayQueueContext(val kind: String = "", val id: String = "", val title: String? = null, val radio: Boolean = false)

@Serializable
data class PlaySettings(val autoplay: Boolean = true, val shuffle: Boolean = false, val repeat: String = "off")

@Serializable
data class PlayQueue(
    val device_id: String = "",
    val version: Long = 0,
    val context: PlayQueueContext = PlayQueueContext(),
    val settings: PlaySettings = PlaySettings(),
    val previous: PlayQueueItem? = null,
    val current: PlayQueueItem? = null,
    val position_ms: Long = 0,
    val upcoming: List<PlayQueueItem> = emptyList(),
    val window_size: Int = 5,
    /** The queue came to its end: [current] is the last song played. */
    val ended: Boolean = false,
) {
    /** The next song that can be heard, if any. */
    val next: PlayQueueItem? get() = upcoming.firstOrNull { it.unavailable == null }
}

/** The account's music settings (ADR 0057 §6), those a queue starts from. */
@Serializable
data class MusicSettings(
    val autoplay: Boolean = true,
    val shuffle: Boolean = false,
    val repeat: String = "off",
    val crossfade_s: Int = 0,
    val normalize: String = "auto",
    val gapless: Boolean = true,
)

/** What the client says it played: [reason] `ended`, `skipped`, `previous` or `jump`. */
data class PlayReport(val itemId: String, val reason: String, val playedMs: Long, val at: String, val nextItemId: String? = null)

/** A YouTube song the client names, with what it shows of it. */
data class PlaySong(val videoId: String, val title: String, val artist: String, val album: String? = null, val durationMs: Long? = null, val image: String? = null)

/** This device's queue; null when it has none. */
suspend fun Api.playQueue(limit: Int = 30): PlayQueue? = call("GET", "/api/v1/music/queue?limit=$limit", null, PlayQueue.serializer())

/**
 * Starts music on this device, replacing its queue: [kind] `track`, `album`, `playlist`, `artist`, `liked` or `radio`;
 * [id] a ProtoFlix id or YouTube Music's; [start] the track or video played first; [song] what a video alone shows.
 */
suspend fun Api.startPlayQueue(kind: String, id: String, start: String? = null, song: PlaySong? = null, shuffle: Boolean? = null): PlayQueue {
    val body = buildJsonObject {
        putJsonObject("context") {
            put("kind", kind)
            put("id", id)
            if (song != null) putJsonObject("song") { putSong(song) }
        }
        start?.let { put("start", it) }
        shuffle?.let { put("shuffle", it) }
    }
    return call("POST", "/api/v1/music/queue", body.toString(), PlayQueue.serializer())!!
}

private fun kotlinx.serialization.json.JsonObjectBuilder.putSong(s: PlaySong) {
    put("video_id", s.videoId)
    put("title", s.title.take(300))
    put("artist", s.artist.take(300))
    s.album?.let { put("album", it.take(300)) }
    s.durationMs?.let { put("duration_ms", it) }
    s.image?.takeIf { it.startsWith("https://") }?.let { put("image", it) }
}

/** Autoplay, shuffle or repeat (`off`, `all`, `one`) for this listening; all but `repeat: one` become the account's too. */
suspend fun Api.setPlayQueue(autoplay: Boolean? = null, shuffle: Boolean? = null, repeat: String? = null): PlayQueue {
    val body = buildJsonObject {
        autoplay?.let { put("autoplay", it) }
        shuffle?.let { put("shuffle", it) }
        repeat?.let { put("repeat", it) }
    }
    return call("PATCH", "/api/v1/music/queue", body.toString(), PlayQueue.serializer())!!
}

/** Says what was played; the server works out what plays now, fills the radio, and answers with the queue. */
suspend fun Api.advancePlayQueue(reports: List<PlayReport>): PlayQueue {
    val body = buildJsonObject {
        putJsonArray("reports") {
            reports.forEach { r ->
                add(buildJsonObject {
                    put("item_id", r.itemId)
                    put("reason", r.reason)
                    put("played_ms", r.playedMs.coerceAtLeast(0))
                    put("at", r.at)
                    r.nextItemId?.let { put("next_item_id", it) }
                })
            }
        }
    }
    return call("POST", "/api/v1/music/queue/advance", body.toString(), PlayQueue.serializer())!!
}

/** The version a change of the queue is made on (If-Match): a queue changed meanwhile is refused with 409. */
private fun ifMatch(version: Long) = mapOf("If-Match" to "\"q$version\"")

/** Takes a song yet to come out of the queue, as it was at [version]. */
suspend fun Api.removeFromQueue(itemId: String, version: Long): PlayQueue =
    call("DELETE", "/api/v1/music/queue/items/${esc(itemId)}", null, PlayQueue.serializer(), extra = ifMatch(version))!!

/** These songs yet to come, in this order, at the head of what comes; the others follow in theirs. */
suspend fun Api.orderQueue(itemIds: List<String>, version: Long): PlayQueue {
    val body = buildJsonObject { putJsonArray("item_ids") { itemIds.forEach { add(kotlinx.serialization.json.JsonPrimitive(it)) } } }
    return call("PUT", "/api/v1/music/queue/order", body.toString(), PlayQueue.serializer(), extra = ifMatch(version))!!
}

/** Empties what comes after the song playing. */
suspend fun Api.clearUpcoming(version: Long): PlayQueue =
    call("DELETE", "/api/v1/music/queue/upcoming", null, PlayQueue.serializer(), extra = ifMatch(version))!!

/** The music of one device of the account, for « Vos autres appareils ». */
@Serializable
data class DeviceQueue(
    val device_id: String = "",
    val device_name: String = "",
    val this_device: Boolean = false,
    val current: PlayQueueItem? = null,
    val position_ms: Long = 0,
    val context: PlayQueueContext = PlayQueueContext(),
    val version: Long = 0,
    val updated_at: String? = null,
)

@Serializable
private data class DeviceQueues(val items: List<DeviceQueue> = emptyList())

/** The account's queues, the latest first. */
suspend fun Api.deviceQueues(): List<DeviceQueue> = get("/api/v1/music/queues", DeviceQueues.serializer()).items

/**
 * « Reprendre ici » ([from] another device: its queue copied here) or « Écouter là-bas » ([to] another device or a
 * TV the account drives: this one's sent there, the other plays it): the queue that arrived.
 */
suspend fun Api.transferQueue(from: String? = null, to: String? = null): PlayQueue {
    val body = buildJsonObject {
        from?.let { put("from", it) }
        to?.let { put("to", it) }
    }
    return call("POST", "/api/v1/music/queue/transfer", body.toString(), PlayQueue.serializer())!!
}

/** Where the song playing is: every 10 s at most while it plays, at a pause, and before leaving. */
suspend fun Api.playQueuePosition(itemId: String, positionMs: Long) {
    val body = buildJsonObject { put("item_id", itemId); put("position_ms", positionMs.coerceAtLeast(0)) }
    call<Unit>("PUT", "/api/v1/music/queue/position", body.toString(), null)
}

/** « Lire ensuite » ([next] true) or « Ajouter à la file » for songs of the library. */
suspend fun Api.queueTracks(trackIds: List<String>, next: Boolean): PlayQueue {
    val body = buildJsonObject {
        put("mode", if (next) "next" else "last")
        putJsonArray("tracks") { trackIds.take(50).forEach { add(buildJsonObject { put("track_id", it) }) } }
    }
    return call("POST", "/api/v1/music/queue/items", body.toString(), PlayQueue.serializer())!!
}

@Serializable
private data class LikedSongs(val items: List<PlayQueueItem> = emptyList())

/** The songs this account likes, the latest first. */
suspend fun Api.likedSongs(limit: Int = 20): List<PlayQueueItem> = get("/api/v1/music/liked?limit=$limit", LikedSongs.serializer()).items

/** « J'aime », or « Pas ce titre » ([action] `like`, `unlike`, `not_this`, `undo_not_this`) for a song of the queue. */
suspend fun Api.musicFeedback(action: String, item: PlayQueueItem) {
    val body: JsonObject = buildJsonObject {
        put("action", action)
        item.track_id?.let { put("track_id", it) } ?: item.video_id?.let { put("video_id", it) }
        put("item_id", item.id)
    }
    call<Unit>("POST", "/api/v1/music/feedback", body.toString(), null)
}

suspend fun Api.musicSettings(): MusicSettings = get("/api/v1/me/music-settings", MusicSettings.serializer())
