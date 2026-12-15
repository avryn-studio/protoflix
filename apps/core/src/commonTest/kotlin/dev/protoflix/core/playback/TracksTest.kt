package dev.protoflix.core.playback

import dev.protoflix.core.api.Preferences
import dev.protoflix.core.api.Track
import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertNull

class TracksTest {
    private fun audio(id: String, lang: String?, default: Boolean = false) = Track(id = id, kind = "audio", language = lang, default = default)
    private fun sub(id: String, lang: String?, forced: Boolean = false, format: String = "text", sdh: Boolean = false) =
        Track(id = id, kind = "subtitle", language = lang, forced = forced, subtitle_format = format, hearing_impaired = sdh)

    @Test
    fun namesAreTheWebsOnes() {
        assertEquals("Dolby Digital Plus Atmos 5.1", audioDetail(Track(id = "a", codec = "eac3", profile = "Dolby Digital Plus + Dolby Atmos", channel_layout = "5.1(side)")))
        assertEquals("DTS 5.1", audioDetail(Track(id = "a", codec = "dts", channels = 6)))
        assertEquals("DTS-HD MA 7.1", audioDetail(Track(id = "a", codec = "dts", profile = "DTS-HD MA", channel_layout = "7.1")))
        assertEquals("VFF", trackVariant("VFF : French", "commentaire"))
        assertEquals("VO", trackVariant("VO : English", "commentaire"))
        assertEquals("commentaire", trackVariant("Director's commentary", "commentaire"))
        assertNull(trackVariant("FR Forced : SRT", "commentaire"))
        assertEquals("Dolby Digital Plus Atmos 5.1", playedAudioName("audio/eac3-joc", 6))
        assertEquals("HEVC", playedVideoName("video/dolby-vision"))
    }

    @Test
    fun languagesAreOneForm() {
        assertEquals("fr", normLanguage("fre"))
        assertEquals("fr", normLanguage("fra"))
        assertEquals("fr", normLanguage("fr"))
        assertEquals("pt", normLanguage("pt-BR"))
        assertNull(normLanguage("und"))
        assertNull(normLanguage(""))
    }

    @Test
    fun audioFollowsPreferenceThenTheFilesDefault() {
        val tracks = listOf(audio("a1", "eng", default = true), audio("a2", "fre"))
        assertEquals("a2", pickTracks(tracks, emptyList(), Preferences(audio_languages = listOf("fr"))).audio?.id)
        assertEquals("a1", pickTracks(tracks, emptyList(), Preferences(audio_languages = listOf("ja"))).audio?.id)
    }

    @Test
    fun forcedOnlyMatchesTheSpokenLanguage() {
        val a = listOf(audio("a1", "fre", default = true))
        val s = listOf(sub("s1", "eng", forced = true), sub("s2", "fre", forced = true))
        assertEquals("s2", pickTracks(a, s, Preferences(subtitle_mode = "forced_only")).subtitle?.id)
    }

    @Test
    fun alwaysSkipsTheSpokenLanguageAndPrefersText() {
        val a = listOf(audio("a1", "eng", default = true))
        val s = listOf(sub("s1", "fre", format = "bitmap"), sub("s2", "fre"), sub("s3", "eng"))
        assertEquals("s2", pickTracks(a, s, Preferences(subtitle_mode = "always", subtitle_languages = listOf("fr"))).subtitle?.id)
        assertNull(pickTracks(a, s, Preferences(subtitle_mode = "always", subtitle_languages = listOf("en"))).subtitle)
        assertNull(pickTracks(a, s, Preferences(subtitle_mode = "off", subtitle_languages = listOf("fr"))).subtitle)
    }

    @Test
    fun hearingImpairedPrefersSdh() {
        val a = listOf(audio("a1", "eng", default = true))
        val s = listOf(sub("s1", "fre"), sub("s2", "fre", sdh = true))
        assertEquals("s2", pickTracks(a, s, Preferences(subtitle_mode = "hearing_impaired", subtitle_languages = listOf("fr"))).subtitle?.id)
        assertEquals("s1", pickTracks(a, s, Preferences(subtitle_mode = "always", subtitle_languages = listOf("fr"))).subtitle?.id)
    }

    @Test
    fun translatedLetteringShowsWhenTheSpokenLanguageIsUnknown() {
        val a = listOf(audio("a1", "und", default = true))
        val s = listOf(sub("s1", "eng", forced = true), sub("s2", "fre", forced = true).copy(translated = true))
        val fr = Preferences(audio_languages = listOf("fr"), subtitle_languages = listOf("fr"))
        assertEquals("s2", pickTracks(a, s, fr.copy(subtitle_mode = "always")).subtitle?.id)
        assertEquals("s2", pickTracks(a, s, fr.copy(subtitle_mode = "forced_only")).subtitle?.id)
        assertNull(pickTracks(a, s, fr.copy(subtitle_mode = "off")).subtitle)
    }

    @Test
    fun aTranslationSaysWhereItsBandGoes() {
        val cue = parseVtt("WEBVTT\n\n00:00:02.000 --> 00:00:04.500 line:94.2%,end position:50.0%,center size:40.0% align:center\n<c.bg_black.band084>Où vont-ils ?</c>\n").single()
        assertEquals("Où vont-ils ?", cue.text)
        val band = cue.band!!
        assertEquals(0.058f, band.bottom, 0.0001f)
        assertEquals(0.5f, band.center, 0.0001f)
        assertEquals(0.4f, band.width, 0.0001f)
        assertEquals(0.084f, band.height, 0.0001f)
        assertEquals(1f, band.room, 0.0001f)
        // A little before the line it hides, and a little after.
        assertEquals(1_920, cue.startMs)
        assertEquals(4_580, cue.endMs)
    }

    @Test
    fun theNextLookFallsOnTheLine() {
        val cues = listOf(Cue(1_000, 2_000, "a"), Cue(2_000, 3_000, "b"))
        assertEquals(200, cueWait(cues, 0))
        assertEquals(50, cueWait(cues, 950))
        assertEquals(100, cueWait(cues, 1_900))
        assertEquals(20, cueWait(cues, 2_995))
        assertEquals(200, cueWait(cues, 9_000))
        assertEquals(200, cueWait(emptyList(), 0))
    }

    @Test
    fun vttIsReadAndFound() {
        val cues = parseVtt(
            """
            WEBVTT

            1
            00:00:01.000 --> 00:00:02.500
            <i>Bonjour</i>

            00:01:00.000 --> 00:01:02.000 align:middle
            Deux
            lignes &amp; plus
            """.trimIndent(),
        )
        assertEquals(2, cues.size)
        assertEquals("Bonjour", cues[0].text)
        assertEquals("Deux\nlignes & plus", cues[1].text)
        assertEquals("Bonjour", cueAt(cues, 1500)?.text)
        assertNull(cueAt(cues, 2500))
        assertNull(cueAt(cues, 30_000))
        assertEquals(60_000L, cueAt(cues, 61_000)?.startMs)
    }
}
