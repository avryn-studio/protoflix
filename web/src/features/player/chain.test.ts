import { afterEach, describe, expect, it } from 'vitest'
import type { ApiTrack } from '../../lib/library'
import { chained, chosenSubtitles, leftPlayerPage, opening, playerClosed, playerOpened, remember, sittingNow, withSitting } from './chain'

const account = { audio_languages: ['fr'], subtitle_languages: ['fr'], subtitle_mode: 'always' as const }
const track = (id: string, language: string, extra: Partial<ApiTrack> = {}) => ({ id, language, ...extra }) as ApiTrack
const version = {
  audio: [track('a-fr', 'fra', { default: true }), track('a-en', 'eng')],
  subtitles: [track('s-fr', 'fra'), track('s-en', 'eng'), track('s-en-pgs', 'eng', { subtitle_format: 'bitmap' }), track('s-fr-forced', 'fra', { forced: true })],
}

afterEach(() => leftPlayerPage())

describe('one stay on the player page', () => {
  it('opens an episode on the account’s preferences when nothing was set', () => {
    const o = opening(version, account)
    expect(o).toMatchObject({ audio: 'a-fr', quality: 'auto', burn: undefined })
    // French sound: only the French forced lines.
    expect(o.text).toBe('s-fr-forced')
  })

  it('opens the next episodes on the languages chosen in the player', () => {
    remember({ audio: 'eng', subtitles: chosenSubtitles(version.subtitles[0]) })
    const o = opening(version, account)
    expect(o.audio).toBe('a-en')
    expect(o.text).toBe('s-fr')
    expect(withSitting(account).audio_languages).toEqual(['eng', 'fr'])
  })

  it('keeps subtitles turned off', () => {
    remember({ subtitles: chosenSubtitles(undefined) })
    expect(opening(version, account).text).toBeNull()
  })

  it('burns an image track from the start once chosen in the player, only offers it otherwise', () => {
    const imageOnly = { audio: version.audio, subtitles: [version.subtitles[2]] }
    const english = { ...account, subtitle_languages: ['en'] }
    expect(opening(imageOnly, english)).toMatchObject({ burn: undefined, offer: 0, text: null })
    remember({ subtitles: chosenSubtitles(version.subtitles[2]) })
    expect(opening(imageOnly, english)).toMatchObject({ burn: 's-en-pgs', offer: undefined })
  })

  it('knows the next episode is chained while the previous view is still drawn', () => {
    expect(chained()).toBe(false)
    playerOpened()
    // The next view is made before the previous one goes: it skips the opening mark.
    expect(chained()).toBe(true)
    playerClosed()
    expect(chained()).toBe(true)
  })

  it('carries volume, speed and quality, and forgets all when the page is left', () => {
    remember({ volume: 1.5, speed: 1.25, quality: '720p' })
    expect(sittingNow()).toMatchObject({ volume: 1.5, speed: 1.25 })
    expect(opening(version, account).quality).toBe('720p')
    leftPlayerPage()
    expect(sittingNow()).toEqual({})
    expect(opening(version, account).quality).toBe('auto')
  })
})
