package dev.protoflix.mobile.ui

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.graphics.Color
import coil3.Image
import coil3.compose.LocalPlatformContext
import coil3.SingletonImageLoader
import coil3.request.ImageRequest
import coil3.request.SuccessResult
import coil3.size.Size
import kotlin.math.max
import kotlin.math.min
import kotlin.math.pow

/*
 * The room's colour (DESIGN.md: "la couleur vient du titre"): the title's own image, sampled small on the device,
 * or its drawn scene when it has none. Always deep enough for white text over it.
 */

/** The pixels of a decoded image as ARGB, small; null where the platform cannot read them. */
expect fun Image.samplePixels(): IntArray?

/** A request whose pixels [samplePixels] can read: on Android, not a hardware bitmap; elsewhere, as it is. */
expect fun ImageRequest.Builder.readablePixels(): ImageRequest.Builder

/** Colours already worked out, for a title seen again. */
private val tones = mutableStateMapOf<String, Color>()

/** The colour [key] lends to the room: from [url]'s image when it loads, else its scene; it fades from one to the next. */
@Composable
fun rememberTone(url: String?, key: String): State<Color> {
    val context = LocalPlatformContext.current
    var target by remember(key) { mutableStateOf(tones[key] ?: sceneTone(key)) }
    LaunchedEffect(url, key) {
        val known = tones[key]
        if (known != null) {
            target = known
            return@LaunchedEffect
        }
        if (url == null) return@LaunchedEffect
        val request = ImageRequest.Builder(context).data(url).size(Size(48, 48)).readablePixels().build()
        val result = SingletonImageLoader.get(context).execute(request) as? SuccessResult ?: return@LaunchedEffect
        val tone = result.image.samplePixels()?.let(::roomTone) ?: return@LaunchedEffect
        tones[key] = tone
        target = tone
    }
    return animateColorAsState(target, tween(Motion.Slow, easing = Motion.Cine), label = "tone")
}

/** Logos already measured: true when one is too dark for the room's tone. */
private val darkLogos = mutableStateMapOf<String, Boolean>()

/**
 * Whether the logo at [url] would vanish on a room's tone (whose lightness is fixed at 0.32): a dark blue title on a
 * dark blue page. The page then draws it in white, as streaming services do with their logos.
 */
@Composable
fun rememberLogoDark(url: String?): Boolean {
    val context = LocalPlatformContext.current
    var dark by remember(url) { mutableStateOf(url?.let { darkLogos[it] } ?: false) }
    LaunchedEffect(url) {
        if (url == null || url in darkLogos) return@LaunchedEffect
        val request = ImageRequest.Builder(context).data(url).size(Size(96, 96)).readablePixels().build()
        val result = SingletonImageLoader.get(context).execute(request) as? SuccessResult ?: return@LaunchedEffect
        val measured = result.image.samplePixels()?.let(::logoLuminance) ?: return@LaunchedEffect
        darkLogos[url] = measured < 0.3f
        dark = measured < 0.3f
    }
    return dark
}

/** The mean relative luminance of a logo's opaque pixels; null when it has none. */
fun logoLuminance(pixels: IntArray): Float? {
    var sum = 0.0
    var n = 0
    for (p in pixels) {
        if ((p ushr 24) < 160) continue
        fun lin(c: Int): Double = (c / 255.0).let { if (it <= 0.04045) it / 12.92 else ((it + 0.055) / 1.055).pow(2.4) }
        sum += 0.2126 * lin(p shr 16 and 0xFF) + 0.7152 * lin(p shr 8 and 0xFF) + 0.0722 * lin(p and 0xFF)
        n++
    }
    return if (n < 8) null else (sum / n).toFloat()
}

/**
 * The colour of a picture, as a room takes it: the mean of its lively pixels (neither black, white nor grey),
 * weighted by how lively they are, brought to a depth where white text reads over it.
 */
fun roomTone(pixels: IntArray): Color? {
    var r = 0.0
    var g = 0.0
    var b = 0.0
    var weight = 0.0
    for (p in pixels) {
        val pr = (p shr 16 and 0xFF) / 255f
        val pg = (p shr 8 and 0xFF) / 255f
        val pb = (p and 0xFF) / 255f
        val hi = max(pr, max(pg, pb))
        val lo = min(pr, min(pg, pb))
        val chroma = hi - lo
        if (hi < 0.12f || chroma < 0.08f) continue
        val w = chroma * chroma * hi
        r += pr * w
        g += pg * w
        b += pb * w
        weight += w
    }
    if (weight < 1e-3) return null
    val (h, s, _) = toHsl((r / weight).toFloat(), (g / weight).toFloat(), (b / weight).toFloat())
    return hsl(h, s.coerceIn(0.38f, 0.72f), 0.32f)
}

private fun toHsl(r: Float, g: Float, b: Float): Triple<Float, Float, Float> {
    val hi = max(r, max(g, b))
    val lo = min(r, min(g, b))
    val l = (hi + lo) / 2
    if (hi == lo) return Triple(0f, 0f, l)
    val d = hi - lo
    val s = if (l > 0.5f) d / (2 - hi - lo) else d / (hi + lo)
    val h = when (hi) {
        r -> ((g - b) / d + (if (g < b) 6 else 0)) * 60
        g -> ((b - r) / d + 2) * 60
        else -> ((r - g) / d + 4) * 60
    }
    return Triple(h, s, l)
}
