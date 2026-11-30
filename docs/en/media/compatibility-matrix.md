<!-- translated from docs/media/compatibility-matrix.md sha256:936e56edad77f8cec01630b16df460a4c55f85935514086af4dd651262e9f7b2 -->

# Client compatibility matrix

> **Interim decision (batch 3a)**: until the test bench exists, the documented expectations below are encoded as `experimental` rules in the profiles, and these rules decide by default (`PROTOFLIX_PLAYBACK_EXPERIMENTAL=true`). Each plan says so (`support: experimental`). A cautious administrator can turn them off, but then nothing will be direct played any more.

> **State on 2026-11-05: no cell has been tested.** The compatibility bench does not exist yet (see [test strategy](../testing/strategy.md) and [corpus](../testing/media-corpus.md)). The decision engine will only use `validated` capabilities. While this table is empty, only the cautious profile `conservative@1` will be usable, and only once its own cells have been validated.

## 1. How to read it

- **Measured result** (browser columns): filled in **only** by the test bench, with the browser version, the OS, the hardware, the date and the link to the run report. Possible values:
  - `not tested`;
  - `validated` (passes on all fixtures of the scenario);
  - `experimental` (passes partially or in a single environment);
  - `unsupported` (fails).
- **Documented expectation**: what the public documentation suggests. It is used to **prioritise** tests, never to decide on playback. Each expectation carries a source and the note "to be verified" until the bench has confirmed it.
- A row covers a format **with its variants stated** (profile, bit depth, container). "HEVC supported" with no profile and no container is not an acceptable row.
- Support often depends on the OS and the hardware (hardware decoding is required for some codecs). Each measured result therefore states the environment.
- Native clients (mobile, TV): columns "to be defined"; their profiles will be created when these clients exist.

Reference sources for the expectations (to be consulted at each update, with the consultation date noted):

- [S1] MDN, *Media container formats* and *Web video codec guide* / *Web audio codec guide*;
- [S2] documentation of `MediaSource.isTypeSupported()` and `MediaCapabilities.decodingInfo()` (MDN, W3C);
- [S3] release notes and developer documentation of each browser (Chrome Platform Status, Firefox release notes, Microsoft Edge docs, WebKit / Safari release notes);
- [S4] HLS specification (RFC 8216) and *HLS authoring specification for Apple devices*.

The web client will play HLS via MSE (hls.js) on Chrome, Firefox and Edge, and native HLS on Safari ([ADR 0011](../adr/0011-protocoles-de-livraison.md)). The actual path may change depending on the measurements. Each result states the playback path used (`progressive`, `mse-hls`, `native-hls`).

## 2. Delivery and containers

| Delivered format | Documented expectation (to be verified) | Source | Chrome | Firefox | Edge | Safari | Native |
|---|---|---|---|---|---|---|---|
| Progressive MP4 (HTTP Range) | Played by all four browsers with compatible codecs | S1 | not tested | not tested | not tested | not tested | to be defined |
| Progressive WebM | Chrome, Firefox, Edge; Safari: partial depending on version | S1, S3 | not tested | not tested | not tested | not tested | to be defined |
| Progressive Matroska (MKV) | Not an officially supported web format; considered not deliverable as is | S1 | not tested | not tested | not tested | not tested | to be defined |
| HLS fMP4 via MSE (hls.js) | Chrome, Firefox, Edge via MSE | S2, S4 | not tested | not tested | not tested | — | to be defined |
| Native HLS fMP4 | Safari | S4 | — | — | — | not tested | to be defined |
| WebVTT subtitles (`<track>` or player) | All four browsers | S1 | not tested | not tested | not tested | not tested | to be defined |

## 3. Video

| Codec and variant | Container | Documented expectation (to be verified) | Source | Chrome | Firefox | Edge | Safari | Native |
|---|---|---|---|---|---|---|---|---|
| H.264 High, ≤ 4.1, 8-bit, 4:2:0, ≤ 1080p | MP4, fMP4 | Wide support | S1 | not tested | not tested | not tested | not tested | to be defined |
| H.264 High, 5.1, 8-bit, 2160p | MP4, fMP4 | Depends on the decoder or the hardware | S1, S3 | not tested | not tested | not tested | not tested | to be defined |
| H.264 High 10 (10-bit) | MP4 | Weak or no web support | S1 | not tested | not tested | not tested | not tested | to be defined |
| HEVC Main, 8-bit | MP4, fMP4 | Safari yes; Chrome and Edge depending on OS and hardware; Firefox limited | S3 | not tested | not tested | not tested | not tested | to be defined |
| HEVC Main10, SDR | MP4, fMP4 | Same, depends on the hardware | S3 | not tested | not tested | not tested | not tested | to be defined |
| HEVC Main10, HDR10 | fMP4 | Depends on the hardware, the OS and the display; HDR rendering not guaranteed | S3 | not tested | not tested | not tested | not tested | to be defined |
| HEVC Main10, HLG | fMP4 | Same | S3 | not tested | not tested | not tested | not tested | to be defined |
| Dolby Vision profile 5 | fMP4 | Browsers: mainly Safari on Apple hardware, to be verified | S3, S4 | not tested | not tested | not tested | not tested | to be defined |
| Dolby Vision profile 8.1 (HDR10 base layer) | fMP4 | Base layer played if DV is not handled, to be verified | S3, S4 | not tested | not tested | not tested | not tested | to be defined |
| VP9 profile 0, 8-bit | WebM, fMP4 | Chrome, Firefox, Edge; Safari depending on version | S1 | not tested | not tested | not tested | not tested | to be defined |
| VP9 profile 2, 10-bit HDR | WebM | Depends on the hardware | S1, S3 | not tested | not tested | not tested | not tested | to be defined |
| AV1 Main, 8-bit | MP4, WebM, fMP4 | Chrome, Firefox, Edge; Safari if hardware decoding | S1, S3 | not tested | not tested | not tested | not tested | to be defined |
| AV1 Main, 10-bit HDR10 | MP4, fMP4 | Depends on the hardware | S1, S3 | not tested | not tested | not tested | not tested | to be defined |
| MPEG-2, VC-1, MPEG-4 Part 2 | — | Not supported by browsers: transcoding expected | S1 | not tested | not tested | not tested | not tested | to be defined |
| Interlaced (any variant) | — | Server-side deinterlacing expected | — | not tested | not tested | not tested | not tested | to be defined |

## 4. Audio

| Codec and variant | Documented expectation (to be verified) | Source | Chrome | Firefox | Edge | Safari | Native |
|---|---|---|---|---|---|---|---|
| AAC-LC stereo | Wide support | S1 | not tested | not tested | not tested | not tested | to be defined |
| AAC-LC 5.1 | Decoding likely; multichannel output depends on the OS and the device | S1 | not tested | not tested | not tested | not tested | to be defined |
| HE-AAC v1/v2 | Variable | S1 | not tested | not tested | not tested | not tested | to be defined |
| Opus stereo / multichannel | Chrome, Firefox, Edge; Safari depending on container and version | S1 | not tested | not tested | not tested | not tested | to be defined |
| FLAC | Variable depending on container | S1 | not tested | not tested | not tested | not tested | to be defined |
| MP3 | Wide support | S1 | not tested | not tested | not tested | not tested | to be defined |
| AC-3 / E-AC-3 (decoding) | Safari and sometimes Edge depending on OS; Chrome and Firefox generally not | S3 | not tested | not tested | not tested | not tested | to be defined |
| E-AC-3 + Atmos (JOC) | No guarantee of object rendering from a browser | S3 | not tested | not tested | not tested | not tested | to be defined |
| DTS, DTS-HD MA, TrueHD | Not supported by browsers: transcoding expected | S1 | not tested | not tested | not tested | not tested | to be defined |
| Bitstream passthrough (all formats) | **Not promised from a browser** | — | not tested | not tested | not tested | not tested | to be defined |

## 5. Subtitles

| Source format | Planned handling | Documented expectation (to be verified) | Chrome | Firefox | Edge | Safari | Native |
|---|---|---|---|---|---|---|---|
| SubRip (SRT), embedded or external | Conversion to WebVTT | WebVTT rendered everywhere | not tested | not tested | not tested | not tested | to be defined |
| WebVTT | Copy | Same | not tested | not tested | not tested | not tested | to be defined |
| ASS/SSA | WebVTT with loss of styling, or burn-in | No native ASS rendering | not tested | not tested | not tested | not tested | to be defined |
| PGS (Blu-ray), VobSub, DVB | Burn-in | No native bitmap rendering | not tested | not tested | not tested | not tested | to be defined |
| Embedded CEA-608/708 captions | To be studied | To be verified | not tested | not tested | not tested | not tested | to be defined |

## 6. Server hardware acceleration

A separate matrix, filled in by the hardware tests (phase 5). The columns are precise (API, driver, GPU) combinations. The rows are decoding, encoding, scaling and tone mapping, by codec and format.

| Pipeline | Software (CPU) | VA-API Intel | QSV Intel | NVENC/NVDEC | AMD |
|---|---|---|---|---|---|
| All | not tested | not tested | not tested | not tested | not tested |

Detecting a device alone fills no cell (level `detected`, see [Transcoding Engine §4](transcoding-engine.md#4-capacités-matérielles--trois-niveaux)).

## 7. Updating

1. A cell only changes through a commit that adds or references the bench report.
2. The versioned client profile (`web-chromium@N`…) is incremented in the same change.
3. A `validated` result that regresses on a new browser version goes back to `experimental` with a note. The regression is not hidden.
