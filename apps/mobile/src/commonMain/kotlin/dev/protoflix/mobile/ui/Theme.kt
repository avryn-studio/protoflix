package dev.protoflix.mobile.ui

import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.staticCompositionLocalOf
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.geist_bold
import dev.protoflix.mobile.res.geist_medium
import dev.protoflix.mobile.res.geist_regular
import dev.protoflix.mobile.res.geist_semibold
import org.jetbrains.compose.resources.Font

/*
 * The web client's tokens (web/src/styles/tokens.css), one for one. On a phone one dp is one CSS pixel:
 * a value here reads like the same value in the web's CSS, which also lays itself out for phones.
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
    val ToneMark = Color(0xFFD4D4D8)

    val Gold = Color(0xFFF5B623)
    val Success = Color(0xFF2FCA7D)
    val Warning = Color(0xFFF2A93B)
    val Danger = Color(0xFFFF4D5E)
    val Info = Color(0xFF5AA2FF)

    val HueMovies = Color(0xFFFF5A5F)
    val HueSeries = Color(0xFF7C8CFF)

    val Sp1 = 4.dp
    val Sp2 = 8.dp
    val Sp3 = 12.dp
    val Sp4 = 16.dp
    val Sp5 = 20.dp
    val Sp6 = 24.dp
    val Sp8 = 32.dp
    val Sp10 = 40.dp

    /** The page's side margin on a phone. */
    val Gutter = 16.dp

    val RSm = RoundedCornerShape(6.dp)
    val RMd = RoundedCornerShape(10.dp)
    val RLg = RoundedCornerShape(14.dp)
    val RXl = RoundedCornerShape(18.dp)
    val RPill = RoundedCornerShape(999.dp)

    const val DurFast = 140
    const val Dur = 240

    /** A card's corner, and its soft depth: offset down, blurred, never a coloured halo. */
    val RCard = RoundedCornerShape(16.dp)
    val RHero = RoundedCornerShape(22.dp)
}

/** The web's motion (tokens.css): one house curve, fast to start and long to land. */
object Motion {
    val Cine = androidx.compose.animation.core.CubicBezierEasing(0.16f, 1f, 0.3f, 1f)
    val Out = androidx.compose.animation.core.CubicBezierEasing(0.22f, 1f, 0.36f, 1f)
    val In = androidx.compose.animation.core.CubicBezierEasing(0.4f, 0f, 1f, 1f)
    const val Fast = 140
    const val Normal = 240
    const val Enter = 560
    const val Slow = 700
    /** Between two items of a cascade. */
    const val Step = 50
}

/** Geist, the web's face, from the app's resources. */
@Composable
fun geist() = FontFamily(
    Font(Res.font.geist_regular, FontWeight.Normal),
    Font(Res.font.geist_medium, FontWeight.Medium),
    Font(Res.font.geist_semibold, FontWeight.SemiBold),
    Font(Res.font.geist_bold, FontWeight.Bold),
)

val LocalFont = staticCompositionLocalOf<FontFamily> { FontFamily.Default }

/** The web's type scale: --fs-3xs 10 … --fs-2xl 32. */
object Type {
    /** The room's title: one per screen, the work's name at full strength. */
    val Hero = TextStyle(fontSize = 40.sp, lineHeight = 42.sp, fontWeight = FontWeight.Bold, letterSpacing = (-1.4).sp)
    val Display = TextStyle(fontSize = 32.sp, lineHeight = 36.sp, fontWeight = FontWeight.Bold, letterSpacing = (-0.9).sp)
    val Title = TextStyle(fontSize = 24.sp, lineHeight = 30.sp, fontWeight = FontWeight.SemiBold, letterSpacing = (-0.3).sp)
    val Heading = TextStyle(fontSize = 20.sp, lineHeight = 26.sp, fontWeight = FontWeight.SemiBold, letterSpacing = (-0.3).sp)
    /** A row's name on a browsing screen: bolder than a heading, tight. */
    val Section = TextStyle(fontSize = 19.sp, lineHeight = 24.sp, fontWeight = FontWeight.Bold, letterSpacing = (-0.4).sp)
    val Large = TextStyle(fontSize = 17.sp, lineHeight = 24.sp, fontWeight = FontWeight.Medium)
    val Body = TextStyle(fontSize = 15.sp, lineHeight = 22.sp)
    val Label = TextStyle(fontSize = 14.sp, lineHeight = 20.sp, fontWeight = FontWeight.Medium)
    val Small = TextStyle(fontSize = 13.sp, lineHeight = 18.sp)
    val Caption = TextStyle(fontSize = 12.sp, lineHeight = 16.sp)
    val Tiny = TextStyle(fontSize = 10.sp, lineHeight = 14.sp, fontWeight = FontWeight.SemiBold, letterSpacing = 0.6.sp)
}
