// @vitest-environment jsdom
import { act, cleanup, render } from '@testing-library/react'
import { useLayoutEffect } from 'react'
import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { t } from '../../i18n'
import { endVerdict, useServerPlayback } from './serverPlayback'
import type { Engine } from './serverPlayback'

/* A stream that breaks off, or ends before its film: what the player does, with a stand-in for hls.js and the server. */

const { FakeHls } = vi.hoisted(() => {
  class FakeHls {
    static Events = { ERROR: 'error', FRAG_LOADED: 'frag' }
    static DefaultConfig = { loader: class {} }
    static isSupported = () => true
    static made: FakeHls[] = []
    on_: Record<string, (e: string, d: unknown) => void> = {}
    sources: string[] = []
    startedAt = -1
    destroyed = false
    constructor() {
      FakeHls.made.push(this)
    }
    on(e: string, f: (e: string, d: unknown) => void) {
      this.on_[e] = f
    }
    attachMedia() {}
    loadSource(u: string) {
      this.sources.push(u)
    }
    startLoad(at: number) {
      this.startedAt = at
    }
    destroy() {
      this.destroyed = true
    }
    stopped = 0
    stopLoad() {
      this.stopped++
    }
    fatal() {
      this.on_.error('error', { fatal: true })
    }
  }
  return { FakeHls }
})
vi.mock('hls.js/light', () => ({ default: FakeHls }))

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const refusal = (code: string, status = 409) => json({ code }, status)
const LENGTH = 6_000

const session = (n: number, more: object = {}) => ({
  id: `s${n}`,
  state: 'ready',
  mode: 'transcode',
  delivery: { protocol: 'hls_fmp4', url: `/media/s${n}.m3u8` },
  duration_ms: LENGTH * 1000,
  reasons: [],
  ...more,
})

/** What the server answers now; the sessions asked for, in order. */
let onGet: () => Response | Promise<Response>
let onReport: () => Response
let onOpen: (n: number) => Response
let opened: { start_position_ms: number }[]
let asked = 0
const video = { paused: true, readyState: 4, ended: false, error: null as { code: number } | null, time: 0 }
let engine: Engine

function Host() {
  const { video: ref, ...rest } = useServerPlayback({ itemId: 'i', start: 0, quality: 'original', subtitle: null })
  useLayoutEffect(() => {
    engine = { video: ref, ...rest }
  })
  return <video ref={ref} />
}

const proto = HTMLMediaElement.prototype
// jsdom has no media error.
Object.defineProperty(proto, 'error', { configurable: true, get: () => null })
beforeEach(() => {
  vi.useFakeTimers()
  FakeHls.made.length = 0
  opened = []
  asked = 0
  Object.assign(video, { paused: true, readyState: 4, ended: false, error: null, time: 0 })
  onGet = () => json(session(1))
  onReport = () => new Response(null, { status: 204 })
  onOpen = (n) => json(session(n))
  for (const k of ['paused', 'readyState', 'ended', 'error'] as const) vi.spyOn(proto, k, 'get').mockImplementation(() => video[k] as never)
  vi.spyOn(proto, 'currentTime', 'get').mockImplementation(() => video.time)
  vi.spyOn(proto, 'currentTime', 'set').mockImplementation((v) => void (video.time = v))
  vi.spyOn(proto, 'canPlayType').mockReturnValue('')
  vi.spyOn(proto, 'load').mockImplementation(() => {})
  vi.spyOn(proto, 'play').mockImplementation(function (this: HTMLMediaElement) {
    video.paused = false
    this.dispatchEvent(new Event('play'))
    return Promise.resolve()
  })
  vi.spyOn(proto, 'pause').mockImplementation(function (this: HTMLMediaElement) {
    video.paused = true
    this.dispatchEvent(new Event('pause'))
  })
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      if (url.endsWith('/progress')) return onReport()
      if (method === 'POST' && url.endsWith('/playback/sessions')) {
        opened.push(JSON.parse(String(init?.body)))
        return onOpen(opened.length)
      }
      if (method === 'GET' && /\/playback\/sessions\/s\d+$/.test(url)) {
        asked++
        return onGet()
      }
      if (method === 'PATCH') return json(session(1))
      return new Response(null, { status: 204 })
    }),
  )
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

const pass = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms))
const fire = (name: string) => act(() => void engine.video.current!.dispatchEvent(new Event(name)))
const last = () => FakeHls.made[FakeHls.made.length - 1]

/** A conversion playing at `at` seconds. */
async function playingAt(at: number) {
  render(<Host />)
  await pass(1)
  expect(opened).toHaveLength(1)
  act(() => engine.play())
  video.time = at
  await fire('timeupdate')
  await fire('playing')
}

it('reads the stream again where it was once the network is back after a cut', async () => {
  await playingAt(300)
  onGet = () => Promise.reject(new TypeError('cut'))
  act(() => last().fatal())
  await pass(3_000)
  expect(FakeHls.made).toHaveLength(1)
  onGet = () => json(session(1))
  await pass(10_000)
  expect(FakeHls.made).toHaveLength(2)
  expect(FakeHls.made[0].destroyed).toBe(true)
  expect(last().startedAt).toBe(300)
  expect(opened).toHaveLength(1) // the same session: no other conversion
  expect(engine.error).toBeNull()
})

it('says the server is away, with Retry, rather than loading for ever', async () => {
  await playingAt(300)
  onGet = () => Promise.reject(new TypeError('cut'))
  act(() => last().fatal())
  await pass(70_000)
  expect(asked).toBe(6)
  expect(engine.error?.retry).toBe(true)
  expect(engine.waiting).toBe(false)
  await act(async () => engine.retry())
  await pass(1)
  expect(opened[1].start_position_ms).toBe(300_000)
})

it('gives up on a stream that breaks again each time', async () => {
  await playingAt(300)
  for (let i = 0; i < 6; i++) {
    act(() => last().fatal())
    await pass(1)
  }
  expect(FakeHls.made).toHaveLength(4) // the first, then three more
  expect(engine.error).toEqual({ text: t.player.engine.failed, retry: true })
})

it('opens nothing while paused, then finds the film again on play', async () => {
  await playingAt(300)
  act(() => engine.pause())
  onGet = () => json(session(1, { state: 'expired', delivery: { protocol: 'hls_fmp4' } }))
  act(() => last().fatal())
  await pass(60_000)
  expect(asked).toBe(0)
  act(() => engine.play())
  await pass(1)
  expect(opened).toHaveLength(2)
  expect(opened[1].start_position_ms).toBe(300_000)
})

it('keeps the place when the video is emptied for another stream', async () => {
  await playingAt(300)
  Object.assign(video, { readyState: 0, time: 0 })
  await fire('timeupdate')
  expect(engine.position).toBe(300)
})

it('stops, and says so, when an administrator stopped the playback', async () => {
  await playingAt(300)
  onReport = () => refusal('session_stopped')
  await pass(10_000)
  expect(engine.error).toEqual(expect.objectContaining({ text: t.errors.playback.sessionStopped, retry: false }))
  expect(video.paused).toBe(true)
  expect(engine.outside.play).toBe(false)
  expect(last().destroyed).toBe(true)
  await pass(60_000)
  expect(opened).toHaveLength(1)
})

it('does not start again what an administrator stopped when the stream says it first', async () => {
  await playingAt(300)
  onGet = () => refusal('session_stopped')
  act(() => last().fatal())
  await pass(1)
  expect(engine.error?.text).toBe(t.errors.playback.sessionStopped)
  expect(opened).toHaveLength(1)
})

it('a jump on a session that ended opens another one there', async () => {
  await playingAt(300)
  const before = globalThis.fetch
  vi.stubGlobal('fetch', (url: string, init?: RequestInit) => (init?.method === 'PATCH' ? Promise.resolve(refusal('session_ended')) : before(url, init)))
  act(() => engine.seek(900))
  await pass(1)
  expect(opened[1].start_position_ms).toBe(900_000)
  expect(engine.error).toBeNull()
})

it('several jumps in a row restart the conversion one at a time, and end at the last place', async () => {
  await playingAt(10)
  const before = globalThis.fetch
  const asks: number[] = []
  const answers: ((r: Response) => void)[] = []
  vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
    if (init?.method !== 'PATCH') return before(url, init)
    asks.push(JSON.parse(String(init.body)).position_ms)
    return new Promise<Response>((r) => answers.push(r))
  })
  const made = FakeHls.made.length
  for (const at of [900, 910, 920, 930]) act(() => engine.seek(at))
  await pass(1)
  expect(asks).toEqual([900_000])
  expect(engine.seekingTo).toBe(930)
  answers[0](json(session(1, { timeline_offset_ms: 900_000 })))
  await pass(1)
  expect(asks).toEqual([900_000, 930_000]) // neither 910 nor 920
  expect(FakeHls.made).toHaveLength(made) // the first answer is not played: the viewer is no longer going there
  answers[1](json(session(1, { timeline_offset_ms: 930_000 })))
  await pass(1)
  expect(engine.position).toBe(930)
  await fire('playing')
  expect(engine.seekingTo).toBeNull()
  expect(engine.error).toBeNull()
  // And the next jump is asked for as usual.
  act(() => engine.seek(2_000))
  await pass(1)
  expect(asks[2]).toBe(2_000_000)
})

it('keeps counting from where the viewer is going while the server restarts, even paused', async () => {
  await playingAt(100)
  act(() => engine.pause())
  const before = globalThis.fetch
  const asks: number[] = []
  const answers: ((r: Response) => void)[] = []
  vi.stubGlobal('fetch', (url: string, init?: RequestInit) => {
    if (init?.method !== 'PATCH') return before(url, init)
    asks.push(JSON.parse(String(init.body)).position_ms)
    return new Promise<Response>((r) => answers.push(r))
  })
  const back = () => act(() => engine.seek(Math.max(0, engine.heading() - 10)))
  back()
  back()
  // The stream before tells its place again, and that it is ready: neither counts any more.
  await fire('timeupdate')
  await fire('canplay')
  expect(engine.seekingTo).toBe(80)
  for (let i = 0; i < 12; i++) back()
  expect(engine.heading()).toBe(0)
  answers[0](json(session(1, { timeline_offset_ms: 90_000 })))
  await pass(1)
  expect(asks).toEqual([90_000, 0])
  answers[1](json(session(1)))
  await pass(1)
  video.time = 0
  await fire('canplay')
  expect(engine.seekingTo).toBeNull()
  video.time = 4
  await fire('timeupdate')
  expect(engine.position).toBe(4) // the new stream's own time counts again
})

it('does not take the stream before for broken while the server is slow to restart elsewhere', async () => {
  await playingAt(10)
  const before = globalThis.fetch
  let answer: (r: Response) => void = () => {}
  vi.stubGlobal('fetch', (url: string, init?: RequestInit) => (init?.method === 'PATCH' ? new Promise<Response>((r) => (answer = r)) : before(url, init)))
  const first = last()
  act(() => engine.seek(900))
  expect(first.stopped).toBe(1)
  for (let i = 0; i < 6; i++) {
    act(() => first.fatal())
    await pass(2_000)
  }
  expect(asked).toBe(0)
  expect(engine.error).toBeNull()
  answer(json(session(1, { timeline_offset_ms: 900_000 })))
  await pass(1)
  expect(first.destroyed).toBe(true)
  expect(last()).not.toBe(first)
  expect(last().startedAt).toBe(0)
  expect(engine.position).toBe(900)
  expect(engine.error).toBeNull()
})

it('ends the film when its stream ends a little before the length the server gives', async () => {
  await playingAt(LENGTH - 2)
  video.ended = true
  await fire('ended')
  expect(engine.ended).toBe(true)
  expect(asked).toBe(0)
  act(() => engine.seek(10))
  expect(engine.ended).toBe(false)
  await pass(1)
})

it('ends the film earlier only when the server says it made it all', async () => {
  await playingAt(LENGTH - 60)
  video.ended = true
  onGet = () => json(session(1, { output_complete: true }))
  await fire('ended')
  await pass(1)
  expect(engine.ended).toBe(true)
  expect(opened).toHaveLength(1)
})

it('goes on from the same place when the conversion stopped in the middle of the film', async () => {
  // What the session said when it opened does not count: the server is asked now.
  onOpen = (n) => json(session(n, { output_complete: true }))
  await playingAt(1_000)
  video.ended = true
  await fire('ended')
  await pass(1)
  expect(engine.ended).toBe(false)
  expect(opened).toHaveLength(2)
  expect(opened[1].start_position_ms).toBe(1_000_000)
})

it('shows why the server refuses to go on after a conversion that stopped', async () => {
  await playingAt(1_000)
  video.ended = true
  onOpen = () => refusal('resources_exhausted', 503)
  await fire('ended')
  await pass(1)
  expect(engine.ended).toBe(false)
  expect(engine.error?.text).toContain(t.errors.playback.resourcesExhausted)
})

it('keeps HEVC after a cut, and gives it up only when it is not decoded', async () => {
  sessionStorage.clear()
  onOpen = (n) => json(session(n, { mode: 'direct_play', delivery: { protocol: 'http_range', url: `/media/s${n}` }, output: { video_codec: 'hevc' } }))
  await playingAt(300)
  video.error = { code: 2 }
  await fire('error')
  await pass(1)
  expect(sessionStorage.getItem('protoflix.hevc.failed')).toBeNull()
  video.error = { code: 3 }
  await fire('error')
  expect(sessionStorage.getItem('protoflix.hevc.failed')).toBe('1')
  sessionStorage.clear()
})

it('judges the end as the apps do', () => {
  const s = (mode: 'direct_play' | 'transcode') => ({ mode, duration_ms: LENGTH * 1000 })
  expect(endVerdict(s('direct_play'), LENGTH - 30)).toBe('ended')
  expect(endVerdict(s('direct_play'), 10)).toBe('unreadable')
  expect(endVerdict(s('transcode'), LENGTH - 4)).toBe('ended')
  expect(endVerdict(s('transcode'), LENGTH - 30)).toBe('ask')
})
