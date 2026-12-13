import { describe, expect, it } from 'vitest'
import { choose, factsOf, merge, noFilters } from './search'

const r = (title: string, seeders = 1, size = 1) => ({ title, seeders, size, magnet: '', source: 's' })

describe('search results', () => {
  it('reads what a title says', () => {
    expect(factsOf('Transformers.2007.MULTI.VFF.2160p.UHD.BluRay.4KLight.10bit.DV.HDR10.AC3.5.1.x265-QTZ')).toEqual({
      quality: '2160p',
      language: 'fr',
      tags: ['4K', 'Dolby Vision', 'HDR', 'MULTI', 'Light', 'H.265'],
      name: 'Transformers',
      years: '2007',
      set: false,
    })
    expect(factsOf('Serie.S01.VOSTFR.1080p.WEB.H264-X')).toMatchObject({ quality: '1080p', language: 'vost' })
    expect(factsOf('Un titre sans rien')).toEqual({ quality: undefined, language: undefined, tags: [], name: 'Un titre sans rien', years: '', set: false })
  })

  it('gives the title as one says it', () => {
    const said = (t: string) => {
      const { name, years, set } = factsOf(t)
      return [name, years, set]
    }
    expect(said('Transformers.COLLECTION.(2007-2017).MULTI.VFF.2160p.BluRay-QTZ')).toEqual(['Transformers', '2007–2017', true])
    expect(said('Transformers.IMAX.COLLECTION.2007.2017.MULTI.1080p')).toEqual(['Transformers IMAX', '2007–2017', true])
    expect(said('1917.2019.FRENCH.1080p.WEB.H264')).toEqual(['1917', '2019', false])
    expect(said('The.Last.of.Us.S02E03.MULTi.1080p')).toEqual(['The Last of Us', 'S02E03', false])
    expect(said('Le Parrain - Trilogie (1972-1990) MULTi')).toEqual(['Le Parrain - Trilogie', '1972–1990', true])
  })

  it('adds a page without repeating, then filters and sorts', () => {
    const one = merge([], [r('A.1080p.FRENCH', 3, 10), r('B.2160p.MULTi', 9, 0)])
    const both = merge(one, [r('B.2160p.MULTi', 9, 0), r('C.1080p.VOSTFR', 50, 5)])
    expect(both.map((x) => x.title[0])).toEqual(['A', 'B', 'C'])
    expect(choose(both, noFilters).map((x) => x.title[0])).toEqual(['C', 'B', 'A'])
    expect(choose(both, { ...noFilters, quality: '1080p', language: 'fr' }).map((x) => x.title[0])).toEqual(['A'])
    expect(choose(both, { ...noFilters, sort: 'smallest' }).map((x) => x.title[0])).toEqual(['C', 'A', 'B'])
  })
})
