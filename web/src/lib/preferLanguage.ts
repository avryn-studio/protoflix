import { normLanguage } from '../i18n/languages'
import type { PlaybackPreferences } from './playbackPrefs'

/*
 * « Toujours utiliser cette langue » (frontend.md §3.8): a track picked by
 * hand in the player counts for this title only, unless the person asks to
 * keep it. Then its language goes first in the account's list; for
 * subtitles, they also show from then on.
 */

/** The preferences with this language first in the audio or subtitle list. */
export function preferLanguage(p: PlaybackPreferences, kind: 'audio' | 'subtitles', code: string): PlaybackPreferences {
  const lang = normLanguage(code)
  if (!lang) return p
  const first = (list: string[]) => [lang, ...list.filter((l) => normLanguage(l) !== lang)]
  if (kind === 'audio') return { ...p, audio_languages: first(p.audio_languages) }
  const shows = p.subtitle_mode === 'always' || p.subtitle_mode === 'hearing_impaired'
  return { ...p, subtitle_languages: first(p.subtitle_languages), subtitle_mode: shows ? p.subtitle_mode : 'always' }
}

/** Whether the language is already the one chosen first (the action has nothing to do). */
export function isPreferred(p: PlaybackPreferences, kind: 'audio' | 'subtitles', code: string) {
  const lang = normLanguage(code)
  if (!lang) return true
  if (kind === 'audio') return normLanguage(p.audio_languages[0]) === lang
  return normLanguage(p.subtitle_languages[0]) === lang && (p.subtitle_mode === 'always' || p.subtitle_mode === 'hearing_impaired')
}
