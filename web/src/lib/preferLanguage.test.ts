import { describe, expect, it } from 'vitest'
import { isPreferred, preferLanguage } from './preferLanguage'
import type { PlaybackPreferences } from './playbackPrefs'

const base: PlaybackPreferences = { audio_languages: ['fr', 'en'], subtitle_languages: ['fr'], subtitle_mode: 'forced_only' }

describe('always use this language', () => {
  it('puts a track’s language first, whatever its code form, once', () => {
    expect(preferLanguage(base, 'audio', 'eng').audio_languages).toEqual(['en', 'fr'])
    expect(preferLanguage(base, 'audio', 'jpn').audio_languages).toEqual(['ja', 'fr', 'en'])
  })

  it('makes subtitles show from then on', () => {
    const p = preferLanguage(base, 'subtitles', 'eng')
    expect(p).toMatchObject({ subtitle_languages: ['en', 'fr'], subtitle_mode: 'always' })
    expect(isPreferred(p, 'subtitles', 'en')).toBe(true)
    expect(preferLanguage({ ...base, subtitle_mode: 'hearing_impaired' }, 'subtitles', 'en').subtitle_mode).toBe('hearing_impaired')
  })

  it('does nothing for an untagged track', () => {
    expect(preferLanguage(base, 'audio', 'und')).toBe(base)
    expect(isPreferred(base, 'audio', 'fre')).toBe(true)
  })
})
