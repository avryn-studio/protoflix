package dev.protoflix.tv.ui.player

import dev.protoflix.core.api.Preferences

/**
 * What the viewer chose in the player during one sitting, kept from an episode to the next (as on the web, chain.ts):
 * the sound's language and the subtitles, put before the account's preferences, and the quality. Forgotten when the player is left, or
 * when a title is opened otherwise than by the next-episode chain.
 */
internal object Sitting {
    private var audioLanguage: String? = null
    /** A language, "" for none; null when not chosen in this sitting. */
    private var subtitleLanguage: String? = null
    /** The quality chosen in the player; null: the one in the settings. */
    var quality: String? = null

    fun choseAudio(language: String?) {
        if (!language.isNullOrBlank()) audioLanguage = language
    }

    fun choseSubtitle(language: String?) {
        subtitleLanguage = language.orEmpty()
    }

    fun clear() {
        audioLanguage = null
        subtitleLanguage = null
        quality = null
    }

    /** The account's preferences with this sitting's choices first. */
    fun over(p: Preferences): Preferences {
        var out = p
        audioLanguage?.let { a -> out = out.copy(audio_languages = listOf(a) + out.audio_languages.filter { it != a }) }
        when (val s = subtitleLanguage) {
            null -> Unit
            "" -> out = out.copy(subtitle_mode = "off")
            else -> out = out.copy(subtitle_mode = if (out.subtitle_mode == "hearing_impaired") "hearing_impaired" else "always",
                subtitle_languages = listOf(s) + out.subtitle_languages.filter { it != s })
        }
        return out
    }
}
