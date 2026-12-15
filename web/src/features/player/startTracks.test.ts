import { describe, expect, it } from 'vitest'
import type { ApiTrack } from '../../lib/library'
import type { PlaybackPreferences } from '../../lib/playbackPrefs'
import { pickTracks } from './startTracks'

const a = (id: string, language: string, extra: Partial<ApiTrack> = {}): ApiTrack => ({ id, kind: 'audio', language, ...extra })
const s = (id: string, language: string, extra: Partial<ApiTrack> = {}): ApiTrack => ({ id, kind: 'subtitle', language, subtitle_format: 'text', ...extra })
const prefs = (p: Partial<PlaybackPreferences>): PlaybackPreferences => ({ audio_languages: [], subtitle_languages: [], subtitle_mode: 'always', ...p })

// A Japanese film as ffprobe tags it: 639-2/B codes, one untagged track.
const film = {
  audio: [a('a1', 'jpn', { default: true }), a('a2', 'fre'), a('a3', 'und')],
  subtitles: [s('s1', 'fre', { forced: true }), s('s2', 'eng'), s('s3', 'fre', { subtitle_format: 'bitmap' }), s('s4', 'fra'), s('s5', 'fre', { hearing_impaired: true })],
}

describe('pickTracks', () => {
  it('Japanese audio and French subtitles, from the account, at once', () => {
    expect(pickTracks(film, prefs({ audio_languages: ['ja'], subtitle_languages: ['fr'] }))).toEqual({ audio: 0, sub: 3 })
  })

  it('takes the first preferred audio language present, else the file default', () => {
    expect(pickTracks(film, prefs({ audio_languages: ['de', 'fr'] })).audio).toBe(1)
    expect(pickTracks(film, prefs({ audio_languages: ['de'] })).audio).toBe(0)
  })

  it('never chooses an untagged track by preference', () => {
    expect(pickTracks({ audio: [a('x', 'und'), a('y', 'eng', { default: true })] }, prefs({ audio_languages: ['und'] })).audio).toBe(1)
  })

  it('subtitles in the spoken language: only the forced lines', () => {
    expect(pickTracks(film, prefs({ audio_languages: ['fr'], subtitle_languages: ['fr'] }))).toEqual({ audio: 1, sub: 0 })
  })

  it('prefers text to image, and SDH only when asked', () => {
    expect(pickTracks(film, prefs({ subtitle_languages: ['fr'] })).sub).toBe(3)
    expect(pickTracks(film, prefs({ subtitle_languages: ['fr'], subtitle_mode: 'hearing_impaired' })).sub).toBe(4)
  })

  it('follows the mode: off, forced only', () => {
    expect(pickTracks(film, prefs({ subtitle_languages: ['fr'], subtitle_mode: 'off' })).sub).toBe(-1)
    expect(pickTracks(film, prefs({ audio_languages: ['fr'], subtitle_mode: 'forced_only' })).sub).toBe(0)
    expect(pickTracks(film, prefs({ subtitle_mode: 'forced_only' })).sub).toBe(-1)
  })

  it('goes down the list when the first language is missing', () => {
    expect(pickTracks(film, prefs({ subtitle_languages: ['de', 'en'] })).sub).toBe(1)
  })

  it('shows the translation of burned-in lines when the file does not say what is spoken', () => {
    const avi = { audio: [a('a1', 'und')], subtitles: [s('s1', 'eng', { forced: true }), s('s2', 'fre', { forced: true, translated: true })] }
    expect(pickTracks(avi, prefs({ audio_languages: ['fr'], subtitle_languages: ['fr'] })).sub).toBe(1)
    expect(pickTracks(avi, prefs({ audio_languages: ['fr'], subtitle_mode: 'forced_only' })).sub).toBe(1)
    expect(pickTracks(avi, prefs({ audio_languages: ['fr'], subtitle_mode: 'off' })).sub).toBe(-1)
    expect(pickTracks(avi, prefs({ subtitle_languages: ['de'] })).sub).toBe(-1)
  })
})
