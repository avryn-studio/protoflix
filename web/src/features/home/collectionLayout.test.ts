import { describe, expect, it } from 'vitest'
import { spanOf } from './collectionLayout'

/** The spans of a wall of n titles, the lead first. */
const wall = (n: number) => Array.from({ length: n }, (_, i) => spanOf(i, n) ?? '-')

/** The cells a wall fills on four columns: the lead 4, a wide tile 2, a banner 4, any other 1. */
const cells = (n: number) => (n < 4 ? n : wall(n).reduce((sum, s, i) => sum + (i === 0 ? 4 : s === 'wide' ? 2 : s === 'full' ? 4 : 1), 0))

describe('collection wall', () => {
  it('lets two or three titles share the width', () => {
    expect(wall(3)).toEqual(['-', '-', '-'])
  })

  it('ends every wall from four titles on a full row', () => {
    for (let n = 4; n <= 16; n++) expect(cells(n) % 4, `${n} titles`).toBe(0)
  })

  it('turns a lone last title into a banner', () => {
    expect(wall(6)).toEqual(['-', '-', '-', '-', '-', 'full'])
  })

  it('widens the third title beside the lead of four', () => {
    expect(wall(4)).toEqual(['-', '-', '-', 'wide'])
  })
})
