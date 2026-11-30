package dev.protoflix.tv.ui.design

import androidx.compose.runtime.Immutable
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.lerp
import kotlin.math.atan2
import kotlin.math.cbrt
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.pow
import kotlin.math.sin

/*
 * "La couleur vient du titre." The same derivation as the web (index.css):
 *   --tone      oklch(from ambient 0.55 clamp(0.09, c, 0.17) h)
 *   --tone-mark oklch(from ambient 0.72 clamp(0.09, c, 0.16) h)
 *   --page-tint color-mix(in oklab, bg 92%, ambient)
 */
@Immutable
data class Tone(val fill: Color, val mark: Color, val ground: Color) {
    companion object {
        val Neutral = Tone(Tok.ToneNeutral, Tok.ToneMarkNeutral, Tok.Bg)

        fun of(ambient: Color): Tone {
            val (l, c, h) = oklch(ambient)
            if (c < 0.012f && l < 0.1f) return Neutral
            // A picture nearly without colour must not get an invented one: the clamp would turn grey into purple.
            if (c < 0.035f) return Neutral.copy(ground = lerp(Tok.Bg, ambient, 0.08f))
            return Tone(
                fill = fromOklch(0.55f, c.coerceIn(0.09f, 0.17f), h),
                mark = fromOklch(0.72f, c.coerceIn(0.09f, 0.16f), h),
                ground = lerp(Tok.Bg, ambient, 0.08f),
            )
        }
    }
}

val LocalTone = compositionLocalOf { Tone.Neutral }

/** A title's colour when its image gives none: the web's tintFor (hash of the id, hsl(h 38% 26%)). */
fun tintFor(id: String): Color {
    var hash = 0
    for (ch in id) hash = (hash * 31 + ch.code)
    val hue = ((Math.floorMod(hash, 360) + 18) % 360).toFloat()
    return Color.hsl(hue, 0.38f, 0.26f)
}

private fun linear(c: Float) = if (c <= 0.04045f) c / 12.92f else ((c + 0.055f) / 1.055f).pow(2.4f)
private fun gamma(c: Float) = if (c <= 0.0031308f) 12.92f * c else 1.055f * c.pow(1f / 2.4f) - 0.055f

fun oklch(color: Color): Triple<Float, Float, Float> {
    val r = linear(color.red); val g = linear(color.green); val b = linear(color.blue)
    val l = cbrt(0.4122214708f * r + 0.5363325363f * g + 0.0514459929f * b)
    val m = cbrt(0.2119034982f * r + 0.6806995451f * g + 0.1073969566f * b)
    val s = cbrt(0.0883024619f * r + 0.2817188376f * g + 0.6299787005f * b)
    val L = 0.2104542553f * l + 0.7936177850f * m - 0.0040720468f * s
    val a = 1.9779984951f * l - 2.4285922050f * m + 0.4505937099f * s
    val bb = 0.0259040371f * l + 0.7827717662f * m - 0.8086757660f * s
    return Triple(L, hypot(a, bb), atan2(bb, a))
}

fun fromOklch(L: Float, c: Float, h: Float): Color {
    val a = c * cos(h); val b = c * sin(h)
    val l = (L + 0.3963377774f * a + 0.2158037573f * b).pow(3)
    val m = (L - 0.1055613458f * a - 0.0638541728f * b).pow(3)
    val s = (L - 0.0894841775f * a - 1.2914855480f * b).pow(3)
    val r = 4.0767416621f * l - 3.3077115913f * m + 0.2309699292f * s
    val g = -1.2684380046f * l + 2.6097574011f * m - 0.3413193965f * s
    val bl = -0.0041960863f * l - 0.7034186147f * m + 1.7076147010f * s
    return Color(gamma(r.coerceIn(0f, 1f)), gamma(g.coerceIn(0f, 1f)), gamma(bl.coerceIn(0f, 1f)))
}
