import { describe, expect, it } from 'vitest'
import type { TitleDetail } from '../../data/titles'
import { nextUp, resolve } from './playback'

const series = (...progress: (number | undefined)[]) =>
  ({ title: 'S', kind: 'series', seasons: [{ n: 1, episodes: progress.map((p, i) => ({ n: i + 1, title: `E${i + 1}`, runtime: '40 min', progress: p })) }] }) as unknown as TitleDetail

describe('the episode a series goes on with', () => {
  it.each([
    ['nothing seen: the first', [undefined, undefined], 1],
    ['the first one seen: the second', [1, undefined], 2],
    ['one started: that one', [undefined, undefined, 0.4], 3],
    ['all seen: from the start', [1, 1], 1],
  ])('%s', (_name, progress, n) => {
    expect(resolve(series(...progress)).episode?.ep.n).toBe(n)
  })
  it('is the one the play button names', () => {
    expect(nextUp(series(1, undefined))?.ep.n).toBe(2)
    expect(nextUp(series(1, 1))).toBeNull()
  })
  it('the one asked for comes first', () => {
    expect(resolve(series(1, undefined, 0.4), 1, 1).episode?.ep.n).toBe(1)
  })
})
