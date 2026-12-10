// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { Clock, correction, expectedMs, newer, roomPath, runsNow } from './together'
import type { Reply } from './together'

describe('synced playback', () => {
  it('reads the server clock from the shortest round trip', () => {
    const c = new Clock()
    c.sample(1000, 1400, 6000) // 400 ms trip: the server answered around 1200 local
    expect(c.offset).toBe(4800)
    c.sample(2000, 2040, 7030) // 40 ms trip: more precise
    expect(c.offset).toBe(5010)
    c.sample(3000, 3900, 9000) // a slow trip does not replace it
    expect(c.offset).toBe(5010)
    expect(c.now(100)).toBe(5110)
  })

  it('knows where the room is', () => {
    const r = { playing: true, position_ms: 60_000, at_ms: 10_000 }
    expect(expectedMs(r, 15_000)).toBe(65_000)
    expect(expectedMs({ ...r, playing: false }, 15_000)).toBe(60_000)
    // A resume announced ahead: still at the position, and not running yet.
    expect(expectedMs(r, 9_500)).toBe(60_000)
    expect(runsNow(r, 9_500)).toBe(false)
    expect(runsNow(r, 10_000)).toBe(true)
  })

  it('jumps when far, nudges the rate when near, leaves it alone when close', () => {
    expect(correction(2_000)).toEqual({ seek: true, rate: 1 })
    expect(correction(-1_600)).toEqual({ seek: true, rate: 1 })
    expect(correction(800)).toEqual({ seek: false, rate: 0.95 })
    expect(correction(-800)).toEqual({ seek: false, rate: 1.05 })
    expect(correction(200)).toEqual({ seek: false, rate: 1 })
    // A catch-up under way goes on below the threshold, and stops once settled.
    expect(correction(-200, true)).toEqual({ seek: false, rate: 1.05 })
    expect(correction(-80, true)).toEqual({ seek: false, rate: 1 })
  })

  it('opens the player where the room is', () => {
    expect(roomPath({ item_id: 'itm_1', title_id: 'itm_1', name: 'Film' }, 125.7)).toBe('/lecture/itm_1?t=125')
    expect(roomPath({ item_id: 'itm_2', title_id: 'itm_9', season: 1, episode: 3, name: 'Ép. 3' }, 0)).toBe('/lecture/itm_9?s=1&e=3&t=0')
  })

  it('keeps the newer state of a room', () => {
    const at = (id: string, version: number) => ({ room: { id, version }, server_time_ms: 0 }) as unknown as Reply
    expect(newer(at('a', 2), at('a', 3))?.room.version).toBe(3)
    expect(newer(at('a', 4), at('a', 3))?.room.version).toBe(4)
    expect(newer(at('a', 4), at('b', 9))?.room.id).toBe('a')
    expect(newer(null, at('b', 1))?.room.id).toBe('b')
  })
})
