import { describe, expect, it } from 'vitest'
import { adaptMessage, autoNow, bufferAhead, Throughput } from './adaptive'

const ranges = (...r: [number, number][]) => ({ length: r.length, start: (i: number) => r[i][0], end: (i: number) => r[i][1] })

describe('automatic quality', () => {
  it('measures the link from the segments, once two came', () => {
    const tp = new Throughput(3)
    tp.sample(1_000_000, 1000)
    expect(tp.estimate()).toBeUndefined()
    tp.sample(1_000_000, 1000)
    expect(tp.estimate()).toBe(8_000_000)
    // Too small to say anything: left out.
    tp.sample(2_000, 1)
    expect(tp.estimate()).toBe(8_000_000)
    // The oldest goes once three are kept: bytes over time, not a mean of rates.
    tp.sample(1_000_000, 4000)
    tp.sample(1_000_000, 4000)
    expect(tp.estimate()).toBe(Math.round((3_000_000 * 8 * 1000) / 9000))
    tp.reset()
    expect(tp.estimate()).toBeUndefined()
  })

  it('counts what is held ahead in the range that holds the position', () => {
    expect(bufferAhead(ranges([0, 10], [30, 50]), 34)).toBe(16_000)
    expect(bufferAhead(ranges([0, 10]), 20)).toBe(0)
    expect(bufferAhead(ranges(), 0)).toBe(0)
  })

  it('says why and to what', () => {
    expect(adaptMessage({ max_bitrate_bps: 4_000_000, direction: 'down', reason: 'throughput_low' }, 720)).toBe('Connexion plus lente : qualité réduite à 720p')
    expect(adaptMessage({ max_bitrate_bps: 2_000_000, direction: 'down', reason: 'stalls' })).toBe('Lecture saccadée : qualité réduite')
    expect(adaptMessage({ max_bitrate_bps: 8_000_000, direction: 'up', reason: 'throughput_high' }, 1080)).toBe('Connexion meilleure : qualité remontée à 1080p')
    expect(adaptMessage({ max_bitrate_bps: 0, direction: 'up', reason: 'throughput_high' })).toBe('Connexion meilleure : retour au fichier d’origine')
  })

  it('shows in « Automatique » what it chose, only while it holds a limit', () => {
    const list = [
      { id: 'auto', detail: 'x' },
      { id: '720p', detail: 'y' },
    ]
    expect(autoNow(list, null)).toBe(list)
    expect(autoNow(list, { advice: { max_bitrate_bps: 0, direction: 'up', reason: 'throughput_high' } })).toBe(list)
    expect(autoNow(list, { advice: { max_bitrate_bps: 4_000_000, direction: 'down', reason: 'stalls' }, height: 720 }).map((q) => q.detail)).toEqual(['En ce moment 720p, selon votre connexion', 'y'])
  })
})

describe('the buffer a start holds on a tight link', () => {
  it('holds 4 s when the stream takes more than three quarters of the link', async () => {
    const { startBufferMs } = await import('./adaptive')
    // Measured on the Pixel at 3 Mb/s: 2.4 Mb/s for 2.75 measured.
    expect(startBufferMs(2_400_000, 2_750_000)).toBe(4000)
  })

  it('plays at once with room on the link, or when either rate is unknown', async () => {
    const { startBufferMs } = await import('./adaptive')
    expect(startBufferMs(2_000_000, 2_750_000)).toBe(0)
    expect(startBufferMs(undefined, 2_750_000)).toBe(0)
    expect(startBufferMs(2_400_000, null)).toBe(0)
  })

  it('never waits for more than is left to play', async () => {
    const { startBufferMs } = await import('./adaptive')
    expect(startBufferMs(2_400_000, 2_750_000, 3000)).toBe(2500)
    expect(startBufferMs(2_400_000, 2_750_000, 200)).toBe(0)
  })
})
