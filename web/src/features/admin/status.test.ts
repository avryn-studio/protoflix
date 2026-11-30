import { describe, expect, it } from 'vitest'
import { playModeMeta } from './status'

describe('a finished play’s mode', () => {
  it('says « Son converti » for a transcode that kept the picture, as the player does', () => {
    expect(playModeMeta('transcode', true).label).toBe('Son converti')
    expect(playModeMeta('transcode', true).tone).toBe('info')
  })

  it('stays a transcode when the picture was converted, unknown, or the server is older', () => {
    expect(playModeMeta('transcode', false).label).toBe('Transcodage')
    expect(playModeMeta('transcode', null).label).toBe('Transcodage')
    expect(playModeMeta('transcode').label).toBe('Transcodage')
    expect(playModeMeta('direct_play', true).label).toBe('Lecture directe')
  })
})
