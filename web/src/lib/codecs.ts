/*
 * The one name of each codec, the same on every screen (title page, player,
 * admin sessions, playback reasons) and in every language: brand names as
 * people know them (« Dolby Digital Plus », not « E-AC-3 »). The analysis'
 * profile refines a name when it says more (DTS-HD MA, Atmos).
 */

// i18n-ignore: technical and brand names
const names: Record<string, string> = {
  h264: 'H.264',
  hevc: 'HEVC',
  h265: 'HEVC',
  av1: 'AV1',
  vp9: 'VP9',
  mpeg2video: 'MPEG-2',
  aac: 'AAC',
  ac3: 'Dolby Digital', // i18n-ignore: brand
  eac3: 'Dolby Digital Plus', // i18n-ignore: brand
  truehd: 'Dolby TrueHD', // i18n-ignore: brand
  dts: 'DTS',
  flac: 'FLAC',
  opus: 'Opus',
  mp3: 'MP3',
  pcm_s16le: 'PCM',
  pcm_s24le: 'PCM',
  subrip: 'SRT',
  ass: 'ASS',
  webvtt: 'WebVTT',
  hdmv_pgs_subtitle: 'PGS',
  dvd_subtitle: 'VobSub',
}

/** DTS's richer forms, from the analysis' profile. */
// i18n-ignore: technical names
const dtsProfiles: [RegExp, string][] = [
  [/hd.?ma|master/i, 'DTS-HD MA'], // i18n-ignore: brand
  [/x\b|dts:?x/i, 'DTS:X'], // i18n-ignore: brand
  [/hd.?hra|high res/i, 'DTS-HD HRA'], // i18n-ignore: brand
]

/** « Dolby Digital Plus », « DTS-HD MA », « HEVC »; an unknown codec in capitals; '' for none. `textName` names mov_text (it has words). */
export function codecName(c?: string | null, profile?: string | null, textName = 'MP4 Text') {
  if (!c) return ''
  const k = c.toLowerCase()
  if (k === 'mov_text') return textName
  if (k === 'dts' && profile) return dtsProfiles.find(([r]) => r.test(profile))?.[1] ?? 'DTS'
  return names[k] ?? c.toUpperCase()
}
