import { useCallback, useSyncExternalStore } from 'react'

/*
 * The client's data layer (frontend.md §3.3, decision D2): resources declared
 * once, read by any number of components, kept fresh by the server's event
 * stream. An event whose payload is a complete view is applied in place; a
 * partial one merges only its safe fields; anything else is a signal and
 * the resource is read again. One EventSource for the whole application.
 *
 * No dependency: a Map of entries read through useSyncExternalStore.
 */

/* ---------- Declarations ---------- */

/** Returned by an event effect: this event calls for reading the resource again. */
export const RELOAD: unique symbol = Symbol('reload')

/** What an event does to a resource's data. */
export type EventEffect<T> =
  /** The resource is read again (the default for any event not proven complete). */
  | 'signal'
  /** A pure function of the current data and the event's payload (complete or merged), or RELOAD. */
  | ((current: T, payload: unknown) => T | typeof RELOAD)

export type ResourceDef<A extends unknown[], T> = {
  /** Unique name; with the arguments, it makes the cache key. */
  name: string
  fetch: (args: A, signal: AbortSignal) => Promise<T>
  /** Milliseconds a read stays fresh; older data shows at once and is read again behind. */
  fresh?: number
  /** Events, as "topic.type" (or "topic.*"), and their effect. */
  events?: Record<string, EventEffect<T>>
  /** Re-read every so often while shown: always without topics, only when the stream is down otherwise. */
  poll?: number
  /** A small resource kept in localStorage for an instant first paint (preferences, active modules). */
  persist?: boolean
}

export type Resource<A extends unknown[], T> = ResourceDef<A, T> & { readonly __resource: true }

export function resource<A extends unknown[], T>(def: ResourceDef<A, T>): Resource<A, T> {
  return { ...def, __resource: true }
}

/* ---------- Entries ---------- */

export type Status = 'idle' | 'loading' | 'ready' | 'error'

/** What a component reads: replaced (never mutated) on every change. */
export type Snapshot<T> = {
  data: T | undefined
  error: unknown
  status: Status
  /** A read is in flight (first load or a refresh behind data already shown). */
  fetching: boolean
  /** Milliseconds since epoch of the last successful read; 0 when never read. */
  at: number
}

type Entry = {
  key: string
  def: Resource<unknown[], unknown>
  args: unknown[]
  snap: Snapshot<unknown>
  subs: Set<() => void>
  stale: boolean
  /** A change came during a read: one more read once it ends (not one per change, nor a restart). */
  again?: boolean
  ctrl?: AbortController
  inflight?: Promise<void>
  gc?: ReturnType<typeof setTimeout>
  poll?: ReturnType<typeof setInterval>
  /** When its last read left, and whether the open stream has followed it since. */
  readAt?: number
  followed?: boolean
}

const EMPTY: Snapshot<never> = { data: undefined, error: undefined, status: 'idle', fetching: false, at: 0 }

/** Injected for tests; the browser's own otherwise. */
type Env = {
  now: () => number
  EventSource?: typeof EventSource
  storage?: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>
  /** Runs a batch of applied events: next frame in the browser, synchronously in tests. */
  batch: (fn: () => void) => void
  /** How long an entry nobody reads is kept. */
  keepMs: number
  /** Delay before the stream reopens on a new set of topics. */
  reopenMs: number
  /** First wait before a stream the browser gave up on is opened again; it doubles up to STREAM_RETRY_MAX_MS. */
  retryMs: number
  streamUrl: (topics: string[], missedMs: number) => string
}

/**
 * Next frame, or 100 ms at most: frames stop in a background tab or a hidden
 * embedded view (while it may still report itself visible), and the events
 * must not wait for one.
 */
const browserBatch = (fn: () => void) => {
  let done = false
  const run = () => {
    if (done) return
    done = true
    fn()
  }
  if (typeof requestAnimationFrame === 'function') requestAnimationFrame(run)
  setTimeout(run, 100)
}

const env: Env = {
  now: () => Date.now(),
  EventSource: typeof EventSource === 'undefined' ? undefined : EventSource,
  storage: typeof localStorage === 'undefined' ? undefined : localStorage,
  batch: browserBatch,
  keepMs: 5 * 60_000,
  reopenMs: 300,
  retryMs: 3_000,
  // i18n-ignore: API path
  streamUrl: (topics, missedMs) => `/api/v1/events?topics=${topics.map(encodeURIComponent).join(',')}&missed_ms=${missedMs}`,
}

/** For tests only: replace parts of the environment. */
export function configureStore(patch: Partial<Env>) {
  Object.assign(env, patch)
}

const entries = new Map<string, Entry>()
const keyOf = (name: string, args: unknown[]) => `${name}:${JSON.stringify(args)}`
// i18n-ignore: storage key
const persistKey = (key: string) => `protoflix.data.${key}`

function entryFor<A extends unknown[], T>(def: Resource<A, T>, args: A): Entry {
  const key = keyOf(def.name, args)
  let e = entries.get(key)
  if (!e) {
    e = { key, def: def as unknown as Resource<unknown[], unknown>, args, snap: EMPTY, subs: new Set(), stale: true }
    if (def.persist && env.storage) {
      try {
        const raw = env.storage.getItem(persistKey(key))
        // Kept data shows at once and is read again: it may be old.
        if (raw) e.snap = { ...EMPTY, data: JSON.parse(raw), status: 'ready' }
      } catch {
        /* unreadable copy: ignored */
      }
    }
    entries.set(key, e)
  }
  return e
}

function set(e: Entry, patch: Partial<Snapshot<unknown>>) {
  e.snap = { ...e.snap, ...patch }
  if (patch.data !== undefined && e.def.persist && env.storage) {
    try {
      env.storage.setItem(persistKey(e.key), JSON.stringify(patch.data))
    } catch {
      /* storage full: the copy is only a convenience */
    }
  }
  for (const fn of [...e.subs]) fn()
}

/** Reads the entry from the server (or the active source); one read at a time per entry. */
function load(e: Entry): Promise<void> {
  if (e.inflight) return e.inflight
  const ctrl = new AbortController()
  e.ctrl = ctrl
  e.readAt = env.now()
  set(e, { fetching: true, status: e.snap.data === undefined ? 'loading' : e.snap.status })
  const p = e.def
    .fetch(e.args, ctrl.signal)
    .then(
      (data) => {
        if (ctrl.signal.aborted) return
        e.stale = false
        set(e, { data, error: undefined, status: 'ready', fetching: false, at: env.now() })
      },
      (error) => {
        if (ctrl.signal.aborted) return
        // A failed refresh keeps the data already shown.
        set(e, { error, status: e.snap.data === undefined ? 'error' : 'ready', fetching: false })
      },
    )
    .finally(() => {
      if (e.ctrl === ctrl) {
        e.inflight = undefined
        e.ctrl = undefined
        if (e.again) {
          e.again = false
          e.stale = true
          revalidate(e)
        }
      }
    })
  e.inflight = p
  return p
}

const isStale = (e: Entry) => e.stale || e.snap.at === 0 || (e.def.fresh !== undefined && env.now() - e.snap.at > e.def.fresh)

/** A change on the server: what is shown is read again, after the read under way if there is one. */
function changed(e: Entry) {
  e.stale = true
  if (e.inflight) e.again = true
  revalidate(e)
}

/** Reads again what is stale, if someone is reading it. */
function revalidate(e: Entry) {
  if (e.subs.size > 0 && isStale(e)) void load(e)
}

/* ---------- Subscriptions ---------- */

function startPoll(e: Entry) {
  const every = e.def.poll
  if (!every || e.poll) return
  const hasTopics = Object.keys(e.def.events ?? {}).length > 0
  // With topics, polling only stands in for a stream that is down.
  if (hasTopics && stream.state === 'connected') return
  e.poll = setInterval(() => {
    if (!hidden()) void load(e)
  }, every)
}

function stopPoll(e: Entry) {
  if (e.poll) clearInterval(e.poll)
  e.poll = undefined
}

function subscribe(e: Entry, fn: () => void) {
  if (e.gc) {
    clearTimeout(e.gc)
    e.gc = undefined
  }
  e.subs.add(fn)
  if (e.subs.size === 1) {
    startPoll(e)
    stream.refresh()
  }
  revalidate(e)
  return () => {
    e.subs.delete(fn)
    if (e.subs.size > 0) return
    e.followed = false
    stopPoll(e)
    stream.refresh()
    // Kept a while for an instant way back, then freed (and its read cancelled).
    e.gc = setTimeout(() => {
      if (e.subs.size > 0) return
      e.ctrl?.abort()
      entries.delete(e.key)
    }, env.keepMs)
  }
}

/* ---------- The event stream ---------- */

export type StreamState = 'off' | 'connected' | 'reconnecting' | 'down'

/** The topic of "topic.type": all but the last part ("music.queue.changed" is on the topic "music.queue"). */
const topicOf = (event: string) => event.slice(0, Math.max(0, event.lastIndexOf('.')))

function wantedTopics(): string[] {
  const t = new Set<string>()
  for (const e of entries.values()) {
    if (e.subs.size === 0) continue
    for (const ev of Object.keys(e.def.events ?? {})) t.add(topicOf(ev))
  }
  return [...t].sort()
}

/** The time a new stream takes to reach the server, roughly: added to what it may have missed. */
const STREAM_TRAVEL_MS = 2_000

/**
 * How long ago the oldest read not followed by a stream left. The server says « resync » if something
 * changed since: otherwise a change between a page's read and its stream would never show.
 */
function missedMs(): number {
  let from = env.now()
  for (const e of entries.values()) {
    if (e.subs.size > 0 && !e.followed && e.readAt !== undefined && Object.keys(e.def.events ?? {}).length > 0) from = Math.min(from, e.readAt)
  }
  return env.now() - from + STREAM_TRAVEL_MS
}

/** A server away for long is asked once a minute at most. */
const STREAM_RETRY_MAX_MS = 60_000

const stream = {
  state: 'off' as StreamState,
  enabled: false,
  source: undefined as EventSource | undefined,
  topics: '',
  timer: undefined as ReturnType<typeof setTimeout> | undefined,
  /** Waiting to open again after a refusal, and how many refusals in a row. */
  retry: undefined as ReturnType<typeof setTimeout> | undefined,
  refused: 0,
  listeners: new Set<() => void>(),
  pending: [] as { name: string; data: unknown }[],
  flushing: false,

  setState(s: StreamState) {
    if (this.state === s) return
    this.state = s
    // Polling stands in for a stream that is down, and stops when it is back.
    for (const e of entries.values()) {
      if (e.subs.size === 0) continue
      if (s === 'connected') {
        if (Object.keys(e.def.events ?? {}).length > 0) stopPoll(e)
      } else startPoll(e)
    }
    for (const fn of [...this.listeners]) fn()
  },

  /** Reopens the stream on the topics now read (after a short delay: views mount in waves). */
  refresh() {
    if (this.timer) clearTimeout(this.timer)
    this.timer = setTimeout(() => this.open(), env.reopenMs)
  },

  open() {
    this.timer = undefined
    const topics = this.enabled ? wantedTopics() : []
    // The listeners depend on the event names too: a new kind of event on a known topic reopens.
    const id = `${topics.join(',')}|${eventNames().join(',')}`
    if (id === this.topics && this.source) return
    this.close()
    this.topics = id
    if (!topics.length || !env.EventSource) {
      this.setState('off')
      return
    }
    const es = new env.EventSource(env.streamUrl(topics, missedMs()), { withCredentials: true })
    this.source = es
    this.setState('reconnecting')
    es.onopen = () => {
      // A new source tells nothing of what it missed: what it would have changed is read again.
      if (this.refused) resyncTopics(topics)
      this.refused = 0
      for (const e of entries.values()) if (e.subs.size > 0 && Object.keys(e.def.events ?? {}).some((ev) => topics.includes(topicOf(ev)))) e.followed = true
      this.setState('connected')
    }
    es.onerror = () => {
      if (es.readyState !== 2) return this.setState('reconnecting')
      // Refused (a proxy's 502 while the server restarts, too many streams): the browser never tries again by itself.
      this.setState('down')
      if (this.source !== es) return
      this.source = undefined
      const wait = Math.min(STREAM_RETRY_MAX_MS, env.retryMs * 2 ** this.refused++)
      this.retry = setTimeout(() => this.again(), wait)
    }
    es.addEventListener('resync', () => resyncTopics(topics))
    for (const name of eventNames()) {
      es.addEventListener(name, (m) => this.receive(name, (m as MessageEvent<string>).data))
    }
  },

  /** Opens a refused stream again; a hidden tab waits to be shown. */
  again() {
    if (this.state === 'down' && !hidden()) this.open()
  },

  close() {
    if (this.retry) clearTimeout(this.retry)
    this.retry = undefined
    this.source?.close()
    this.source = undefined
    this.topics = ''
  },

  receive(name: string, raw: string) {
    ;(globalThis as unknown as { __protoflixData?: { events: { name: string; at: number }[] } }).__protoflixData?.events.push({ name, at: env.now() })
    let data: unknown
    try {
      data = JSON.parse(raw)
    } catch {
      data = undefined
    }
    this.pending.push({ name, data })
    if (this.flushing) return
    this.flushing = true
    // A burst (a scan) becomes one change per entry and one render.
    env.batch(() => {
      this.flushing = false
      const batch = this.pending.splice(0)
      for (const ev of batch) apply(ev.name, ev.data)
    })
  },
}

/** Every event name some resource declares (the stream listens to those only). */
function eventNames(): string[] {
  const n = new Set<string>()
  for (const e of entries.values()) for (const ev of Object.keys(e.def.events ?? {})) if (!ev.endsWith('.*')) n.add(ev)
  return [...n]
}

function effectFor(e: Entry, name: string): EventEffect<unknown> | undefined {
  const evs = e.def.events ?? {}
  return evs[name] ?? evs[`${topicOf(name)}.*`]
}

function apply(name: string, payload: unknown) {
  for (const e of entries.values()) {
    const effect = effectFor(e, name)
    if (!effect) continue
    if (effect === 'signal' || e.snap.data === undefined) {
      changed(e)
      continue
    }
    const next = effect(e.snap.data, payload)
    if (next === RELOAD) changed(e)
    else if (next !== e.snap.data) set(e, { data: next })
  }
}

function resyncTopics(topics: string[]) {
  for (const e of entries.values()) {
    if (Object.keys(e.def.events ?? {}).some((ev) => topics.includes(topicOf(ev)))) changed(e)
  }
}

/** The stream follows the session: on only for a signed-in account on a real server. */
export function setStreamEnabled(on: boolean) {
  if (stream.enabled === on) return
  stream.enabled = on
  stream.refresh()
}

export function useStream(): StreamState {
  return useSyncExternalStore(
    (fn) => {
      stream.listeners.add(fn)
      return () => stream.listeners.delete(fn)
    },
    () => stream.state,
    () => 'off',
  )
}

/** Follows the stream's state outside React (the version watch): returns the unsubscribe function. */
export function onStream(fn: (s: StreamState) => void): () => void {
  const l = () => fn(stream.state)
  stream.listeners.add(l)
  return () => void stream.listeners.delete(l)
}

/* ---------- Visibility ---------- */

const hidden = () => typeof document !== 'undefined' && document.visibilityState === 'hidden'

if (typeof document !== 'undefined') {
  document.addEventListener('visibilitychange', () => {
    if (hidden()) return
    // Back on the tab: what aged while away is read again.
    for (const e of entries.values()) revalidate(e)
    stream.again()
  })
}

/* ---------- Reading ---------- */

/** A resource's current state; reads it (once, shared) and keeps it fresh while shown. */
export function useResource<A extends unknown[], T>(def: Resource<A, T>, ...args: A): Snapshot<T> & { refresh: () => Promise<void> } {
  const key = keyOf(def.name, args)
  const sub = useCallback((fn: () => void) => subscribe(entryFor(def, args), fn), [key]) // eslint-disable-line react-hooks/exhaustive-deps
  const get = useCallback(() => entries.get(key)?.snap ?? entryFor(def, args).snap, [key]) // eslint-disable-line react-hooks/exhaustive-deps
  const snap = useSyncExternalStore(sub, get, () => EMPTY) as Snapshot<T>
  const refresh = useCallback(() => {
    const e = entryFor(def, args)
    e.stale = true
    return load(e)
  }, [key]) // eslint-disable-line react-hooks/exhaustive-deps
  return { ...snap, refresh }
}

const noop = () => () => {}
const empty = () => EMPTY

/** Like useResource, but reads nothing while `enabled` is false (outside the view that needs it). */
export function useResourceIf<A extends unknown[], T>(enabled: boolean, def: Resource<A, T>, ...args: A): Snapshot<T> {
  const key = keyOf(def.name, args)
  const sub = useCallback((fn: () => void) => (enabled ? subscribe(entryFor(def, args), fn) : noop()), [key, enabled]) // eslint-disable-line react-hooks/exhaustive-deps
  const get = useCallback(() => (enabled ? (entries.get(key)?.snap ?? entryFor(def, args).snap) : EMPTY), [key, enabled]) // eslint-disable-line react-hooks/exhaustive-deps
  return useSyncExternalStore(sub, get, empty) as Snapshot<T>
}

/** Subscribes outside React (tests, services): returns the unsubscribe function. */
export function watch<A extends unknown[], T>(def: Resource<A, T>, args: A, onChange: (s: Snapshot<T>) => void): () => void {
  const e = entryFor(def, args)
  return subscribe(e, () => onChange(e.snap as Snapshot<T>))
}

/** The current snapshot, without subscribing. */
export function read<A extends unknown[], T>(def: Resource<A, T>, ...args: A): Snapshot<T> {
  return (entries.get(keyOf(def.name, args))?.snap ?? EMPTY) as Snapshot<T>
}

/** The data without subscribing (an instant first paint from a list's row). */
export function peek<A extends unknown[], T>(def: Resource<A, T>, ...args: A): T | undefined {
  return entries.get(keyOf(def.name, args))?.snap.data as T | undefined
}

/** Reads (or re-reads) a resource outside React: loaders, prefetch on hover. */
export function prefetch<A extends unknown[], T>(def: Resource<A, T>, ...args: A): Promise<void> {
  const e = entryFor(def, args)
  return isStale(e) ? load(e) : Promise.resolve()
}

/* ---------- Writing ---------- */

type Touch = { def: Resource<never, unknown>; args: unknown[] }

/**
 * After a change on the server: what was read before it is out of date,
 * including a read still in flight (it left before the change and would
 * bring back the old state). That read is dropped and a new one starts.
 */
function reread(e: Entry) {
  if (e.inflight) {
    e.ctrl?.abort()
    e.inflight = undefined
    e.ctrl = undefined
  }
  e.again = false
  e.stale = true
  revalidate(e)
}

/** A resource with its arguments, for mutations. */
export const at = <A extends unknown[], T>(def: Resource<A, T>, ...args: A) => ({ def, args }) as unknown as Touch & { __t?: T }

export type Optimistic<T> = { target: Touch & { __t?: T }; update: (current: T) => T }

/**
 * Runs a change on the server. Optimistic updates show at once and are
 * undone if the server refuses; the listed resources are read again after.
 */
export async function mutate<R>(run: () => Promise<R>, opts: { optimistic?: Optimistic<unknown>[]; invalidate?: Touch[] } = {}): Promise<R> {
  const undo: { e: Entry; data: unknown }[] = []
  for (const o of opts.optimistic ?? []) {
    const e = entryFor(o.target.def as Resource<unknown[], unknown>, o.target.args)
    if (e.snap.data === undefined) continue
    undo.push({ e, data: e.snap.data })
    set(e, { data: o.update(e.snap.data) })
  }
  try {
    const result = await run()
    for (const t of [...(opts.invalidate ?? []), ...(opts.optimistic ?? []).map((o) => o.target)]) {
      const e = entries.get(keyOf(t.def.name, t.args))
      if (e) reread(e)
    }
    return result
  } catch (err) {
    for (const u of undo.reverse()) set(u.e, { data: u.data })
    throw err
  }
}

/** Stores what the server just returned (the answer to a change), without reading again. */
export function put<A extends unknown[], T>(def: Resource<A, T>, args: A, data: T) {
  const e = entryFor(def, args)
  e.stale = false
  set(e, { data, error: undefined, status: 'ready', at: env.now() })
}

/** Marks every entry of a resource stale (all argument sets), and re-reads those shown. */
export function invalidate(def: { readonly name: string }) {
  for (const e of entries.values()) {
    if (e.def.name === def.name) reread(e)
  }
}

/* ---------- Account boundary ---------- */

/** Another account (or none): nothing read for the previous one may show. */
export function resetStore() {
  for (const [key, e] of entries) {
    e.ctrl?.abort()
    e.ctrl = undefined
    e.inflight = undefined
    e.again = false
    stopPoll(e)
    if (e.gc) clearTimeout(e.gc)
    e.gc = undefined
    if (e.def.persist && env.storage) env.storage.removeItem(persistKey(e.key))
    if (e.subs.size === 0) {
      entries.delete(key)
      continue
    }
    // Still shown: emptied in place (its readers keep their subscription), then read again.
    e.stale = true
    set(e, EMPTY)
    startPoll(e)
    void load(e)
  }
  stream.close()
  stream.refresh()
}

/* ---------- Helpers for event effects ---------- */

type WithId = { id: string }

/** Complete payload: replaces (or adds) the item with the same id in a list. */
export const upsertById =
  <T extends WithId>(accepts: (item: T) => boolean = () => true) =>
  (list: T[], payload: unknown): T[] => {
    const item = payload as T
    if (!item || typeof item.id !== 'string') return list
    const i = list.findIndex((x) => x.id === item.id)
    if (!accepts(item)) return i < 0 ? list : list.filter((x) => x.id !== item.id)
    if (i < 0) return [item, ...list]
    const next = list.slice()
    next[i] = item
    return next
  }

/** A deletion ({id}): drops the item from a list. */
export const removeById =
  <T extends WithId>() =>
  (list: T[], payload: unknown): T[] => {
    const id = (payload as WithId | undefined)?.id
    return id && list.some((x) => x.id === id) ? list.filter((x) => x.id !== id) : list
  }

/** Partial payload: copies only the named fields onto the item with the same id. */
export const mergeById =
  <T extends WithId>(fields: (keyof T)[]) =>
  (list: T[], payload: unknown): T[] => {
    const p = payload as Partial<T> & WithId
    const i = list.findIndex((x) => x.id === p?.id)
    if (i < 0) return list
    const next = list.slice()
    const merged = { ...next[i] }
    for (const f of fields) if (f in p) merged[f] = p[f] as T[keyof T]
    next[i] = merged
    return next
  }

/* ---------- Development ---------- */

if (import.meta.env?.DEV && typeof window !== 'undefined' && new URLSearchParams(window.location.search).has('debug')) {
  ;(window as unknown as { __protoflixData: unknown }).__protoflixData = {
    entries: () =>
      [...entries.values()].map((e) => ({ key: e.key, status: e.snap.status, readers: e.subs.size, ageMs: e.snap.at ? env.now() - e.snap.at : null, stale: e.stale })),
    stream: () => ({ state: stream.state, topics: stream.topics }),
    data: (key: string) => entries.get(key)?.snap.data,
    events: [] as { name: string; at: number }[],
  }
}
