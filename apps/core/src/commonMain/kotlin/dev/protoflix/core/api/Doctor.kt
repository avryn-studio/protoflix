package dev.protoflix.core.api

import kotlinx.serialization.Serializable
import kotlin.time.TimeSource

/*
 * The playback doctor and the welcome of relatives (ADR 0040): two modules of the server, off by default. Each
 * answers 403 module_disabled when off; the apps then show nothing of them.
 */

/** One thing the doctor found: a cause, how grave, and a remedy the app says in its words. */
@Serializable
data class PlaybackFinding(
    val code: String,
    val cause: String = "",
    val severity: String = "info",
    val fix: String? = null,
    val params: Map<String, String> = emptyMap(),
)

@Serializable
data class DiagnosisMeasures(
    val samples: Int = 0,
    val throughput_min_bps: Long? = null,
    val throughput_avg_bps: Long? = null,
    val needed_bps: Long? = null,
    val buffer_min_ms: Long? = null,
)

/** "Why does it stutter?": smooth, stalled or unknown, and why. */
@Serializable
data class PlaybackDiagnosis(
    val session_id: String = "",
    val live: Boolean = false,
    val mode: String = "",
    val verdict: String = "unknown",
    val stalls: Int = 0,
    val stall_ms: Long = 0,
    val software_fallback: Boolean = false,
    val findings: List<PlaybackFinding> = emptyList(),
    val measures: DiagnosisMeasures = DiagnosisMeasures(),
)

/** A connection measured on arrival, as the server keeps it. */
@Serializable
data class WelcomeCheck(
    val account_id: String = "",
    val at: String = "",
    val down_bps: Long = 0,
    val rtt_ms: Long = 0,
    val network: String = "",
    val device: String = "",
    val display_name: String? = null,
)

@Serializable
data class WelcomeSpeed(val down_bps: Long, val rtt_ms: Long, val device: String)

@Serializable
data class WelcomeChecks(val items: List<WelcomeCheck> = emptyList())

suspend fun Api.diagnosis(sessionId: String): PlaybackDiagnosis =
    get("/api/v1/playback/sessions/${esc(sessionId)}/diagnosis", PlaybackDiagnosis.serializer())

/** The last connection measured by each account (administrators). */
suspend fun Api.welcomeChecks(): List<WelcomeCheck> = get("/api/v1/admin/welcome/checks", WelcomeChecks.serializer()).items

/** Keeps a measure; 403 module_disabled when the welcome module is off. */
suspend fun Api.sendWelcomeSpeed(s: WelcomeSpeed): WelcomeCheck =
    call("POST", "/api/v1/me/welcome/speed", Wire.encodeToString(WelcomeSpeed.serializer(), s), WelcomeCheck.serializer())!!

/** What the link to the server carries: a small request for the round trip, then [bytes] timed. */
data class LinkMeasure(val downBps: Long, val rttMs: Long)

suspend fun Api.measureLink(bytes: Int = 8 * 1024 * 1024): LinkMeasure {
    val clock = TimeSource.Monotonic
    val ping = clock.markNow()
    download("/api/v1/playback/bandwidth-test?bytes=1024", { _, _ -> }) {}
    val rtt = ping.elapsedNow().inWholeMilliseconds
    var got = 0L
    val start = clock.markNow()
    download("/api/v1/playback/bandwidth-test?bytes=$bytes", { _, n -> got += n }) {}
    val ms = start.elapsedNow().inWholeMilliseconds.coerceAtLeast(1)
    return LinkMeasure(got * 8 * 1000 / ms, rtt)
}
