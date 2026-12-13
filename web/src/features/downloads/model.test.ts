import { describe, expect, it } from 'vitest'
import type { ApiDownload } from '../../lib/downloads'
import { identify, withGuess } from './identify'
import { displayTitle, fromServer } from './model'

const download = (more: Partial<ApiDownload>): ApiDownload => ({
  id: 'dl_1',
  name: 'Surveillant.S01E01.FRENCH.1080p.WEB.H264-GL0P.mkv',
  source_kind: 'url',
  route: 'debrid',
  state: 'completed',
  cached_ratio: 1,
  progress: 1,
  bytes_total: 100,
  bytes_done: 100,
  rate_bps: 0,
  eta_ms: null,
  destination_library_id: 'lib_series',
  owner_id: 'acc_1',
  error: null,
  created_at: '2026-11-13T16:20:02Z',
  finished_at: '2026-11-13T16:35:00Z',
  ...more,
})

describe('a download whose work waits to be identified', () => {
  it('is asked about on its card', () => {
    const item = fromServer({}, {})(download({ identify: { item_id: 'itm_1', title: 'Surveillant S01E01' } }))
    expect(item.identify).toEqual({ itemId: 'itm_1', title: 'Surveillant S01E01' })
  })
  it('is not, once recognised', () => {
    expect(fromServer({}, {})(download({})).identify).toBeUndefined()
  })
})

describe('a download in the catalogue', () => {
  it('carries its work and picture to its card', () => {
    const item = fromServer({}, {})(download({ work: { item_id: 'itm_2', kind: 'series', title: 'Surveillant', image: '/api/v1/artwork/art_1' } }))
    expect(item.work).toEqual({ itemId: 'itm_2', kind: 'series', title: 'Surveillant', image: '/api/v1/artwork/art_1' })
  })
})

describe('a download the server recognised from its name', () => {
  const guess = { kind: 'movie' as const, source: 'tmdb' as const, title: 'Big Buck Bunny', year: 2008, image: '/api/v1/downloads/dl_1/image', backdrop: '/api/v1/downloads/dl_1/image?kind=backdrop' }
  it('shows its title and picture before any file is there', () => {
    const item = fromServer({}, {})(download({ name: 'Big.Buck.Bunny.2008.1080p.BluRay.x264.mkv', state: 'downloading', guess }))
    const media = withGuess(identify(item.name), item.guess)
    expect(media.match).toMatchObject({ title: 'Big Buck Bunny', year: 2008, kind: 'movie', source: 'TMDB', inLibrary: false })
    expect(media.server).toBe(true)
    expect(displayTitle(media)).toBe('Big Buck Bunny')
    expect(item.guess?.backdrop).toBe('/api/v1/downloads/dl_1/image?kind=backdrop')
  })
  it('keeps the episode its name says', () => {
    const media = withGuess(identify('Severance.S02E01.2160p.WEB-DL.mkv'), { kind: 'series', source: 'tmdb', title: 'Severance' })
    expect(displayTitle(media)).toBe('Severance · S02E01')
  })
  it('names an album with its artist, found in the library', () => {
    const media = withGuess(identify('Stromae - Racine carrée (2013) [FLAC]'), { kind: 'album', source: 'library', title: 'Racine carrée', artist: 'Stromae' })
    expect(media.match).toMatchObject({ kind: 'music', inLibrary: true, source: 'library' })
    expect(displayTitle(media)).toBe('Stromae · Racine carrée')
  })
  it('leaves the name alone when the server found nothing', () => {
    expect(withGuess(identify('Vacances.zip'), undefined).match).toBeUndefined()
  })
})

describe('a download that asks which album', () => {
  it('carries what the server proposes to its form', () => {
    const item = fromServer({}, {})(download({ state: 'paused', error: { code: 'needs_album', message: '' }, album_hint: { artist: 'Niska', album: 'Lova' } }))
    expect(item.album).toBe(true)
    expect(item.albumHint).toEqual({ artist: 'Niska', album: 'Lova' })
  })
})

describe('a download held back for what someone is watching', () => {
  it('says so, and only then', () => {
    expect(fromServer({}, {})(download({ state: 'downloading', slowed: true })).slowed).toBe(true)
    expect(fromServer({}, {})(download({})).slowed).toBeUndefined()
  })
})

describe('the peers of a torrent', () => {
  it('reach its card while it downloads, and only then', () => {
    expect(fromServer({}, {})(download({ source_kind: 'magnet', state: 'downloading', peers: 7 })).peers).toBe(7)
    expect(fromServer({}, {})(download({ peers: null })).peers).toBeUndefined()
  })
})
