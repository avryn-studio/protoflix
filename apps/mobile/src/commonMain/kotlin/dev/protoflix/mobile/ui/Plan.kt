package dev.protoflix.mobile.ui

import dev.protoflix.core.api.PlanReason
import dev.protoflix.mobile.res.Res
import dev.protoflix.mobile.res.reason_file_arriving
import dev.protoflix.mobile.res.reason_not_arrived
import dev.protoflix.mobile.res.plan_direct
import dev.protoflix.mobile.res.plan_direct_detail
import dev.protoflix.mobile.res.plan_remux
import dev.protoflix.mobile.res.plan_remux_detail
import dev.protoflix.mobile.res.plan_transcode
import dev.protoflix.mobile.res.plan_transcode_detail
import dev.protoflix.mobile.res.reason_audio_channels
import dev.protoflix.mobile.res.reason_audio_codec
import dev.protoflix.mobile.res.reason_audio_object
import dev.protoflix.mobile.res.reason_audio_track
import dev.protoflix.mobile.res.reason_bitrate
import dev.protoflix.mobile.res.reason_burn
import dev.protoflix.mobile.res.reason_burn_unavailable
import dev.protoflix.mobile.res.reason_container
import dev.protoflix.mobile.res.reason_hdr_mapped
import dev.protoflix.mobile.res.reason_hdr_unavailable
import dev.protoflix.mobile.res.reason_interlaced
import dev.protoflix.mobile.res.reason_refused_by_device
import dev.protoflix.mobile.res.reason_limited
import dev.protoflix.mobile.res.reason_other
import dev.protoflix.mobile.res.reason_policy
import dev.protoflix.mobile.res.reason_profile
import dev.protoflix.mobile.res.reason_quality
import dev.protoflix.mobile.res.reason_sub_converted
import dev.protoflix.mobile.res.reason_sub_style
import dev.protoflix.mobile.res.reason_sub_unsupported
import dev.protoflix.mobile.res.reason_video_codec
import dev.protoflix.mobile.res.reason_video_profile
import dev.protoflix.mobile.res.reason_video_size
import dev.protoflix.mobile.res.reason_server_slow
import org.jetbrains.compose.resources.StringResource

/* The plan of a playback in words: shown by the player and by the administration's playback list. */

/** What the server does with the file: its name and what it means, for the mode of a plan. */
fun modeText(mode: String): Pair<StringResource, StringResource> = when (mode) {
    "direct_play" -> Res.string.plan_direct to Res.string.plan_direct_detail
    "remux", "direct_stream" -> Res.string.plan_remux to Res.string.plan_remux_detail
    else -> Res.string.plan_transcode to Res.string.plan_transcode_detail
}

/** One of the server's reasons, in the app's words (the codes are stable; an unknown one is said as such). */
fun reasonText(r: PlanReason): StringResource = when (r.code) {
    "file_arriving" -> Res.string.reason_file_arriving
    "not_arrived_yet" -> Res.string.reason_not_arrived
    "audio_channels_unsupported" -> Res.string.reason_audio_channels
    "audio_codec_unsupported" -> Res.string.reason_audio_codec
    "audio_object_metadata_dropped" -> Res.string.reason_audio_object
    "audio_track_selection" -> Res.string.reason_audio_track
    "client_profile_fallback" -> Res.string.reason_profile
    "container_unsupported" -> Res.string.reason_container
    "hdr_tone_mapped" -> Res.string.reason_hdr_mapped
    "hdr_tonemap_unavailable", "hdr_unsupported" -> Res.string.reason_hdr_unavailable
    "output_limited_by_server" -> Res.string.reason_limited
    "server_too_slow" -> Res.string.reason_server_slow
    "subtitle_burn_in_required" -> Res.string.reason_burn
    "subtitle_burn_in_unavailable" -> Res.string.reason_burn_unavailable
    "subtitle_converted" -> Res.string.reason_sub_converted
    "subtitle_not_yet_supported" -> Res.string.reason_sub_unsupported
    "subtitle_style_lost" -> Res.string.reason_sub_style
    "video_codec_unsupported" -> Res.string.reason_video_codec
    "video_profile_unsupported" -> Res.string.reason_video_profile
    "video_resolution_exceeds_limit" -> Res.string.reason_video_size
    "video_interlaced" -> Res.string.reason_interlaced
    "video_refused_by_device" -> Res.string.reason_refused_by_device
    "bitrate_exceeds_limit" -> Res.string.reason_bitrate
    "user_requested_quality" -> Res.string.reason_quality
    "user_policy_limit" -> Res.string.reason_policy
    else -> Res.string.reason_other
}

/** A reason in words, with its number where it has one ("Pas encore téléchargé : lecture à 12 min"). */
@androidx.compose.runtime.Composable
fun reasonLine(r: PlanReason): String {
    if (r.code == "not_arrived_yet") {
        val ms = ((r.params as? kotlinx.serialization.json.JsonObject)?.get("reachable_ms") as? kotlinx.serialization.json.JsonPrimitive)?.content?.toLongOrNull() ?: 0L
        return org.jetbrains.compose.resources.stringResource(Res.string.reason_not_arrived, (ms / 60_000).toInt())
    }
    return org.jetbrains.compose.resources.stringResource(reasonText(r))
}
