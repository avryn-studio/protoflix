/*
 * Episodes in a row, on one stay on the player's page:
 * - when the last player view closed: the next episode, opened a moment later, skips the opening
 *   mark;
 * - what the viewer set in the player (volume, sound cut, speed, quality, the languages chosen
 *   for the sound and the subtitles): the next episode starts with it, instead of the defaults
 *   and the account's preferences.
 * Leaving the page makes the next opening a new start.
 */
import { sameLanguage } from '../../i18n/languages'
import type { ApiTrack } from '../../lib/library'
import type { PlaybackPreferences } from '../../lib/playbackPrefs'
import type { ServerQuality } from './serverPlayback'
import { pickTracks } from './startTracks'

let closedAt = 0
// Player views drawn now: the next episode's is made while the previous one is still there.
let open = 0

/** What the viewer set during this stay; undefined: not touched, the defaults hold. */
export type Sitting = {
  volume?: number
  muted?: boolean
  speed?: number
  quality?: ServerQuality
  /** The language of the sound chosen in the player. */
  audio?: string
  /** The subtitles chosen in the player: their language and kind, or none (null). */
  subtitles?: { language: string; forced: boolean; sdh: boolean } | null
}

let sitting: Sitting = {}

/** A player view was drawn. */
export function playerOpened() {
  open++
}

/** A player view closed (another episode may follow). */
export function playerClosed() {
  open = Math.max(0, open - 1)
  closedAt = Date.now()
}

/** The player's page was left: the next opening is a new start, with its mark and the defaults. */
export function leftPlayerPage() {
  closedAt = 0
  sitting = {}
}

/**
 * Whether a new player view follows another one, chained (the next episode): the previous one is
 * still drawn (it is made in the same change, before the previous goes), or closed a moment ago.
 */
export function chained(): boolean {
  return open > 0 || Date.now() - closedAt < 15_000
}

/** What the viewer set so far during this stay. */
export const sittingNow = (): Readonly<Sitting> => sitting

/** Something set in the player, kept for the next episodes. */
export function remember(change: Sitting) {
  sitting = { ...sitting, ...change }
}

/** The subtitles chosen, as the next episodes look for them (by language and kind, not by id). */
export function chosenSubtitles(track: ApiTrack | undefined): Sitting['subtitles'] {
  if (!track?.language) return track ? undefined : null
  return { language: track.language, forced: !!track.forced, sdh: !!track.hearing_impaired }
}

/**
 * The account's preferences with the languages chosen during this stay put first: the next
 * episode's tracks (pickTracks), and the session prepared for it (nextUp.ts), follow them.
 */
export function withSitting(p: PlaybackPreferences): PlaybackPreferences {
  const out = { ...p }
  if (sitting.audio) out.audio_languages = [sitting.audio, ...p.audio_languages.filter((l) => !sameLanguage(l, sitting.audio))]
  const s = sitting.subtitles
  if (s === null) out.subtitle_mode = 'off'
  else if (s) {
    out.subtitle_mode = s.forced ? 'forced_only' : s.sdh ? 'hearing_impaired' : 'always'
    out.subtitle_languages = [s.language, ...p.subtitle_languages.filter((l) => !sameLanguage(l, s.language))]
  }
  return out
}

/**
 * How an episode opens: its tracks (the account's languages, those chosen during this stay
 * first) and its quality. A text track is shown at once. An image one is only offered: burning
 * it in re-encodes the video and may hold the server's only encoding slot, so it waits for a
 * choice made in the player; once made during this stay, the next episodes burn it from the start.
 * The player (PlayerPage) and the session prepared ahead (nextUp.ts) open the same way.
 */
export function opening(version: { audio?: ApiTrack[]; subtitles?: ApiTrack[] } | undefined, account: PlaybackPreferences) {
  const first = pickTracks(version, withSitting(account))
  const sub = first.sub >= 0 ? version?.subtitles?.[first.sub] : undefined
  const bitmap = sub?.subtitle_format === 'bitmap'
  const burn = bitmap && sitting.subtitles ? sub?.id : undefined
  return {
    first,
    audio: version?.audio?.[first.audio]?.id,
    /** The text track shown on top, if any. */
    text: bitmap ? null : (sub?.id ?? null),
    burn,
    /** An image track offered, not burnt: its index. */
    offer: bitmap && !burn ? first.sub : undefined,
    quality: sitting.quality ?? ('auto' as ServerQuality),
  }
}
