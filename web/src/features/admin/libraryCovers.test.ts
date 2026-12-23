import { describe, expect, it } from 'vitest'
import { coversOf } from './libraryCovers'

const it_ = (...a: [string, string][]) => ({ artwork: a.map(([kind, url]) => ({ kind, url })) }) as Parameters<typeof coversOf>[0][number]

describe('the pictures of a library', () => {
  it('are one per title, of the first kind it has, and never twice the same', () => {
    const items = [it_(['backdrop', '/b1'], ['poster', '/p1']), it_(['backdrop', '/b2']), {}, it_(['poster', '/p1']), it_(['poster', '/p3'])]
    expect(coversOf(items, ['poster'])).toEqual(['/p1', '/p3'])
    expect(coversOf(items, ['poster', 'backdrop'])).toEqual(['/p1', '/b2', '/p3'])
  })

  it('stop at what a card shows', () => {
    expect(coversOf(Array.from({ length: 40 }, (_, i) => it_(['poster', `/p${i}`])), ['poster'])).toHaveLength(12)
  })
})
