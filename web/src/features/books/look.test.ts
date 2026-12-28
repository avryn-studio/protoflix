import { describe, expect, it } from 'vitest'
import { follows } from './view'
import type { Shown } from './view'
import { entryAt, flatten, frameSettings, papers, parseLook, percentAt, placeAt, usual } from './look'

/** Contrast of two colours (WCAG 2). */
function contrast(a: string, b: string) {
  const l = (hex: string) => {
    const [r, g, bl] = [1, 3, 5].map((i) => Number.parseInt(hex.slice(i, i + 2), 16) / 255).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
    return 0.2126 * r + 0.7152 * g + 0.0722 * bl
  }
  const [x, y] = [l(a), l(b)].sort((m, n) => n - m)
  return (x + 0.05) / (y + 0.05)
}

describe('the look kept on the device', () => {
  it('falls back to the usual look for anything unknown', () => {
    expect(parseLook(null)).toEqual(usual)
    expect(parseLook('not json')).toEqual(usual)
    expect(parseLook('[]')).toEqual(usual)
    expect(parseLook('{"theme":"pink","size":9000,"zoom":"x","flow":"scroll","spread":false}')).toEqual({ ...usual, flow: 'scroll', spread: false })
    expect(parseLook('{"invert":"yes"}').invert).toBe(false)
    expect(parseLook('{"invert":true}').invert).toBe(true)
  })

  it('keeps every theme readable', () => {
    for (const p of Object.values(papers)) {
      expect(contrast(p.ink, p.paper)).toBeGreaterThan(7)
      for (const on of [p.paper, p.raise]) {
        expect(contrast(p.dim, on)).toBeGreaterThan(4.5)
        expect(contrast(p.accent, on)).toBeGreaterThan(4.5)
      }
    }
  })

  it('takes two columns only where they fit, and never a line too long', () => {
    expect(frameSettings(usual, 390, '', true).settings.columns).toBe(1)
    const wide = frameSettings(usual, 1920, '', true)
    expect(wide.settings.columns).toBe(2)
    expect(wide.frame).toBeLessThan(1920)
    expect(frameSettings({ ...usual, spread: false }, 1920, '', true).settings.columns).toBe(1)
    expect(frameSettings({ ...usual, flow: 'scroll' }, 1920, '', true).settings.columns).toBe(1)
    const one = frameSettings({ ...usual, spread: false }, 1920, '', true)
    expect(1920 - 2 * one.settings.side).toBeLessThanOrEqual(one.settings.size * 34 + 1)
  })
})

describe('where one stands', () => {
  const lengths = [100, 300, 600]
  it('goes from a place to the percent and back', () => {
    expect(percentAt(lengths, 0, 0)).toBe(0)
    expect(percentAt(lengths, 1, 150)).toBeCloseTo(0.25)
    for (const p of [0, 0.05, 0.1, 0.39, 0.4, 0.77]) {
      const to = placeAt(lengths, p)
      expect(percentAt(lengths, to.place, to.offset)).toBeCloseTo(p, 1)
    }
    expect(placeAt(lengths, 1).place).toBe(2)
  })
  it('weighs the chapters of a picture book the same', () => {
    expect(percentAt([0, 0, 0, 0], 2, 0)).toBe(0.5)
    expect(placeAt([0, 0, 0, 0], 0.5)).toEqual({ place: 2, offset: 0 })
  })
  it('ends a book read through, not one jumped into', () => {
    const at = (s: Partial<Shown>): Shown => ({ place: 0, offset: 0, until: 100, percent: 0, page: 0, pages: 2, end: false, text: '', ...s })
    expect(follows(at({}), at({ offset: 100, until: 200, page: 1 }))).toBe(true)
    expect(follows(at({}), at({ offset: 400, until: 500, page: 1 }))).toBe(false)
    expect(follows(at({ offset: 100, page: 1 }), at({ place: 1 }))).toBe(true)
    expect(follows(at({}), at({ place: 1 }))).toBe(false)
    expect(follows(at({ page: 1 }), at({ place: 1, page: 1 }))).toBe(false)
    expect(follows(at({ page: 1 }), at({ place: 2 }))).toBe(false)
    // Two pages of a PDF facing each other: the next one is two further.
    expect(follows(at({ page: 1, through: 1 }), at({ place: 2 }))).toBe(true)
  })
  it('finds the entry of the contents', () => {
    const lines = flatten([{ title: 'Un', chapter: 0, offset: 0, children: [{ title: 'Un, suite', chapter: 0, offset: 50 }] }, { title: 'Deux', chapter: 2, offset: 0 }, { title: 'Perdu', chapter: -1, offset: 0 }])
    expect(lines.map((l) => l.depth)).toEqual([0, 1, 0, 0])
    expect(lines[entryAt(lines, 0, 10)].title).toBe('Un')
    expect(lines[entryAt(lines, 1, 0)].title).toBe('Un, suite')
    expect(lines[entryAt(lines, 2, 5)].title).toBe('Deux')
    expect(entryAt([], 0, 0)).toBe(-1)
  })
})
