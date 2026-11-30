package dev.protoflix.mobile.ui

import androidx.compose.runtime.Composable
import dev.protoflix.core.api.Item
import dev.protoflix.core.api.originOf
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.ago_days
import dev.protoflix.mobile.res.ago_hours
import dev.protoflix.mobile.res.ago_minutes
import dev.protoflix.mobile.res.ago_now
import dev.protoflix.mobile.res.duration_hours
import dev.protoflix.mobile.res.duration_minutes
import dev.protoflix.mobile.res.duration_short
import dev.protoflix.mobile.res.episodes
import dev.protoflix.mobile.res.seasons
import org.jetbrains.compose.resources.pluralStringResource
import org.jetbrains.compose.resources.stringResource

/** Widths the server makes of an image: any other is refused (400). */
object ArtWidth {
    const val Small = 360
    const val Medium = 720

    /** No width asked: the server's largest copy. */
    const val Large = 0
}

/** The address of an image at a width the server serves, absolute against [base]. */
fun artUrl(base: String, url: String?, width: Int): String? {
    if (url == null) return null
    // The server's own images, by their path: an address elsewhere, or a path that does not start at the root (which
    // pasted to the base could name another host: "@host/x"), is not loaded.
    val abs = when {
        url.startsWith("/") && !url.startsWith("//") -> base.trimEnd('/') + url
        url.startsWith("http://") || url.startsWith("https://") -> url.takeIf { originOf(it) != null && originOf(it) == originOf(base) } ?: return null
        else -> return null
    }
    if (width == 0) return abs
    return if ('?' in abs) "$abs&w=$width" else "$abs?w=$width"
}

/** "1 h 52", "45 min", "< 1 min". */
@Composable
fun duration(ms: Long): String {
    val minutes = ((ms + 30_000) / 60_000).toInt()
    return when {
        minutes >= 60 -> stringResource(Res.string.duration_hours, minutes / 60, (minutes % 60).toString().padStart(2, '0'))
        minutes == 0 -> stringResource(Res.string.duration_short)
        else -> stringResource(Res.string.duration_minutes, minutes)
    }
}

/** How long, or how many: only what the server knows. */
@Composable
fun extent(item: Item): String? {
    val count = item.child_count
    val length = item.duration_ms
    return when {
        item.kind == "series" && count != null -> pluralStringResource(Res.plurals.seasons, count, count)
        item.kind == "season" && count != null -> pluralStringResource(Res.plurals.episodes, count, count)
        length != null && length > 0 -> duration(length)
        else -> null
    }
}

/** "1,8 Go", "640 Mo" ("1.8 GB" in English): decimal units. */
@Composable
fun bytes(n: Long): String {
    val english = androidx.compose.ui.text.intl.Locale.current.language == "en"
    val units = if (english) listOf("B", "kB", "MB", "GB", "TB") else listOf("o", "Ko", "Mo", "Go", "To")
    var v = n.toDouble()
    var i = 0
    while (v >= 1000 && i < units.lastIndex) { v /= 1000; i++ }
    val sep = if (english) '.' else ','
    val text = if (v >= 100 || i == 0) v.toLong().toString() else ((v * 10 + 0.5).toLong()).let { "${it / 10}$sep${it % 10}" }
    return "$text ${units[i]}"
}

/** "il y a 5 min", "il y a 3 h", "il y a 2 j"; null for a date the app cannot read. */
@OptIn(kotlin.time.ExperimentalTime::class)
@Composable
fun ago(iso: String?): String? {
    val at = iso?.let { runCatching { kotlin.time.Instant.parse(it) }.getOrNull() } ?: return null
    val minutes = ((kotlin.time.Clock.System.now() - at).inWholeMinutes).coerceAtLeast(0)
    return when {
        minutes < 1 -> stringResource(Res.string.ago_now)
        minutes < 60 -> stringResource(Res.string.ago_minutes, minutes.toInt())
        minutes < 60 * 24 -> stringResource(Res.string.ago_hours, (minutes / 60).toInt())
        else -> stringResource(Res.string.ago_days, (minutes / (60 * 24)).toInt())
    }
}
