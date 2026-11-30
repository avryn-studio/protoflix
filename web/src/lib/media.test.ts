import { describe, expect, it } from 'vitest'
import { mediaSrc } from './media'

describe('mediaSrc', () => {
  it('offers the server artwork at the widths the server makes', () => {
    const m = mediaSrc('/api/v1/artwork/art_1', 'poster')
    expect(m.src).toBe('/api/v1/artwork/art_1?w=360')
    expect(m.srcSet).toBe('/api/v1/artwork/art_1?w=360 360w, /api/v1/artwork/art_1?w=720 720w, /api/v1/artwork/art_1?w=1440 1440w, /api/v1/artwork/art_1?w=2880 2880w')
  })

  it('keeps any other address as is, and the demo files at their two widths', () => {
    expect(mediaSrc('/api/v1/admin/metadata/image?p=x', 'poster')).toEqual({ src: '/api/v1/admin/metadata/image?p=x', srcSet: undefined })
    expect(mediaSrc('dune', 'poster').src).toBe('/media/dune-400.webp')
  })
})
