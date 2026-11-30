import { describe, expect, it } from 'vitest'
import { coversOf, moved, toPlaylistAlbum } from './playlists'
import type { ApiPlaylistDetail, PlaylistEntry } from './playlists'

const entry = (n: number, album: string): PlaylistEntry => ({
  entry_id: `e${n}`,
  album_title: `Album ${album}`,
  track: { id: `t${n}`, album_id: album, title: `Titre ${n}`, artist: 'Essai', disc: 1, number: n, duration_ms: 60_000, available: true },
})

describe('playlists', () => {
  it('moves one entry and keeps the others in their order', () => {
    expect(moved(['a', 'b', 'c', 'd'], 0, 2)).toEqual(['b', 'c', 'a', 'd'])
    expect(moved(['a', 'b', 'c', 'd'], 3, 2)).toEqual(['a', 'b', 'd', 'c'])
    // Past an end: nothing moves.
    const same = ['a', 'b']
    expect(moved(same, 0, -1)).toBe(same)
    expect(moved(same, 1, 2)).toBe(same)
  })

  it('shows one cover per album, four at most, in the order met', () => {
    const covers = coversOf([entry(1, 'x'), entry(2, 'x'), entry(3, 'y'), entry(4, 'z'), entry(5, 'w'), entry(6, 'v')])
    expect(covers).toEqual(['x', 'y', 'z', 'w'].map((a) => `/api/v1/music/albums/${a}/cover`))
  })

  it('plays as an album whose tracks keep their own album', () => {
    const d: ApiPlaylistDetail = {
      id: 'p1',
      name: 'Route',
      track_count: 2,
      duration_ms: 120_000,
      cover_url: '/api/v1/music/albums/x/cover',
      created_at: '2026-11-08T10:00:00Z',
      updated_at: '2026-11-08T10:00:00Z',
      entries: [entry(1, 'x'), entry(2, 'y')],
    }
    const a = toPlaylistAlbum(d)
    expect(a.href).toBe('/musique/playlist/p1')
    expect(a.server).toEqual({ trackCount: 2, durationMs: 120_000 })
    expect(a.tracks.map((tr) => [tr.n, tr.id, tr.album, tr.cover])).toEqual([
      [1, 't1', 'Album x', '/api/v1/music/albums/x/cover'],
      [2, 't2', 'Album y', '/api/v1/music/albums/y/cover'],
    ])
  })
})
