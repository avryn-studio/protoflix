package dev.protoflix.mobile.ui

import androidx.compose.animation.core.Animatable
import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.requiredSize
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
import androidx.compose.ui.graphics.BlendMode
import androidx.compose.ui.graphics.BlurEffect
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.ColorFilter
import androidx.compose.ui.graphics.CompositingStrategy
import androidx.compose.ui.graphics.TileMode
import androidx.compose.ui.graphics.TransformOrigin
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import coil3.compose.AsyncImage
import kotlinx.coroutines.delay

/*
 * Lights down, as on the TV (apps/tv/.../player/Curtain.kt): the title alone on black until its picture really
 * comes, at its place. The mark comes into focus like a lens, the title's colour breathes behind it, a thin line
 * advances, and the curtain lifts on a picture already there. Nothing of the video's arrival is seen, nor the
 * screen turning: the player turns to landscape under it.
 */

/** How long the curtain holds at least, so an opening is seen and not flashed. */
const val CURTAIN_HOLD_MS = 1100L

/** True once [ready] has come and the curtain has held long enough; it stays true (a later stall is not a curtain). */
@Composable
fun rememberCurtainLifted(ready: Boolean, holdMs: Long = CURTAIN_HOLD_MS): Boolean {
    var held by remember { mutableStateOf(false) }
    var lifted by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) {
        delay(holdMs)
        held = true
    }
    LaunchedEffect(ready, held) { if (ready && held) lifted = true }
    return lifted
}

/**
 * The curtain over a player. [logo] is the title's drawn name, shown as the mark (in white when too dark); without it
 * the [title] is the mark. [over] names the series of an episode, [under] says which one.
 */
@Composable
fun Curtain(
    lifted: Boolean,
    key: String,
    backdrop: String?,
    logo: String?,
    title: String?,
    over: String? = null,
    under: String? = null,
    modifier: Modifier = Modifier,
    /** False: nothing loads here (a film playing on a TV), the title rises above the middle and no line runs. */
    waiting: Boolean = true,
) {
    val lift = remember { Animatable(0f) }
    var gone by remember { mutableStateOf(false) }
    LaunchedEffect(lifted) {
        if (lifted) {
            lift.animateTo(1f, tween(800, easing = CubicBezierEasing(0.22f, 1f, 0.36f, 1f)))
            gone = true
        }
    }
    if (gone) return
    val tone by rememberTone(backdrop, key)

    BoxWithConstraints(
        modifier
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
        // The title's picture, far behind: a memory of the page just left.
        if (backdrop != null) {
            AsyncImage(backdrop, null, Modifier.fillMaxSize().graphicsLayer { alpha = 0.22f }, contentScale = androidx.compose.ui.layout.ContentScale.Crop)
            // A vignette as wide as the screen's longer side: no edge of a disc shows, upright or lying down.
            Box(
                Modifier.fillMaxSize().drawWithCache {
                    val brush = Brush.radialGradient(
                        0f to Color.Black.copy(alpha = 0.25f), 0.6f to Color.Black.copy(alpha = 0.7f), 1f to Color.Black.copy(alpha = 0.92f),
                        center = Offset(size.width / 2, size.height / 2), radius = maxOf(size.width, size.height) * 0.75f,
                    )
                    onDrawBehind { drawRect(brush) }
                },
            )
        }
        Aura(tone, maxOf(maxWidth, maxHeight) * 0.9f)
        Column(
            Modifier.fillMaxWidth().padding(horizontal = 40.dp).offset(y = if (waiting) 0.dp else -maxHeight * 0.24f),
            horizontalAlignment = Alignment.CenterHorizontally,
            verticalArrangement = Arrangement.spacedBy(Tok.Sp2),
        ) {
            if (over != null) Rising(160) { T(over.uppercase(), Type.Label, Tok.TextSecondary, maxLines = 1) }
            Lens {
                if (logo != null) {
                    val dark = rememberLogoDark(logo)
                    AsyncImage(
                        logo, title, Modifier.width(260.dp).height(96.dp),
                        colorFilter = if (dark) ColorFilter.tint(Color.White, BlendMode.SrcIn) else null,
                    )
                } else if (title != null) {
                    T(title, Type.Display.copy(textAlign = TextAlign.Center), maxLines = 3)
                }
            }
            if (logo != null && title != null && over != null) Rising(320) { T(title, Type.Body, Tok.TextSecondary, maxLines = 1) }
            if (under != null) Rising(380) { T(under, Type.Caption, Tok.TextMuted, maxLines = 1) }
            Spacer(Modifier.height(Tok.Sp3))
            if (waiting) Rising(440) { LoadingLine(lifted, tone) }
        }
    }
}

/** The title's colour, breathing: one soft disc scaled in its layer, drawn once. */
@Composable
private fun Aura(tone: Color, size: androidx.compose.ui.unit.Dp) {
    val transition = rememberInfiniteTransition(label = "aura")
    val breath by transition.animateFloat(0f, 1f, infiniteRepeatable(tween(2600), RepeatMode.Reverse), label = "aura")
    Box(
        Modifier
            // Its full size whatever the screen's height: squeezed, its circle would show an edge.
            .requiredSize(size)
            .graphicsLayer {
                val s = 0.86f + 0.2f * breath
                scaleX = s
                scaleY = s
                alpha = 0.5f + 0.5f * breath
            }
            .drawWithCache {
                val brush = Brush.radialGradient(
                    0f to tone.copy(alpha = 0.55f), 0.35f to tone.copy(alpha = 0.26f), 0.7f to tone.copy(alpha = 0.06f), 1f to Color.Transparent,
                    center = Offset(this.size.width / 2, this.size.height / 2), radius = this.size.width / 2,
                )
                onDrawBehind { drawRect(brush) }
            },
    )
}

/** Comes into focus, from a blur where the platform draws one (Android 12 and later). */
@Composable
private fun Lens(content: @Composable () -> Unit) {
    val p = remember { Animatable(0f) }
    LaunchedEffect(Unit) { p.animateTo(1f, tween(1300, delayMillis = 120, easing = Motion.Cine)) }
    Box(
        Modifier.graphicsLayer {
            val v = p.value
            alpha = v
            val s = 1.14f - 0.14f * v
            scaleX = s
            scaleY = s
            val r = (1f - v) * 16f * density
            renderEffect = if (r > 0.5f) BlurEffect(r, r, TileMode.Decal) else null
        },
        contentAlignment = Alignment.Center,
    ) { content() }
}

@Composable
private fun Rising(delayMs: Int, content: @Composable () -> Unit) {
    val p = remember { Animatable(0f) }
    LaunchedEffect(Unit) { p.animateTo(1f, tween(700, delayMillis = delayMs, easing = Motion.Cine)) }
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
        if (done) p.animateTo(1f, tween(300)) else p.animateTo(0.88f, tween(7000, easing = CubicBezierEasing(0.1f, 0.7f, 0.2f, 1f)))
    }
    // The tone is deep (lightness 0.32, made for white text over it): the line takes it lit, to read on black.
    val lit = remember(tone) { tone.copy(red = (tone.red * 1.9f).coerceAtMost(1f), green = (tone.green * 1.9f).coerceAtMost(1f), blue = (tone.blue * 1.9f).coerceAtMost(1f)) }
    Box(Modifier.width(180.dp).height(3.dp).clip(Tok.RPill).background(Color.White.copy(alpha = 0.14f))) {
        Box(
            Modifier
                .fillMaxSize()
                .graphicsLayer {
                    scaleX = p.value
                    transformOrigin = TransformOrigin(0f, 0.5f)
                }
                .background(lit),
        )
    }
}
