import { describe, expect, it } from 'vitest'
import { parseVtt } from '../features/player/serverPlayback'
import { artFor, badges, fromContinue, runtime, tintFor, toPoster, toTitleDetail, audioLabel, trackName } from './library'

describe('parseVtt', () => {
  it('reads cues with hours, without hours, settings and markup', () => {
    const body = 'WEBVTT\n\n1\n00:00:01.000 --> 00:00:04.500 line:85%\n<i>Bonjour</i>\n\n00:01.000 --> 00:02.000\nDeux\nlignes\n'
    expect(parseVtt(body)).toEqual([
      { start: 1, end: 4.5, text: 'Bonjour' },
      { start: 1, end: 2, text: 'Deux\nlignes' },
    ])
  })

  it('ignores a header and empty cues, and Windows line ends', () => {
    expect(parseVtt('WEBVTT\r\n\r\nNOTE rien\r\n\r\n00:00:05.000 --> 00:00:06.000\r\n\r\n')).toEqual([])
  })

  it('decodes the escaped characters, &amp; last so nothing is decoded twice', () => {
    const body = 'WEBVTT\n\n00:01.000 --> 00:02.000\nTom &amp; Jerry &lt;3&gt;&nbsp;!&lrm;&rlm; &amp;lt;b&amp;gt; <i>x</i>\n'
    expect(parseVtt(body)[0].text).toBe('Tom & Jerry <3> !‎‏ &lt;b&gt; x')
  })
})

describe('catalogue conversions', () => {
  it('draws a stable, distinct scene per title', () => {
    expect(artFor('itm_A')).toEqual(artFor('itm_A'))
    expect(artFor('itm_A').palette.skyTop).not.toBe(artFor('itm_B').palette.skyTop)
    expect(tintFor('itm_A')).toMatch(/^#[0-9a-f]{6}$/)
  })

  it('keeps only badges the analysis proves', () => {
    expect(badges(['2160p', 'hdr10', 'hdr10plus', '7.1', 'unknown'])).toEqual(['4K UHD', 'HDR10'])
  })

  it('says durations for a person', () => {
    expect(runtime(undefined)).toBe('')
    expect(runtime(20_000)).toBe('Moins d’une minute')
    expect(runtime(42 * 60_000)).toBe('42 min')
    expect(runtime(134 * 60_000)).toBe('2 h 14 min')
  })

  it('makes a poster card with the quality name the title header uses', () => {
    const p = toPoster({ id: 'itm_X', kind: 'movie', title: 'X', year: 2020, badges: ['2160p', 'dolby_vision'], artwork: [{ kind: 'poster', url: '/api/v1/artwork/a' }] })
    expect(p).toMatchObject({ id: 'itm_X', poster: '/api/v1/artwork/a', badge: 'Dolby Vision', year: 2020 })
  })

  it('builds a title with its real versions and resume position', () => {
    const t = toTitleDetail({
      id: 'itm_F',
      kind: 'movie',
      title: 'F',
      duration_ms: 6_000_000,
      progress: { position_ms: 600_000, completed: false },
      editions: [{ id: 'ed', label: null, versions: [{ id: 'v1', label: '1080p', video: [{ id: 'v', kind: 'video', codec: 'hevc', height: 1080 }], audio: [], subtitles: [] }] }],
    })
    expect(t.server.resumeMs).toBe(600_000)
    expect(t.versionFiles.map((v) => v.label)).toEqual(['1080p'])
    expect(t.file.video).toBe('1080p · HEVC')
    expect(t.resume?.progress).toBeCloseTo(0.1)
  })
})

describe('fromContinue', () => {
  const film = { id: 'itm_F', kind: 'movie' as const, title: 'Le Phare', availability: 'available' as const, duration_ms: 6_000_000 }
  const ep = { id: 'itm_E', kind: 'episode' as const, title: 'Le Retour', index_number: 4, availability: 'available' as const }

  it('resumes a film where it stopped', () => {
    const r = fromContinue({ item: film, position_ms: 1_500_000, duration_ms: 6_000_000, updated_at: '', up_next: false })
    expect(r).toMatchObject({ mediaId: 'itm_F', title: 'Le Phare', progress: 0.25, remainingMin: 75, upNext: false })
    expect(r.season).toBeUndefined()
  })

  it('opens an episode in its series when the server names it', () => {
    const r = fromContinue({ item: ep, parent_id: 'itm_S', parent_title: 'Les Rivages', season_number: 2, position_ms: 0, duration_ms: 2_400_000, updated_at: '', up_next: true })
    expect(r).toMatchObject({ mediaId: 'itm_S', season: 2, episode: 4, title: 'Les Rivages', subtitle: 'S2 · Ép. 4 · Le Retour', progress: 0, upNext: true })
  })

  it('plays the episode alone without the series id', () => {
    const r = fromContinue({ item: ep, parent_title: 'Les Rivages', season_number: 2, position_ms: 600_000, duration_ms: 2_400_000, updated_at: '', up_next: false })
    expect(r).toMatchObject({ mediaId: 'itm_E', title: 'Les Rivages', progress: 0.25 })
    expect(r.season).toBeUndefined()
  })
})

describe('track names', () => {
  it('say the language in words, with what the file’s title adds, and the format by its known name', () => {
    expect(audioLabel({ id: 'a', kind: 'audio', language: 'fre', label: 'VFF dts HD-MA @3 692 kb/s (5.1)', codec: 'dts', profile: 'DTS-HD MA', channels: 6 })).toBe('Français (VFF) · DTS-HD MA 5.1')
    expect(audioLabel({ id: 'b', kind: 'audio', language: 'eng', label: 'VO : English', codec: 'eac3', profile: 'Dolby Digital Plus + Dolby Atmos', channel_layout: '5.1(side)' })).toBe('Anglais (VO) · Dolby Digital Plus Atmos 5.1')
    expect(audioLabel({ id: 'c', kind: 'audio', language: 'eng', label: 'Director’s commentary', codec: 'ac3', channel_layout: 'stereo' })).toBe('Anglais (commentaire) · Dolby Digital 2.0')
  })

  it('keep the file’s title when the language is not tagged', () => {
    expect(trackName({ id: 'd', kind: 'audio', label: 'Piste 2' })).toBe('Piste 2')
  })
})

describe('dominant colours that can light a page', () => {
  it('keeps a real colour, and leaves near black and near grey to the computed tint', async () => {
    const { usableTint } = await import('./library')
    expect(usableTint('#3b4a6a')).toBe('#3b4a6a')
    expect(usableTint('#010005')).toBeUndefined()
    expect(usableTint('#808283')).toBeUndefined()
    expect(usableTint(undefined)).toBeUndefined()
  })
})
