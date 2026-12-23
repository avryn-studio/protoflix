package dev.protoflix.tv.ui.saver

import android.content.Context
import android.graphics.Bitmap
import android.graphics.Canvas
import android.graphics.Paint
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.core.content.res.ResourcesCompat
import dev.protoflix.core.screensaver.Scene
import dev.protoflix.core.screensaver.SceneCard
import dev.protoflix.tv.R
import dev.protoflix.tv.ui.design.EffectsPolicy
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.player.MusicPlayback
import java.time.LocalDateTime
import java.time.format.DateTimeFormatter
import java.util.Locale
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlin.math.sin

/*
 * The fireside (ADR 0043): a wood fire, and next to nothing else. The time stands on the dark stone beside the hearth,
 * lit by the fire as the stone is; under it the day and, if the server's module knows it, the temperature. What the
 * music plays is one line under the hearth. No bubble, no clock face.
 */
@Composable
internal fun HearthScreen(scene: Scene?, hearth: Hearth, modifier: Modifier = Modifier) {
    val context = LocalContext.current
    val now = rememberNow()
    val locale = LocalConfiguration.current.locales[0]
    val night = scene?.settings?.night?.covers(now.hour * 60 + now.minute) == true
    // Android's "remove animations", or a set that cannot draw it: the same fire, as a photograph.
    var still by remember { mutableStateOf(EffectsPolicy.systemMotionOff(context) || !hearthDrawable(context)) }
    val sharp = LocalEffects.current.sharpImages

    val minute = now.withSecond(0).withNano(0)
    val temperature = remember(scene) { scene?.cards()?.firstNotNullOfOrNull { it as? SceneCard.Weather }?.now?.temp_c }
    val caption = remember(minute, temperature, locale) {
        words(context, now.format(DateTimeFormatter.ofPattern("HH:mm")) to 62f, hearthLine(now, temperature, locale) to 21f)
    }
    val track = MusicPlayback.controller?.takeIf { it.playing }?.current
    val music = remember(track?.id) { track?.let { t -> words(context, listOf(t.title, t.artist).filter { it.isNotBlank() }.joinToString(" · ").clipped(70) to 22f) } }

    Box(modifier.fillMaxSize().background(Color.Black)) {
        if (!still) AndroidView(
            factory = { HearthView(it, hearth, sharp) { still = true } },
            modifier = Modifier.fillMaxSize(),
            update = { v -> v.words(caption, music); v.night(night) },
        ) else BoxWithConstraints(Modifier.fillMaxSize()) {
            Image(painterResource(hearth.still), null, Modifier.fillMaxSize().alpha(if (night) 0.55f else 0.9f), contentScale = ContentScale.Crop)
            val place = HearthPlace.at(minute.atZone(java.time.ZoneOffset.UTC).toInstant().toEpochMilli() + 30_000)
            val tint = ColorFilter.tint(Color(0xFFD09468))
            Image(
                caption.asImageBitmap(), null, colorFilter = tint, alpha = if (night) 0.47f else 0.6f,
                modifier = Modifier.offset(maxWidth * place.x - (caption.width / 2).dp, maxHeight * place.y - (caption.height / 2).dp),
            )
            music?.let { Image(it.asImageBitmap(), null, Modifier.align(Alignment.TopCenter).offset(y = maxHeight * HearthPlace.MUSIC_Y - (it.height / 2).dp), colorFilter = tint, alpha = if (night) 0.40f else 0.52f) }
        }
    }
}

/** « lun. 22 déc. · 4° » */
internal fun hearthLine(now: LocalDateTime, temperature: Double?, locale: Locale): String {
    val pattern = android.text.format.DateFormat.getBestDateTimePattern(locale, "EEEdMMM")?.ifEmpty { null } ?: "EEE d MMM"
    return listOfNotNull(now.format(DateTimeFormatter.ofPattern(pattern, locale)), temperature?.let { "${it.roundToInt()}°" }).joinToString(" · ")
}

internal fun String.clipped(n: Int) = if (length <= n) this else take(n - 1).trimEnd() + "…"

/** Where the time stands: in the dark on one side of the hearth, wandering up and down, on the other side the next hour. */
internal object HearthPlace {
    /** Middle of the words, in parts of the screen from the top left; how visible they are; a slow sideways sway. */
    data class Place(val x: Float, val y: Float, val alpha: Float, val sway: Float)

    const val MUSIC_Y = 0.958f
    private const val HOUR = 3_600_000L

    /** [local]: milliseconds of the TV's own clock. */
    fun at(local: Long): Place {
        val hour = Math.floorDiv(local, HOUR)
        val into = Math.floorMod(local, HOUR)
        val minutes = local / 60_000.0
        val sway = (sin(minutes / 7) * 0.006).toFloat()
        // Gone for a moment while it changes sides.
        val edge = minOf(into, HOUR - into)
        return Place(
            (if (hour % 2 == 0L) 0.082f else 0.918f) + sway,
            (0.52 + 0.20 * sin(minutes / 23)).toFloat(),
            ((abs(edge) - 500L) / 3000f).coerceIn(0f, 1f), sway,
        )
    }
}

/** A few centred lines in Geist, white on nothing, for a screen 1920 wide; whoever draws them gives the colour. */
private fun words(context: Context, vararg lines: Pair<String, Float>): Bitmap {
    val face = ResourcesCompat.getFont(context, R.font.geist_regular)
    val paints = lines.map { (_, size) -> Paint(Paint.ANTI_ALIAS_FLAG).apply { typeface = face; textSize = size; color = android.graphics.Color.WHITE; textAlign = Paint.Align.CENTER; fontFeatureSettings = "tnum"; letterSpacing = if (size > 40) -0.02f else 0.03f } }
    val w = lines.indices.maxOf { paints[it].measureText(lines[it].first) }.toInt() + 8
    val heights = paints.map { it.fontSpacing }
    val b = Bitmap.createBitmap(w, heights.sum().toInt() + 8, Bitmap.Config.ARGB_8888)
    val c = Canvas(b)
    var y = 4f
    lines.forEachIndexed { i, (text, _) -> c.drawText(text, w / 2f, y - paints[i].ascent(), paints[i]); y += heights[i] }
    return b
}
