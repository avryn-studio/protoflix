// @vitest-environment jsdom
import { act, cleanup, renderHook } from '@testing-library/react'
import { afterEach, beforeAll, beforeEach, expect, it, vi } from 'vitest'
import type { Album } from '../data/music'
import { dismissToast } from '../design/primitives/toast'
import { usePlayerPosition, usePlayerState } from './player'

/* The music player's own decisions, with a stand-in for <audio>, hls.js and the server. */

const { FakeHls } = vi.hoisted(() => {
  class FakeHls {
    static Events = { ERROR: 'error' }
    static isSupported = () => true
    static made: FakeHls[] = []
    on_: Record<string, (e: string, d: unknown) => void> = {}
    destroyed = false
    constructor() {
      FakeHls.made.push(this)
    }
    on(e: string, f: (e: string, d: unknown) => void) {
      this.on_[e] = f
    }
    attachMedia() {}
    loadSource() {}
    destroy() {
      this.destroyed = true
    }
  }
  return { FakeHls }
})
vi.mock('hls.js/light', () => ({ default: FakeHls }))

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
const gone = { id: 's', delivery: { protocol: 'hls_fmp4' } }

class FakeAudio extends EventTarget {
  static made: FakeAudio[] = []
  paused = true
  readyState = 4
  currentTime = 0
  duration = NaN
  volume = 1
  preload = ''
  error: { code: number } | null = null
  source = ''
  constructor() {
    super()
    FakeAudio.made.push(this)
  }
  get src() {
    return this.source
  }
  set src(v: string) {
    this.source = new URL(v, location.href).href
    this.error = null
  }
  removeAttribute() {
    this.source = ''
  }
  load() {}
  play() {
    this.paused = false
    this.dispatchEvent(new Event('play'))
    return Promise.resolve()
  }
  pause() {
    this.paused = true
    this.dispatchEvent(new Event('pause'))
  }
  at(s: number) {
    this.currentTime = s
    this.dispatchEvent(new Event('timeupdate'))
  }
  fail(code: number) {
    this.error = { code }
    this.dispatchEvent(new Event('error'))
  }
}

let onGet: () => Response
let onReport: () => Response
let protocol: string
let opened: { start_position_ms: number }[]
let closed: string[]

// Loaded on demand by the player: the first load takes real time, which the fake clock does not wait for.
beforeAll(() => Promise.all([import('../features/player/capabilities'), import('../features/player/serverPlayback'), import('hls.js/light')]))
beforeEach(() => {
  vi.useFakeTimers()
  FakeAudio.made.length = 0
  FakeHls.made.length = 0
  opened = []
  closed = []
  protocol = 'hls_fmp4'
  onGet = () => json(gone)
  onReport = () => new Response(null, { status: 204 })
  vi.stubGlobal('Audio', FakeAudio)
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      if (url.startsWith('/api/v1/music/queue')) return json({ code: 'not_found' }, 404) // an older server: the player alone
      if (url.endsWith('/progress')) return onReport()
      if (method === 'POST' && url.endsWith('/playback/sessions')) {
        opened.push(JSON.parse(String(init?.body)))
        return json({ id: `s${opened.length}`, delivery: { protocol, url: `/media/s${opened.length}` } })
      }
      if (method === 'DELETE') closed.push(url.split('/').pop()!)
      if (method === 'GET' && url.includes('/playback/sessions/')) return onGet()
      return new Response(null, { status: 204 })
    }),
  )
})
afterEach(() => {
  cleanup()
  dismissToast()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

/** Time passes, and the player's parts loaded on demand arrive. */
const pass = (ms = 0) =>
  act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
    for (let i = 0; i < 3; i++) {
      await vi.dynamicImportSettled()
      await vi.advanceTimersByTimeAsync(0)
    }
  })
const album = (track: object, id = 'alb_1') =>
  ({ id, title: 'A', artist: 'B', year: 0, genre: '', format: '', hiRes: false, palette: ['', '', ''], motif: 'orb', addedDaysAgo: 0, tracks: [{ n: 1, title: 'x', duration: 200, ...track }], server: { trackCount: 1, durationMs: 200_000 } }) as unknown as Album

async function playing(a: Album) {
  const h = renderHook(() => ({ p: usePlayerState(), position: usePlayerPosition() }))
  act(() => h.result.current.p.play(a))
  await pass(20)
  const el = FakeAudio.made[0]
  expect(el.paused).toBe(false)
  act(() => el.at(50))
  return { ...h, el }
}

it('stops the music when the shell goes (a film opens, a sign-out)', async () => {
  const { unmount, el } = await playing(album({ id: 'trk_1' }))
  unmount()
  await pass(1)
  expect(el.paused).toBe(true)
  expect(el.src).toBe('')
  expect(FakeHls.made[0].destroyed).toBe(true)
  expect(closed).toContain('s1')
})

it('pauses a passing song, which has no session, and plays it on from there', async () => {
  const { result, el } = await playing(album({ url: '/api/v1/music/youtube/passing/v/audio' }, 'yt:v'))
  act(() => result.current.p.toggle())
  expect(el.paused).toBe(true)
  expect(result.current.p.playing).toBe(false)
  act(() => result.current.p.toggle())
  expect(el.paused).toBe(false)
  expect(el.currentTime).toBe(50)
})

it('opens a song again where it was when its session ended during a long pause', async () => {
  const { result, el } = await playing(album({ id: 'trk_1' }))
  act(() => result.current.p.toggle())
  onReport = () => json({ code: 'session_ended' }, 409)
  act(() => result.current.p.toggle())
  await pass(1)
  expect(opened).toHaveLength(2)
  expect(opened[1].start_position_ms).toBe(50_000)
  onReport = () => new Response(null, { status: 204 })
  await pass(1)
  expect(el.paused).toBe(false)
  expect(result.current.p.failed).toBe(false)
})

it('opens it again a few times at most when its stream keeps breaking', async () => {
  const { result } = await playing(album({ id: 'trk_1' }))
  for (let i = 0; i < 6; i++) {
    act(() => FakeHls.made[FakeHls.made.length - 1].on_.error('error', { fatal: true }))
    await pass(20)
  }
  expect(opened).toHaveLength(4)
  expect(result.current.p.failed).toBe(true)
  expect(result.current.p.playing).toBe(false)
})

it('opens nothing by itself while paused', async () => {
  const { result } = await playing(album({ id: 'trk_1' }))
  act(() => result.current.p.toggle())
  act(() => FakeHls.made[0].on_.error('error', { fatal: true }))
  await pass(20)
  expect(opened).toHaveLength(1)
  act(() => result.current.p.toggle())
  await pass(20)
  expect(opened[1].start_position_ms).toBe(50_000)
})

it('a file whose session ended is opened again; one the browser cannot play is not', async () => {
  protocol = 'http_range'
  const { result, el } = await playing(album({ id: 'trk_1' }))
  act(() => el.fail(2))
  await pass(20)
  expect(opened).toHaveLength(2)
  act(() => el.fail(3))
  await pass(20)
  expect(opened).toHaveLength(2)
  expect(result.current.p.failed).toBe(true)
})

it('stays stopped when an administrator stopped it', async () => {
  const { result, el } = await playing(album({ id: 'trk_1' }))
  onGet = () => json({ code: 'session_stopped' }, 409)
  act(() => FakeHls.made[0].on_.error('error', { fatal: true }))
  await pass(60_000)
  expect(el.paused).toBe(true)
  expect(result.current.p.playing).toBe(false)
  expect(opened).toHaveLength(1)
})

it('keeps the place when the audio is emptied', async () => {
  const { result, el } = await playing(album({ id: 'trk_1' }))
  el.readyState = 0
  act(() => el.at(0))
  expect(result.current.position).toBe(50)
})
