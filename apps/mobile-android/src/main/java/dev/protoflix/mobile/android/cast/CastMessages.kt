package dev.protoflix.mobile.android.cast

import kotlinx.serialization.json.Json
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.add
import kotlinx.serialization.json.addJsonObject
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.contentOrNull
import kotlinx.serialization.json.doubleOrNull
import kotlinx.serialization.json.intOrNull
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.serialization.json.putJsonObject

/** The JSON payloads this sender writes and the few it reads, apart from the link so that they are tested. */
internal object CastMessages {
    /** What the receiver is asked to play: [startMs] on the address's own timeline. */
    data class Load(
        val url: String,
        val hls: Boolean,
        val startMs: Long,
        val title: String?,
        val subtitleUrl: String? = null,
        val subtitleLanguage: String? = null,
    )

    /** The receiver application running, and where its messages go. */
    data class App(val appId: String, val sessionId: String, val transportId: String)

    /**
     * The media's state as the receiver says it; [idleReason] when it stopped (FINISHED, ERROR, CANCELLED…). While a
     * conversion grows the receiver knows no duration: [durationMs] is then what it can already reach.
     */
    data class Media(val mediaSessionId: Int, val state: String, val positionMs: Long, val durationMs: Long?, val idleReason: String?)

    private val json = Json { ignoreUnknownKeys = true }

    fun simple(type: String) = """{"type":"$type"}"""

    fun launch(requestId: Int, appId: String = CastWire.DEFAULT_RECEIVER) = buildJsonObject {
        put("type", "LAUNCH"); put("requestId", requestId); put("appId", appId)
    }.toString()

    fun stopApp(requestId: Int, sessionId: String) = buildJsonObject {
        put("type", "STOP"); put("requestId", requestId); put("sessionId", sessionId)
    }.toString()

    fun load(requestId: Int, sessionId: String, l: Load, autoplay: Boolean) = buildJsonObject {
        put("type", "LOAD"); put("requestId", requestId); put("sessionId", sessionId)
        put("autoplay", autoplay)
        put("currentTime", l.startMs / 1000.0)
        putJsonObject("media") {
            put("contentId", l.url)
            put("contentUrl", l.url)
            put("streamType", "BUFFERED")
            if (l.hls) {
                put("contentType", "application/x-mpegURL")
                // The server's conversions are HLS of fMP4 segments (ADR 0011), not of transport streams.
                put("hlsSegmentFormat", "fmp4")
                put("hlsVideoSegmentFormat", "fmp4")
            } else put("contentType", "video/mp4")
            putJsonObject("metadata") {
                put("metadataType", 0)
                l.title?.let { put("title", it) }
            }
            if (l.subtitleUrl != null) {
                putJsonArray("tracks") {
                    addJsonObject {
                        put("trackId", 1); put("type", "TEXT"); put("subtype", "SUBTITLES")
                        put("trackContentId", l.subtitleUrl); put("trackContentType", "text/vtt")
                        l.subtitleLanguage?.let { put("language", it) }
                    }
                }
            }
        }
        if (l.subtitleUrl != null) putJsonArray("activeTrackIds") { add(1) }
    }.toString()

    fun media(type: String, requestId: Int, mediaSessionId: Int) = buildJsonObject {
        put("type", type); put("requestId", requestId); put("mediaSessionId", mediaSessionId)
    }.toString()

    fun seek(requestId: Int, mediaSessionId: Int, ms: Long) = buildJsonObject {
        put("type", "SEEK"); put("requestId", requestId); put("mediaSessionId", mediaSessionId)
        // No resumeState: a paused film stays paused where it was moved to, as on the phone.
        put("currentTime", ms / 1000.0)
    }.toString()

    fun getStatus(requestId: Int) = buildJsonObject { put("type", "GET_STATUS"); put("requestId", requestId) }.toString()

    fun setVolume(requestId: Int, level: Double) = buildJsonObject {
        put("type", "SET_VOLUME"); put("requestId", requestId)
        putJsonObject("volume") { put("level", level.coerceIn(0.0, 1.0)) }
    }.toString()

    fun type(payload: String): String? = obj(payload)?.get("type")?.jsonPrimitive?.contentOrNull

    /** The running [appId] of a RECEIVER_STATUS; null while it is not (or no longer) running. */
    fun app(payload: String, appId: String = CastWire.DEFAULT_RECEIVER): App? {
        val o = obj(payload) ?: return null
        val apps = runCatching { o["status"]?.jsonObject?.get("applications")?.jsonArray }.getOrNull() ?: return null
        for (a in apps) {
            val x = runCatching { a.jsonObject }.getOrNull() ?: continue
            if (x.str("appId") != appId) continue
            return App(appId, x.str("sessionId") ?: continue, x.str("transportId") ?: continue)
        }
        return null
    }

    /** The receiver's volume, 0 to 1; null when it did not say. */
    fun volume(payload: String): Double? = runCatching {
        obj(payload)?.get("status")?.jsonObject?.get("volume")?.jsonObject?.get("level")?.jsonPrimitive?.doubleOrNull
    }.getOrNull()

    /** The first media of a MEDIA_STATUS; null when there is none (the media was unloaded). */
    fun media(payload: String): Media? {
        val o = obj(payload) ?: return null
        val s = runCatching { o["status"]?.jsonArray?.firstOrNull()?.jsonObject }.getOrNull() ?: return null
        val id = (s["mediaSessionId"] as? JsonPrimitive)?.intOrNull ?: return null
        val seconds = (s["currentTime"] as? JsonPrimitive)?.doubleOrNull ?: 0.0
        val duration = runCatching { s["media"]?.jsonObject?.get("duration")?.jsonPrimitive?.doubleOrNull }.getOrNull()?.takeIf { it > 0 }
            ?: runCatching { s["liveSeekableRange"]?.jsonObject?.get("end")?.jsonPrimitive?.doubleOrNull }.getOrNull()
        return Media(id, s.str("playerState") ?: "IDLE", (seconds * 1000).toLong(), duration?.takeIf { it > 0 }?.let { (it * 1000).toLong() }, s.str("idleReason"))
    }

    private fun obj(payload: String): JsonObject? = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull()
    private fun JsonObject.str(k: String) = (this[k] as? JsonPrimitive)?.contentOrNull
}
