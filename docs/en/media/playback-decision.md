<!-- translated from docs/media/playback-decision.md sha256:b95f3f7a8d898452b82123290d98a59872ff58c3c17bc1d7230714404547c26f -->

# Playback decision engine

> **Status: batches 3a, 4a, 4b, subtitles and the Pixel 6 hardware pipeline implemented (2026-11-06).** `internal/playback.Decide` computes the full plan, with all the reasons, and everything it decides is carried out: direct play, remux, audio transcoding, software video encoding. An impossible plan carries `blocked` (`hdr_tonemap_unavailable`, `no_compatible_plan`, `transcoder_unavailable`). Interim deviations:
> - **HDR**: an HDR film that the client cannot display is refused (`hdr_tonemap_unavailable`): no tone mapping until it has been validated (phase 5, §6).
> - The profiles are in Go (`internal/playback/profiles.go`), not yet in a declarative format.
> - **All their rules are `experimental`**, because the compatibility bench does not exist. They decide by default (`PROTOFLIX_PLAYBACK_EXPERIMENTAL=true`), otherwise nothing would be playable. The plan says so (`support: experimental`).
> - **Text subtitles** (2026-11-06): embedded in the file, served as WebVTT separately from the picture (`sidecar_webvtt`), with all tracks available without a new session. The picture and the sound do not change. Bitmap, formats that FFmpeg does not convert, or a server without FFmpeg: `subtitle_not_yet_supported` (new code), playback unchanged. Files placed next to the film: same tracks, converted by the server without FFmpeg, action `convert` (`naming.md` §8). **Burn-in** (2026-11-06): a chosen bitmap track (PGS, VobSub, DVB) forces the video to be re-encoded (`burn_in`, `subtitle_burn_in_required`), only if it is requested. With no encoder, or on an HDR video (no tone mapping): playback without it, reason `subtitle_burn_in_unavailable`, parameter `cause` (`no_encoder`, `hdr_video`, `no_video`). ASS: conversion with loss of styling. **Since 2026-12-10**, an ASS/SSA track of the file that comes with its fonts (attachments) is burned in by libass, styles and fonts included (`burn_in`, `subtitle_burn_in_required` with `format: ass`, fonts in `tracks[].fonts`), when the server's FFmpeg has libass; otherwise styling is lost as before.
> - The `webm` container is not distinguished from `matroska` by the analysis: a WebM file is therefore remuxed.
> - Deciding by frame rate remains to be done. The server capabilities come down to two flags: `CanConvert` (FFmpeg found), `CanEncodeVideo` (libx264 passed its start-up test). Resources are managed at run time: `resources_exhausted`, with no automatic degradation.

Related decisions: [ADR 0010](../adr/0010-moteur-media-ffmpeg.md) (FFmpeg engine), [ADR 0011](../adr/0011-protocoles-de-livraison.md) (delivery protocols). The HTTP negotiation contract is described in `api/openapi.yaml`; this document describes the logic that produces its response.

## 1. Role

The engine receives a playback request and produces a **Playback Plan**: a typed, deterministic object that can be inspected and tested without FFmpeg or a database. It starts nothing. The Session Manager then carries out the plan: it serves the file as is or hands a job to the Transcoding Engine.

Rules:

- **Pure function.** Same inputs, same plan. No reading of the clock, the disk or the network in the engine; that data arrives as input.
- **No conditions in the HTTP handlers.** The handler validates the request, builds the inputs and calls the engine.
- **Every compromise has a reason**, in the form of a stable code (§6). A plan with no reason is a full Direct Play.
- **Original quality is the default.** Having a transcoder is never a reason to transcode.

## 2. Inputs

| Input | Source | Reliability |
|---|---|---|
| Technical description of the version and its tracks | Stored ffprobe analysis (`media_files`, `media_streams`) | Reliable if the analysis is up to date (analyser version and file fingerprint) |
| Normalised client capabilities | Known profile + client declaration (§3) | **Not reliable**: validated and bounded |
| Request preferences | Audio track, subtitles, maximum quality, start position | Validated (existing track identifiers, bounds) |
| Account policy | Maximum bitrate and resolution (including maximum remote quality), transcoding allowed, age limit (ADR 0009) | Server side, authoritative |
| Network context | Local / remote (source address after resolving trusted proxies), configured limit | Estimate; never a guaranteed measurement |
| Server capabilities | Encoders, decoders, filters at `validated` level, or `experimental` if allowed; instant availability from the Resource Manager | From capability tests, not from mere detection |

The engine **never** receives a file path: it handles file and track identifiers. Resolution to a path happens in `storage`, at execution time.

## 3. Representing client capabilities

### 3.1 The problem

A "device × codec × profile × level × bit depth × container × protocol" matrix is unmanageable if each device is a hand-written row, and dangerous if what the client declares is trusted blindly.

### 3.2 Chosen model

1. **Named, versioned profiles** maintained in the repository (`server/internal/device/profiles/`, declarative format), by client family and not by device model: `web-chromium@1`, `web-firefox@1`, `web-safari@1`, `conservative@1`. Each profile lists **capability rules**:
   - accepted delivery containers (`mp4`, `webm`, `hls-fmp4`…);
   - per video codec: profiles, maximum level, bit depth, chroma subsampling, maximum resolution and frame rate, HDR formats;
   - per audio codec: maximum channels, sample rates;
   - subtitle formats rendered by the client (`webvtt`, and possibly others);
   - recommended maximum bitrate.
   Each rule carries a level `validated`, `experimental` or `untested`, taken from the [compatibility matrix](compatibility-matrix.md). By default, the engine only uses `validated`. `experimental` can be turned on by the administrator. `untested` is never used for a decision.
2. **Client declaration.** The client sends the profile name it claims and, optionally, the result of local probes (on the web: `MediaSource.isTypeSupported`, `MediaCapabilities.decodingInfo`, `canPlayType`). The server validates the schema, bounds the values and ignores unknown keys.
3. **Cautious intersection.** Effective capability = known profile ∩ client declaration. A declaration can **remove** a capability (the browser says it does not decode HEVC), never **add** one that is absent from the validated profile. Exception: a "custom profile" mode reserved for the administrator, logged.
4. **Conservative fallback.** Missing or unknown profile, or invalid declaration: `conservative@1` (H.264 High ≤ level 4.1, 8-bit, 4:2:0, ≤ 1080p; AAC-LC stereo; HLS fMP4; WebVTT or burnt-in subtitles). The plan then carries the reason `client_profile_fallback`.
5. **Versioning.** The plan records the profile and version used (`web-chromium@1`) so that the diagnostics of a past session remain interpretable after the profiles have been updated.

### 3.3 Why this stays manageable

- The number of profiles grows with the **families of decoding engines**, not with devices.
- Fine variants (profile, level, bit depth) are **rule attributes**, not new rows.
- Client probes correct locally (driver, OS, setting) without widening what has been validated.
- The test bench produces the support levels. A profile only changes together with the test results that justify it.

## 4. Algorithm

Overall order of preference: **Direct Play > Remux (Direct Stream) > partial transcoding (audio and/or subtitles only) > video transcoding**. The decision is made **per track**, and the overall mode follows from the combination.

```mermaid
flowchart TD
    A[Playback request] --> B[Validate the request<br/>and the chosen tracks]
    B --> C[Effective capabilities =<br/>known profile ∩ declaration]
    C --> D[Apply the user<br/>and network policy]
    D --> E{Video: codec, profile,<br/>level, bit depth, HDR,<br/>resolution, bitrate OK?}
    E -- yes --> EV[Video: copy]
    E -- no --> ET[Video: transcode<br/>+ reasons]
    EV --> F{Chosen audio decodable?}
    ET --> F
    F -- yes --> FA[Audio: copy]
    F -- no --> FT[Audio: transcode<br/>+ reasons]
    FA --> G{Chosen subtitle}
    FT --> G
    G -- none / client rendering possible --> GS[Subtitle: copy or extract]
    G -- text conversion possible --> GC[Subtitle: convert]
    G -- bitmap not rendered by client --> GB[Subtitle: burn-in<br/>⇒ video: transcode]
    GS --> H{Source container<br/>deliverable as is?}
    GC --> H
    GB --> H
    H -- yes, all tracks copy --> DP[Mode: direct_play<br/>HTTP Range]
    H -- no, all tracks copy --> RX[Mode: remux<br/>HLS fMP4]
    H -- at least one track transcode --> TC[Mode: transcode<br/>HLS fMP4]
    TC --> R{Server resources<br/>available?}
    R -- no --> X[Refusal: resources_exhausted<br/>or allowed degradation]
    R -- yes --> P[Playback Plan]
    DP --> P
    RX --> P
```

Details:

1. **Video.** Copy if all the conditions are true: codec, profile, level, bit depth, chroma, HDR format and resolution accepted by the effective capabilities; track bitrate under the effective limit (the minimum of the user policy, the configured network limit and the requested quality). Otherwise, transcode, with one reason per violated condition (and not only the first).
2. **Audio.** Copy if codec, channels and sample rate are accepted. Otherwise transcode **this track only**, keeping the number of channels if the target allows it (for example multichannel AAC), otherwise downmix with the reason `audio_channels_unsupported`.
3. **Subtitles.** See §5. Burn-in forces video transcoding.
4. **Container.** Direct Play only if the original container can be delivered as is to the client **and** all the retained tracks are `copy` **and** the tracks not retained cause no known playback problem. Otherwise remux to HLS fMP4.
5. **Overall mode.** `direct_play` if everything is `copy` in the original container; `remux` if everything is `copy` but the container changes; `transcode` if at least one track is re-encoded. The plan states the granularity (`partial: true` if the video is copied).
6. **Resources.** For `transcode`, the engine consults an availability snapshot supplied as input. If there is no capacity: refusal `resources_exhausted`, or degradation (lower resolution) only if the policy allows it. This choice is written into the plan.
7. **No silent loop.** If no plan is possible (codec that FFmpeg cannot decode, corrupt track), refusal with a stable error code (`no_compatible_plan`, `media_unreadable`).

## 5. Subtitles

| Situation | Action | Cost | Reason |
|---|---|---|---|
| No subtitle, or subtitle turned off | nothing | none | — |
| Text track (SRT, WebVTT) | `extract` + conversion to WebVTT served separately | low, no video re-encoding | `subtitle_converted` (if the format changes) |
| Styled text track (ASS/SSA), client that does not render ASS | conversion to WebVTT **with loss of styling** and a burn-in option | low or high | `subtitle_style_lost` or `subtitle_burn_in_required` |
| Bitmap track (PGS, VobSub, DVB) and client without bitmap rendering | `burn-in` | **high**: forces video transcoding | `subtitle_burn_in_required` |
| External subtitle (file alongside) | same logic, depending on the format | — | — |

Order of preference:

1. rendering by the client;
2. extraction or conversion without touching the video;
3. burn-in only as a last resort.

Burn-in is always visible in the diagnostics as a cause of transcoding. For ASS, the current rule (2026-12-10): burn-in when the file attaches fonts (a typeset release: signs, karaoke, positions), loss of styling otherwise. The account can change it: the **Styled subtitles** preference (`burn_styled_subtitles`, on by default, approved by the owner on 2026-12-10), on the account page of the web and the phone. Off, ASS goes as WebVTT and the picture is left as it is.

The web renders WebVTT through `<track>` or through the player's rendering engine; rendering ASS or PGS in the browser (third-party JavaScript libraries) is a future option, not planned for V1.

## 6. HDR and colour

- The formats are distinct: `hdr10`, `hdr10plus`, `hlg`, `dolby_vision` with **profile** (5, 7, 8.1, 8.2, 8.4…) and base layer compatibility. The analysis stores primaries, transfer, matrix and range for each video track.
- **HDR Direct Play** only if the client's effective capability includes that format **and** that profile.
- **Dolby Vision:**
  - profile 8.1: the base layer is HDR10. If the client does not handle DV but handles HDR10, the stream can be served as HDR10, losing the dynamic metadata (reason `hdr_dynamic_metadata_dropped`). Feasibility by copy (without re-encoding) **to be verified** on the bench.
  - profile 5: no compatible base layer. Without client support, tone mapping is mandatory. Since 2026-11-11, ProtoFlix's tone filter reshapes the signal using each frame's RPU, and outputs the same picture as libplacebo (`engine/ffmpeg/README.md`, step F). The server transcodes it when its FFmpeg has this filter (`ToneFilterDoVi`), and refuses it otherwise (`hdr_tonemap_unavailable`).
  - profile 7 (dual layer): not supported in V1 except Direct Play to a client that handles it.
  - **No generic DV conversion.**
- **HDR kept** (step B of `engine/ffmpeg/PLAN.md`): an HDR10 video, or Dolby Vision on an HDR10 base, that has to be transcoded goes out as **HEVC Main 10 HDR10** when the client declares 10-bit HEVC and HDR10 (`keep_hdr` in the track), and the server's card can run this pipeline (`KeepsHDR10`, checked at start-up, metadata included). No reason of its own: the track says what forced the transcoding. Otherwise, or with a burnt-in image subtitle, the tones are mapped.
- **HEVC output** (step C): when the server's card can do HEVC (`EncodesHEVC`) and the client plays 8-bit HEVC Main, a transcoded video goes out as HEVC instead of H.264 (`hevc` in the track), at the same bitrate, and without the hardware encoder penalty when choosing the size under a bitrate limit.
- **HDR → SDR tone mapping** (reason `hdr_tonemap_required`): only with a (filter, backend) pair at `validated` level for that source format. Otherwise an explicit refusal `hdr_tonemap_unavailable` rather than a picture with wrong colours.
- SDR → SDR transcoding keeps the original primaries, transfer, matrix and range; a signalling error is a blocking bug.

## 7. Audio

- Never re-encode a track that the client decodes.
- The number of channels is preserved if the target allows it; a downmix carries the reason `audio_channels_unsupported`.
- **Passthrough (AC-3, E-AC-3, DTS, TrueHD, Atmos):** from a browser, the server **promises no passthrough**. The browser decodes or refuses; bitstream output to an amplifier depends on the OS and the hardware, outside the server's control. Native clients will be able to declare a passthrough capability, to be tested per device.
- Atmos: object metadata kept only when copying (`copy`); any re-encoding loses it (reason `audio_object_metadata_dropped`).

## 8. Reason codes (stable)

The codes are a contract: added, never renamed. The readable text is produced by the client from the code (i18n), with structured parameters.

| Code | Meaning | Parameters |
|---|---|---|
| `container_unsupported` | The original container cannot be delivered as is | `container` |
| `file_arriving` | The file is still downloading: it goes through the server (HLS), which does not read beyond what has arrived (ADR 0048) | — |
| `not_arrived_yet` | The requested position has not been downloaded yet: playback starts from the last safe point (ADR 0048) | `reachable_ms` |
| `video_codec_unsupported` | Video codec the client cannot decode | `codec` |
| `video_profile_unsupported` | Profile, level, bit depth or chroma outside capability | `profile`, `level`, `bit_depth`, `chroma` |
| `video_resolution_exceeds_limit` | Resolution above the effective limit | `width`, `height`, `limit` |
| `video_framerate_unsupported` | Frame rate not accepted | `fps` |
| `bitrate_exceeds_limit` | Bitrate above the limit (network, policy or chosen quality) | `bitrate`, `limit`, `limit_source` |
| `hdr_unsupported` / `hdr_tonemap_required` | HDR format not handled, tone mapping required | `hdr_format`, `dv_profile` |
| `hdr_tonemap_unavailable` | No validated tone mapping pipeline | `hdr_format` |
| `hdr_dynamic_metadata_dropped` | Dynamic metadata lost | `hdr_format` |
| `audio_codec_unsupported` | Audio codec that cannot be decoded | `codec` |
| `audio_channels_unsupported` | Downmix required | `channels`, `max_channels` |
| `audio_object_metadata_dropped` | Object metadata (Atmos) lost | — |
| `subtitle_converted` | Subtitle converted to another format, with no known loss | `from`, `to` |
| `subtitle_style_lost` | Conversion with loss of styling | `from`, `to` |
| `subtitle_burn_in_required` | Burn-in, a cause of video transcoding | `format` |
| `user_policy_limit` | Limit imposed by the user's or profile's policy | `policy` |
| `user_requested_quality` | Lower quality explicitly requested | `quality` |
| `client_profile_fallback` | Unknown or invalid client profile: cautious profile | `requested_profile` |
| `server_capability_degraded` | Degradation due to server resources | `resource` |
| `video_refused_by_device` | This device already took this picture and never showed it (ADR 0065): it is converted | `codec`, `bit_depth` |
| `video_interlaced` | Interlaced picture: copying causes random decoding errors in Chromium, deinterlacing required | — |
| `audio_track_selection` | Audio track other than the default one: a player given the file plays the default track, so the server must select it | `stream` |
| `hdr_tone_mapped` | HDR converted to SDR by the hardware pipeline | `hdr_format` |
| `subtitle_burn_in_unavailable` | Bitmap track chosen, burn-in not possible here; playback without it | `format`, `cause` |
| `subtitle_not_yet_supported` | Text subtitle that FFmpeg does not convert, or server without FFmpeg; the picture and the sound do not change | `format` |

Refusal errors (`no_compatible_plan`, `resources_exhausted`, `media_unreadable`, `storage_offline`…) belong to the API error contract, not to the reasons.

## 9. Shape of the Playback Plan

The examples follow the target shape. The public API only exposes a reduced view of it to non-administrators: no job identifier, no encoder, no path.

### 9.1 Direct Play

```json
{
  "plan_version": 1,
  "mode": "direct_play",
  "partial": false,
  "delivery": { "protocol": "http_range", "container": "mp4" },
  "client_profile": "web-chromium@1",
  "tracks": [
    { "kind": "video", "stream": "str_01JD…", "action": "copy",
      "source": { "codec": "h264", "profile": "high", "level": 4.1, "width": 1920, "height": 1080, "bit_depth": 8 } },
    { "kind": "audio", "stream": "str_01JE…", "action": "copy",
      "source": { "codec": "aac", "channels": 2 } },
    { "kind": "subtitle", "stream": "str_01JF…", "action": "extract",
      "source": { "format": "subrip" }, "output": { "format": "webvtt" } }
  ],
  "reasons": [ { "code": "subtitle_converted", "params": { "from": "subrip", "to": "webvtt" } } ]
}
```

Converting an external subtitle does not break the Direct Play of the audio and the video.

### 9.2 Remux (MKV container, compatible tracks)

```json
{
  "plan_version": 1,
  "mode": "remux",
  "partial": false,
  "delivery": { "protocol": "hls", "segment_container": "fmp4" },
  "client_profile": "web-firefox@1",
  "tracks": [
    { "kind": "video", "stream": "str_…", "action": "copy", "source": { "codec": "h264" } },
    { "kind": "audio", "stream": "str_…", "action": "copy", "source": { "codec": "aac", "channels": 6 } }
  ],
  "reasons": [ { "code": "container_unsupported", "params": { "container": "matroska" } } ]
}
```

### 9.3 Partial transcoding (audio only)

```json
{
  "plan_version": 1,
  "mode": "transcode",
  "partial": true,
  "delivery": { "protocol": "hls", "segment_container": "fmp4" },
  "client_profile": "web-chromium@1",
  "tracks": [
    { "kind": "video", "stream": "str_…", "action": "copy",
      "source": { "codec": "hevc", "profile": "main10", "hdr": "hdr10" } },
    { "kind": "audio", "stream": "str_…", "action": "transcode",
      "source": { "codec": "truehd", "channels": 8 },
      "output": { "codec": "aac", "channels": 6, "bitrate": 384000 } }
  ],
  "reasons": [
    { "code": "container_unsupported", "params": { "container": "matroska" } },
    { "code": "audio_codec_unsupported", "params": { "codec": "truehd" } },
    { "code": "audio_channels_unsupported", "params": { "channels": 8, "max_channels": 6 } },
    { "code": "audio_object_metadata_dropped", "params": {} }
  ]
}
```

This example assumes that the client profile validates HEVC Main10 HDR10. That is not a given: see the [matrix](compatibility-matrix.md).

### 9.4 Video transcoding (PGS burn-in + tone mapping)

```json
{
  "plan_version": 1,
  "mode": "transcode",
  "partial": false,
  "delivery": { "protocol": "hls", "segment_container": "fmp4" },
  "client_profile": "conservative@1",
  "tracks": [
    { "kind": "video", "stream": "str_…", "action": "transcode",
      "source": { "codec": "hevc", "profile": "main10", "width": 3840, "height": 2160, "hdr": "hdr10" },
      "output": { "codec": "h264", "profile": "high", "width": 1920, "height": 1080, "bit_depth": 8, "max_bitrate": 12000000 },
      "filters": ["tonemap", "scale", "subtitle_overlay"] },
    { "kind": "audio", "stream": "str_…", "action": "copy", "source": { "codec": "aac", "channels": 2 } },
    { "kind": "subtitle", "stream": "str_…", "action": "burn_in", "source": { "format": "hdmv_pgs_subtitle" } }
  ],
  "reasons": [
    { "code": "client_profile_fallback", "params": { "requested_profile": "unknown-tv@3" } },
    { "code": "video_codec_unsupported", "params": { "codec": "hevc" } },
    { "code": "hdr_tonemap_required", "params": { "hdr_format": "hdr10" } },
    { "code": "video_resolution_exceeds_limit", "params": { "width": 3840, "height": 2160, "limit": "1920x1080" } },
    { "code": "subtitle_burn_in_required", "params": { "format": "hdmv_pgs_subtitle" } }
  ],
  "admin": { "engine": "ffmpeg", "backend": "software", "encoder": "libx264", "job": "job_…" }
}
```

The `admin` block is only returned with the administration permission.

## 10. Expected tests

- Case table (technical description fixtures, not real files): one case per reason code, plus the combinations (bitmap + HDR, bitrate + resolution).
- Properties to check with generative tests (`testing/quick` or Go fuzzing):
  - a `direct_play` plan contains only `copy`;
  - a reason always accompanies a `transcode`;
  - a client declaration cannot widen the profile;
  - the result is deterministic.
- Regression tests: any change to a versioned profile reruns the full table.
