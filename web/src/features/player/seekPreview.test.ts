import { describe, expect, it } from 'vitest'
import { previewFrame } from '../../lib/library'
import { sheetsAround, spriteStyle } from './seekPreview'

// 100 tiles a sheet, one every 10 s: sheet 0 covers 0–990 s, sheet 1 1000–1990 s.
const p = { interval_ms: 10_000, tile_width: 320, tile_height: 180, columns: 10, rows: 10, frames: 250, sheets: ['/s0', '/s1', '/s2'] }

describe('sheets to load', () => {
  it('are the one under the pointer and its nearer neighbour', () => {
    expect(sheetsAround(p, 100_000)).toEqual({ sheet: '/s0', neighbour: undefined })
    expect(sheetsAround(p, 800_000)).toEqual({ sheet: '/s0', neighbour: '/s1' })
    expect(sheetsAround(p, 1_100_000)).toEqual({ sheet: '/s1', neighbour: '/s0' })
    expect(sheetsAround(p, 99_999_999)).toEqual({ sheet: '/s2', neighbour: '/s1' })
  })
})

describe('a tile drawn in its box', () => {
  it('scales the sheet to a tile per box width and places it in percentages', () => {
    const s = spriteStyle(previewFrame(p, 125_000), 3200, 1800) // column 2, row 1
    expect(s.backgroundImage).toBe('url("/s0")')
    expect(s.backgroundSize).toBe('1000% auto')
    expect(s.backgroundPosition).toBe(`${(640 / 2880) * 100}% ${(180 / 1620) * 100}%`)
  })

  it('reaches the last column and row exactly', () => {
    expect(spriteStyle(previewFrame(p, 990_000), 3200, 1800).backgroundPosition).toBe('100% 100%')
  })

  it('copes with a sheet one tile wide or high', () => {
    expect(spriteStyle({ sheet: '/x', x: 0, y: 0, width: 320, height: 180 }, 320, 180).backgroundPosition).toBe('0% 0%')
  })
})
