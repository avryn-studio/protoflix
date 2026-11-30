import { describe, expect, it } from 'vitest'
import { pathMapOf, whole } from './migration'
import type { MigrationReport } from './migration'

describe('a migration report', () => {
  it('has its lists even when the server sends null for an empty one', () => {
    // Everything matched: the server once sent `unmatched: null`, and the page broke on it.
    const r = whole({ unmatched: null, path_map: null, users: [], libraries: [{ name: 'Films', kind: 'movies', folders: null }] } as unknown as MigrationReport)
    expect(r.unmatched).toEqual([])
    expect(r.path_map).toEqual([])
    expect(r.libraries[0].folders).toEqual([])
  })
})

describe('the path map sent', () => {
  it('drops the rows left empty and trims the others', () => {
    expect(pathMapOf([{ from: ' /data ', to: '/media ' }, { from: '', to: '/x' }])).toEqual([{ from: '/data', to: '/media' }])
  })
})
