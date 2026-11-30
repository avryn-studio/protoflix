import { describe, expect, it } from 'vitest'
import type { ApiDownload } from '../../lib/downloads'
import { fromServer } from './model'

const download = (more: Partial<ApiDownload>): ApiDownload => ({
  id: 'dl_1',
  name: 'Surveillant.S01E01.FRENCH.1080p.WEB.H264-GL0P.mkv',
  source_kind: 'url',
  route: 'debrid',
  state: 'completed',
  cached_ratio: 1,
  progress: 1,
  bytes_total: 100,
  bytes_done: 100,
  rate_bps: 0,
  eta_ms: null,
  destination_library_id: 'lib_series',
  owner_id: 'acc_1',
  error: null,
  created_at: '2026-11-13T16:20:02Z',
  finished_at: '2026-11-13T16:35:00Z',
  ...more,
})

describe('a download whose work waits to be identified', () => {
  it('is asked about on its card', () => {
    const item = fromServer({}, {})(download({ identify: { item_id: 'itm_1', title: 'Surveillant S01E01' } }))
    expect(item.identify).toEqual({ itemId: 'itm_1', title: 'Surveillant S01E01' })
  })
  it('is not, once recognised', () => {
    expect(fromServer({}, {})(download({})).identify).toBeUndefined()
  })
})

describe('a download in the catalogue', () => {
  it('carries its work and picture to its card', () => {
    const item = fromServer({}, {})(download({ work: { item_id: 'itm_2', kind: 'series', title: 'Surveillant', image: '/api/v1/artwork/art_1' } }))
    expect(item.work).toEqual({ itemId: 'itm_2', kind: 'series', title: 'Surveillant', image: '/api/v1/artwork/art_1' })
  })
})
