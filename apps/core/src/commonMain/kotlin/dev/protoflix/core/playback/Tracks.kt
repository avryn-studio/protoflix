package dev.protoflix.core.playback

import dev.protoflix.core.api.Preferences
import dev.protoflix.core.api.Track

/*
 * Languages and first tracks: the rules of the web's startTracks.ts and frontend.md §3.8.
 * Tracks carry ISO 639-2 codes as the file labelled them, preferences carry BCP 47. Never compare labels.
 */

private val BIBLIOGRAPHIC = mapOf(
    "fre" to "fr", "fra" to "fr", "eng" to "en", "ger" to "de", "deu" to "de", "spa" to "es", "ita" to "it", "por" to "pt",
    "jpn" to "ja", "chi" to "zh", "zho" to "zh", "kor" to "ko", "dut" to "nl", "nld" to "nl", "rus" to "ru", "ara" to "ar",
    "pol" to "pl", "swe" to "sv", "dan" to "da", "nor" to "no", "fin" to "fi", "tur" to "tr", "cze" to "cs", "ces" to "cs",
    "gre" to "el", "ell" to "el", "hun" to "hu", "ron" to "ro", "rum" to "ro", "hin" to "hi", "heb" to "he", "tha" to "th",
    "ukr" to "uk", "vie" to "vi", "ind" to "id", "cat" to "ca", "bul" to "bg", "hrv" to "hr", "srp" to "sr", "slk" to "sk", "slo" to "sk",
)

/** One form for every language code; null when the file does not say. */
fun normLanguage(code: String?): String? {
    val c = code?.trim()?.lowercase()?.substringBefore('-')?.substringBefore('_') ?: return null
    if (c.isEmpty() || c == "und" || c == "mul" || c == "zxx") return null
    return BIBLIOGRAPHIC[c] ?: c
}

fun sameLanguage(a: String?, b: String?): Boolean {
    val x = normLanguage(a) ?: return false
    return x == normLanguage(b)
}

/* The one name of each codec and track, the same as on the web (lib/codecs.ts, lib/library.ts). */

private val CODECS = mapOf(
    "h264" to "H.264", "hevc" to "HEVC", "h265" to "HEVC", "av1" to "AV1", "vp9" to "VP9", "mpeg2video" to "MPEG-2",
    "aac" to "AAC", "ac3" to "Dolby Digital", "eac3" to "Dolby Digital Plus", "truehd" to "Dolby TrueHD", "dts" to "DTS",
    "flac" to "FLAC", "opus" to "Opus", "mp3" to "MP3", "vorbis" to "Vorbis",
)
private val DTS_FORMS = listOf(
    Regex("hd.?ma|master", RegexOption.IGNORE_CASE) to "DTS-HD MA",
    Regex("""x\b|dts:?x""", RegexOption.IGNORE_CASE) to "DTS:X",
    Regex("hd.?hra|high res", RegexOption.IGNORE_CASE) to "DTS-HD HRA",
)
private val VARIANT = Regex("""\b(VFF|VFQ|VFI|VF2|VOSTFR|VOST|VO|VF|AD)\b""", RegexOption.IGNORE_CASE)
private val COMMENTARY = Regex("comment", RegexOption.IGNORE_CASE)

fun codecName(codec: String?, profile: String? = null): String {
    val c = codec?.lowercase() ?: return ""
    if (c == "dts" && profile != null) return DTS_FORMS.firstOrNull { it.first.containsMatchIn(profile) }?.second ?: "DTS"
    return CODECS[c] ?: c.uppercase()
}

/** Channels as people say them: 5.1, 7.1, 2.0. */
fun channelsName(layout: String?, channels: Int?): String = when {
    !layout.isNullOrBlank() -> layout.replace("(side)", "").replace("stereo", "2.0").replace("mono", "1.0")
    channels == null || channels <= 0 -> ""
    else -> when (channels) { 1 -> "1.0"; 2 -> "2.0"; 6 -> "5.1"; 8 -> "7.1"; else -> "$channels ch" }
}

/** "Dolby Digital Plus Atmos 5.1". */
fun audioDetail(t: Track): String {
    val atmos = if (t.profile?.contains("atmos", ignoreCase = true) == true) "Atmos" else ""
    return listOf(codecName(t.codec, t.profile), atmos, channelsName(t.channel_layout, t.channels)).filter { it.isNotEmpty() }.joinToString(" ")
}

/** What a track's title adds to its language, and only that: VFF, VFQ, VO; the rest of a title is noise. */
fun trackVariant(label: String?, commentary: String): String? {
    if (label == null) return null
    if (COMMENTARY.containsMatchIn(label)) return commentary
    return VARIANT.find(label)?.groupValues?.get(1)?.uppercase()
}

/** What the player reports it is playing, in the same words. */
fun playedAudioName(mime: String?, channels: Int): String {
    val name = when (mime?.substringAfter('/')) {
        "mp4a-latm" -> "AAC"; "ac3" -> "Dolby Digital"; "eac3" -> "Dolby Digital Plus"; "eac3-joc" -> "Dolby Digital Plus Atmos"
        "true-hd" -> "Dolby TrueHD"; "vnd.dts" -> "DTS"; "vnd.dts.hd" -> "DTS-HD"; "flac" -> "FLAC"; "opus" -> "Opus"; "mpeg" -> "MP3"; "vorbis" -> "Vorbis"
        else -> mime?.substringAfter('/')?.uppercase().orEmpty()
    }
    return listOf(name, channelsName(null, channels)).filter { it.isNotEmpty() }.joinToString(" ")
}

fun playedVideoName(mime: String?): String = when (mime?.substringAfter('/')) {
    "hevc", "dolby-vision" -> "HEVC"; "avc" -> "H.264"; "av01" -> "AV1"; "x-vnd.on2.vp9" -> "VP9"
    else -> mime?.substringAfter('/')?.uppercase().orEmpty()
}

data class StartTracks(val audio: Track?, val subtitle: Track?)

/** The first tracks of a file, from the account's preferences. */
fun pickTracks(audio: List<Track>, subtitles: List<Track>, prefs: Preferences): StartTracks {
    var a: Track? = null
    for (lang in prefs.audio_languages) {
        a = audio.firstOrNull { sameLanguage(it.language, lang) }
        if (a != null) break
    }
    if (a == null) a = audio.firstOrNull { it.default } ?: audio.firstOrNull()
    val spoken = normLanguage(a?.language)

    // Among tracks of one language, text before image: an image track must be burnt in, a cost.
    fun best(list: List<Track>) = list.firstOrNull { it.subtitle_format != "bitmap" } ?: list.firstOrNull()
    // A file that does not say what is spoken: the translation of the lines written in its picture (ADR 0069), in a language of the account.
    val forced = best(subtitles.filter { it.forced && normLanguage(it.language) == spoken })
        ?: (prefs.subtitle_languages + prefs.audio_languages).takeIf { spoken == null }
            ?.firstNotNullOfOrNull { lang -> subtitles.firstOrNull { it.forced && it.translated && sameLanguage(it.language, lang) } }

    val sub = when (prefs.subtitle_mode) {
        "off" -> null
        "forced_only" -> forced
        else -> {
            val sdh = prefs.subtitle_mode == "hearing_impaired"
            var chosen: Track? = null
            for (lang in prefs.subtitle_languages) {
                if (normLanguage(lang) == spoken) { chosen = forced; break }
                val same = subtitles.filter { sameLanguage(it.language, lang) && !it.forced }
                chosen = best(if (sdh) same.filter { it.hearing_impaired }.ifEmpty { same } else same.filter { !it.hearing_impaired }.ifEmpty { same })
                if (chosen != null) break
            }
            chosen ?: forced
        }
    }
    return StartTracks(a, sub)
}

/* Subtitles: WebVTT read here, so an extraction still running can be fetched again without touching playback. */

data class Cue(val startMs: Long, val endMs: Long, val text: String, val band: Band? = null)

/** A translation drawn on a black band over the line it stands for (ADR 0069): fractions of the film's picture, the bottom counted from below. */
data class Band(val bottom: Float, val center: Float, val width: Float, val height: Float) {
    /** The most it may take, so as to stay centred and inside the picture. */
    val room: Float get() = 2 * minOf(center, 1 - center)
}

/** A band comes a little before the line it hides and leaves a little after: the line is never seen. */
private const val BAND_MORE_MS = 80L

private val BAND = Regex("""^<c[^>]*\.band(\d{3})\b""")
private val LINE = Regex("""\bline:([\d.]+)%""")
private val POSITION = Regex("""\bposition:([\d.]+)%""")
private val SIZE = Regex("""\bsize:([\d.]+)%""")

/** Where a band goes: the cue's own settings, and its height (in thousandths) from the class of its text. */
private fun bandOf(settings: String, text: String): Band? {
    fun percent(r: Regex) = r.find(settings)?.groupValues?.get(1)?.toFloatOrNull()?.div(100)
    val height = BAND.find(text)?.groupValues?.get(1)?.toFloat() ?: return null
    val bottom = percent(LINE) ?: return null
    return Band(1 - bottom, percent(POSITION) ?: 0.5f, percent(SIZE) ?: 0.6f, height / 1000)
}

private val TIME = Regex("""(?:(\d+):)?(\d{2}):(\d{2})[.,](\d{3})""")
private val TAG = Regex("""</?[^>]+>""")

private fun parseTime(s: String): Long? {
    val m = TIME.find(s) ?: return null
    val (h, min, sec, ms) = m.destructured
    return (h.ifEmpty { "0" }.toLong() * 3600 + min.toLong() * 60 + sec.toLong()) * 1000 + ms.toLong()
}

fun parseVtt(body: String): List<Cue> {
    val cues = ArrayList<Cue>()
    val lines = body.replace("\r\n", "\n").split('\n')
    var i = 0
    while (i < lines.size) {
        val line = lines[i]
        val arrow = line.indexOf("-->")
        if (arrow < 0) { i++; continue }
        val start = parseTime(line.substring(0, arrow))
        val end = parseTime(line.substring(arrow + 3))
        i++
        val text = StringBuilder()
        val band = if (i < lines.size) bandOf(line, lines[i]) else null
        while (i < lines.size && lines[i].isNotBlank()) {
            if (text.isNotEmpty()) text.append('\n')
            text.append(lines[i].replace(TAG, "").replace("&amp;", "&").replace("&lt;", "<").replace("&gt;", ">").replace("&nbsp;", " "))
            i++
        }
        if (start != null && end != null && text.isNotEmpty()) {
            val more = if (band != null) BAND_MORE_MS else 0
            cues.add(Cue(maxOf(start - more, 0), end + more, text.toString(), band))
        }
    }
    cues.sortBy { it.startMs }
    return cues
}

/** The line to show at a time, by bisection: this runs four times a second through the whole film. */
/** How long to wait before asking [cueAt] again: until a line comes or goes, and never long, for a jump or a pause. */
fun cueWait(cues: List<Cue>, ms: Long): Long {
    var low = 0; var high = cues.size
    while (low < high) { // the first line that ends after now
        val mid = (low + high) ushr 1
        if (cues[mid].endMs <= ms) low = mid + 1 else high = mid
    }
    val next = cues.getOrNull(low)?.let { if (it.startMs > ms) it.startMs else it.endMs } ?: return 200
    return (next - ms).coerceIn(20, 200)
}

fun cueAt(cues: List<Cue>, ms: Long): Cue? {
    var low = 0; var high = cues.lastIndex
    while (low <= high) {
        val mid = (low + high) ushr 1
        val c = cues[mid]
        when {
            ms < c.startMs -> high = mid - 1
            ms >= c.endMs -> low = mid + 1
            else -> return c
        }
    }
    return null
}
