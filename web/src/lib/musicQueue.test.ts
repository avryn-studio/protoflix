import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Album } from '../data/music'
import { followAccount } from './accountTraces'
import { asAlbum, firstOf, gainFactor, movedOrder, nextToPrepare, previousOf, queueApi, stepFrom } from './musicQueue'
import type { Queue, QueueItem } from './musicQueue'

const item = (id: string, more: Partial<QueueItem> = {}): QueueItem => ({ id, part: 'context', source: 'library', track_id: `trk_${id}`, title: id, artist: 'A', liked: false, ...more })

const queue = (current: QueueItem | null, upcoming: QueueItem[], previous: QueueItem | null = null): Queue => ({
  device_id: 'dev_1',
  version: 3,
  context: { kind: 'album', id: 'alb_1', radio: true },
  settings: { autoplay: true, shuffle: false, repeat: 'off' },
  previous,
  current,
  upcoming,
  window_size: 5,
  counts: {},
  ended: false,
})

describe('stepFrom', () => {
  it('moves to the next song and keeps the one played as previous', () => {
    const a = item('a')
    const { queue: q, next } = stepFrom(queue(a, [item('b'), item('c')]), a)
    expect(next?.id).toBe('b')
    expect(q.current?.id).toBe('b')
    expect(q.previous?.id).toBe('a')
    expect(q.upcoming.map((x) => x.id)).toEqual(['c'])
  })

  it('skips a song the server marks unavailable, without a word', () => {
    const a = item('a')
    const { next, queue: q } = stepFrom(queue(a, [item('b', { unavailable: 'gone' }), item('c')]), a)
    expect(next?.id).toBe('c')
    expect(q.upcoming).toEqual([])
  })

  it('waits at the end when nothing is held', () => {
    const a = item('a')
    const { next, queue: q } = stepFrom(queue(a, []), a)
    expect(next).toBeNull()
    expect(q.current?.id).toBe('a')
  })

  it('steps past a song that is itself in the window (a passing song YouTube refused)', () => {
    const b = item('b', { source: 'youtube', video_id: 'v' })
    const { next } = stepFrom(queue(item('a'), [b, item('c')]), b)
    expect(next?.id).toBe('c')
  })
})

describe('previousOf', () => {
  it('goes back to the song before and puts the current one first again', () => {
    const r = previousOf(queue(item('b'), [item('c')], item('a')))
    expect(r?.prev.id).toBe('a')
    expect(r?.queue.current?.id).toBe('a')
    expect(r?.queue.previous).toBeNull()
    expect(r?.queue.upcoming.map((x) => x.id)).toEqual(['b', 'c'])
  })

  it('has nothing to go back to at the start', () => {
    expect(previousOf(queue(item('a'), []))).toBeNull()
  })
})

describe('firstOf', () => {
  it('plays the current song, or the first available one', () => {
    expect(firstOf(queue(item('a'), [item('b')]))?.id).toBe('a')
    expect(firstOf(queue(item('a', { unavailable: 'offline' }), [item('b', { unavailable: 'gone' }), item('c')]))?.id).toBe('c')
    expect(firstOf(queue(null, []))).toBeNull()
  })
})

describe('asAlbum', () => {
  const ctx = {
    id: 'alb_1',
    title: 'Album',
    artist: 'A',
    year: 2020,
    genre: '',
    format: '',
    hiRes: false,
    palette: ['#000', '#fff', '#c00'],
    motif: 'orb',
    tracks: [
      { n: 1, title: 'a', duration: 100, id: 'trk_a' },
      { n: 2, title: 'b', duration: 100, id: 'trk_b' },
    ],
    addedDaysAgo: 0,
    server: { trackCount: 2, durationMs: 200_000 },
  } as Album

  it('shows a song of the context inside its album, so the page marks it', () => {
    const r = asAlbum(item('b'), ctx)
    expect(r.album).toBe(ctx)
    expect(r.index).toBe(1)
  })

  it('makes an album of one for a song of the radio, with its reason', () => {
    const r = asAlbum(item('z', { part: 'auto', album_id: 'alb_9', reason: { code: 'same_artist', text: 'Même artiste' } }), ctx)
    expect(r.album.id).toBe('alb_9')
    expect(r.album.tracks[0].id).toBe('trk_z')
    expect(r.album.tracks[0].reason).toBe('Même artiste')
  })

  it('reads a passing song from its address, never through a session', () => {
    const r = asAlbum(item('y', { part: 'auto', source: 'youtube', track_id: undefined, video_id: 'abc', ready: true }), null)
    expect(r.album.id).toBe('queue:y')
    expect(r.album.tracks[0].id).toBeUndefined()
    expect(r.album.tracks[0].url).toBe('/api/v1/music/youtube/passing/abc/audio')
  })
})

describe('movedOrder', () => {
  const ups = [item('a'), item('b'), item('c'), item('d')]
  it('moves a song down: the ones up to it first, the rest follow in their order', () => {
    expect(movedOrder(ups, 'b', 1)).toEqual(['a', 'c', 'b'])
  })
  it('moves a song up', () => {
    expect(movedOrder(ups, 'c', -1)).toEqual(['a', 'c', 'b'])
  })
  it('cannot move past either end, nor a song not there', () => {
    expect(movedOrder(ups, 'a', -1)).toBeNull()
    expect(movedOrder(ups, 'd', 1)).toBeNull()
    expect(movedOrder(ups, 'z', 1)).toBeNull()
  })
})

describe('ReplayGain', () => {
  it('turns a gain into what the volume is multiplied by, never above 1', () => {
    expect(gainFactor(undefined)).toBe(1)
    expect(gainFactor(-6)).toBeCloseTo(0.501, 3)
    expect(gainFactor(4)).toBe(1)
    expect(gainFactor(Number.NaN)).toBe(1)
  })
  it('plays a song of the radio at its own loudness, out of its album', () => {
    const it2 = { ...item('r', { part: 'auto' }), replaygain: { track_db: -8, album_db: -5 } } as QueueItem
    expect(asAlbum(it2, null).album.tracks[0].gain).toBe(-8)
    expect(asAlbum(item('n'), null).album.tracks[0].gain).toBeUndefined()
  })
})

describe('nextToPrepare', () => {
  it("loads the queue's next library song", () => {
    const q = queue(item('1'), [item('2'), item('3')])
    expect(nextToPrepare(q, null, 0)).toBe('trk_2')
  })
  it('loads nothing while a song repeats, nor a passing song', () => {
    const q = queue(item('1'), [item('2')])
    expect(nextToPrepare({ ...q, settings: { ...q.settings, repeat: 'one' } }, null, 0)).toBeUndefined()
    const yt = queue(item('1'), [item('y', { source: 'youtube', track_id: undefined, video_id: 'abc' })])
    expect(nextToPrepare(yt, null, 0)).toBeUndefined()
  })
  it("without a queue, the album's next track that is there", () => {
    const a = { server: { trackCount: 3, durationMs: 0 }, tracks: [{ id: 'a' }, { id: 'b', available: false }, { id: 'c' }] } as unknown as Album
    expect(nextToPrepare(null, a, 0)).toBe('c')
    expect(nextToPrepare(null, a, 2)).toBeUndefined()
  })
})

describe('whether the server keeps queues', () => {
  const answers = (...statuses: number[]) => {
    const fetch = vi.fn(async () => {
      const status = statuses.shift() ?? 204
      return new Response(status === 204 ? null : '{}', { status, headers: { 'Content-Type': 'application/json' } })
    })
    vi.stubGlobal('fetch', fetch)
    return fetch
  }
  afterEach(() => {
    followAccount('someone', storage)
    vi.unstubAllGlobals()
  })
  const storage = { getItem: () => null, setItem: () => {}, removeItem: () => {}, key: () => null, length: 0 }

  it('asks again after a page opened signed out', async () => {
    followAccount('someone', storage)
    const fetch = answers(401, 204)
    expect(await queueApi.keeps()).toBe(false)
    expect(await queueApi.keeps()).toBe(true)
    expect(await queueApi.keeps()).toBe(true)
    expect(fetch).toHaveBeenCalledTimes(2)
  })

  it('asks again for another account', async () => {
    followAccount('child', storage)
    answers(403, 204)
    expect(await queueApi.keeps()).toBe(false)
    expect(await queueApi.keeps()).toBe(false)
    followAccount('parent', storage)
    expect(await queueApi.keeps()).toBe(true)
  })
})
