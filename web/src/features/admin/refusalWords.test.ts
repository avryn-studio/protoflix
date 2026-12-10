import { describe, expect, it } from 'vitest'
import { describeRefusal } from './refusalWords'

describe('describeRefusal', () => {
  it('names the card, the codec, its bits and its HDR', () => {
    const r = { chain: 'vaapi:/dev/dri/renderD128', codec: 'hevc', bit_depth: 10, hdr: 'hdr10', seen_at: '2026-12-10T12:00:00Z', times: 2 }
    expect(describeRefusal(r, (n) => (n.startsWith('vaapi') ? 'AMD · renderD128' : n))).toBe('AMD · renderD128 · HEVC · 10 bits · HDR10')
  })
  it('says the file as it is, and SDR', () => {
    const r = { chain: '', codec: 'h264', bit_depth: 8, seen_at: '2026-12-10T12:00:00Z', times: 1 }
    expect(describeRefusal(r, (n) => n)).toBe('Le fichier tel quel · H264 · 8 bits · SDR')
  })
})
