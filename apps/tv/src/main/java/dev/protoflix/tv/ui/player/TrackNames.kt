package dev.protoflix.tv.ui.player

import android.content.Context
import dev.protoflix.core.api.Track
import dev.protoflix.core.playback.normLanguage
import dev.protoflix.core.playback.trackVariant
import java.util.Locale

/* Track names in the viewer's language: the rules are in core (playback/Tracks.kt), the words in Android's resources. */

fun languageName(code: String?, context: Context): String? {
    val norm = normLanguage(code) ?: return null
    val locale = context.resources.configuration.locales[0]
    val name = Locale.forLanguageTag(norm).getDisplayLanguage(locale)
    return name.ifBlank { norm }.replaceFirstChar { it.uppercase(locale) }
}

/** "Français (VFF)"; the title alone when the file gives no language. */
fun trackName(t: Track, context: Context): String? {
    val language = languageName(t.language, context) ?: return t.label
    val variant = trackVariant(t.label, context.getString(dev.protoflix.tv.R.string.track_commentary)) ?: return language
    return "$language ($variant)"
}
