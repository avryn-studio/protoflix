import { describe, expect, it } from 'vitest'
import { t as dict } from '../../i18n'
import { chapterAt, serverChapters } from './playback'

const c = (start_ms: number, end_ms: number, title = '') => ({ start_ms, end_ms, title })

describe('server chapters', () => {
  it('become seconds, end to end, from 0 to the end', () => {
    const list = serverChapters([c(2_000, 60_000, 'Intro'), c(61_000, 300_000, 'Milieu'), c(300_000, 590_000, 'Fin')], 600)
    expect(list).toEqual([
      { start: 0, end: 61, name: 'Intro' },
      { start: 61, end: 300, name: 'Milieu' },
      { start: 300, end: 600, name: 'Fin' },
    ])
  })

  it('name an untitled chapter by its number in the file', () => {
    const list = serverChapters([c(0, 10_000, 'A'), c(10_000, 20_000, '  ')], 20)
    expect(list[1].name).toBe(dict.player.chapters.chapter(2))
  })

  it('drop those past the end or out of order', () => {
    const list = serverChapters([c(0, 10_000, 'A'), c(5_000, 8_000, 'B'), c(0, 1_000, 'C'), c(20_000, 30_000, 'D'), c(90_000, 99_000, 'E')], 60)
    expect(list.map((x) => x.name)).toEqual(['A', 'B', 'D'])
    expect(list.at(-1)).toMatchObject({ start: 20, end: 60 })
  })

  it('are none when the file has none', () => {
    expect(serverChapters([], 600)).toEqual([])
    expect(serverChapters(undefined, 600)).toEqual([])
  })
})

describe('the chapter at a position', () => {
  const list = serverChapters([c(0, 0, 'A'), c(100_000, 0, 'B')], 200)
  it('is the one it falls in, the last holding its very end', () => {
    expect(chapterAt(list, 0)?.name).toBe('A')
    expect(chapterAt(list, 99.9)?.name).toBe('A')
    expect(chapterAt(list, 100)?.name).toBe('B')
    expect(chapterAt(list, 200)?.name).toBe('B')
    expect(chapterAt(list, 201)).toBeUndefined()
    expect(chapterAt([], 10)).toBeUndefined()
  })
})
