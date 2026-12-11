package dev.protoflix.wear

import dev.protoflix.core.remote.RemoteTarget

/** The TVs the watch can drive: those of this account or that accepted it, still there; this account's first. */
fun drivable(targets: List<RemoteTarget>): List<RemoteTarget> =
    targets.filter { it.allowed && !it.gone }
        .sortedWith(compareByDescending<RemoteTarget> { it.same_account }.thenBy { it.name.lowercase() })

/** [targets] with [heard] put in its place, or added; a TV that left is removed. */
fun merged(targets: List<RemoteTarget>, heard: RemoteTarget): List<RemoteTarget> {
    val others = targets.filter { it.device_id != heard.device_id }
    return if (heard.gone) others else others + heard
}

/** A position as the player shows it: 4:05, or 1:02:03 past an hour. */
fun clock(ms: Long): String {
    val s = (ms.coerceAtLeast(0) / 1000)
    val h = s / 3600
    val m = (s % 3600) / 60
    val sec = s % 60
    return if (h > 0) "$h:${two(m)}:${two(sec)}" else "$m:${two(sec)}"
}

private fun two(n: Long) = n.toString().padStart(2, '0')

/**
 * The crown turned into volume steps: one step per [pixelsPerStep] of rotation, either way. What remains is kept for
 * the next turn, so a slow turn still counts.
 */
class Crown(private val pixelsPerStep: Float = 48f) {
    private var left = 0f

    /** Steps for this much rotation: positive up, negative down. */
    fun turn(pixels: Float): Int {
        left += pixels
        val steps = (left / pixelsPerStep).toInt()
        left -= steps * pixelsPerStep
        return steps
    }
}
