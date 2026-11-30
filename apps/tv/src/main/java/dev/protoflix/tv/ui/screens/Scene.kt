package dev.protoflix.tv.ui.screens

import android.content.Context
import android.graphics.Bitmap
import androidx.collection.LruCache
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawBehind
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.geometry.toRect
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Paint
import androidx.compose.ui.graphics.drawscope.drawIntoCanvas
import androidx.compose.ui.graphics.Canvas
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.ImageBitmapConfig
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.CanvasDrawScope
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection
import coil3.Image
import coil3.SingletonImageLoader
import coil3.decode.DecodeResult
import coil3.decode.Decoder
import coil3.request.CachePolicy
import coil3.request.ImageRequest
import coil3.request.allowHardware
import coil3.size.Precision
import coil3.size.Scale
import coil3.toBitmap
import dev.protoflix.tv.ui.design.ArtWidth
import dev.protoflix.tv.ui.design.Effects
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.LocalServerBase
import dev.protoflix.tv.ui.design.artUrl
import dev.protoflix.tv.ui.design.drawTitleScene
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.withContext
import kotlin.math.roundToInt

/*
 * Scene: the full-bleed image under a page, with the shades that make text readable on it.
 *
 * On the small GPUs of TV chipsets, full-screen transparent gradients are what costs: three of them
 * per frame took 117 ms a frame on a Mali-G31. So the picture and its shades are composed once, away
 * from the main thread, into one opaque image held in graphics memory. Every frame then draws a single
 * opaque image: the same look, for a fraction of the GPU's time.
 */

/** One full-bleed image of the app: what it shows, and the title it draws a scene for without one. */
data class SceneImage(val seed: String, val url: String?)

/** Where a page needs its shades, in fractions of the scene. */
data class Shade(
    val leftStop: Float = 0.62f,
    val bottom: Float = 0.42f,
    /** A soft pool behind the floors' index, leaving the sky above it clear. */
    val rightIndex: Boolean = false,
    /** The left veil thins toward the top: the page has no text up there, and the picture owns it. */
    val openSky: Boolean = false,
    val aspect: Float = 16f / 9f,
    /** A picture too small or too narrow for the screen becomes a soft wash of its colours, never a stretched blur of pixels. */
    val softSmall: Boolean = false,
)

private val baked = object : LruCache<String, ImageBitmap>(5) {}

private fun sceneUrl(base: String, url: String?, fx: Effects) =
    artUrl(base, url, if (fx.sharpImages) ArtWidth.Large else ArtWidth.Medium)

/**
 * The picture a scene starts from, bounded to the scene's size whatever the server sends. Never kept in
 * memory: it is 3.7 MB of ordinary memory for one use, since the finished scene is what gets remembered.
 */
private fun sceneSource(context: Context, base: String, url: String?, fx: Effects): ImageRequest? {
    val src = sceneUrl(base, url, fx) ?: return null
    val width = if (fx.sharpImages) 1280 else 960
    // Inexact: an image is only ever reduced here, never blown up at decode to cover the size.
    return ImageRequest.Builder(context).data(src).allowHardware(false)
        .size(width, width * 9 / 16).scale(Scale.FILL).precision(Precision.INEXACT)
        .memoryCachePolicy(CachePolicy.DISABLED).build()
}

/** Brings a scene's picture onto the disk for the next press, without decoding it: a press may never come. */
fun fetchSceneAhead(context: Context, base: String, url: String?, fx: Effects) {
    val src = sceneUrl(base, url, fx) ?: return
    SingletonImageLoader.get(context).enqueue(
        ImageRequest.Builder(context).data(src).memoryCachePolicy(CachePolicy.DISABLED).decoderFactory(NoDecoding).build(),
    )
}

private object NoImage : Image {
    override val size = 0L
    override val width = 1
    override val height = 1
    override val shareable = true
    override fun draw(canvas: coil3.Canvas) = Unit
}

private val NoDecoding = Decoder.Factory { result, _, _ ->
    Decoder {
        result.source.close()
        DecodeResult(NoImage, isSampled = false)
    }
}

/** Reduced to its colours, then enlarged by many small steps: each softens the last, where one big step would show blocks. */
private fun softWash(source: Bitmap): Bitmap {
    var wash = Bitmap.createScaledBitmap(source, 40, 22, true)
    while (wash.width < 800) wash = Bitmap.createScaledBitmap(wash, wash.width * 3 / 2, wash.height * 3 / 2, true)
    return wash
}

private suspend fun bake(context: Context, base: String, image: SceneImage, shade: Shade, ground: Color, fx: Effects): ImageBitmap {
    val width = if (fx.sharpImages) 1280 else 960
    val height = (width / shade.aspect).roundToInt()
    val key = "${image.seed}|${image.url}|$width|$height|${ground.value}|$shade"
    baked[key]?.let { return it }

    val source: Bitmap? = sceneSource(context, base, image.url, fx)?.let { request ->
        runCatching { SingletonImageLoader.get(context).execute(request).image?.toBitmap() }.getOrNull()
    }

    return withContext(Dispatchers.Default) {
        val target = ImageBitmap(width, height, if (fx.sharpImages) ImageBitmapConfig.Argb8888 else ImageBitmapConfig.Rgb565, hasAlpha = false)
        val size = Size(width.toFloat(), height.toFloat())
        CanvasDrawScope().draw(Density(1f), LayoutDirection.Ltr, Canvas(target), size) {
            if (source != null) {
                // Cover, cropped from the bottom: never through faces (the web's rule for its hero).
                val tooSmall = shade.softSmall && (source.width < width * 0.6f || source.width < source.height)
                val src = (if (tooSmall) softWash(source) else source).asImageBitmap()
                val scale = maxOf(width.toFloat() / src.width, height.toFloat() / src.height)
                val cropW = (width / scale).roundToInt().coerceAtMost(src.width)
                val cropH = (height / scale).roundToInt().coerceAtMost(src.height)
                drawImage(
                    src,
                    srcOffset = IntOffset((src.width - cropW) / 2, 0),
                    srcSize = IntSize(cropW, cropH),
                    dstSize = IntSize(width, height),
                    filterQuality = FilterQuality.Low, // about 1:1 now: mipmaps would only cost
                )
            } else {
                drawTitleScene(image.seed)
            }
            val left = Brush.horizontalGradient(
                0f to ground.copy(alpha = 0.92f),
                shade.leftStop * 0.42f to ground.copy(alpha = 0.72f),
                shade.leftStop * 0.8f to ground.copy(alpha = 0.3f),
                shade.leftStop to Color.Transparent,
            )
            if (shade.openSky) {
                // Software, once: a layer here costs nothing per frame.
                drawIntoCanvas { canvas ->
                    canvas.saveLayer(size.toRect(), Paint())
                    drawRect(left)
                    drawRect(Brush.verticalGradient(0f to Color.Black.copy(alpha = 0.3f), 0.42f to Color.Black), blendMode = BlendMode.DstIn)
                    canvas.restore()
                }
                // A narrow strip under the rail's icons, which stay readable on the palest sky.
                drawRect(Brush.horizontalGradient(0f to ground.copy(alpha = 0.72f), 0.1f to Color.Transparent))
            } else {
                drawRect(left)
            }
            drawRect(
                Brush.verticalGradient(
                    (1f - shade.bottom) to Color.Transparent,
                    1f - shade.bottom * 0.3f to ground.copy(alpha = 0.86f),
                    1f to ground,
                ),
            )
            if (shade.rightIndex) {
                val r = height * 0.5f
                drawRect(
                    Brush.radialGradient(
                        0f to ground.copy(alpha = 0.86f),
                        0.5f to ground.copy(alpha = 0.66f),
                        1f to Color.Transparent,
                        center = Offset(width.toFloat(), height * 0.5f),
                        radius = r,
                    ),
                )
            }
        }
        // Into graphics memory here, so the first frame that draws it does not pay for the upload.
        val ready = runCatching { target.asAndroidBitmap().copy(Bitmap.Config.HARDWARE, false).asImageBitmap() }.getOrDefault(target)
        baked.put(key, ready)
        ready
    }
}

/**
 * A scene behind a page. It changes only once the new one is ready, so a fast run of the remote
 * passes over titles without flashing or preparing each one.
 */
@Composable
fun Scene(target: SceneImage?, ground: Color, shade: Shade, modifier: Modifier = Modifier, settleMs: Long = 110) {
    val fx = LocalEffects.current
    val context = LocalContext.current
    val base = LocalServerBase.current
    var front by remember { mutableStateOf<ImageBitmap?>(null) }
    var back by remember { mutableStateOf<ImageBitmap?>(null) }
    val mix = remember { Animatable(1f) }

    LaunchedEffect(target, ground, fx.sharpImages) {
        if (target == null) return@LaunchedEffect
        if (front != null) delay(settleMs)
        val next = bake(context, base, target, shade, ground, fx)
        if (next === front) return@LaunchedEffect
        back = front
        front = next
        if (fx.dissolves && back != null) {
            mix.snapTo(0f)
            mix.animateTo(1f, tween(380, easing = LinearEasing))
        } else {
            mix.snapTo(1f)
        }
        back = null
    }

    val drift = if (fx.drift) rememberDrift() else null
    val motion = if (drift != null) Modifier.graphicsLayer {
        val s = drift()
        scaleX = s; scaleY = s
        transformOrigin = TransformOrigin(0.5f, 0f)
    } else Modifier

    // Drawn straight on the canvas: the dissolve touches this draw only, no layer and no recomposition.
    modifier.then(motion).let { m ->
        androidx.compose.foundation.layout.Box(
            m.drawBehind {
                val dst = IntSize(size.width.roundToInt(), size.height.roundToInt())
                val f = front
                if (f == null) {
                    drawRect(ground)
                } else {
                    val a = mix.value
                    val b = back
                    if (b != null && a < 1f) drawImage(b, dstSize = dst, filterQuality = FilterQuality.Low)
                    drawImage(f, dstSize = dst, alpha = a, filterQuality = FilterQuality.Low)
                }
            },
        )
    }
}

/** The web's slow drift: a pull-back over sixteen seconds, one layer, no recomposition. */
@Composable
private fun rememberDrift(): () -> Float {
    val transition = rememberInfiniteTransition(label = "drift")
    val value = transition.animateFloat(1.045f, 1f, infiniteRepeatable(tween(16000, easing = LinearEasing), RepeatMode.Reverse), label = "drift")
    return { value.value }
}
