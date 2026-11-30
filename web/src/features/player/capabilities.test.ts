// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

type Probe = { main10_4k?: boolean; main10_hd?: boolean; main_4k?: boolean; hdr?: boolean; screenHdr?: boolean }

/** A browser that decodes what `p` says, on a screen that is HDR or not. */
function browser(p: Probe) {
  vi.stubGlobal('MediaSource', { isTypeSupported: () => true })
  vi.stubGlobal('matchMedia', (q: string) => ({ matches: q.includes('dynamic-range: high') ? !!p.screenHdr : false }))
  Object.defineProperty(navigator, 'mediaCapabilities', {
    configurable: true,
    value: {
      decodingInfo: async ({ video }: { video: { contentType: string; transferFunction?: string } }) => {
        const c = video.contentType
        const ok = video.transferFunction
          ? !!p.hdr
          : c.includes('hvc1.2.4.L153') ? !!p.main10_4k : c.includes('hvc1.2.4.L123') ? !!p.main10_hd : c.includes('hvc1.1.6') ? !!p.main_4k : false
        return { supported: ok, smooth: ok, powerEfficient: ok }
      },
    },
  })
}

beforeEach(() => {
  vi.resetModules()
  sessionStorage.clear()
})
afterEach(() => vi.unstubAllGlobals())

const load = () => import('./capabilities')

describe('what the browser tells the server', () => {
  it('declares HEVC 4K 10 bits and HDR10 only when proven, H.264 always beside it', async () => {
    browser({ main10_4k: true, main_4k: true, hdr: true, screenHdr: true })
    const caps = await (await load()).capabilitiesFor('original', 'web-chromium@1')
    expect(caps.video).toEqual([
      { codec: 'h264', max_width: 3840, max_height: 2160, bit_depths: [8] },
      { codec: 'hevc', max_width: 3840, max_height: 2160, bit_depths: [8, 10], hdr: ['hdr10'] },
    ])
  })

  it('keeps HDR out on a screen that does not show it', async () => {
    browser({ main10_4k: true, hdr: true, screenHdr: false })
    const caps = await (await load()).capabilitiesFor('original', 'web-chromium@1')
    expect(caps.video?.[1]).toEqual({ codec: 'hevc', max_width: 3840, max_height: 2160, bit_depths: [10] })
  })

  it('sends only its profile when HEVC is not proven, as before', async () => {
    browser({})
    expect(await (await load()).capabilitiesFor('original', 'web-firefox@1')).toEqual({ profile: 'web-firefox@1' })
  })

  it('stops offering HEVC once the browser failed to decode it', async () => {
    browser({ main10_4k: true })
    const m = await load()
    m.forgetHevc()
    expect((await m.capabilitiesFor('original', 'web-chromium@1')).video).toBeUndefined()
  })

  /**
   * A link: 50 ms of latency, then `burst` bytes at once (a modem's or operator's bucket), then
   * `mbps`. The test file comes in 64 KiB chunks; the clock moves as they come.
   */
  function link(mbps: number, burst: number) {
    let clock = 0
    vi.spyOn(performance, 'now').mockImplementation(() => clock)
    vi.stubGlobal('fetch', async (url: string) => {
      const bytes = Number(new URL(url, 'http://x').searchParams.get('bytes'))
      clock += 50
      let sent = 0
      const body = new ReadableStream<Uint8Array>({
        pull(c) {
          if (sent >= bytes) return c.close()
          const n = Math.min(64 * 1024, bytes - sent)
          if (sent >= burst) clock += (n * 8) / (mbps * 1000)
          sent += n
          c.enqueue(new Uint8Array(n))
        },
      })
      return new Response(body)
    })
    return () => clock
  }

  it('measures the link for « auto », latency set aside', async () => {
    browser({})
    link(100, 256 * 1024)
    const caps = await (await load()).capabilitiesFor('auto', 'web-chromium@1')
    expect(caps.max_bitrate_bps).toBeGreaterThan(95_000_000)
    expect(caps.max_bitrate_bps).toBeLessThan(105_000_000)
  })

  it('reads a slow link after its burst, and soon (3 Mb/s behind a 256 KiB burst)', async () => {
    browser({})
    const clock = link(3, 256 * 1024)
    const m = await load()
    const caps = await m.capabilitiesFor('auto', 'web-chromium@1')
    // The burst came at once: counted, it would say some hundred Mb/s.
    expect(caps.max_bitrate_bps).toBeGreaterThan(2_800_000)
    expect(caps.max_bitrate_bps).toBeLessThan(3_300_000)
    // The playback waited for the probe at most PROBE_MS, and a chunk.
    expect(clock()).toBeLessThan(m.PROBE_MS + 300)
  })

  it('still says something on a link too slow to get past the burst', async () => {
    browser({})
    link(0.5, 128 * 1024)
    const caps = await (await load()).capabilitiesFor('auto', 'web-chromium@1')
    // All that came over all the time: the burst makes it a little more than 0,5 Mb/s, not nothing.
    expect(caps.max_bitrate_bps).toBeGreaterThan(400_000)
    expect(caps.max_bitrate_bps).toBeLessThan(1_000_000)
  })
})

describe('a link’s speed from one read', () => {
  it('is the pace after the burst', async () => {
    const { estimateBps } = await load()
    // 512 KiB at once, then 1 MiB in 1 s.
    expect(estimateBps([[1, 512 * 1024], [1001, 1536 * 1024]])).toBe(8_388_608)
  })

  it('is nothing when nothing came', async () => {
    const { estimateBps } = await load()
    expect(estimateBps([])).toBeNull()
  })
})
