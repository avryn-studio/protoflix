/*
 * The first seconds of the next episode, downloaded during the countdown (nextUp.ts) and held in
 * memory: its playlist, its init segment and its first media segments. The next player's hls.js
 * reads them through the loaders below instead of the network, so its picture comes at once.
 *
 * The server's HLS files are not cacheable (no-store: a seek rewrites the same names), so the
 * browser's HTTP cache cannot do this. Each held response is handed over once; whatever was not
 * used is let go with the prepared session (dropPrefetched).
 */
import type Hls from 'hls.js/light'
import type { HlsConfig, Loader, LoaderCallbacks, LoaderConfiguration, LoaderContext } from 'hls.js/light'

/** How much is downloaded ahead: enough to start and play while hls.js takes over. */
export const AHEAD_SECONDS = 10
/** At most this much in memory (a 4K file copied as is weighs some 15 MB per 2 s segment). */
export const AHEAD_BYTES = 64 * 1024 * 1024
/** Between two readings of a playlist the server has not written yet. */
const POLL_MS = 300

type Held = Promise<ArrayBuffer | string | null>

const held = new Map<string, Held>()
/** The downloads (cancelled when let go), and the asking for more (stopped once handed over). */
let run: { owner: string; fetches: AbortController; asking: AbortController } | null = null

/** What was not claimed is let go this long after the hand-over. */
const KEEP_AFTER_MS = 60_000

/** The response held for this address, handed over once (later asks go to the network). */
export function claim(url: string): Held | undefined {
  const h = held.get(url)
  if (h) held.delete(url)
  return h
}

/** Stops what is being downloaded and lets go of what is held; with an owner, only if held for that session. */
export function dropPrefetched(owner?: string) {
  if (owner !== undefined && run?.owner !== owner) return
  run?.fetches.abort()
  run?.asking.abort()
  run = null
  held.clear()
}

/**
 * The next player took the prepared session: nothing more is asked (it reads the rest itself,
 * and the same segment would come twice), what is on its way still arrives; the rest goes later.
 */
export function handOverPrefetched() {
  const r = run
  if (!r) return
  r.asking.abort()
  setTimeout(() => run === r && dropPrefetched(), KEEP_AFTER_MS)
}

/** A media playlist as far as it is written: its init segment, its segments and whether it is complete. */
export function parsePlaylist(text: string, base: string): { init?: string; segments: { url: string; seconds: number }[]; complete: boolean } {
  const out: { init?: string; segments: { url: string; seconds: number }[]; complete: boolean } = { segments: [], complete: false }
  let seconds = 0
  for (const raw of text.split('\n')) {
    const line = raw.trim()
    if (line.startsWith('#EXT-X-MAP:')) {
      const uri = /URI="([^"]+)"/.exec(line)?.[1]
      if (uri) out.init = new URL(uri, base).href
    } else if (line.startsWith('#EXTINF:')) seconds = parseFloat(line.slice(8)) || 0
    else if (line === '#EXT-X-ENDLIST') out.complete = true
    else if (line && !line.startsWith('#')) {
      out.segments.push({ url: new URL(line, base).href, seconds })
      seconds = 0
    }
  }
  return out
}

const wait = (ms: number, signal: AbortSignal) =>
  new Promise<void>((done) => {
    const t = setTimeout(done, ms)
    signal.addEventListener('abort', () => (clearTimeout(t), done()), { once: true })
  })

/**
 * Downloads the start of a stream: its playlist (asked again until the server has written
 * enough), then its init segment and segments up to AHEAD_SECONDS. One stream at a time: a new
 * one lets the previous go.
 */
export async function prefetchStream(playlistUrl: string, owner = ''): Promise<void> {
  dropPrefetched()
  const mine = { owner, fetches: new AbortController(), asking: new AbortController() }
  run = mine
  const signal = mine.asking.signal
  const base = new URL(playlistUrl, window.location.href).href
  const get = (url: string, as: 'text' | 'arrayBuffer'): Held =>
    fetch(url, { credentials: 'include', cache: 'no-store', signal: mine.fetches.signal })
      .then((r): Held => (!r.ok ? Promise.resolve(null) : as === 'text' ? r.text() : r.arrayBuffer()))
      .catch(() => null)

  const asked = new Set<string>()
  let seconds = 0
  let bytes = 0
  const take = (url: string): Held => {
    asked.add(url)
    const h = get(url, 'arrayBuffer')
    held.set(url, h)
    return h
  }
  while (!signal.aborted) {
    const text = await get(base, 'text')
    if (signal.aborted) return
    if (typeof text === 'string') {
      // The latest copy: the player's first reading of the playlist is served from it.
      held.set(base, Promise.resolve(text))
      const p = parsePlaylist(text, base)
      if (p.init && !asked.has(p.init)) void take(p.init)
      // One segment after the other: the bytes held are counted before the next is asked
      // (a 4K file copied as is weighs some 15 MB per segment).
      for (const s of p.segments) {
        if (seconds >= AHEAD_SECONDS || bytes >= AHEAD_BYTES || signal.aborted) break
        if (asked.has(s.url)) continue
        seconds += s.seconds
        const b = await take(s.url)
        if (b instanceof ArrayBuffer) bytes += b.byteLength
      }
      if (signal.aborted) return
      if (seconds >= AHEAD_SECONDS || bytes >= AHEAD_BYTES || p.complete) return
    }
    await wait(POLL_MS, signal)
  }
}

/**
 * hls.js loaders that serve what was downloaded ahead, then go to the network as usual. A
 * response from memory carries no transfer time, so the automatic quality learns nothing from it.
 */
export function memoryLoaders(H: typeof Hls): Pick<HlsConfig, 'fLoader' | 'pLoader'> {
  const Base = H.DefaultConfig.loader as unknown as new (config: HlsConfig) => Loader<LoaderContext>
  class Memory extends Base {
    // Aborted or destroyed while the held response was awaited: nothing is said any more.
    private gone = false
    abort() {
      this.gone = true
      super.abort()
    }
    destroy() {
      this.gone = true
      super.destroy()
    }
    load(context: LoaderContext, config: LoaderConfiguration, callbacks: LoaderCallbacks<LoaderContext>) {
      // hls.js says rangeEnd 0 for a whole file: only a real byte range goes to the network.
      const h = !context.rangeEnd ? claim(context.url) : undefined
      if (!h) return super.load(context, config, callbacks)
      this.context = context
      void h.then((data) => {
        const stats = this.stats
        if (this.gone || !stats) return
        const wanted = context.responseType === 'arraybuffer' ? data instanceof ArrayBuffer : typeof data === 'string'
        if (!data || !wanted) return super.load(context, config, callbacks)
        const at = performance.now()
        const size = typeof data === 'string' ? data.length : data.byteLength
        stats.loading.start = stats.loading.first = stats.loading.end = at
        stats.loaded = stats.total = size
        callbacks.onSuccess({ url: context.url, data }, stats, context, null)
      })
    }
  }
  return {
    fLoader: Memory as unknown as HlsConfig['fLoader'],
    pLoader: Memory as unknown as HlsConfig['pLoader'],
  }
}
