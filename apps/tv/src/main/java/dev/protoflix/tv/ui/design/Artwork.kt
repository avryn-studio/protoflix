package dev.protoflix.tv.ui.design

import android.content.Context
import android.graphics.Bitmap
import androidx.collection.LruCache
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.ColorMatrix
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.DrawScope
import androidx.compose.ui.graphics.lerp
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import coil3.SingletonImageLoader
import coil3.compose.AsyncImage
import coil3.request.ImageRequest
import coil3.request.allowHardware
import coil3.request.allowRgb565
import coil3.request.crossfade
import coil3.size.Size
import coil3.toBitmap
import dev.protoflix.core.api.Art
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlin.math.sin

/*
 * The widths asked of the server (GET /artwork/{id}?w=). It refuses any but 360, 720, 1440 and 2880, then
 * serves the provider's first size at least that wide, and the original above its largest: a backdrop asked
 * at 1440 came back at 3840×2160, 33 MB to decode for a 1280 scene. Without a width it serves its default
 * size, which for a backdrop is exactly that scene's 1280.
 */
object ArtWidth {
    /** A poster's w500; a backdrop's w780. */
    const val Small = 360
    /** A poster's w780; a backdrop's w780. */
    const val Medium = 720
    /** No width asked: a backdrop's w1280. */
    const val Large = 0
    /** A logo's w500: Medium would be its original, of any size. */
    const val Logo = 360
}

/** The address of an image at a width the server serves. Absolute against the session's server. */
fun artUrl(base: String, url: String?, width: Int): String? {
    if (url == null) return null
    val abs = if (url.startsWith("http")) url else base.trimEnd('/') + url
    if (width == 0) return abs
    return if ('?' in abs) "$abs&w=$width" else "$abs?w=$width"
}

val LocalServerBase = androidx.compose.runtime.staticCompositionLocalOf { "" }

/**
 * A title's image, with its drawn scene behind it: no image never means a hole.
 * Sized by the server to the width asked and decoded to the layout's size by Coil.
 */
@Composable
fun Artwork(
    url: String?,
    seed: String,
    width: Int,
    modifier: Modifier = Modifier,
    scale: ContentScale = ContentScale.Crop,
    alignment: Alignment = Alignment.Center,
    drawnBehind: Boolean = true,
    /** Its server does not answer: dim, and without its colours. */
    off: Boolean = false,
) {
    val fx = LocalEffects.current
    val context = LocalContext.current
    val base = LocalServerBase.current
    val src = artUrl(base, url, width)
    // An address the server cannot fill (an album without a picture: 404) gets the drawn scene too, not a grey square.
    var failed by remember(src) { mutableStateOf(false) }
    Box(if (off) modifier.alpha(0.42f) else modifier) {
        // A drawn scene is paths and gradients: only where there is no image, never under one.
        if ((src == null || failed) && drawnBehind) DrawnScene(seed, Modifier.fillMaxSize())
        else if (drawnBehind) Box(Modifier.fillMaxSize().background(Tok.Surface2))
        if (src != null) {
            val request = remember(src, fx.sharpImages, fx.dissolves) {
                ImageRequest.Builder(context)
                    .data(src)
                    .allowRgb565(!fx.sharpImages)
                    .crossfade(if (fx.dissolves) 220 else 0)
                    .build()
            }
            AsyncImage(request, null, Modifier.fillMaxSize(), contentScale = scale, alignment = alignment, colorFilter = if (off) Greyed else null, onError = { failed = true })
        }
    }
}

private val Greyed = ColorFilter.colorMatrix(ColorMatrix().apply { setToSaturation(0f) })

/**
 * "Des scènes dessinées, jamais des visuels de démonstration." A sky and two ridges
 * from the title's id, like the web's Artwork: each title still reads apart without an image.
 */
@Composable
fun DrawnScene(seed: String, modifier: Modifier = Modifier) {
    Canvas(modifier) { drawTitleScene(seed) }
}

fun DrawScope.drawTitleScene(seed: String) {
    val tint = tintFor(seed)
    val shape = seed.hashCode()
    val top = lerp(tint, Color.Black, 0.55f)
    val horizon = lerp(tint, Color.White, 0.22f)
    drawRect(Brush.verticalGradient(0f to top, 0.68f to horizon, 1f to horizon, startY = 0f, endY = size.height))
    val glowX = size.width * (0.25f + (Math.floorMod(shape, 50)) / 100f)
    drawRect(Brush.radialGradient(listOf(Color.White.copy(alpha = 0.14f), Color.Transparent), center = Offset(glowX, size.height * 0.62f), radius = size.width * 0.42f))
    for (layer in 0..1) {
        val base = size.height * (0.72f + 0.12f * layer)
        val amp = size.height * (0.09f - 0.02f * layer)
        val phase = shape % 7 + layer * 2.1f
        val p = Path().apply {
            moveTo(0f, size.height)
            val steps = 14
            for (i in 0..steps) {
                val x = size.width * i / steps
                val y = base - amp * (sin(i * 0.9f + phase) * 0.6f + sin(i * 2.3f + phase) * 0.4f)
                lineTo(x, y)
            }
            lineTo(size.width, size.height)
            close()
        }
        drawPath(p, lerp(tint, Color.Black, 0.55f + 0.25f * layer))
    }
}

/*
 * The colour of a title, for the page around it. From the server when it gives one;
 * otherwise measured here from the smallest image, once, and remembered.
 */
private val measured = LruCache<String, Color>(256)

private fun parseHex(hex: String?): Color? = runCatching {
    hex?.let { Color(android.graphics.Color.parseColor(it)) }
}.getOrNull()

private suspend fun measure(context: Context, url: String): Color? {
    measured[url]?.let { return it }
    val request = ImageRequest.Builder(context).data(url).size(Size(32, 18)).allowHardware(false).memoryCacheKey("tint:$url").build()
    val image = SingletonImageLoader.get(context).execute(request).image ?: return null
    val bitmap = image.toBitmap()
    val colour = withContext(Dispatchers.Default) { vivid(bitmap) }
    measured.put(url, colour)
    return colour
}

/** The average of a picture's most coloured pixels, kept dark: a ground, not a highlight. */
private fun vivid(bitmap: Bitmap): Color {
    val w = bitmap.width; val h = bitmap.height
    val pixels = IntArray(w * h)
    bitmap.getPixels(pixels, 0, w, 0, 0, w, h)
    var r = 0f; var g = 0f; var b = 0f; var total = 0f
    for (p in pixels) {
        val pr = (p shr 16 and 255) / 255f; val pg = (p shr 8 and 255) / 255f; val pb = (p and 255) / 255f
        val max = maxOf(pr, pg, pb); val min = minOf(pr, pg, pb)
        val weight = (max - min) * (max - min) + 0.002f
        r += pr * weight; g += pg * weight; b += pb * weight; total += weight
    }
    val c = Color(r / total, g / total, b / total)
    val (_, chroma, hue) = oklch(c)
    return fromOklch(0.32f, chroma.coerceIn(0f, 0.12f), hue)
}

/** The tone of whatever title [art] belongs to; neutral while effects forbid it. */
@Composable
fun rememberTitleColor(id: String?, art: Art?): Color {
    val fx = LocalEffects.current
    val context = LocalContext.current
    val base = LocalServerBase.current
    val given = parseHex(art?.dominant_color)
    // The server's colour is the picture's average, often grey on a colourful film: then the most coloured pixels decide.
    val usable = given?.takeIf { oklch(it).second >= 0.035f }
    var colour by remember(id, art?.url) { mutableStateOf(usable ?: given ?: id?.let { tintFor(it) } ?: Tok.Bg) }
    if (art != null && usable == null && fx.ambient) {
        LaunchedEffect(art.url) {
            artUrl(base, art.url, ArtWidth.Small)?.let { url -> runCatching { measure(context, url) }.getOrNull()?.let { colour = it } }
        }
    }
    return colour
}
