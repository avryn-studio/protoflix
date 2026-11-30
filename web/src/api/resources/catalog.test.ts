import { describe, expect, it } from 'vitest'
import { browseQuery } from './catalog'

describe('catalogue filters sent to the server', () => {
  it('says one year as a range of one, and leaves the default sort out', () => {
    expect(browseQuery({ kind: 'movie', year: 2019, sort: 'added_desc' })).toBe('kind=movie&year_min=2019&year_max=2019')
  })

  it('keeps every filter, in a stable order (the cache key)', () => {
    expect(browseQuery({ kind: 'series', genre: 'Science-fiction', quality: 'hdr', sort: 'title_asc' })).toBe('kind=series&genre=Science-fiction&quality=hdr&sort=title_asc')
  })

  it('asks the facets without the sort', () => {
    expect(browseQuery({ kind: 'movie', quality: '2160p', sort: 'year_desc' }, false)).toBe('kind=movie&quality=2160p')
  })
})
