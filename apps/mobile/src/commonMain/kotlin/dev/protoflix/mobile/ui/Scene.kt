package dev.protoflix.mobile.ui

import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.drawWithCache
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.drawscope.Stroke
import kotlin.math.PI
import kotlin.math.abs
import kotlin.math.min
import kotlin.math.sin

/*
 * Drawn scenes (DESIGN.md: "des scènes dessinées, jamais des visuels de démonstration"), the site's grammar
 * (site/src/art/Scene.tsx) in Compose: a landscape grown from a seed, where a title has no picture. The same title
 * always draws the same scene, and lends its colour to the room ([sceneTone]).
 */

enum class SceneKind { Peaks, Sea, City, Dunes, Forest, Aurora }

/** What a key draws: its seed, its hue (degrees), its kind and its hour (0 night … 1 day). */
data class SceneSeed(val seed: Int, val hue: Float, val kind: SceneKind, val light: Float)

fun sceneSeed(key: String): SceneSeed {
    var h = 0x811C9DC5.toInt()
    for (c in key) h = (h xor c.code) * 0x01000193
    val r = rng(h)
    // Hues of a dark cinema: amber, ember, teal, ink blue, violet, rose; never a flat green.
    val hues = floatArrayOf(28f, 14f, 188f, 214f, 262f, 330f, 40f, 200f)
    val hue = hues[(r() * hues.size).toInt().coerceAtMost(hues.lastIndex)] + (r() - 0.5f) * 16f
    val kind = SceneKind.entries[(r() * SceneKind.entries.size).toInt().coerceAtMost(SceneKind.entries.lastIndex)]
    return SceneSeed(h, hue, kind, 0.18f + r() * 0.42f)
}

/** The colour a scene lends to the room: its lit sky, deep enough for white text over it. */
fun sceneTone(key: String): Color {
    val s = sceneSeed(key)
    return hsl(s.hue - 12f, 0.62f, 0.34f)
}

/** The landscape of [key], filling its box. */
@Composable
fun Scene(key: String, modifier: Modifier = Modifier) {
    val s = sceneSeed(key)
    Box(modifier.drawWithCache {
        val w = size.width
        val h = size.height
        val r = rng(s.seed * 9301 + 49297)
        val light = s.light
        val hue = s.hue
        val horizon = h * when (s.kind) {
            SceneKind.Sea -> 0.58f
            SceneKind.Aurora -> 0.7f
            else -> 0.62f
        }
        val sunX = w * (0.2f + r() * 0.6f)
        val sunR = min(w, h) * (0.06f + r() * 0.07f)
        val sunY = horizon - h * (0.08f + r() * 0.22f) * (0.4f + light)
        val stars = if (light < 0.4f) List(60) { Triple(Offset(r() * w, r() * horizon * 0.85f), 0.4f + r() * 1.3f, 0.25f + r() * 0.6f) } else emptyList()
        val ridges = (0..2).map { i ->
            val amp = h * when (s.kind) {
                SceneKind.Peaks -> 0.3f - i * 0.07f
                SceneKind.Dunes -> 0.08f
                else -> 0.14f - i * 0.03f
            }
            val sharp = when (s.kind) {
                SceneKind.Peaks -> 1f
                SceneKind.Dunes -> 0f
                else -> 0.5f
            }
            ridge(r, w, h, horizon + h * (0.02f + i * 0.09f), amp, sharp) to hsl(hue + 20 + i * 8, (28f - i * 6) / 100f, (18f - i * 5 + light * 10) / 100f)
        }
        val towers = if (s.kind == SceneKind.City) List(22) { i ->
            val bw = w / 22
            val th = h * (0.08f + r() * 0.3f) * (if (i % 7 == 3) 1.6f else 1f)
            Triple(i * bw + r() * 3, bw * (0.7f + r() * 0.35f), th) to List((th / (h / 34)).toInt()) { r() > 0.62f }
        } else emptyList()
        val trees = if (s.kind == SceneKind.Forest) List(40) { Triple(r() * w, 0.5f + r() * 1.1f, r()) } else emptyList()
        // Small boxes (covers, thumbnails) get fewer bands: three glowing ribbons crossing in 160 dp read as a smear.
        val small = min(w, h) < 220 * density
        val bands = if (s.kind == SceneKind.Aurora) List(if (small) 1 else 3) { listOf(h * (0.15f + r() * 0.3f), h * (0.05f + r() * 0.08f), 1 + r() * 2, r() * 6) } else emptyList()

        val sky = Brush.verticalGradient(
            0f to hsl(hue + 10, 0.45f, 0.06f + light * 0.2f),
            horizon / h to hsl(hue - 15, 0.65f, 0.22f + light * 0.35f),
            1f to hsl(hue, 0.4f, 0.08f),
        )
        val glow = hsl(hue - 30, 0.95f, 0.7f)
        val sunHalo = Brush.radialGradient(listOf(hsl(hue - 30, 1f, 0.92f), glow.copy(alpha = 0.9f), glow.copy(alpha = 0f)), Offset(sunX, sunY), sunR * 3.2f)
        val sea = Brush.verticalGradient(listOf(hsl(hue - 10, 0.55f, 0.24f + light * 0.2f), hsl(hue + 20, 0.5f, 0.05f)), horizon, h)
        val fade = Brush.verticalGradient(0.55f to Color.Transparent, 1f to Color.Black.copy(alpha = 0.75f))
        onDrawBehind {
            drawRect(sky)
            stars.forEach { (o, sz, a) -> drawCircle(Color.White.copy(alpha = a), sz * density / 2, o) }
            bands.forEachIndexed { i, (y, a, f, p) ->
                // A smooth curve (a point every 4 dp), drawn three times, wide and faint to narrow and brighter: a glow.
                val steps = (w / (4 * density)).toInt().coerceIn(24, 240)
                val path = Path().apply {
                    moveTo(0f, y + sin(p) * a)
                    for (k in 1..steps) lineTo(k.toFloat() / steps * w, y + sin(k.toFloat() / steps * 2 * PI.toFloat() * f + p) * a)
                }
                val c = hsl(hue + 90 + i * 30, 0.9f, 0.65f)
                val base = min(w, h) * 0.07f
                // Small boxes keep a glow too (a wide faint stroke under a soft core), only fewer bands.
                if (!small) drawPath(path, c.copy(alpha = 0.07f), style = Stroke(base * 2.4f, cap = StrokeCap.Round))
                drawPath(path, c.copy(alpha = if (small) 0.09f else 0.12f), style = Stroke(base * (if (small) 2f else 1.3f), cap = StrokeCap.Round))
                drawPath(path, c.copy(alpha = if (small) 0.14f else 0.18f), style = Stroke(base * (if (small) 0.8f else 0.55f), cap = StrokeCap.Round))
            }
            drawCircle(sunHalo, sunR * 3.2f, Offset(sunX, sunY), alpha = 0.55f + light * 0.4f)
            drawCircle(hsl(hue - 30, 1f, 0.88f), sunR, Offset(sunX, sunY), alpha = 0.92f)
            if (s.kind == SceneKind.Sea) {
                drawRect(sea, Offset(0f, horizon), Size(w, h - horizon))
                for (i in 0 until 14) {
                    val y = horizon + 6 + i * i * (h - horizon) * 0.0045f
                    val half = sunR * (0.6f + i * 0.25f)
                    drawRect(hsl(hue - 30, 1f, 0.85f).copy(alpha = (0.55f - i * 0.035f).coerceAtLeast(0f)), Offset(sunX - half, y), Size(half * 2, 1.5f + i * 0.35f))
                }
            } else {
                ridges.forEach { (p, c) -> drawPath(p, c) }
            }
            towers.forEach { (t, lit) ->
                val (x, tw, th) = t
                val top = horizon + h * 0.06f - th
                drawRect(hsl(hue + 35, 0.25f, 0.07f + light * 0.06f), Offset(x, top), Size(tw, h - top))
                lit.forEachIndexed { k, on ->
                    if (on) drawRect(hsl(hue - 25, 1f, 0.75f).copy(alpha = 0.75f), Offset(x + tw * 0.3f, top + h / 60 + k * (h / 34)), Size(tw * 0.4f, h / 120))
                }
            }
            trees.forEach { (x, sc, l) ->
                val base = horizon + h * (0.1f + l * 0.25f)
                val th = h * 0.12f * sc
                drawPath(Path().apply { moveTo(x, base - th); lineTo(x + th * 0.28f, base); lineTo(x - th * 0.28f, base); close() }, hsl(hue + 40, 0.3f, 0.05f + l * 0.08f))
            }
            drawRect(fade)
        }
    })
}

private fun ridge(r: () -> Float, w: Float, h: Float, base: Float, amp: Float, sharp: Float): Path {
    val f1 = 1 + r() * 2.5f
    val f2 = 3 + r() * 5
    val p1 = r() * 6.28f
    val p2 = r() * 6.28f
    val step = w / 60
    return Path().apply {
        moveTo(0f, base)
        var x = 0f
        while (x <= w + step) {
            val t = x / w
            val y = base - amp * (0.55f + 0.45f * sin(t * f1 * 6.28f + p1)) * (1 - sharp * 0.3f) - amp * sharp * 0.45f * abs(sin(t * f2 * 6.28f + p2))
            lineTo(x, y)
            x += step
        }
        lineTo(w, h)
        lineTo(0f, h)
        close()
    }
}

/** The site's xorshift: the same seed gives the same scene on every device. */
private fun rng(seed: Int): () -> Float {
    var s = if (seed == 0) 1 else seed
    return {
        s = s xor (s shl 13)
        s = s xor (s ushr 17)
        s = s xor (s shl 5)
        ((s.toLong() and 0xFFFFFFFFL) % 100000) / 100000f
    }
}

/** An HSL colour (hue in degrees, saturation and lightness 0…1). */
fun hsl(h: Float, s: Float, l: Float): Color {
    val hue = ((h % 360) + 360) % 360
    val c = (1 - abs(2 * l - 1)) * s
    val x = c * (1 - abs((hue / 60) % 2 - 1))
    val m = l - c / 2
    val (r, g, b) = when {
        hue < 60 -> Triple(c, x, 0f)
        hue < 120 -> Triple(x, c, 0f)
        hue < 180 -> Triple(0f, c, x)
        hue < 240 -> Triple(0f, x, c)
        hue < 300 -> Triple(x, 0f, c)
        else -> Triple(c, 0f, x)
    }
    return Color((r + m).coerceIn(0f, 1f), (g + m).coerceIn(0f, 1f), (b + m).coerceIn(0f, 1f))
}
