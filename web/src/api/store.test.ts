import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { at, configureStore, invalidate, mergeById, mutate, onStream, read, RELOAD, removeById, resetStore, resource, setStreamEnabled, upsertById, watch } from './store'
import type { Snapshot } from './store'

/* ---------- A stand-in for the browser's EventSource ---------- */

class FakeSource {
  static last: FakeSource | undefined
  static opened = 0
  url: string
  readyState = 0
  onopen: (() => void) | null = null
  onerror: (() => void) | null = null
  listeners = new Map<string, ((m: { data: string }) => void)[]>()
  closed = false
  constructor(url: string) {
    this.url = url
    FakeSource.last = this
    FakeSource.opened++
  }
  addEventListener(name: string, fn: (m: { data: string }) => void) {
    this.listeners.set(name, [...(this.listeners.get(name) ?? []), fn])
  }
  close() {
    this.closed = true
    this.readyState = 2
  }
  open() {
    this.readyState = 1
    this.onopen?.()
  }
  emit(name: string, data: unknown = {}) {
    for (const fn of this.listeners.get(name) ?? []) fn({ data: JSON.stringify(data) })
  }
  fail(closed: boolean) {
    this.readyState = closed ? 2 : 0
    this.onerror?.()
  }
}

const memory = new Map<string, string>()
const storage = {
  getItem: (k: string) => memory.get(k) ?? null,
  setItem: (k: string, v: string) => void memory.set(k, v),
  removeItem: (k: string) => void memory.delete(k),
}

let now = 1_000_000
let n = 0
/** A unique name per test: the store is module-wide. */
const uniq = (s: string) => `${s}-${++n}`

/** Lets pending promises (fetches) settle. */
const settle = async () => {
  for (let i = 0; i < 5; i++) await Promise.resolve()
}

beforeEach(() => {
  vi.useFakeTimers()
  now = 1_000_000
  memory.clear()
  FakeSource.last = undefined
  configureStore({
    now: () => now,
    EventSource: FakeSource as unknown as typeof EventSource,
    storage,
    batch: (fn) => fn(),
    keepMs: 1_000,
    reopenMs: 0,
  })
  setStreamEnabled(true)
})

afterEach(() => {
  resetStore()
  setStreamEnabled(false)
  vi.runOnlyPendingTimers()
  vi.useRealTimers()
})

type Job = { id: string; state: string; label: string }
type Lib = { id: string; name: string; item_count: number; accepts_downloads: boolean }

describe('reading', () => {
  it('shares one read between readers', async () => {
    const fetch = vi.fn(async () => 42)
    const r = resource<[], number>({ name: uniq('n'), fetch: () => fetch() })
    const seen: Snapshot<number>[] = []
    const a = watch(r, [], (s) => seen.push(s))
    const b = watch(r, [], () => {})
    await settle()
    expect(fetch).toHaveBeenCalledTimes(1)
    expect(read(r).data).toBe(42)
    expect(seen.at(-1)).toMatchObject({ status: 'ready', fetching: false })
    a()
    b()
  })

  it('shows old data at once and reads again behind it when stale', async () => {
    let v = 1
    const fetch = vi.fn(async () => v)
    const r = resource<[], number>({ name: uniq('fresh'), fetch: () => fetch(), fresh: 1_000 })
    const off = watch(r, [], () => {})
    await settle()
    off()
    v = 2
    now += 500
    const again = watch(r, [], () => {})
    await settle()
    expect(fetch).toHaveBeenCalledTimes(1) // still fresh
    again()
    now += 1_000
    const third = watch(r, [], () => {})
    expect(read(r).data).toBe(1) // shown at once…
    await settle()
    expect(read(r).data).toBe(2) // …then replaced
    expect(fetch).toHaveBeenCalledTimes(2)
    third()
  })

  it('keeps the data shown when a refresh fails', async () => {
    let fail = false
    const r = resource<[], string>({ name: uniq('keep'), fetch: async () => (fail ? Promise.reject(new Error('down')) : 'ok'), fresh: 0 })
    const off = watch(r, [], () => {})
    await settle()
    fail = true
    now += 10
    off()
    const again = watch(r, [], () => {})
    await settle()
    expect(read(r)).toMatchObject({ data: 'ok', status: 'ready' })
    expect(read(r).error).toBeInstanceOf(Error)
    again()
  })

  it('frees an entry nobody reads after the keep delay', async () => {
    const r = resource<[], number>({ name: uniq('gc'), fetch: async () => 1 })
    const off = watch(r, [], () => {})
    await settle()
    off()
    vi.advanceTimersByTime(999)
    expect(read(r).data).toBe(1)
    vi.advanceTimersByTime(2)
    expect(read(r).data).toBeUndefined()
  })
})

describe('events', () => {
  it('opens one stream on the topics read', async () => {
    const opened = FakeSource.opened
    const a = resource<[], Job[]>({ name: uniq('jobs'), fetch: async () => [], events: { 'jobs.updated': upsertById<Job>() } })
    const b = resource<[], Job[]>({ name: uniq('jobs2'), fetch: async () => [], events: { 'jobs.updated': 'signal' } })
    const offA = watch(a, [], () => {})
    const offB = watch(b, [], () => {})
    vi.advanceTimersByTime(1)
    expect(FakeSource.opened - opened).toBe(1)
    expect(FakeSource.last?.url).toContain('topics=jobs')
    offA()
    offB()
  })

  it('takes a dotted topic whole (music.queue / changed, ADR 0057)', async () => {
    const r = resource<[], number>({ name: uniq('queue'), fetch: async () => 1, events: { 'music.queue.changed': 'signal' } })
    const off = watch(r, [], () => {})
    vi.advanceTimersByTime(1)
    expect(FakeSource.last?.url).toContain('music.queue')
    expect(FakeSource.last?.url).not.toMatch(/topics=([^&]*,)?music(,|$)/)
    off()
  })

  it('applies a complete payload in place, without reading again', async () => {
    const fetch = vi.fn(async () => [{ id: 'j1', state: 'queued', label: 'Scan' }])
    const r = resource<[], Job[]>({ name: uniq('jobs'), fetch: () => fetch(), events: { 'jobs.updated': upsertById<Job>() } })
    const off = watch(r, [], () => {})
    await settle()
    vi.advanceTimersByTime(1)
    FakeSource.last!.open()
    FakeSource.last!.emit('jobs.updated', { id: 'j1', state: 'running', label: 'Scan' })
    FakeSource.last!.emit('jobs.updated', { id: 'j2', state: 'queued', label: 'Analyse' })
    expect(read(r).data?.map((j) => [j.id, j.state])).toEqual([
      ['j2', 'queued'],
      ['j1', 'running'],
    ])
    expect(fetch).toHaveBeenCalledTimes(1)
    off()
  })

  it('merges only the safe fields of a partial payload', async () => {
    const r = resource<[], Lib[]>({
      name: uniq('libs'),
      fetch: async () => [{ id: 'l1', name: 'Films', item_count: 120, accepts_downloads: false }],
      // libraries.updated carries counters at 0 (library.go): they must not overwrite.
      events: { 'libraries.updated': mergeById<Lib>(['name', 'accepts_downloads']), 'libraries.deleted': removeById<Lib>() },
    })
    const off = watch(r, [], () => {})
    await settle()
    vi.advanceTimersByTime(1)
    FakeSource.last!.emit('libraries.updated', { id: 'l1', name: 'Cinéma', item_count: 0, accepts_downloads: true })
    expect(read(r).data?.[0]).toEqual({ id: 'l1', name: 'Cinéma', item_count: 120, accepts_downloads: true })
    FakeSource.last!.emit('libraries.deleted', { id: 'l1' })
    expect(read(r).data).toEqual([])
    off()
  })

  it('reads again when an effect asks for it (RELOAD)', async () => {
    const fetch = vi.fn(async () => [{ id: 'l1', name: 'Films', item_count: 1, accepts_downloads: false }])
    const r = resource<[], Lib[]>({
      name: uniq('reload'),
      fetch: () => fetch(),
      events: { 'jobs.updated': (list, p) => ((p as Job).state === 'succeeded' ? RELOAD : list) },
    })
    const off = watch(r, [], () => {})
    await settle()
    vi.advanceTimersByTime(1)
    FakeSource.last!.emit('jobs.updated', { id: 'j', state: 'running', label: 'Scan' })
    await settle()
    expect(fetch).toHaveBeenCalledTimes(1)
    FakeSource.last!.emit('jobs.updated', { id: 'j', state: 'succeeded', label: 'Scan' })
    await settle()
    expect(fetch).toHaveBeenCalledTimes(2)
    off()
  })

  it('reads again on a signal, and on resync', async () => {
    const fetch = vi.fn(async () => 1)
    const r = resource<[], number>({ name: uniq('sig'), fetch: () => fetch(), events: { 'modules.updated': 'signal' } })
    const off = watch(r, [], () => {})
    await settle()
    vi.advanceTimersByTime(1)
    FakeSource.last!.emit('modules.updated')
    await settle()
    expect(fetch).toHaveBeenCalledTimes(2)
    FakeSource.last!.emit('resync')
    await settle()
    expect(fetch).toHaveBeenCalledTimes(3)
    off()
  })

  it('says how long ago it read, so that nothing is missed before the stream opens', async () => {
    const r = resource<[], number>({ name: uniq('gap'), fetch: async () => 1, events: { 'modules.updated': 'signal' } })
    const off = watch(r, [], () => {})
    await settle()
    now += 300
    vi.advanceTimersByTime(1)
    expect(FakeSource.last!.url).toContain('missed_ms=2300')
    FakeSource.last!.open()
    // Followed since: a new topic opens the stream again, without asking for that time twice.
    now += 60_000
    const other = resource<[], number>({ name: uniq('gap'), fetch: async () => 1, events: { 'jobs.updated': 'signal' } })
    const off2 = watch(other, [], () => {})
    await settle()
    now += 100
    vi.advanceTimersByTime(1)
    expect(FakeSource.last!.url).toContain('missed_ms=2100')
    off()
    off2()
  })

  it('reads once more after a read under way, however many signals came meanwhile', async () => {
    const ends: ((v: number) => void)[] = []
    const fetch = vi.fn(() => new Promise<number>((done) => ends.push(done)))
    const r = resource<[], number>({ name: uniq('again'), fetch: () => fetch(), events: { 'modules.updated': 'signal' } })
    const off = watch(r, [], () => {})
    await settle()
    vi.advanceTimersByTime(1)
    for (let i = 0; i < 3; i++) FakeSource.last!.emit('modules.updated')
    await settle()
    expect(fetch).toHaveBeenCalledTimes(1)
    ends[0](1)
    await settle()
    expect(fetch).toHaveBeenCalledTimes(2)
    ends[1](2)
    await settle()
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(read(r).data).toBe(2)
    off()
  })

  it('polls while the stream is down, and stops when it is back', async () => {
    const fetch = vi.fn(async () => 1)
    const r = resource<[], number>({ name: uniq('poll'), fetch: () => fetch(), poll: 5_000, events: { 'jobs.updated': 'signal' } })
    const off = watch(r, [], () => {})
    await settle()
    vi.advanceTimersByTime(1)
    FakeSource.last!.open()
    vi.advanceTimersByTime(20_000)
    await settle()
    expect(fetch).toHaveBeenCalledTimes(1) // connected: no polling
    FakeSource.last!.fail(true)
    vi.advanceTimersByTime(5_000)
    await settle()
    expect(fetch).toHaveBeenCalledTimes(2) // down: polling stands in
    FakeSource.last!.open()
    vi.advanceTimersByTime(20_000)
    await settle()
    expect(fetch).toHaveBeenCalledTimes(3) // back: read once for what the stream missed, then no polling
    off()
  })

  it('opens a refused stream again, less and less often, and reads what it missed', async () => {
    const fetch = vi.fn(async () => 1)
    const r = resource<[], number>({ name: uniq('refused'), fetch: () => fetch(), events: { 'libraries.updated': 'signal' } })
    const off = watch(r, [], () => {})
    await settle()
    vi.advanceTimersByTime(1)
    const states: string[] = []
    const quiet = onStream((s) => states.push(s))
    FakeSource.last!.open()
    const before = FakeSource.opened
    FakeSource.last!.fail(true)
    vi.advanceTimersByTime(2_999)
    expect(FakeSource.opened).toBe(before)
    vi.advanceTimersByTime(1)
    expect(FakeSource.opened).toBe(before + 1)
    FakeSource.last!.fail(true)
    vi.advanceTimersByTime(5_999)
    expect(FakeSource.opened).toBe(before + 1)
    vi.advanceTimersByTime(1)
    expect(FakeSource.opened).toBe(before + 2)
    // Never more than once a minute for a server that stays away.
    for (let i = 0; i < 5; i++) {
      FakeSource.last!.fail(true)
      vi.advanceTimersByTime(60_000)
    }
    expect(FakeSource.opened).toBe(before + 7)
    expect(fetch).toHaveBeenCalledTimes(1)
    FakeSource.last!.open()
    await settle()
    expect(fetch).toHaveBeenCalledTimes(2)
    expect(states.at(-1)).toBe('connected') // what the version watch follows
    vi.advanceTimersByTime(600_000)
    expect(FakeSource.opened).toBe(before + 7)
    quiet()
    off()
  })
})

describe('writing', () => {
  it('shows an optimistic change and undoes it when the server refuses', async () => {
    const r = resource<[], Lib[]>({ name: uniq('opt'), fetch: async () => [{ id: 'l1', name: 'Films', item_count: 3, accepts_downloads: false }] })
    const off = watch(r, [], () => {})
    await settle()
    const open = (list: Lib[]) => list.map((l) => ({ ...l, accepts_downloads: true }))
    const failing = mutate(() => Promise.reject(new Error('refused')), { optimistic: [{ target: at(r), update: open as (c: unknown) => unknown }] })
    expect(read(r).data?.[0].accepts_downloads).toBe(true)
    await expect(failing).rejects.toThrow('refused')
    expect(read(r).data?.[0].accepts_downloads).toBe(false)
    off()
  })

  it('drops a read that left before a change, and shows the one after', async () => {
    // The server's state: the list is empty until the change lands.
    let server: string[] = []
    const answers: ((v: string[]) => void)[] = []
    const r = resource<[], string[]>({
      name: uniq('race'),
      fetch: () => {
        const state = server
        return new Promise((ok) => answers.push(() => ok(state)))
      },
    })
    const off = watch(r, [], () => {})
    // A first read is in flight; the change happens and asks for a new read.
    server = ['itm_1']
    invalidate(r)
    expect(answers).toHaveLength(2)
    // The old read answers last: it must not win.
    answers[1]([])
    await settle()
    answers[0]([])
    await settle()
    expect(read(r).data).toEqual(['itm_1'])
    off()
  })
})

describe('account boundary', () => {
  it('drops everything read for the previous account', async () => {
    let who = 'alice'
    const r = resource<[], string>({ name: uniq('me'), fetch: async () => who, persist: true })
    const off = watch(r, [], () => {})
    await settle()
    expect(read(r).data).toBe('alice')
    expect([...memory.keys()].length).toBe(1)
    who = 'bob'
    resetStore()
    expect(read(r).data).toBeUndefined() // never alice's data under bob
    await settle()
    expect(read(r).data).toBe('bob')
    off()
  })
})
