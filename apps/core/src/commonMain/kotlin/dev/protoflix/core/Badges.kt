package dev.protoflix.core

/**
 * A title's technical marks as they are read, in the server's order: the words of the web (`library.ts`), one table for
 * the TV and the phone, which showed the codes themselves (« dolby_vision », 2026-12-23). A code not known yet is
 * left out, as on the web.
 */
fun badgeLabels(codes: List<String>): List<String> = codes.mapNotNull(labels::get).distinct()

/** The mark drawn in gold. */
const val BADGE_4K = "4K UHD"

private val labels = mapOf(
    "2160p" to BADGE_4K,
    "1080p" to "1080p",
    "hdr10" to "HDR10",
    "hdr10plus" to "HDR10",
    "hlg" to "HLG",
    "dolby_vision" to "Dolby Vision",
    "dolby_atmos" to "Dolby Atmos",
    "5.1" to "5.1",
    "7.1" to "7.1",
)
