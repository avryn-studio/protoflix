import type { TitleDetail } from '../../data/titles'
import type { Prefs } from '../../lib/account'
import { normLanguage, sameLanguage } from '../../i18n/languages'
import type { ApiTrack } from '../../lib/library'
import type { PlaybackPreferences } from '../../lib/playbackPrefs'

/** The demo's first tracks, from the browser's choices (its titles carry labels, not language codes). */
export function startTracks(t: TitleDetail, p: Prefs) {
  const find = (list: string[], lang: string) => list.findIndex((x) => x.startsWith(lang))
  // i18n-ignore: the demo's track labels (Français, Anglais), matched as data
  const audio = p.audio === 'fr' ? find(t.file.audio, 'Français') : p.audio === 'en' ? find(t.file.audio, 'Anglais') : 0
  const a = Math.max(0, audio)
  const french = t.file.audio[a].startsWith('Français') // i18n-ignore: demo track label
  const sub =
    p.subtitles === 'off'
      ? -1
      : p.subtitles === 'en'
        ? find(t.file.subtitles, 'Anglais') // i18n-ignore: demo track label
        : p.subtitles === 'fr'
          ? t.file.subtitles.indexOf('Français') // i18n-ignore: demo track label
          : // Auto: French dialogue needs only the forced lines; anything else gets full French subtitles.
            t.file.subtitles.indexOf(french ? 'Français (forcés)' : 'Français') // i18n-ignore: demo track labels
  return { audio: a, sub }
}

/** Placeholder cue language: English for the English SDH track, French otherwise. */

/**
 * A real file's first tracks, from the account's preferences and the tracks'
 * language codes, never their labels (frontend.md §3.8):
 * - audio: the first preferred language present; else the file's default
 *   track (the original version), else the first;
 * - subtitles, by mode: none; the forced track in the audio's language;
 *   or the first preferred language present, unless it is the audio's own
 *   (then only a forced track), SDH tracks first in hearing_impaired mode.
 * When nothing else is chosen, a translation of the lines written in the
 * picture (ADR 0069), in a language of the account: a file that does not say
 * what is spoken would otherwise never start with it.
 * Among tracks of one language, text before image (an image track must be
 * burnt in, a cost the player asks for first). -1: no subtitles.
 */
export function pickTracks(v: { audio?: ApiTrack[]; subtitles?: ApiTrack[] } | undefined, p: PlaybackPreferences): { audio: number; sub: number } {
  const audio = v?.audio ?? []
  const subs = v?.subtitles ?? []

  let a = -1
  for (const lang of p.audio_languages) {
    a = audio.findIndex((t) => sameLanguage(t.language, lang))
    if (a >= 0) break
  }
  if (a < 0) a = Math.max(0, audio.findIndex((t) => t.default))
  const spoken = normLanguage(audio[a]?.language)

  const rank = (t: ApiTrack) => (t.subtitle_format === 'bitmap' ? 1 : 0)
  const best = (list: { t: ApiTrack; i: number }[]) => list.sort((x, y) => rank(x.t) - rank(y.t))[0]?.i ?? -1
  const indexed = subs.map((t, i) => ({ t, i }))
  const forcedIn = (lang: string | null) => (lang ? best(indexed.filter((x) => x.t.forced && sameLanguage(x.t.language, lang))) : -1)

  if (p.subtitle_mode === 'off') return { audio: a, sub: -1 }
  const lettering = () => {
    for (const lang of [...p.subtitle_languages, ...p.audio_languages]) {
      const i = subs.findIndex((t) => t.forced && t.translated && sameLanguage(t.language, lang))
      if (i >= 0) return i
    }
    return -1
  }
  const needed = () => {
    const i = forcedIn(spoken)
    return i >= 0 || spoken ? i : lettering()
  }
  if (p.subtitle_mode === 'forced_only') return { audio: a, sub: needed() }

  for (const lang of p.subtitle_languages) {
    if (spoken && sameLanguage(lang, spoken)) return { audio: a, sub: forcedIn(spoken) }
    const full = indexed.filter((x) => !x.t.forced && sameLanguage(x.t.language, lang))
    if (!full.length) continue
    const sdh = full.filter((x) => x.t.hearing_impaired)
    const plain = full.filter((x) => !x.t.hearing_impaired)
    const pick = p.subtitle_mode === 'hearing_impaired' ? best(sdh.length ? sdh : plain) : best(plain.length ? plain : sdh)
    return { audio: a, sub: pick }
  }
  // No preferred language here: still the forced lines of what is spoken, if any.
  return { audio: a, sub: needed() }
}
