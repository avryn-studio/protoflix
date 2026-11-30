import { describe, expect, it } from 'vitest'
import { markerAt, previewFrame } from './library'
import { mediaSrc } from './media'

const p = { interval_ms: 10_000, tile_width: 320, tile_height: 180, columns: 10, rows: 10, frames: 250, sheets: ['/s0', '/s1', '/s2'] }

describe('seek-bar images', () => {
  it('finds a position on its sheet, left to right then top to bottom', () => {
    expect(previewFrame(p, 0)).toMatchObject({ sheet: '/s0', x: 0, y: 0 })
    expect(previewFrame(p, 125_000)).toMatchObject({ sheet: '/s0', x: 2 * 320, y: 1 * 180 }) // frame 12
    expect(previewFrame(p, 1_005_000)).toMatchObject({ sheet: '/s1', x: 0, y: 0 }) // frame 100
  })

  it('keeps to the last frame past the end', () => {
    expect(previewFrame(p, 99_999_999)).toMatchObject({ sheet: '/s2', x: 9 * 320, y: 4 * 180 }) // frame 249
  })
})

describe('people and sagas pictures', () => {
  it('are sized by the server, like artwork', () => {
    expect(mediaSrc('/api/v1/people/prs_1/photo', 'poster').src).toBe('/api/v1/people/prs_1/photo?w=360')
    expect(mediaSrc('/api/v1/collections/col_1/artwork/backdrop', 'backdrop').src).toBe('/api/v1/collections/col_1/artwork/backdrop?w=1440')
  })
})

describe('credits markers', () => {
  const markers = [
    { kind: 'intro' as const, start_ms: 30_000, end_ms: 95_000 },
    { kind: 'credits' as const, start_ms: 2_500_000, end_ms: 2_580_000 },
  ]
  it('say the span the position is in, its last second excluded', () => {
    expect(markerAt(markers, 'intro', 31)?.end_ms).toBe(95_000)
    expect(markerAt(markers, 'intro', 94.5)).toBeUndefined()
    expect(markerAt(markers, 'intro', 29)).toBeUndefined()
    expect(markerAt(markers, 'credits', 2_510)?.kind).toBe('credits')
    expect(markerAt(undefined, 'intro', 40)).toBeUndefined()
  })
})
