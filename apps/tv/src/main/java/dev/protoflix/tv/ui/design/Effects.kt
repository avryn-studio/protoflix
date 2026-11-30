package dev.protoflix.tv.ui.design

import android.app.ActivityManager
import android.content.Context
import android.provider.Settings
import androidx.compose.runtime.Immutable
import androidx.compose.runtime.compositionLocalOf

/*
 * What the interface may spend, as one value read by every component.
 * Each effect is named for what the viewer sees, and each can be turned off alone.
 * Nothing is tied to a screen: turning off "drift" removes it everywhere at once.
 */
@Immutable
data class Effects(
    /** Cross-dissolves between scenes (the hero, a title opening). Off: a clean cut. */
    val dissolves: Boolean = true,
    /** The very slow camera drift over a scene holding the screen. */
    val drift: Boolean = true,
    /** The page takes on the colour of the title under focus. */
    val ambient: Boolean = true,
    /** Cards grow under focus, and the strip opens with a glide rather than a jump. */
    val focusMotion: Boolean = true,
    /** Scenes at full definition (1280 wide, 32-bit colour) instead of 960 wide in 16-bit colour. */
    val sharpImages: Boolean = true,
    /** The staging of a title: its picture behind the opening curtain, the lens's blur, the glow under the controls. */
    val flourish: Boolean = true,
) {
    /** Duration of a motion, 0 when motion is off. */
    fun dur(ms: Int, on: Boolean = focusMotion) = if (on) ms else 0
}

enum class EffectsPreset { Auto, Cinema, Balanced, Light, Custom }

object EffectsPolicy {
    val Cinema = Effects()
    val Balanced = Effects(drift = false, flourish = false)
    val Light = Effects(dissolves = false, drift = false, ambient = false, focusMotion = false, sharpImages = false, flourish = false)

    /** What "Auto" resolves to here, and why: chosen from the memory the device really has. */
    fun auto(context: Context): EffectsPreset {
        val am = context.getSystemService(Context.ACTIVITY_SERVICE) as ActivityManager
        val info = ActivityManager.MemoryInfo().also(am::getMemoryInfo)
        val gb = info.totalMem / (1024.0 * 1024 * 1024)
        return when {
            am.isLowRamDevice || gb < 1.6 -> EffectsPreset.Light
            gb < 3.5 -> EffectsPreset.Balanced
            else -> EffectsPreset.Cinema
        }
    }

    /** The system's "remove animations" wins over any preset. */
    fun systemMotionOff(context: Context): Boolean =
        Settings.Global.getFloat(context.contentResolver, Settings.Global.ANIMATOR_DURATION_SCALE, 1f) == 0f

    fun of(preset: EffectsPreset, custom: Effects, context: Context): Effects {
        val base = when (preset) {
            EffectsPreset.Auto -> of(auto(context), custom, context)
            EffectsPreset.Cinema -> Cinema
            EffectsPreset.Balanced -> Balanced
            EffectsPreset.Light -> Light
            EffectsPreset.Custom -> custom
        }
        return if (systemMotionOff(context)) base.copy(dissolves = false, drift = false, focusMotion = false, flourish = false) else base
    }
}

val LocalEffects = compositionLocalOf { Effects() }
