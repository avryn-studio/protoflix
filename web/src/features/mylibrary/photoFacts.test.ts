import { beforeAll, describe, expect, it } from 'vitest'
import { loadMyLibraryText } from '../../i18n/dict'
import { byMonth, coords, ratioOf } from './photoFacts'
import type { PrivatePhoto } from './uploads'

beforeAll(() => loadMyLibraryText())

const photo = (id: string, taken: string | null, created = '2026-11-07T10:00:00Z', o: Partial<PrivatePhoto> = {}): PrivatePhoto => ({
  id,
  name: `${id}.jpg`,
  content_type: 'image/jpeg',
  size_bytes: 1000,
  width: 4000,
  height: 3000,
  taken_at: taken,
  location: null,
  orientation: 1,
  url: `/p/${id}/file`,
  thumbnail_url: `/p/${id}/thumbnail`,
  created_at: created,
  ...o,
})

describe('the photo grid', () => {
  it('keeps each picture’s shape, turned as its thumbnail is', () => {
    expect(ratioOf({ width: 4000, height: 3000, orientation: 1 })).toBeCloseTo(4 / 3)
    expect(ratioOf({ width: 4000, height: 3000, orientation: 6 })).toBeCloseTo(3 / 4)
    // A panorama stays readable, an unknown size is a square.
    expect(ratioOf({ width: 12000, height: 1000, orientation: 1 })).toBe(3)
    expect(ratioOf({ width: 0, height: 0, orientation: 1 })).toBe(1)
  })

  it('groups by the month the camera says, newest first, else the day it arrived', () => {
    const months = byMonth([photo('a', '2024-07-14T15:30:00'), photo('b', null, '2026-11-07T10:00:00Z'), photo('c', '2024-07-02T09:00:00'), photo('d', '2025-01-01T00:10:00')])
    expect(months.map((m) => [m.key, m.photos.map((p) => p.id)])).toEqual([
      ['2026-11', ['b']],
      ['2025-01', ['d']],
      ['2024-07', ['a', 'c']],
    ])
    expect(months[2].label).toBe('Juillet 2024')
  })

  it('says a place in degrees, with its cardinal points', () => {
    expect(coords(48.85661, 2.35222)).toBe('48,8566° N · 2,3522° E')
    expect(coords(-33.8688, -151.2093)).toBe('33,8688° S · 151,2093° O')
  })
})
