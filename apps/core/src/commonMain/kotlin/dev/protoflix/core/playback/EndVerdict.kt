package dev.protoflix.core.playback

/** What the player's end means: the TV and the phone decide it the same way. */
enum class EndVerdict { Ended, AskServer, Unreadable }

/** Close enough to the film's end to call it ended, whatever the session said when it opened. */
const val END_SLACK_MS = 5000L

/**
 * A file sent as it is ended where it ends, unless that is long before the film's end: then the device did not read
 * it (an AVI of Lost "ended" after 0.1 s on the TV and the next episode came instead, 2026-12-08), and the server
 * converts it. A conversion has ended if the server finished it, or if the film is at its end; otherwise its list
 * only ran out of what was made, and the server is asked (the TV stayed on the last picture, 2026-12-08 and 09).
 */
fun endVerdict(mode: String, outputComplete: Boolean, positionMs: Long, durationMs: Long): EndVerdict {
    val near = durationMs <= 0 || positionMs >= durationMs - END_SLACK_MS
    return when {
        mode == "direct_play" ->
            if (durationMs > 0 && positionMs < durationMs - 60_000 && positionMs < durationMs / 10 * 9) EndVerdict.Unreadable
            else EndVerdict.Ended
        outputComplete || near -> EndVerdict.Ended
        else -> EndVerdict.AskServer
    }
}
