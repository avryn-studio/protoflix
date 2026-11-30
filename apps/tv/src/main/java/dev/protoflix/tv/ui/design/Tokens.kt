package dev.protoflix.tv.ui.design

import androidx.compose.animation.core.CubicBezierEasing
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.PathParser
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.addPathNodes
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.tv.R

/*
 * The web client's tokens (web/src/styles/tokens.css), one for one, at TV scale.
 * The whole app is laid out in units of one pixel at 1920×1080 (see Scale in AppRoot),
 * the size the web is checked at: a value here reads like the same value in the web's CSS.
 */
object Tok {
    val Bg = Color(0xFF0A0A0B)
    val BgElevated = Color(0xFF0F0F10)
    val Surface1 = Color(0xFF141416)
    val Surface2 = Color(0xFF19191B)
    val Surface3 = Color(0xFF212124)
    val SurfaceHover = Color(0xFF29292C)
    val FloatBg = Color(0xFF1C1C1F)

    val BorderSubtle = Color.White.copy(alpha = 0.06f)
    val Border = Color.White.copy(alpha = 0.1f)
    val BorderStrong = Color.White.copy(alpha = 0.18f)

    val Text = Color(0xFFF5F5F6)
    val TextSecondary = Color(0xFFC9C9CD)
    val TextMuted = Color(0xFFA3A3AA)
    val TextDim = Color(0xFF8A8A91)
    val OnContrast = Bg

    val Accent = Color(0xFFE8142C)
    val ToneNeutral = Color(0xFF34343A)
    val ToneMarkNeutral = Color(0xFFD4D4D8)

    val Gold = Color(0xFFF5B623)
    val Success = Color(0xFF2FCA7D)
    val Warning = Color(0xFFF2A93B)
    val Danger = Color(0xFFFF4D5E)
    val DangerFill = Color(0xFFD22F40)
    val Info = Color(0xFF5AA2FF)

    val HueMovies = Color(0xFFFF5A5F)
    val HueSeries = Color(0xFF7C8CFF)
    val HuePersonal = Color(0xFF2FCA7D)
    val HueTv = Color(0xFF17B8A6)

    /* The focus ring: a gap in the ground's colour, then the mark. Reads from three metres. */
    val RingGap = 4.dp
    val RingWidth = 4.dp
    /** What a focused element needs around it: the ring, and the growth of a large card. A list leaves it at its edges. */
    val RingRoom = 16.dp

    /* Safe margins of a TV picture. */
    val SafeX = 64.dp
    val SafeY = 40.dp
    val RailWidth = 96.dp
    val PageStart = 128.dp

    val RSm = RoundedCornerShape(8.dp)
    val RMd = RoundedCornerShape(12.dp)
    val RLg = RoundedCornerShape(18.dp)
    val RXl = RoundedCornerShape(22.dp)
    val RPill = RoundedCornerShape(999.dp)

    val EaseCine = CubicBezierEasing(0.16f, 1f, 0.3f, 1f)
    val EaseOut = CubicBezierEasing(0.22f, 1f, 0.36f, 1f)
    val EaseIn = CubicBezierEasing(0.4f, 0f, 1f, 1f)
    const val DurFast = 140
    const val Dur = 240
    const val DurEnter = 560
}

val Geist = FontFamily(
    Font(R.font.geist_regular, FontWeight.Normal),
    Font(R.font.geist_medium, FontWeight.Medium),
    Font(R.font.geist_semibold, FontWeight.SemiBold),
    Font(R.font.geist_bold, FontWeight.Bold),
)

/* One scale for the whole app; nothing below 20 is read from a sofa. */
object Type {
    private val base = TextStyle(fontFamily = Geist, color = Tok.Text)
    val Display = base.copy(fontSize = 68.sp, lineHeight = 72.sp, fontWeight = FontWeight.Normal, letterSpacing = 6.sp)
    val H1 = base.copy(fontSize = 48.sp, lineHeight = 56.sp, fontWeight = FontWeight.SemiBold, letterSpacing = (-0.4).sp)
    val H2 = base.copy(fontSize = 30.sp, lineHeight = 38.sp, fontWeight = FontWeight.SemiBold)
    val Title = base.copy(fontSize = 26.sp, lineHeight = 32.sp, fontWeight = FontWeight.SemiBold)
    val Body = base.copy(fontSize = 25.sp, lineHeight = 37.sp)
    val Meta = base.copy(fontSize = 25.sp, lineHeight = 32.sp, fontWeight = FontWeight.Medium)
    val Label = base.copy(fontSize = 23.sp, lineHeight = 30.sp, fontWeight = FontWeight.Medium)
    val Small = base.copy(fontSize = 21.sp, lineHeight = 28.sp)
    val Badge = base.copy(fontSize = 18.sp, lineHeight = 22.sp, fontWeight = FontWeight.SemiBold)
    val Numbers = Small.copy(fontFeatureSettings = "tnum")
}

/** A Lucide icon: stroke only, 24 box, round caps, as the web draws them. */
internal fun lucide(path: String): ImageVector =
    ImageVector.Builder(defaultWidth = 24.dp, defaultHeight = 24.dp, viewportWidth = 24f, viewportHeight = 24f)
        .addPath(
            pathData = addPathNodes(path),
            stroke = SolidColor(Color.White),
            strokeLineWidth = 2f,
            strokeLineCap = StrokeCap.Round,
            strokeLineJoin = StrokeJoin.Round,
        )
        .build()

val Dp.half: Dp get() = this / 2
