package dev.protoflix.tv.ui.player

/** The server profile this app plays under (server/internal/playback/profiles.go). */
const val TV_PROFILE = "androidtv@1"

/** Picture subtitles this app draws from a file sent as it is (PictureSubtitleLayer): the server then leaves them in it. */
internal val PICTURE_SUBTITLES = listOf("pgs", "dvb", "vobsub")

/** What this TV says it plays, as a film's playback says it: the title page's forecast sends the same. */
fun tvCapabilities(caps: dev.protoflix.core.playback.DeviceCaps, without: Set<String> = emptySet()) =
    caps.declare(TV_PROFILE, without).copy(subtitles = PICTURE_SUBTITLES)
