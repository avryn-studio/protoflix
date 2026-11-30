package dev.protoflix.tv.ui.player

import android.os.Build
import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.BlurEffect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.TileMode
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import dev.protoflix.tv.ui.design.LocalEffects
import dev.protoflix.tv.ui.design.T
import dev.protoflix.tv.ui.design.Tok
import dev.protoflix.tv.ui.design.Type
import dev.protoflix.tv.ui.screens.Scene
import dev.protoflix.tv.ui.screens.SceneImage
import dev.protoflix.tv.ui.screens.Shade
import kotlinx.coroutines.delay

/*
 * Lights down, as on the site: the title alone on black until its picture really comes. The mark comes
 * into focus like a lens, its colour breathes behind it, a thin line advances, and the curtain lifts on a
 * picture already at its shape. Nothing of the video's arrival is ever seen.
 *
 * What it costs follows the effects: "Léger" is a plain black page with the mark and the line, which is
 * enough to know what is opening; "Mise en scène" adds the title's picture far behind and the lens's blur.
 */

/** How long the curtain holds at least, so an opening is seen and not flashed. */
const val CURTAIN_HOLD_MS = 1100L

private val CurtainShade = Shade(leftStop = 0f, bottom = 0f)

@Composable
fun Curtain(
    lifted: Boolean,
    tone: Color,
    backdrop: SceneImage? = null,
    over: String? = null,
    title: String? = null,
    note: String? = null,
    under: String? = null,
    mark: @Composable () -> Unit,
) {
    val fx = LocalEffects.current
    val lift = remember { Animatable(0f) }
    var gone by remember { mutableStateOf(false) }
    LaunchedEffect(lifted) {
        if (lifted) {
            lift.animateTo(1f, tween(if (fx.dissolves) 800 else 0, easing = androidx.compose.animation.core.CubicBezierEasing(0.22f, 1f, 0.36f, 1f)))
            gone = true
        } else {
            gone = false
            lift.snapTo(0f)
        }
    }
    if (gone) return

    Box(
        Modifier
            .fillMaxSize()
            .graphicsLayer {
                alpha = 1f - lift.value
                val s = 1f + 0.05f * lift.value
                scaleX = s
                scaleY = s
                compositingStrategy = CompositingStrategy.ModulateAlpha
            }
            .background(Color.Black),
        contentAlignment = Alignment.Center,
    ) {
        if (fx.flourish && backdrop?.url != null) {
            Scene(backdrop, Color.Black, CurtainShade, Modifier.fillMaxSize().graphicsLayer { alpha = 0.26f }, settleMs = 0)
        }
        if (fx.dissolves) Aura(tone)
        Column(Modifier.padding(horizontal = 160.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp)) {
            Lens { mark() }
            Spacer(Modifier.height(10.dp))
            if (over != null) Rising(240) { T(over.uppercase(), Type.Label, Tok.TextSecondary, maxLines = 1) }
            if (title != null) Rising(360) { T(title, Type.H2.copy(textAlign = TextAlign.Center), maxLines = 2) }
            if (under != null) Rising(420) { T(under, Type.Label, Tok.TextSecondary, maxLines = 1) }
            Spacer(Modifier.height(8.dp))
            Rising(460) { LoadingLine(lifted, tone) }
            if (note != null) T(note, Type.Small, Tok.TextMuted, maxLines = 2)
        }
    }
}

/** The title's colour, breathing: one soft disc moved in its layer, drawn once. */
@Composable
private fun Aura(tone: Color) {
    val transition = rememberInfiniteTransition(label = "aura")
    val breath by transition.animateFloat(0f, 1f, infiniteRepeatable(tween(2600), RepeatMode.Reverse), label = "aura")
    Box(
        Modifier
            .size(900.dp)
            .graphicsLayer {
                val s = 0.86f + 0.2f * breath
                scaleX = s
                scaleY = s
                alpha = 0.5f + 0.5f * breath
            }
            .drawWithCache {
                val brush = Brush.radialGradient(0f to tone.copy(alpha = 0.42f), 0.35f to tone.copy(alpha = 0.22f), 0.7f to tone.copy(alpha = 0.05f), 1f to Color.Transparent, center = Offset(size.width / 2, size.height / 2), radius = size.width / 2)
                onDrawBehind { drawCircle(brush) }
            },
    )
}

/** Comes into focus. The blur needs Android 12, and is part of "Mise en scène". */
@Composable
private fun Lens(content: @Composable () -> Unit) {
    val fx = LocalEffects.current
    val p = remember { Animatable(if (fx.dissolves) 0f else 1f) }
    LaunchedEffect(Unit) { p.animateTo(1f, tween(if (fx.dissolves) 1300 else 0, delayMillis = 120, easing = Tok.EaseCine)) }
    val blur = fx.flourish && Build.VERSION.SDK_INT >= Build.VERSION_CODES.S
    Box(
        Modifier.graphicsLayer {
            val v = p.value
            alpha = v
            val s = 1.14f - 0.14f * v
            scaleX = s
            scaleY = s
            if (blur) {
                val r = (1f - v) * 16f * density
                renderEffect = if (r > 0.5f) BlurEffect(r, r, TileMode.Decal) else null
            }
        },
    ) { content() }
}

@Composable
private fun Rising(delayMs: Int, content: @Composable () -> Unit) {
    val fx = LocalEffects.current
    val p = remember { Animatable(if (fx.dissolves) 0f else 1f) }
    LaunchedEffect(Unit) { p.animateTo(1f, tween(if (fx.dissolves) 700 else 0, delayMillis = delayMs, easing = Tok.EaseCine)) }
    Box(
        Modifier.graphicsLayer {
            alpha = p.value
            translationY = (1f - p.value) * 14f * density
        },
    ) { content() }
}

/** Advances quickly, then slowly, while the stream gets ready; completes the moment it is. */
@Composable
private fun LoadingLine(done: Boolean, tone: Color) {
    val p = remember { Animatable(0f) }
    LaunchedEffect(done) {
        if (done) p.animateTo(1f, tween(300)) else p.animateTo(0.88f, tween(7000, easing = androidx.compose.animation.core.CubicBezierEasing(0.1f, 0.7f, 0.2f, 1f)))
    }
    Box(Modifier.width(260.dp).height(3.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.14f))) {
        Box(
            Modifier
                .fillMaxSize()
                .graphicsLayer {
                    scaleX = p.value
                    transformOrigin = TransformOrigin(0f, 0.5f)
                }
                .background(tone),
        )
    }
}

/** A stream catching up, once the picture is there: a turning arc in the title's colour, and what is happening. */
@Composable
fun Preparing(tone: Color, label: String?, modifier: Modifier = Modifier) {
    // Half a second of grace: a short stall shows nothing.
    var shown by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(500)
        shown = true
    }
    if (!shown) return
    val transition = rememberInfiniteTransition(label = "spin")
    val turn by transition.animateFloat(0f, 360f, infiniteRepeatable(tween(900, easing = LinearEasing)), label = "spin")
    Column(modifier, horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Canvas(Modifier.size(64.dp).graphicsLayer { rotationZ = turn }) {
            val stroke = 5.dp.toPx()
            drawArc(
                Brush.sweepGradient(0f to Color.Transparent, 0.75f to tone),
                startAngle = 0f, sweepAngle = 300f, useCenter = false,
                style = Stroke(stroke, cap = StrokeCap.Round),
            )
        }
        if (label != null) T(label, Type.Label, Tok.TextSecondary, maxLines = 1)
    }
}
