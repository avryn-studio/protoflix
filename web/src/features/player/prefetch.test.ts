// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import type Hls from 'hls.js/light'
import { claim, dropPrefetched, handOverPrefetched, memoryLoaders, parsePlaylist, prefetchStream } from './prefetch'

const base = 'http://pf.test/hls/tok/index.m3u8'
const playlist = (n: number, end = false) =>
  ['#EXTM3U', '#EXT-X-TARGETDURATION:2', '#EXT-X-MAP:URI="init.mp4"', ...Array.from({ length: n }, (_, i) => `#EXTINF:2.000,\nseg${String(i).padStart(5, '0')}.m4s`), end ? '#EXT-X-ENDLIST' : '']
    .filter(Boolean)
    .join('\n')
const seg = (i: number) => `http://pf.test/hls/tok/seg${String(i).padStart(5, '0')}.m4s`

/** A server that writes its playlist after `delay` readings, `per` segments at each reading. */
function server({ delay = 0, per = 10, end = false } = {}) {
  let reads = 0
  const asked: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      asked.push(url)
      if (url === base) {
        reads++
        if (reads <= delay) return Promise.resolve(new Response('', { status: 404 }))
        return Promise.resolve(new Response(playlist(Math.min(30, (reads - delay) * per), end)))
      }
      return Promise.resolve(new Response(new Uint8Array(1000)))
    }),
  )
  return asked
}

afterEach(() => {
  dropPrefetched()
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('the first seconds of the next episode, in memory', () => {
  it('reads a playlist as far as it is written', () => {
    const p = parsePlaylist(playlist(2), base)
    expect(p.init).toBe('http://pf.test/hls/tok/init.mp4')
    expect(p.segments).toEqual([
      { url: seg(0), seconds: 2 },
      { url: seg(1), seconds: 2 },
    ])
    expect(p.complete).toBe(false)
    expect(parsePlaylist(playlist(1, true), base).complete).toBe(true)
  })

  it('downloads the init and the first 10 s, no further', async () => {
    const asked = server()
    await prefetchStream(base)
    expect(asked.filter((u) => u !== base)).toEqual(['http://pf.test/hls/tok/init.mp4', seg(0), seg(1), seg(2), seg(3), seg(4)])
    expect(await claim(seg(0))).toBeInstanceOf(ArrayBuffer)
    // Handed over once.
    expect(claim(seg(0))).toBeUndefined()
    expect(typeof (await claim(base))).toBe('string')
  })

  it('asks again until the server has written its playlist', async () => {
    vi.useFakeTimers()
    const asked = server({ delay: 3, per: 2 })
    const done = prefetchStream(base)
    await vi.advanceTimersByTimeAsync(5000)
    await done
    expect(asked.filter((u) => u === base).length).toBeGreaterThan(3)
    expect(claim(seg(4))).toBeDefined()
    expect(claim(seg(5))).toBeUndefined()
  })

  it('lets go only for the session it was held for', async () => {
    server()
    await prefetchStream(base, 'ses-next')
    dropPrefetched('ses-playing') // the current episode changed stream: not its own
    expect(claim(seg(0))).toBeDefined()
    dropPrefetched('ses-next') // the next episode's player seeks further on
    expect(claim(seg(1))).toBeUndefined()
  })

  it('stops asking once handed over, and lets go of all when dropped', async () => {
    vi.useFakeTimers()
    const asked = server({ delay: 100 })
    void prefetchStream(base)
    await vi.advanceTimersByTimeAsync(1000)
    handOverPrefetched()
    const before = asked.length
    await vi.advanceTimersByTimeAsync(3000)
    expect(asked.length).toBe(before)
    dropPrefetched()
    expect(claim(base)).toBeUndefined()
  })
})

describe('the loaders hls.js is given', () => {
  // The network loader hls.js would use: it records what reaches it.
  const network: string[] = []
  class Net {
    stats = { aborted: false, loaded: 0, total: 0, loading: { start: 0, first: 0, end: 0 } }
    context: unknown = null
    load(context: { url: string }) {
      network.push(context.url)
    }
    abort() {}
    destroy() {}
  }
  const H = { DefaultConfig: { loader: Net } } as unknown as typeof Hls
  const run = (url: string, responseType = 'arraybuffer') => {
    const { fLoader } = memoryLoaders(H)
    const loader = new (fLoader as unknown as new (c: unknown) => { load: (...a: unknown[]) => void; abort: () => void })({})
    const onSuccess = vi.fn()
    // As hls.js asks for a whole segment: a range of 0 to 0.
    loader.load({ url, responseType, rangeStart: 0, rangeEnd: 0 }, {}, { onSuccess, onError: vi.fn(), onTimeout: vi.fn() })
    return { onSuccess, loader }
  }

  it('serves what is held, without a transfer time, then goes to the network', async () => {
    server()
    await prefetchStream(base)
    const { onSuccess } = run(seg(0))
    await new Promise((r) => setTimeout(r, 0))
    expect(onSuccess).toHaveBeenCalledOnce()
    const [response, stats] = onSuccess.mock.calls[0]
    expect(response.data).toBeInstanceOf(ArrayBuffer)
    expect(stats.loading.end - stats.loading.first).toBe(0) // the automatic quality learns nothing from it
    network.length = 0
    run(seg(0)) // a second ask: the network
    expect(network).toEqual([seg(0)])
  })

  it('says nothing for a request hls.js aborted meanwhile', async () => {
    server()
    await prefetchStream(base)
    const { onSuccess, loader } = run(seg(1))
    loader.abort()
    await new Promise((r) => setTimeout(r, 0))
    expect(onSuccess).not.toHaveBeenCalled()
  })
})
